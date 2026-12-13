package application

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/hetznercloud/hcloud-go/v2/hcloud"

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
		field    *hetzneracct.FieldError
		uncertn  *hetzneracct.UncertainError
		refused  *hetzneracct.RejectedError
		actFail  *hetzneracct.ActionFailedError
	)
	switch {
	case errors.As(err, &cerr):
		return cerr
	case errors.As(err, &field):
		return connectx.InvalidArgument(ctx, field.Field, field.Message)
	case errors.Is(err, hetzneracct.ErrBusy), errors.Is(err, hetzneracct.ErrRulesChanged):
		return connect.NewError(connect.CodeAborted, err.Error()).WithCause(err)
	case errors.Is(err, hetzneracct.ErrNotSnapshot):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	case errors.Is(err, hetzneracct.ErrVolumeSize):
		return connectx.InvalidArgument(ctx, "size_gb", err.Error())
	case errors.Is(err, hetzneracct.ErrLogUnavailable):
		return connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	case errors.As(err, &uncertn):
		return connect.NewError(connect.CodeUnknown, uncertn.Error()).WithCause(uncertn)
	case errors.As(err, &actFail):
		return connect.NewError(connect.CodeFailedPrecondition, actFail.Error()).WithCause(actFail)
	case errors.As(err, &refused):
		return hetznerRejectedErr(refused)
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

// hetznerRejectedErr maps a change Hetzner refused by its error code.
func hetznerRejectedErr(err *hetzneracct.RejectedError) error {
	code := connect.CodeFailedPrecondition
	switch {
	case hcloud.IsError(err.Err, hcloud.ErrorCodeInvalidInput, hcloud.ErrorCodeJSONError):
		code = connect.CodeInvalidArgument
	case hcloud.IsError(err.Err, hcloud.ErrorCodeUniquenessError):
		code = connect.CodeAlreadyExists
	case hcloud.IsError(err.Err, hcloud.ErrorCodeResourceLimitExceeded):
		code = connect.CodeResourceExhausted
	}
	return connect.NewError(code, err.Error()).WithCause(err)
}
