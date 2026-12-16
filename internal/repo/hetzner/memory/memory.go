// Package memory is an in-memory hetzner.Repository for tests.
package memory

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	repo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

type Store struct {
	mu       sync.Mutex
	ops      map[string]*repo.Operation
	policies map[string]*repo.Policy
	days     map[string]*repo.DailySnapshot   // connection id + "/" + day
	states   map[string]*repo.InspectionState // connection id

	// FailCreate and FailFinish make the next calls fail, to test what
	// happens when the operation log can't be written.
	FailCreate, FailFinish bool
}

var _ repo.Repository = (*Store)(nil)

func New() *Store {
	return &Store{ops: make(map[string]*repo.Operation), policies: make(map[string]*repo.Policy),
		days: make(map[string]*repo.DailySnapshot), states: make(map[string]*repo.InspectionState)}
}

var errInjected = errors.New("injected repository failure")

func copyOp(op *repo.Operation) *repo.Operation {
	cp := *op
	cp.Before = copyMap(op.Before)
	cp.After = copyMap(op.After)
	return &cp
}

func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (s *Store) CreateOperation(_ context.Context, op *repo.Operation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailCreate {
		return errInjected
	}
	s.ops[op.ID] = copyOp(op)
	return nil
}

func (s *Store) FinishOperation(_ context.Context, op *repo.Operation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailFinish {
		return errInjected
	}
	cur, ok := s.ops[op.ID]
	if !ok {
		return repo.ErrNotFound
	}
	cur.Status, cur.Error, cur.After, cur.HetznerActionID, cur.FinishedAt = op.Status, op.Error, copyMap(op.After), op.HetznerActionID, op.FinishedAt
	cur.ResourceID, cur.ResourceName = op.ResourceID, op.ResourceName
	return nil
}

func (s *Store) ListOperations(_ context.Context, f repo.OperationFilter) ([]*repo.Operation, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []*repo.Operation
	for _, op := range s.ops {
		if op.UserID != f.UserID || op.ConnectionID != f.ConnectionID {
			continue
		}
		if f.Kind != "" && op.Kind != f.Kind {
			continue
		}
		if f.ResourceID != "" && op.ResourceID != f.ResourceID {
			continue
		}
		all = append(all, op)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.After(all[j].CreatedAt)
		}
		return all[i].ID > all[j].ID
	})
	total := len(all)
	if f.Offset > len(all) {
		f.Offset = len(all)
	}
	all = all[f.Offset:]
	if f.Limit > 0 && f.Limit < len(all) {
		all = all[:f.Limit]
	}
	out := make([]*repo.Operation, 0, len(all))
	for _, op := range all {
		out = append(out, copyOp(op))
	}
	return out, total, nil
}

func (s *Store) MarkPendingUnknown(_ context.Context, errMsg string, at time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, op := range s.ops {
		if op.Status == repo.StatusPending {
			op.Status, op.Error, op.FinishedAt = repo.StatusUnknown, errMsg, at
			n++
		}
	}
	return n, nil
}

func key(connectionID, serverID string) string { return connectionID + "/" + serverID }

func (s *Store) GetPolicy(_ context.Context, connectionID, serverID string) (*repo.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.policies[key(connectionID, serverID)]
	if !ok {
		return nil, repo.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (s *Store) UpsertPolicy(_ context.Context, p *repo.Policy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key(p.ConnectionID, p.ServerID)
	cur, ok := s.policies[k]
	if !ok {
		cp := *p
		s.policies[k] = &cp
		return nil
	}
	cur.Enabled, cur.CronExpr, cur.RetentionCount, cur.DescriptionPrefix, cur.UpdatedAt =
		p.Enabled, p.CronExpr, p.RetentionCount, p.DescriptionPrefix, p.UpdatedAt
	return nil
}

func (s *Store) DeletePolicy(_ context.Context, connectionID, serverID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.policies, key(connectionID, serverID))
	return nil
}

func (s *Store) list(match func(*repo.Policy) bool) []*repo.Policy {
	var out []*repo.Policy
	for _, p := range s.policies {
		if match(p) {
			cp := *p
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConnectionID != out[j].ConnectionID {
			return out[i].ConnectionID < out[j].ConnectionID
		}
		return out[i].ServerID < out[j].ServerID
	})
	return out
}

func (s *Store) ListPolicies(_ context.Context, userID, connectionID string) ([]*repo.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(func(p *repo.Policy) bool { return p.UserID == userID && p.ConnectionID == connectionID }), nil
}

func (s *Store) ListEnabledPolicies(_ context.Context) ([]*repo.Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(func(p *repo.Policy) bool { return p.Enabled }), nil
}

func (s *Store) RecordPolicyRun(_ context.Context, connectionID, serverID string, at time.Time, status, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.policies[key(connectionID, serverID)]
	if !ok {
		return repo.ErrNotFound
	}
	p.LastRunAt, p.LastStatus, p.LastError = at, status, errMsg
	return nil
}

func (s *Store) DeleteConnectionData(_ context.Context, connectionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, op := range s.ops {
		if op.ConnectionID == connectionID {
			delete(s.ops, id)
		}
	}
	for k, p := range s.policies {
		if p.ConnectionID == connectionID {
			delete(s.policies, k)
		}
	}
	for k, d := range s.days {
		if d.ConnectionID == connectionID {
			delete(s.days, k)
		}
	}
	delete(s.states, connectionID)
	return nil
}

func (s *Store) UpsertDailySnapshot(_ context.Context, d *repo.DailySnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *d
	s.days[key(d.ConnectionID, d.Day)] = &cp
	return nil
}

func (s *Store) GetDailySnapshot(_ context.Context, connectionID, day string) (*repo.DailySnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.days[key(connectionID, day)]
	if !ok {
		return nil, repo.ErrNotFound
	}
	cp := *d
	return &cp, nil
}

func (s *Store) ListDailySnapshots(_ context.Context, userID, connectionID, fromDay, toDay string) ([]*repo.DailySnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*repo.DailySnapshot
	for _, d := range s.days {
		if d.UserID != userID || d.ConnectionID != connectionID || d.Day < fromDay || d.Day > toDay {
			continue
		}
		cp := *d
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}

func (s *Store) GetInspectionState(_ context.Context, connectionID string) (*repo.InspectionState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[connectionID]
	if !ok {
		return nil, repo.ErrNotFound
	}
	return copyState(st), nil
}

func (s *Store) SaveInspectionState(_ context.Context, st *repo.InspectionState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states[st.ConnectionID] = copyState(st)
	return nil
}

func copyState(st *repo.InspectionState) *repo.InspectionState {
	cp := *st
	cp.ServerStatuses = copyMap(st.ServerStatuses)
	cp.LBHealth = copyMap(st.LBHealth)
	cp.IdleSince = copyMap(st.IdleSince)
	return &cp
}
