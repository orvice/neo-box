package hetzneracct

import (
	"context"
	"fmt"
	"strings"
	"time"

	"butterfly.orx.me/core/log"

	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// DailySnapshot is one UTC day's resource counts and estimated monthly cost
// of a connection (see hzrepo.DailySnapshot).
type DailySnapshot = hzrepo.DailySnapshot

// MaxSnapshotDays is the longest range ListDailySnapshots serves.
const MaxSnapshotDays = 366

// DefaultSnapshotDays is the range used when none is asked for.
const DefaultSnapshotDays = 30

// IncompleteError means a read the daily snapshot needs failed, so nothing
// was stored: a snapshot with missing resources would show up in the trend as
// a drop in cost.
type IncompleteError struct{ Issues []ReadIssue }

func (e *IncompleteError) Error() string {
	parts := make([]string, 0, len(e.Issues))
	for _, is := range e.Issues {
		parts = append(parts, is.Source+": "+is.Message)
	}
	if len(parts) == 0 {
		return "Hetzner Cloud could not be read completely, so no snapshot was stored"
	}
	return "Hetzner Cloud could not be read completely, so no snapshot was stored (" + strings.Join(parts, "; ") + ")"
}

// billableSources are the lists the monthly cost estimate and the daily
// snapshot are made from (ssh keys, firewalls and networks are not billed).
var billableSources = map[string]bool{
	"servers": true, "volumes": true, "images": true, "load_balancers": true,
	"primary_ips": true, "floating_ips": true, "pricing": true,
}

func isBillable(source string) bool { return billableSources[source] }

func dayOf(t time.Time) string { return t.UTC().Format(hzrepo.DayLayout) }

// dailySnapshot builds the snapshot of day from what was collected. It
// returns an IncompleteError when a billable list or pricing is missing.
func (st *overviewState) dailySnapshot(conn connectionRef, day string, at time.Time) (*DailySnapshot, error) {
	cost := st.cost()
	if !cost.Complete {
		return nil, &IncompleteError{Issues: st.issues.snapshot()}
	}
	var out int64
	for _, s := range st.servers {
		if s != nil {
			out += int64(s.OutgoingTraffic)
		}
	}
	return &DailySnapshot{
		ConnectionID: conn.ID, UserID: conn.UserID, Day: day, CapturedAt: at.UTC(),
		Servers: len(st.servers), Volumes: len(st.volumes), Snapshots: len(st.snapshots),
		LoadBalancers: len(st.loadBalancers), PrimaryIPs: len(st.primaryIPs), FloatingIPs: len(st.floatingIPs),
		TotalEURNet: cost.TotalEURNet, ServersEURNet: cost.ServersEURNet, BackupsEURNet: cost.BackupsEURNet,
		PrimaryIPv4EURNet: cost.PrimaryIPv4EUR, VolumesEURNet: cost.VolumesEURNet,
		SnapshotsEURNet: cost.SnapshotsEURNet, LoadBalancersEURNet: cost.LoadBalancersEUR,
		FloatingIPsEURNet: cost.FloatingIPsEUR, OutgoingTrafficBytes: out,
	}, nil
}

// connectionRef is the part of a connection a snapshot records.
type connectionRef struct{ ID, UserID string }

// SyncDailySnapshot reads the project now and stores today's snapshot,
// replacing the one already taken today. It only reads from Hetzner.
func (a *Account) SyncDailySnapshot(ctx context.Context) (*DailySnapshot, error) {
	st, err := a.collect(ctx, isBillable)
	if err != nil {
		return nil, err
	}
	now := a.m.now()
	snap, err := st.dailySnapshot(connectionRef{ID: a.conn.ID, UserID: a.conn.UserID}, dayOf(now), now)
	if err != nil {
		return nil, err
	}
	if err := a.m.repo.UpsertDailySnapshot(ctx, snap); err != nil {
		return nil, fmt.Errorf("store daily snapshot: %w", err)
	}
	return snap, nil
}

// DailySnapshots returns the stored snapshots of the last days days
// (including today), oldest first. days outside 1..MaxSnapshotDays is a
// FieldError; 0 means DefaultSnapshotDays.
func (a *Account) DailySnapshots(ctx context.Context, days int) ([]*DailySnapshot, error) {
	if days == 0 {
		days = DefaultSnapshotDays
	}
	if days < 1 || days > MaxSnapshotDays {
		return nil, &FieldError{Field: "days", Message: fmt.Sprintf("must be between 1 and %d", MaxSnapshotDays)}
	}
	today := a.m.now()
	from := today.AddDate(0, 0, -(days - 1))
	return a.m.repo.ListDailySnapshots(ctx, a.conn.UserID, a.conn.ID, dayOf(from), dayOf(today))
}

func (m *Manager) logSnapshotSkipped(ctx context.Context, connectionID string, err error) {
	log.FromContext(ctx).Warn("hetzner daily snapshot skipped", "connection_id", connectionID, "err", err)
}
