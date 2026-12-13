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
