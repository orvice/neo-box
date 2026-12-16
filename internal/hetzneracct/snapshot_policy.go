package hetzneracct

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"github.com/robfig/cron/v3"

	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/notify"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// Labels Neo Box puts on the snapshots its scheduler takes. Retention only
// ever deletes snapshots that carry both, so manual snapshots are safe.
const (
	ScheduledSnapshotLabel = ReservedLabelPrefix + "scheduled-snapshot"
	ScheduledServerLabel   = ReservedLabelPrefix + "server-id"
)

const (
	defaultDescriptionPrefix = "neobox"
	// minPolicyInterval is the shortest time between two runs of a
	// policy; snapshots are billed storage.
	minPolicyInterval = time.Hour
)

// CronParser accepts standard 5-field expressions, descriptors such as
// "@daily", and an optional "CRON_TZ=Area/City " prefix.
var CronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// ValidateCron checks a schedule and that it runs at most once an hour.
func ValidateCron(expr string) error {
	sched, err := CronParser.Parse(strings.TrimSpace(expr))
	if err != nil {
		return &FieldError{Field: "cron_expr", Message: "is not a valid cron schedule: " + err.Error()}
	}
	t := time.Now()
	for i := 0; i < 24; i++ {
		next := sched.Next(t)
		if next.IsZero() {
			return &FieldError{Field: "cron_expr", Message: "never runs"}
		}
		after := sched.Next(next)
		if !after.IsZero() && after.Sub(next) < minPolicyInterval {
			return &FieldError{Field: "cron_expr", Message: "must run at most once an hour"}
		}
		t = next
	}
	return nil
}

// SnapshotPolicy is a server's snapshot schedule.
type SnapshotPolicy struct {
	hzrepo.Policy
	// NextRun is when the scheduler runs it next; zero when it is disabled
	// or not scheduled in this process.
	NextRun time.Time
}

// SnapshotPolicyInput is a policy as requested.
type SnapshotPolicyInput struct {
	Enabled           bool
	CronExpr          string
	RetentionCount    int
	DescriptionPrefix string
}

func policyKey(connectionID, serverID string) string { return connectionID + "/" + serverID }

func (m *Manager) withNextRun(p *hzrepo.Policy) SnapshotPolicy {
	return SnapshotPolicy{Policy: *p, NextRun: m.NextRun(p.ConnectionID, p.ServerID)}
}

// SnapshotPolicy returns the server's policy, or nil when it has none.
func (a *Account) SnapshotPolicy(ctx context.Context, serverID int64) (*SnapshotPolicy, error) {
	p, err := a.m.repo.GetPolicy(ctx, a.conn.ID, formatID(serverID))
	if errors.Is(err, hzrepo.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := a.m.withNextRun(p)
	return &out, nil
}

// SnapshotPolicies returns every policy of the connection.
func (a *Account) SnapshotPolicies(ctx context.Context) ([]SnapshotPolicy, error) {
	ps, err := a.m.repo.ListPolicies(ctx, a.conn.UserID, a.conn.ID)
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotPolicy, 0, len(ps))
	for _, p := range ps {
		out = append(out, a.m.withNextRun(p))
	}
	return out, nil
}

// UpsertSnapshotPolicy creates or replaces the server's policy and
// (re)schedules it.
func (a *Account) UpsertSnapshotPolicy(ctx context.Context, serverID int64, in SnapshotPolicyInput) (*SnapshotPolicy, error) {
	in.CronExpr = strings.TrimSpace(in.CronExpr)
	if err := ValidateCron(in.CronExpr); err != nil {
		return nil, err
	}
	if in.RetentionCount < 1 || in.RetentionCount > maxPolicyRetention {
		return nil, &FieldError{Field: "retention_count", Message: fmt.Sprintf("must be between 1 and %d", maxPolicyRetention)}
	}
	in.DescriptionPrefix = strings.TrimSpace(in.DescriptionPrefix)
	if in.DescriptionPrefix == "" {
		in.DescriptionPrefix = defaultDescriptionPrefix
	}
	if len(in.DescriptionPrefix) > maxPolicyPrefixLength {
		return nil, &FieldError{Field: "description_prefix", Message: "is too long"}
	}
	if _, err := a.GetServer(ctx, serverID); err != nil {
		return nil, err
	}
	p := &hzrepo.Policy{
		ConnectionID: a.conn.ID, ServerID: formatID(serverID), UserID: a.conn.UserID,
		Enabled: in.Enabled, CronExpr: in.CronExpr, RetentionCount: in.RetentionCount,
		DescriptionPrefix: in.DescriptionPrefix, UpdatedAt: a.m.now(),
	}
	if err := a.m.repo.UpsertPolicy(ctx, p); err != nil {
		return nil, err
	}
	stored, err := a.m.repo.GetPolicy(ctx, p.ConnectionID, p.ServerID)
	if err != nil {
		return nil, err
	}
	a.m.schedule(ctx, stored)
	out := a.m.withNextRun(stored)
	return &out, nil
}

// DeleteSnapshotPolicy removes the server's policy and its schedule.
// Snapshots it already took stay.
func (a *Account) DeleteSnapshotPolicy(ctx context.Context, serverID int64) error {
	id := formatID(serverID)
	if err := a.m.repo.DeletePolicy(ctx, a.conn.ID, id); err != nil {
		return err
	}
	a.m.unschedule(a.conn.ID, id)
	return nil
}

// --- scheduler ---

// Start fails operations an earlier process left pending, starts the cron
// scheduler (snapshot policies and the hourly inspection), and loads the
// enabled snapshot policies. Runs stop being
// started when ctx is cancelled; in-flight runs are cancelled with it. The
// scheduler assumes a single neo-box process.
func (m *Manager) Start(ctx context.Context) error {
	logger := log.FromContext(ctx)
	n, err := m.repo.MarkPendingUnknown(ctx, "interrupted by server restart; the change may or may not have been made", m.now())
	if err != nil {
		return err
	}
	if n > 0 {
		logger.Warn("marked interrupted hetzner operations unknown", "count", n)
	}
	m.mu.Lock()
	m.runCtx = ctx
	m.cron = cron.New(cron.WithParser(CronParser))
	if schedule := m.cfg.InspectSchedule; schedule != "-" {
		if schedule == "" {
			schedule = DefaultInspectSchedule
		}
		if _, err := m.cron.AddFunc(schedule, func() { m.runInspection(ctx) }); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("hetzner inspection schedule %q: %w", schedule, err)
		}
	}
	m.cron.Start()
	c := m.cron
	m.mu.Unlock()
	if m.cfg.InspectSchedule != "-" && m.cfg.InspectOnStart {
		go m.runInspection(ctx)
	}
	go func() {
		<-ctx.Done()
		<-c.Stop().Done()
	}()
	return m.ReloadSchedules(ctx)
}

func (m *Manager) runInspection(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	m.wg.Add(1)
	defer m.wg.Done()
	m.InspectAll(ctx)
}

// Wait blocks until in-flight scheduled runs have returned (after the Start
// context is cancelled).
func (m *Manager) Wait() { m.wg.Wait() }

// ReloadSchedules replaces every cron entry with the enabled policies.
func (m *Manager) ReloadSchedules(ctx context.Context) error {
	policies, err := m.repo.ListEnabledPolicies(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.cron == nil {
		m.mu.Unlock()
		return nil
	}
	for key, id := range m.entries {
		m.cron.Remove(id)
		delete(m.entries, key)
	}
	m.mu.Unlock()
	for _, p := range policies {
		m.schedule(ctx, p)
	}
	log.FromContext(ctx).Info("hetzner snapshot schedules loaded", "count", len(policies))
	return nil
}

// schedule (re)registers a policy's cron entry; a disabled policy is only
// unscheduled. It does nothing before Start.
func (m *Manager) schedule(ctx context.Context, p *hzrepo.Policy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cron == nil {
		return
	}
	key := policyKey(p.ConnectionID, p.ServerID)
	if id, ok := m.entries[key]; ok {
		m.cron.Remove(id)
		delete(m.entries, key)
	}
	if !p.Enabled {
		return
	}
	connID, serverID := p.ConnectionID, p.ServerID
	id, err := m.cron.AddFunc(p.CronExpr, func() { m.runScheduled(connID, serverID) })
	if err != nil {
		log.FromContext(ctx).Warn("skipping hetzner snapshot policy with invalid cron", "connection_id", connID, "server_id", serverID, "cron", p.CronExpr, "err", err)
		return
	}
	m.entries[key] = id
}

func (m *Manager) unschedule(connectionID, serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := policyKey(connectionID, serverID)
	if id, ok := m.entries[key]; ok && m.cron != nil {
		m.cron.Remove(id)
	}
	delete(m.entries, key)
}

func (m *Manager) unscheduleConnection(connectionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, id := range m.entries {
		if strings.HasPrefix(key, connectionID+"/") {
			if m.cron != nil {
				m.cron.Remove(id)
			}
			delete(m.entries, key)
		}
	}
}

// NextRun returns when a policy runs next, or zero.
func (m *Manager) NextRun(connectionID, serverID string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cron == nil {
		return time.Time{}
	}
	id, ok := m.entries[policyKey(connectionID, serverID)]
	if !ok {
		return time.Time{}
	}
	return m.cron.Entry(id).Next
}

func (m *Manager) runScheduled(connectionID, serverID string) {
	m.mu.Lock()
	ctx := m.runCtx
	m.mu.Unlock()
	if ctx == nil || ctx.Err() != nil {
		return
	}
	m.wg.Add(1)
	defer m.wg.Done()
	if err := m.RunSnapshotPolicy(ctx, connectionID, serverID); err != nil && !errors.Is(err, errPolicyRunning) {
		log.FromContext(ctx).Warn("scheduled hetzner snapshot failed", "connection_id", connectionID, "server_id", serverID, "err", err)
	}
}

var errPolicyRunning = errors.New("a scheduled snapshot of this server is already running")

// RunSnapshotPolicy takes a scheduled snapshot of the policy's server, then
// deletes the scheduled snapshots of that server beyond the newest
// RetentionCount, and records the outcome on the policy. Only snapshots with
// the Neo Box scheduled labels are ever deleted. A failed run raises an
// alert when a notifier is set.
func (m *Manager) RunSnapshotPolicy(ctx context.Context, connectionID, serverID string) error {
	key := policyKey(connectionID, serverID)
	m.mu.Lock()
	if _, busy := m.running[key]; busy {
		m.mu.Unlock()
		return errPolicyRunning
	}
	m.running[key] = struct{}{}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, key)
		m.mu.Unlock()
	}()

	policy, err := m.repo.GetPolicy(ctx, connectionID, serverID)
	if err != nil {
		return err
	}
	if !policy.Enabled {
		return nil
	}
	conn, err := m.conns.GetByID(ctx, connectionID)
	if err != nil {
		return fmt.Errorf("load connection: %w", err)
	}
	serverName, runErr := m.runPolicy(ctx, conn, policy)

	status, msg := hzrepo.RunSucceeded, ""
	if runErr != nil {
		status, msg = hzrepo.RunFailed, truncate(runErr.Error(), maxErrorChars)
	}
	rctx := context.WithoutCancel(ctx)
	if err := m.repo.RecordPolicyRun(rctx, connectionID, serverID, m.now(), status, msg); err != nil && !errors.Is(err, hzrepo.ErrNotFound) {
		log.FromContext(ctx).Warn("record hetzner snapshot policy run failed", "connection_id", connectionID, "server_id", serverID, "err", err)
	}
	if runErr != nil && !errors.Is(runErr, ErrBusy) {
		if serverName == "" {
			serverName = "#" + serverID
		}
		m.notify(rctx, notify.Alert{
			UserID: policy.UserID, Source: "hetzner", ConnectionID: connectionID, Kind: "snapshot_failed",
			Key:      fmt.Sprintf("hetzner:snapshot_failed:%s:%s:%s", connectionID, serverID, m.now().UTC().Format("2006-01-02T15")),
			Severity: notify.Warning,
			Title:    fmt.Sprintf("Scheduled snapshot of Hetzner server %s failed", serverName),
			Body:     msg,
			Link:     fmt.Sprintf("/connections/%s", connectionID),
		})
	}
	return runErr
}

func (m *Manager) notify(ctx context.Context, a notify.Alert) {
	m.mu.Lock()
	n := m.notifier
	m.mu.Unlock()
	if n != nil {
		n.Notify(ctx, a)
	}
}

func (m *Manager) runPolicy(ctx context.Context, conn *connrepo.Connection, p *hzrepo.Policy) (serverName string, err error) {
	acct, err := m.Open(conn)
	if err != nil {
		return "", err
	}
	serverID, err := ParseID(p.ServerID, "server_id")
	if err != nil {
		return "", err
	}
	stamp := m.now().UTC().Format("2006-01-02 15:04 UTC")
	prefix := strings.TrimSpace(p.DescriptionPrefix)
	if prefix == "" {
		prefix = defaultDescriptionPrefix
	}
	labels := map[string]string{
		ScheduledSnapshotLabel: "true",
		ScheduledServerLabel:   p.ServerID,
	}
	res, err := acct.createSnapshot(ctx, schedulerActor, serverID, prefix+" "+stamp, labels, "scheduled_snapshot", m.cfg.scheduledActionTimeout())
	if err != nil {
		return "", fmt.Errorf("create snapshot: %w", err)
	}
	name := ""
	if res.Operation != nil {
		name = res.Operation.ResourceName
	}
	if !res.Completed {
		return name, fmt.Errorf("the snapshot did not finish in time (%s); retention skipped", res.Operation.Error)
	}
	if err := acct.pruneScheduledSnapshots(ctx, serverID, p.RetentionCount); err != nil {
		return name, fmt.Errorf("snapshot created, but retention cleanup failed: %w", err)
	}
	return name, nil
}

// pruneScheduledSnapshots deletes the scheduled snapshots of a server beyond
// the newest keep. It lists by the Neo Box labels and checks them again on
// every candidate, so a manual snapshot is never deleted.
func (a *Account) pruneScheduledSnapshots(ctx context.Context, serverID int64, keep int) error {
	selector := fmt.Sprintf("%s=true,%s=%s", ScheduledSnapshotLabel, ScheduledServerLabel, formatID(serverID))
	imgs, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.Image, *hcloud.Response, error) {
		return a.api.HC.Image.List(ctx, hcloud.ImageListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage, LabelSelector: selector},
			Type:     []hcloud.ImageType{hcloud.ImageTypeSnapshot},
		})
	})
	if err != nil {
		return a.classify(ctx, err)
	}
	scheduled := imgs[:0]
	for _, img := range imgs {
		if img == nil || img.Type != hcloud.ImageTypeSnapshot ||
			img.Labels[ScheduledSnapshotLabel] != "true" || img.Labels[ScheduledServerLabel] != formatID(serverID) {
			continue
		}
		scheduled = append(scheduled, img)
	}
	sort.Slice(scheduled, func(i, j int) bool {
		if !scheduled[i].Created.Equal(scheduled[j].Created) {
			return scheduled[i].Created.After(scheduled[j].Created)
		}
		return scheduled[i].ID > scheduled[j].ID
	})
	if len(scheduled) <= keep {
		return nil
	}
	var errs []error
	for _, img := range scheduled[keep:] {
		if img.Status == hcloud.ImageStatusCreating {
			continue
		}
		if _, err := a.deleteSnapshot(ctx, schedulerActor, img.ID, "prune_scheduled_snapshot"); err != nil {
			errs = append(errs, fmt.Errorf("delete snapshot %d: %w", img.ID, err))
		}
	}
	return errors.Join(errs...)
}
