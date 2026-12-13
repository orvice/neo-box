package postgres

import (
	"context"
	"fmt"
	"time"

	"go.orx.me/apps/neo-box/internal/ent"
	"go.orx.me/apps/neo-box/internal/ent/hetznerresourceoperation"
	"go.orx.me/apps/neo-box/internal/ent/hetznersnapshotpolicy"
	"go.orx.me/apps/neo-box/internal/ent/predicate"
	repo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

type Store struct {
	client *ent.Client
}

var _ repo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store {
	return &Store{client: client}
}

func (s *Store) CreateOperation(ctx context.Context, op *repo.Operation) error {
	c := s.client.HetznerResourceOperation.Create().
		SetID(op.ID).
		SetUserID(op.UserID).
		SetConnectionID(op.ConnectionID).
		SetResourceKind(string(op.Kind)).
		SetResourceID(op.ResourceID).
		SetResourceName(op.ResourceName).
		SetAction(op.Action).
		SetRequestedSummary(op.RequestedSummary).
		SetHetznerActionID(op.HetznerActionID).
		SetStatus(string(op.Status)).
		SetError(op.Error).
		SetActorID(op.ActorID).
		SetActorName(op.ActorName).
		SetCreatedAt(op.CreatedAt).
		SetNillableFinishedAt(nilIfZero(op.FinishedAt))
	if op.Before != nil {
		c.SetBefore(op.Before)
	}
	if op.After != nil {
		c.SetAfter(op.After)
	}
	if err := c.Exec(ctx); err != nil {
		return fmt.Errorf("insert hetzner operation: %w", err)
	}
	return nil
}

func (s *Store) FinishOperation(ctx context.Context, op *repo.Operation) error {
	u := s.client.HetznerResourceOperation.UpdateOneID(op.ID).
		SetStatus(string(op.Status)).
		SetError(op.Error).
		SetHetznerActionID(op.HetznerActionID).
		SetResourceID(op.ResourceID).
		SetResourceName(op.ResourceName).
		SetNillableFinishedAt(nilIfZero(op.FinishedAt))
	if op.After != nil {
		u.SetAfter(op.After)
	} else {
		u.ClearAfter()
	}
	if err := u.Exec(ctx); err != nil {
		if ent.IsNotFound(err) {
			return repo.ErrNotFound
		}
		return fmt.Errorf("finish hetzner operation: %w", err)
	}
	return nil
}

func (s *Store) ListOperations(ctx context.Context, f repo.OperationFilter) ([]*repo.Operation, int, error) {
	q := s.client.HetznerResourceOperation.Query().Where(
		hetznerresourceoperation.UserID(f.UserID),
		hetznerresourceoperation.ConnectionID(f.ConnectionID),
	)
	if f.Kind != "" {
		q = q.Where(hetznerresourceoperation.ResourceKind(string(f.Kind)))
	}
	if f.ResourceID != "" {
		q = q.Where(hetznerresourceoperation.ResourceID(f.ResourceID))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count hetzner operations: %w", err)
	}
	q = q.Order(ent.Desc(hetznerresourceoperation.FieldCreatedAt), ent.Desc(hetznerresourceoperation.FieldID)).Offset(f.Offset)
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list hetzner operations: %w", err)
	}
	out := make([]*repo.Operation, 0, len(rows))
	for _, row := range rows {
		out = append(out, operationFromRow(row))
	}
	return out, total, nil
}

func (s *Store) MarkPendingUnknown(ctx context.Context, errMsg string, at time.Time) (int, error) {
	n, err := s.client.HetznerResourceOperation.Update().
		Where(hetznerresourceoperation.Status(string(repo.StatusPending))).
		SetStatus(string(repo.StatusUnknown)).
		SetError(errMsg).
		SetFinishedAt(at).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("mark pending hetzner operations unknown: %w", err)
	}
	return n, nil
}

func (s *Store) GetPolicy(ctx context.Context, connectionID, serverID string) (*repo.Policy, error) {
	row, err := s.client.HetznerSnapshotPolicy.Query().Where(
		hetznersnapshotpolicy.ConnectionID(connectionID),
		hetznersnapshotpolicy.ServerID(serverID),
	).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, repo.ErrNotFound
		}
		return nil, fmt.Errorf("get snapshot policy: %w", err)
	}
	return policyFromRow(row), nil
}

// UpsertPolicy keeps last_run_at, last_status and last_error of an existing
// policy: only the settings are replaced on conflict.
func (s *Store) UpsertPolicy(ctx context.Context, p *repo.Policy) error {
	err := s.client.HetznerSnapshotPolicy.Create().
		SetConnectionID(p.ConnectionID).
		SetServerID(p.ServerID).
		SetUserID(p.UserID).
		SetEnabled(p.Enabled).
		SetCronExpr(p.CronExpr).
		SetRetentionCount(p.RetentionCount).
		SetDescriptionPrefix(p.DescriptionPrefix).
		SetUpdatedAt(p.UpdatedAt).
		OnConflictColumns(hetznersnapshotpolicy.FieldConnectionID, hetznersnapshotpolicy.FieldServerID).
		Update(func(u *ent.HetznerSnapshotPolicyUpsert) {
			u.UpdateEnabled()
			u.UpdateCronExpr()
			u.UpdateRetentionCount()
			u.UpdateDescriptionPrefix()
			u.UpdateUpdatedAt()
		}).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("upsert snapshot policy: %w", err)
	}
	return nil
}

func (s *Store) DeletePolicy(ctx context.Context, connectionID, serverID string) error {
	_, err := s.client.HetznerSnapshotPolicy.Delete().Where(
		hetznersnapshotpolicy.ConnectionID(connectionID),
		hetznersnapshotpolicy.ServerID(serverID),
	).Exec(ctx)
	if err != nil {
		return fmt.Errorf("delete snapshot policy: %w", err)
	}
	return nil
}

func (s *Store) ListPolicies(ctx context.Context, userID, connectionID string) ([]*repo.Policy, error) {
	return s.findPolicies(ctx, hetznersnapshotpolicy.UserID(userID), hetznersnapshotpolicy.ConnectionID(connectionID))
}

func (s *Store) ListEnabledPolicies(ctx context.Context) ([]*repo.Policy, error) {
	return s.findPolicies(ctx, hetznersnapshotpolicy.Enabled(true))
}

func (s *Store) findPolicies(ctx context.Context, ps ...predicate.HetznerSnapshotPolicy) ([]*repo.Policy, error) {
	rows, err := s.client.HetznerSnapshotPolicy.Query().Where(ps...).
		Order(ent.Asc(hetznersnapshotpolicy.FieldConnectionID), ent.Asc(hetznersnapshotpolicy.FieldServerID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list snapshot policies: %w", err)
	}
	out := make([]*repo.Policy, 0, len(rows))
	for _, row := range rows {
		out = append(out, policyFromRow(row))
	}
	return out, nil
}

func (s *Store) RecordPolicyRun(ctx context.Context, connectionID, serverID string, at time.Time, status, errMsg string) error {
	n, err := s.client.HetznerSnapshotPolicy.Update().Where(
		hetznersnapshotpolicy.ConnectionID(connectionID),
		hetznersnapshotpolicy.ServerID(serverID),
	).SetLastRunAt(at).SetLastStatus(status).SetLastError(errMsg).Save(ctx)
	if err != nil {
		return fmt.Errorf("record snapshot policy run: %w", err)
	}
	if n == 0 {
		return repo.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteConnectionData(ctx context.Context, connectionID string) error {
	if _, err := s.client.HetznerResourceOperation.Delete().
		Where(hetznerresourceoperation.ConnectionID(connectionID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete hetzner operations: %w", err)
	}
	if _, err := s.client.HetznerSnapshotPolicy.Delete().
		Where(hetznersnapshotpolicy.ConnectionID(connectionID)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete snapshot policies: %w", err)
	}
	return nil
}

func operationFromRow(row *ent.HetznerResourceOperation) *repo.Operation {
	op := &repo.Operation{
		ID: row.ID, UserID: row.UserID, ConnectionID: row.ConnectionID,
		Kind: repo.Kind(row.ResourceKind), ResourceID: row.ResourceID, ResourceName: row.ResourceName,
		Action: row.Action, RequestedSummary: row.RequestedSummary,
		Before: row.Before, After: row.After, HetznerActionID: row.HetznerActionID,
		Status: repo.Status(row.Status), Error: row.Error,
		ActorID: row.ActorID, ActorName: row.ActorName, CreatedAt: row.CreatedAt,
	}
	if row.FinishedAt != nil {
		op.FinishedAt = *row.FinishedAt
	}
	return op
}

func policyFromRow(row *ent.HetznerSnapshotPolicy) *repo.Policy {
	p := &repo.Policy{
		ConnectionID: row.ConnectionID, ServerID: row.ServerID, UserID: row.UserID,
		Enabled: row.Enabled, CronExpr: row.CronExpr, RetentionCount: row.RetentionCount,
		DescriptionPrefix: row.DescriptionPrefix, LastStatus: row.LastStatus, LastError: row.LastError,
		UpdatedAt: row.UpdatedAt,
	}
	if row.LastRunAt != nil {
		p.LastRunAt = *row.LastRunAt
	}
	return p
}

func nilIfZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
