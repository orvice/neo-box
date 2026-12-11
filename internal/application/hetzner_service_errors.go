package application

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"

	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
)

// mapHetznerErr maps hetzneracct / Hetzner API errors to Connect codes.
// Invalid tokens become FailedPrecondition (never Unauthenticated).
func mapHetznerErr(ctx context.Context, err error) error {
	var (
		cerr     *connect.Error
		rejected *hetzneracct.CredentialsRejectedError
		perm     *hetzneracct.PermissionError
		limited  *hetzneracct.RateLimitedError
	)
	switch {
	case errors.As(err, &cerr):
		return cerr
	case errors.As(err, &rejected):
		return connect.NewError(connect.CodeFailedPrecondition, rejected.Error()).WithCause(rejected)
	case errors.As(err, &perm):
		return connect.NewError(connect.CodePermissionDenied, perm.Error()).WithCause(perm)
	case errors.As(err, &limited):
		return connect.NewError(connect.CodeResourceExhausted, limited.Error()).WithCause(limited)
	case hetzner.IsNotFound(err):
		return connectx.NotFound("not found at Hetzner Cloud")
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error()).WithCause(err)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	}
	return connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
}
