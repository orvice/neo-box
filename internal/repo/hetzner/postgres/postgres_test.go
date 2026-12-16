package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	repo "go.orx.me/apps/neo-box/internal/repo/hetzner"
	"go.orx.me/apps/neo-box/internal/repo/internal/pgtest"
)

var t0 = time.Now().UTC().Truncate(time.Microsecond)

func TestOperationLifecycle(t *testing.T) {
	s := New(pgtest.NewClient(t))
	ctx := context.Background()

	op := &repo.Operation{
		ID: "o1", UserID: "u1", ConnectionID: "c1", Kind: repo.KindServer, ResourceID: "101", ResourceName: "web",
		Action: "power_off", RequestedSummary: "Power off", Before: map[string]string{"status": "running"},
		Status: repo.StatusPending, ActorID: "u1", ActorName: "Ada", CreatedAt: t0,
	}
	if err := s.CreateOperation(ctx, op); err != nil {
		t.Fatalf("CreateOperation: %v", err)
	}
	op.Status, op.After, op.HetznerActionID, op.FinishedAt = repo.StatusSucceeded, map[string]string{"status": "off"}, "9", t0.Add(time.Second)
	if err := s.FinishOperation(ctx, op); err != nil {
		t.Fatalf("FinishOperation: %v", err)
	}
	if err := s.CreateOperation(ctx, &repo.Operation{
		ID: "o2", UserID: "u1", ConnectionID: "c1", Kind: repo.KindVolume, ResourceID: "5", Action: "resize",
		Status: repo.StatusPending, CreatedAt: t0.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOperation(ctx, &repo.Operation{
		ID: "o3", UserID: "u2", ConnectionID: "c2", Kind: repo.KindServer, ResourceID: "1", Action: "reboot",
		Status: repo.StatusSucceeded, CreatedAt: t0,
	}); err != nil {
		t.Fatal(err)
	}

	got, total, err := s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1"})
	if err != nil || total != 2 || len(got) != 2 || got[0].ID != "o2" || got[1].ID != "o1" {
		t.Fatalf("ListOperations = %+v total=%d err=%v", got, total, err)
	}
	o1 := got[1]
	if o1.Status != repo.StatusSucceeded || o1.After["status"] != "off" || o1.Before["status"] != "running" || o1.HetznerActionID != "9" || !o1.FinishedAt.Equal(op.FinishedAt) {
		t.Fatalf("stored operation = %+v", o1)
	}
	if got, total, _ = s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1", Kind: repo.KindVolume}); total != 1 || got[0].ID != "o2" {
		t.Fatalf("kind filter = %+v", got)
	}
	if got, total, _ = s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1", ResourceID: "101", Limit: 1}); total != 1 || len(got) != 1 {
		t.Fatalf("resource filter = %+v", got)
	}
	if got, total, _ = s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1", Offset: 1, Limit: 1}); total != 2 || len(got) != 1 || got[0].ID != "o1" {
		t.Fatalf("paging = %+v", got)
	}
	if _, total, _ = s.ListOperations(ctx, repo.OperationFilter{UserID: "u2", ConnectionID: "c1"}); total != 0 {
		t.Fatal("another user's operations listed")
	}

	n, err := s.MarkPendingUnknown(ctx, "restarted", t0.Add(time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("MarkPendingUnknown = %d, %v", n, err)
	}
	got, _, _ = s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1"})
	if got[0].Status != repo.StatusUnknown || got[0].Error != "restarted" {
		t.Fatalf("after restart: %+v", got[0])
	}
}

func TestPolicies(t *testing.T) {
	s := New(pgtest.NewClient(t))
	ctx := context.Background()

	if _, err := s.GetPolicy(ctx, "c1", "101"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("GetPolicy missing: %v", err)
	}
	p := &repo.Policy{ConnectionID: "c1", ServerID: "101", UserID: "u1", Enabled: true, CronExpr: "0 3 * * *", RetentionCount: 3, DescriptionPrefix: "web", UpdatedAt: t0}
	if err := s.UpsertPolicy(ctx, p); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := s.RecordPolicyRun(ctx, "c1", "101", t0.Add(time.Hour), repo.RunFailed, "boom"); err != nil {
		t.Fatalf("RecordPolicyRun: %v", err)
	}
	// Editing the settings keeps the last-run result.
	p.RetentionCount, p.CronExpr, p.UpdatedAt = 7, "@daily", t0.Add(2*time.Hour)
	if err := s.UpsertPolicy(ctx, p); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := s.GetPolicy(ctx, "c1", "101")
	if err != nil || got.RetentionCount != 7 || got.CronExpr != "@daily" || got.LastStatus != repo.RunFailed || got.LastError != "boom" || !got.LastRunAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("policy = %+v %v", got, err)
	}
	if err := s.UpsertPolicy(ctx, &repo.Policy{ConnectionID: "c1", ServerID: "102", UserID: "u1", Enabled: false, CronExpr: "@daily", RetentionCount: 1, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListPolicies(ctx, "u1", "c1")
	if err != nil || len(list) != 2 || list[0].ServerID != "101" {
		t.Fatalf("ListPolicies = %+v %v", list, err)
	}
	if en, err := s.ListEnabledPolicies(ctx); err != nil || len(en) != 1 || en[0].ServerID != "101" {
		t.Fatalf("ListEnabledPolicies = %+v %v", en, err)
	}
	if err := s.DeletePolicy(ctx, "c1", "102"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePolicy(ctx, "c1", "102"); err != nil {
		t.Fatalf("deleting a missing policy: %v", err)
	}

	if err := s.CreateOperation(ctx, &repo.Operation{ID: "o", UserID: "u1", ConnectionID: "c1", Kind: repo.KindServer, ResourceID: "1", Action: "reboot", Status: repo.StatusSucceeded, CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConnectionData(ctx, "c1"); err != nil {
		t.Fatalf("DeleteConnectionData: %v", err)
	}
	if _, err := s.GetPolicy(ctx, "c1", "101"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("policy left: %v", err)
	}
	if _, total, _ := s.ListOperations(ctx, repo.OperationFilter{UserID: "u1", ConnectionID: "c1"}); total != 0 {
		t.Fatal("operations left")
	}
}

func TestDailySnapshotsAndInspectionState(t *testing.T) {
	s := New(pgtest.NewClient(t))
	ctx := context.Background()

	snap := func(conn, day string, servers int, total float64) *repo.DailySnapshot {
		return &repo.DailySnapshot{
			ConnectionID: conn, UserID: "u1", Day: day, CapturedAt: t0, Servers: servers, Volumes: 2, Snapshots: 3,
			LoadBalancers: 1, PrimaryIPs: 4, FloatingIPs: 5, TotalEURNet: total, ServersEURNet: total / 2,
			BackupsEURNet: 0.5, PrimaryIPv4EURNet: 1, VolumesEURNet: 2, SnapshotsEURNet: 3, LoadBalancersEURNet: 4,
			FloatingIPsEURNet: 5, OutgoingTrafficBytes: 1 << 40,
		}
	}
	if _, err := s.GetDailySnapshot(ctx, "c1", "2026-06-01"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("missing snapshot: %v", err)
	}
	for _, d := range []*repo.DailySnapshot{
		snap("c1", "2026-06-02", 2, 20), snap("c1", "2026-06-01", 1, 10), snap("c1", "2026-06-03", 3, 30),
		snap("c2", "2026-06-01", 9, 90),
	} {
		if err := s.UpsertDailySnapshot(ctx, d); err != nil {
			t.Fatalf("UpsertDailySnapshot: %v", err)
		}
	}
	// A second upsert of the same day replaces the row.
	again := snap("c1", "2026-06-01", 7, 70)
	again.CapturedAt = t0.Add(time.Hour)
	if err := s.UpsertDailySnapshot(ctx, again); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	got, err := s.GetDailySnapshot(ctx, "c1", "2026-06-01")
	if err != nil || got.Servers != 7 || got.TotalEURNet != 70 || !got.CapturedAt.Equal(t0.Add(time.Hour)) ||
		got.OutgoingTrafficBytes != 1<<40 || got.FloatingIPs != 5 || got.FloatingIPsEURNet != 5 {
		t.Fatalf("snapshot = %+v %v", got, err)
	}
	list, err := s.ListDailySnapshots(ctx, "u1", "c1", "2026-06-01", "2026-06-02")
	if err != nil || len(list) != 2 || list[0].Day != "2026-06-01" || list[1].Day != "2026-06-02" {
		t.Fatalf("ListDailySnapshots = %+v %v", list, err)
	}
	if list, _ = s.ListDailySnapshots(ctx, "u2", "c1", "2026-06-01", "2026-06-30"); len(list) != 0 {
		t.Fatalf("another user's snapshots listed: %+v", list)
	}

	if _, err := s.GetInspectionState(ctx, "c1"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("missing state: %v", err)
	}
	st := &repo.InspectionState{
		ConnectionID: "c1", UserID: "u1", InspectedAt: t0,
		ServerStatuses: map[string]string{"101": "running"}, LBHealth: map[string]string{"601": "healthy"},
		IdleSince: map[string]string{"volume:5": "2026-06-01"},
	}
	if err := s.SaveInspectionState(ctx, st); err != nil {
		t.Fatalf("SaveInspectionState: %v", err)
	}
	st.ServerStatuses, st.LBHealth, st.IdleSince, st.InspectedAt = map[string]string{"101": "off"}, nil, nil, t0.Add(time.Hour)
	if err := s.SaveInspectionState(ctx, st); err != nil {
		t.Fatalf("second save: %v", err)
	}
	gs, err := s.GetInspectionState(ctx, "c1")
	if err != nil || gs.ServerStatuses["101"] != "off" || len(gs.LBHealth) != 0 || len(gs.IdleSince) != 0 || !gs.InspectedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("state = %+v %v", gs, err)
	}
	if err := s.SaveInspectionState(ctx, &repo.InspectionState{ConnectionID: "c2", UserID: "u1", InspectedAt: t0}); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteConnectionData(ctx, "c1"); err != nil {
		t.Fatalf("DeleteConnectionData: %v", err)
	}
	if _, err := s.GetDailySnapshot(ctx, "c1", "2026-06-02"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("snapshot left: %v", err)
	}
	if _, err := s.GetInspectionState(ctx, "c1"); !errors.Is(err, repo.ErrNotFound) {
		t.Fatalf("state left: %v", err)
	}
	if _, err := s.GetDailySnapshot(ctx, "c2", "2026-06-01"); err != nil {
		t.Fatalf("another connection's snapshot deleted: %v", err)
	}
	if _, err := s.GetInspectionState(ctx, "c2"); err != nil {
		t.Fatalf("another connection's state deleted: %v", err)
	}
}
