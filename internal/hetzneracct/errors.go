package hetzneracct

import (
	"context"
	"errors"
	"fmt"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

var (
	// ErrLogUnavailable: the change could not be logged, so it was not sent.
	ErrLogUnavailable = errors.New("the operation could not be logged, so nothing was changed")
	// ErrBusy: another change to the same resource is being made by Neo Box.
	ErrBusy = errors.New("another change to this resource is in progress; try again in a moment")
	// ErrRulesChanged: a firewall rule is not the one the caller edited.
	ErrRulesChanged = errors.New("the firewall's rules changed since they were loaded; refresh and try again")
	// ErrNotSnapshot: only snapshot images are deleted by Neo Box.
	ErrNotSnapshot = errors.New("only snapshots can be deleted here, not system images or backups")
	// ErrVolumeSize: a volume can only grow.
	ErrVolumeSize = errors.New("a volume can only be resized to a larger size")
)

// FieldError is an invalid request field.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return e.Field + ": " + e.Message }

// UncertainError means a change was sent but Hetzner's answer never came (or
// was a server error), so it may or may not have been made. It is logged as
// unknown and never sent again.
type UncertainError struct{ Err error }

func (e *UncertainError) Error() string {
	return "Hetzner Cloud did not confirm the change, so it may or may not have been made; check the operation log: " + e.Err.Error()
}
func (e *UncertainError) Unwrap() error { return e.Err }

// RejectedError is a change Hetzner refused (invalid input, locked, protected,
// a name already taken ...). Nothing was changed.
type RejectedError struct{ Err error }

func (e *RejectedError) Error() string { return "Hetzner Cloud refused the change: " + e.Err.Error() }
func (e *RejectedError) Unwrap() error { return e.Err }

// ActionFailedError is an asynchronous Hetzner action that finished with an
// error.
type ActionFailedError struct {
	ID      int64
	Message string
}

func (e *ActionFailedError) Error() string {
	return fmt.Sprintf("Hetzner Cloud action %d failed: %s", e.ID, e.Message)
}

// CredentialsRejectedError means Hetzner no longer accepts the connection token;
// the connection health has been marked error.
type CredentialsRejectedError struct{ Err error }

func (e *CredentialsRejectedError) Error() string {
	return "Hetzner Cloud does not accept this connection's API token (invalid or revoked); update the connection: " + e.Err.Error()
}
func (e *CredentialsRejectedError) Unwrap() error { return e.Err }

// PermissionError means the token is valid but lacks permission for the request.
type PermissionError struct {
	Err error
	// Write is set when a change was refused: the token is a Read-only
	// token.
	Write bool
}

func (e *PermissionError) Error() string {
	if e.Write {
		return fmt.Sprintf("The current Hetzner Cloud API token is read-only; replace it with a Read & Write token in the Hetzner Console and update this connection (%v)", e.Err)
	}
	return fmt.Sprintf("the Hetzner Cloud API token may not perform this request (%v)", e.Err)
}
func (e *PermissionError) Unwrap() error { return e.Err }

// RateLimitedError means Hetzner throttled the request even after SDK retries.
type RateLimitedError struct{ Err error }

func (e *RateLimitedError) Error() string {
	return "Hetzner Cloud rate limit exceeded; please wait a moment and try again"
}
func (e *RateLimitedError) Unwrap() error { return e.Err }

func (a *Account) classify(ctx context.Context, err error) error {
	switch {
	case hetzner.IsAuthError(err):
		return a.credentialsRejected(ctx, err)
	case hetzner.IsPermissionDenied(err):
		return &PermissionError{Err: err}
	case hetzner.IsRateLimited(err):
		return &RateLimitedError{Err: err}
	case hetzner.IsNotFound(err):
		return err
	}
	return err
}

func (a *Account) credentialsRejected(ctx context.Context, err error) error {
	a.m.recordRejected(ctx, a.conn.ID, err)
	return &CredentialsRejectedError{Err: err}
}

// IsCredentialsRejected reports whether err is a CredentialsRejectedError.
func IsCredentialsRejected(err error) bool {
	var e *CredentialsRejectedError
	return errors.As(err, &e)
}

// classifyWrite maps the error of a change that was sent. A refused token is
// never an error state of the connection unless Hetzner says it is invalid.
func (a *Account) classifyWrite(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case hetzner.IsAuthError(err):
		return a.credentialsRejected(ctx, err)
	case hetzner.IsPermissionDenied(err):
		return &PermissionError{Err: err, Write: true}
	case hetzner.IsRateLimited(err):
		return &RateLimitedError{Err: err}
	case hetzner.IsNotFound(err):
		return err
	case hetzner.IsUncertain(err):
		return &UncertainError{Err: err}
	}
	var api hcloud.Error
	if errors.As(err, &api) {
		return &RejectedError{Err: err}
	}
	return err
}
