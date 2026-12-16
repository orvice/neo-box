// Package hetzneracct implements the Hetzner Cloud connection provider,
// live-read helpers for HetznerService RPCs, the Day-2 changes Neo Box makes
// (every one logged before it is sent, see operations.go), the scheduled
// snapshot policies (snapshot_policy.go) and the background inspection
// (inspect.go): daily resource and cost snapshots (daily.go) and alerts.
package hetzneracct

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"golang.org/x/time/rate"

	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/notify"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// Connections is what the Manager needs from the connection service (*connection.Service).
type Connections interface {
	Open(c *connrepo.Connection, config, secret any) error
	RecordStatus(ctx context.Context, id string, err error)
	Get(ctx context.Context, userID, id string) (*connrepo.Connection, error)
	GetByID(ctx context.Context, id string) (*connrepo.Connection, error)
	List(ctx context.Context, f connrepo.Filter) ([]*connrepo.Connection, error)
}

// Config tunes Hetzner API clients created by this manager.
type Config struct {
	Endpoint string
	// RetryBackoff overrides the SDK retry backoff (tests).
	RetryBackoff func(retries int) time.Duration
	// Limiter returns the rate limiter of a new connection; nil means hetzner.NewLimiter.
	Limiter func() *rate.Limiter
	// Now overrides the clock (metrics windows, operation log); nil uses time.Now.
	Now func() time.Time
	// ActionTimeout is how long a change waits for its Hetzner action to
	// finish before the operation is logged as unknown (default 2m).
	ActionTimeout time.Duration
	// ScheduledActionTimeout is the same for scheduled snapshots, which run
	// in the background and may take long (default 30m).
	ScheduledActionTimeout time.Duration
	// PollBackoff overrides how often an action is polled (tests).
	PollBackoff func(retries int) time.Duration
	// RateLimitRetries is how often a write answered with 429 is sent
	// again (default 3). Other write failures are never retried.
	RateLimitRetries int
	// InspectSchedule is the cron expression of the background inspection
	// (daily snapshot and alerts); empty means DefaultInspectSchedule and
	// "-" turns the inspection off.
	InspectSchedule string
	// InspectOnStart also inspects once when the Manager starts, so a
	// restart does not wait for the next scheduled run.
	InspectOnStart bool
}

func (c Config) actionTimeout() time.Duration {
	if c.ActionTimeout > 0 {
		return c.ActionTimeout
	}
	return 2 * time.Minute
}

func (c Config) scheduledActionTimeout() time.Duration {
	if c.ScheduledActionTimeout > 0 {
		return c.ScheduledActionTimeout
	}
	return 30 * time.Minute
}

func (c Config) rateLimitRetries() int {
	if c.RateLimitRetries > 0 {
		return c.RateLimitRetries
	}
	return 3
}

// Manager owns per-connection rate limiters, builds authenticated API
// clients, logs changes, and runs the snapshot scheduler.
type Manager struct {
	cfg   Config
	repo  hzrepo.Repository
	conns Connections
	newID func() string

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	notifier notify.Notifier
	cron     *cron.Cron
	entries  map[string]cron.EntryID // policy key -> entry
	running  map[string]struct{}     // policy keys with a run in progress
	runCtx   context.Context         // set by Start; scheduled runs use it
	wg       sync.WaitGroup          // in-flight scheduled runs
	// inspecting is set while an inspection of all connections runs.
	inspecting bool

	// locks holds a mutex per resource a change reads and then writes,
	// keyed by kind, connection and id (see lockResource).
	locks sync.Map
}

// New creates a Manager. Call Start to run scheduled snapshot policies and the
// background inspection.
func New(cfg Config, r hzrepo.Repository, conns Connections) *Manager {
	return &Manager{
		cfg:      cfg,
		repo:     r,
		conns:    conns,
		newID:    uuid.NewString,
		limiters: make(map[string]*rate.Limiter),
		entries:  make(map[string]cron.EntryID),
		running:  make(map[string]struct{}),
	}
}

// SetNotifier makes failed scheduled snapshots and the background inspection
// raise alerts.
func (m *Manager) SetNotifier(n notify.Notifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifier = n
}

func (m *Manager) limiter(connectionID string) *rate.Limiter {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.limiters[connectionID]
	if !ok {
		if m.cfg.Limiter != nil {
			l = m.cfg.Limiter()
		} else {
			l = hetzner.NewLimiter()
		}
		m.limiters[connectionID] = l
	}
	return l
}

func (m *Manager) forget(connectionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.limiters, connectionID)
}

func (m *Manager) newAPIClient(token string, limiter *rate.Limiter) (*hetzner.Client, error) {
	return m.newClient(token, limiter, false)
}

// newWriteClient builds the client changes are sent with. It never retries a
// request: a write whose answer was lost must not be sent twice.
func (m *Manager) newWriteClient(token string, limiter *rate.Limiter) (*hetzner.Client, error) {
	return m.newClient(token, limiter, true)
}

func (m *Manager) newClient(token string, limiter *rate.Limiter, write bool) (*hetzner.Client, error) {
	opts := hetzner.Options{
		Endpoint: m.cfg.Endpoint,
		Token:    token,
		Limiter:  limiter,
		NoRetry:  write,
	}
	if m.cfg.RetryBackoff != nil {
		opts.BackoffFunc = m.cfg.RetryBackoff
	}
	if m.cfg.PollBackoff != nil {
		opts.PollBackoff = m.cfg.PollBackoff
	}
	return hetzner.New(opts)
}

// Account is a Hetzner Cloud connection opened for one request.
type Account struct {
	m    *Manager
	conn *connrepo.Connection
	api  *hetzner.Client
	// write sends changes; see Manager.newWriteClient.
	write *hetzner.Client
}

// Open decrypts c's credentials and prepares a rate-limited client. c must be a Hetzner connection.
func (m *Manager) Open(c *connrepo.Connection) (*Account, error) {
	if c.Provider != hetzner.ProviderType {
		return nil, fmt.Errorf("connection %s is not a Hetzner Cloud connection", c.ID)
	}
	var (
		cfg hetzner.ConnectionConfig
		sec hetzner.ConnectionSecret
	)
	if err := m.conns.Open(c, &cfg, &sec); err != nil {
		return nil, err
	}
	api, err := m.newAPIClient(sec.APIToken, m.limiter(c.ID))
	if err != nil {
		return nil, err
	}
	write, err := m.newWriteClient(sec.APIToken, m.limiter(c.ID))
	if err != nil {
		return nil, err
	}
	return &Account{m: m, conn: c, api: api, write: write}, nil
}

func (m *Manager) now() time.Time {
	if m.cfg.Now != nil {
		return m.cfg.Now().UTC()
	}
	return time.Now().UTC()
}
