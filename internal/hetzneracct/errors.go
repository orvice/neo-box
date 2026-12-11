package hetzneracct

import (
	"context"
	"errors"
	"fmt"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// CredentialsRejectedError means Hetzner no longer accepts the connection token;
// the connection health has been marked error.
type CredentialsRejectedError struct{ Err error }

func (e *CredentialsRejectedError) Error() string {
	return "Hetzner Cloud does not accept this connection's API token (invalid or revoked); update the connection: " + e.Err.Error()
}
func (e *CredentialsRejectedError) Unwrap() error { return e.Err }

// PermissionError means the token is valid but lacks permission for the request.
type PermissionError struct{ Err error }

func (e *PermissionError) Error() string {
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
