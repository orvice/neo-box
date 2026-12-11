// Package hetzneracct implements the Hetzner Cloud connection provider and
// live-read helpers for HetznerService RPCs.
package hetzneracct

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"go.orx.me/apps/neo-box/internal/hetzner"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
)

// Connections is what the Manager needs from the connection service (*connection.Service).
type Connections interface {
	Open(c *connrepo.Connection, config, secret any) error
	RecordStatus(ctx context.Context, id string, err error)
	Get(ctx context.Context, userID, id string) (*connrepo.Connection, error)
}

// Config tunes Hetzner API clients created by this manager.
type Config struct {
	Endpoint string
	// RetryBackoff overrides the SDK retry backoff (tests).
	RetryBackoff func(retries int) time.Duration
	// Limiter returns the rate limiter of a new connection; nil means hetzner.NewLimiter.
	Limiter func() *rate.Limiter
	// Now overrides the clock used for server metrics windows (tests); nil uses time.Now.
	Now func() time.Time
}

// Manager owns per-connection rate limiters and builds authenticated API clients.
type Manager struct {
	cfg   Config
	conns Connections

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

// New creates a Manager.
func New(cfg Config, conns Connections) *Manager {
	return &Manager{
		cfg:      cfg,
		conns:    conns,
		limiters: make(map[string]*rate.Limiter),
	}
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
	opts := hetzner.Options{
		Endpoint: m.cfg.Endpoint,
		Token:    token,
		Limiter:  limiter,
	}
	if m.cfg.RetryBackoff != nil {
		opts.BackoffFunc = m.cfg.RetryBackoff
	}
	return hetzner.New(opts)
}

// Account is a Hetzner Cloud connection opened for one request.
type Account struct {
	m    *Manager
	conn *connrepo.Connection
	api  *hetzner.Client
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
	return &Account{m: m, conn: c, api: api}, nil
}

func (m *Manager) now() time.Time {
	if m.cfg.Now != nil {
		return m.cfg.Now().UTC()
	}
	return time.Now().UTC()
}
