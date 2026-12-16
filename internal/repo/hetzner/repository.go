// Package hetzner persists what Neo Box keeps about Hetzner Cloud
// connections: the log of changes started from Neo Box, the scheduled
// snapshot policies, the daily resource and cost snapshots and the state of
// the background inspection. Everything is owned by one user and one connection.
package hetzner

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when an operation or policy does not exist.
var ErrNotFound = errors.New("hetzner record not found")

// Kind says which kind of Hetzner resource an operation changed.
type Kind string

const (
	KindServer   Kind = "server"
	KindFirewall Kind = "firewall"
	KindSnapshot Kind = "snapshot"
	KindVolume   Kind = "volume"
	KindSSHKey   Kind = "ssh_key"
)

// Status is an operation's outcome.
type Status string

const (
	// StatusPending: recorded before the change was sent, with no outcome
	// recorded since.
	StatusPending   Status = "pending"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	// StatusUnknown: sent, but the answer never arrived or the Hetzner
	// action did not finish in time, so the change may or may not have
	// been made. It is never sent again.
	StatusUnknown Status = "unknown"
)

// Operation is one change to a Hetzner resource started from Neo Box.
type Operation struct {
	ID           string
	UserID       string
	ConnectionID string
	Kind         Kind
	// ResourceID and ResourceName identify the resource; the name is the
	// one it had when the change was started.
	ResourceID   string
	ResourceName string
	// Action names the change, e.g. "power_on". The set is owned by the
	// hetzneracct package.
	Action string
	// RequestedSummary says what was asked in words. It never holds
	// credentials.
	RequestedSummary string
	// Before and After describe the affected state. They never hold
	// credentials.
	Before map[string]string
	After  map[string]string
	// HetznerActionID is the id(s) of the Hetzner action(s) the change
	// started, comma separated.
	HetznerActionID string
	Status          Status
	// Error says why it failed or is unknown.
	Error      string
	ActorID    string
	ActorName  string
	CreatedAt  time.Time
	FinishedAt time.Time
}

// OperationFilter narrows ListOperations. UserID and ConnectionID are
// required; an empty Kind or ResourceID lists everything.
type OperationFilter struct {
	UserID       string
	ConnectionID string
	Kind         Kind
	ResourceID   string
	Offset       int
	Limit        int
}

// Policy schedules snapshots of one server.
type Policy struct {
	ConnectionID      string
	ServerID          string
	UserID            string
	Enabled           bool
	CronExpr          string
	RetentionCount    int
	DescriptionPrefix string
	LastRunAt         time.Time
	// LastStatus is "", "succeeded" or "failed".
	LastStatus string
	LastError  string
	UpdatedAt  time.Time
}

// Run statuses recorded on a Policy.
const (
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
)

// DayLayout is the format of DailySnapshot.Day (a UTC day).
const DayLayout = "2006-01-02"

// DailySnapshot is one UTC day's resource counts and estimated monthly cost
// (EUR net) of a connection. There is one per connection and day.
type DailySnapshot struct {
	ConnectionID string
	UserID       string
	// Day is the UTC day, formatted with DayLayout.
	Day        string
	CapturedAt time.Time

	Servers, Volumes, Snapshots, LoadBalancers, PrimaryIPs, FloatingIPs int

	TotalEURNet         float64
	ServersEURNet       float64
	BackupsEURNet       float64
	PrimaryIPv4EURNet   float64
	VolumesEURNet       float64
	SnapshotsEURNet     float64
	LoadBalancersEURNet float64
	FloatingIPsEURNet   float64

	// OutgoingTrafficBytes is the month-to-date outgoing traffic of all
	// servers.
	OutgoingTrafficBytes int64
}

// InspectionState is what the background inspection of a connection
// remembers between runs.
type InspectionState struct {
	ConnectionID string
	UserID       string
	// ServerStatuses maps a server id to its status in the last run.
	ServerStatuses map[string]string
	// LBHealth maps a load balancer id to "healthy" or "unhealthy".
	LBHealth map[string]string
	// IdleSince maps "<kind>:<id>" of an idle paid resource to the UTC day
	// (DayLayout) it was first seen idle.
	IdleSince   map[string]string
	InspectedAt time.Time
}

type Repository interface {
	// CreateOperation stores a new operation, normally pending.
	CreateOperation(ctx context.Context, op *Operation) error
	// FinishOperation records the outcome: status, after, action id, error,
	// finished time and the resource id and name (a create learns them
	// late). Everything else is fixed at create.
	FinishOperation(ctx context.Context, op *Operation) error
	// ListOperations returns one page of matching operations, newest first,
	// and how many match in all.
	ListOperations(ctx context.Context, f OperationFilter) ([]*Operation, int, error)
	// MarkPendingUnknown turns every operation still pending into unknown
	// with the given error (a restart interrupted it) and returns how many.
	MarkPendingUnknown(ctx context.Context, errMsg string, at time.Time) (int, error)

	// GetPolicy returns the server's policy, or ErrNotFound.
	GetPolicy(ctx context.Context, connectionID, serverID string) (*Policy, error)
	// UpsertPolicy stores the settings of a policy (enabled, cron,
	// retention, prefix) and keeps its last-run fields.
	UpsertPolicy(ctx context.Context, p *Policy) error
	// DeletePolicy removes a server's policy; a missing one is not an error.
	DeletePolicy(ctx context.Context, connectionID, serverID string) error
	// ListPolicies returns the connection's policies ordered by server id.
	ListPolicies(ctx context.Context, userID, connectionID string) ([]*Policy, error)
	// ListEnabledPolicies returns every enabled policy of every connection.
	ListEnabledPolicies(ctx context.Context) ([]*Policy, error)
	// RecordPolicyRun stores the outcome of a scheduled run.
	RecordPolicyRun(ctx context.Context, connectionID, serverID string, at time.Time, status, errMsg string) error

	// UpsertDailySnapshot stores the snapshot of its day, replacing the one
	// the connection already has for that day.
	UpsertDailySnapshot(ctx context.Context, s *DailySnapshot) error
	// GetDailySnapshot returns the connection's snapshot of a UTC day, or
	// ErrNotFound.
	GetDailySnapshot(ctx context.Context, connectionID, day string) (*DailySnapshot, error)
	// ListDailySnapshots returns the connection's snapshots from fromDay to
	// toDay (inclusive, DayLayout), oldest first.
	ListDailySnapshots(ctx context.Context, userID, connectionID, fromDay, toDay string) ([]*DailySnapshot, error)

	// GetInspectionState returns the connection's inspection state, or
	// ErrNotFound when it was never inspected.
	GetInspectionState(ctx context.Context, connectionID string) (*InspectionState, error)
	// SaveInspectionState stores the state, replacing the previous one.
	SaveInspectionState(ctx context.Context, s *InspectionState) error

	// DeleteConnectionData deletes everything stored for the connection:
	// operations, policies, daily snapshots and inspection state.
	DeleteConnectionData(ctx context.Context, connectionID string) error
}
