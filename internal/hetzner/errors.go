package hetzner

import (
	"errors"
	"net"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

// IsAuthError reports whether Hetzner rejected the API token (invalid or revoked).
func IsAuthError(err error) bool {
	return hcloud.IsError(err, hcloud.ErrorCodeUnauthorized)
}

// IsPermissionDenied reports whether the token is valid but may not perform the call.
func IsPermissionDenied(err error) bool {
	return hcloud.IsError(err, hcloud.ErrorCodeForbidden)
}

// IsNotFound reports whether the requested resource does not exist.
func IsNotFound(err error) bool {
	return hcloud.IsError(err, hcloud.ErrorCodeNotFound)
}

// IsRateLimited reports whether Hetzner throttled the request.
func IsRateLimited(err error) bool {
	return hcloud.IsError(err, hcloud.ErrorCodeRateLimitExceeded)
}

// IsRetryableHTTP reports whether a read should be retried (429, 5xx, or transient network errors).
func IsRetryableHTTP(err error) bool {
	var api hcloud.Error
	if errors.As(err, &api) {
		if resp := api.Response(); resp != nil {
			switch resp.StatusCode {
			case 429:
				return true
			default:
				return resp.StatusCode >= 500
			}
		}
		if IsRateLimited(err) {
			return true
		}
		return hcloud.IsError(err, hcloud.ErrorCodeServerError, hcloud.ErrorCodeBadGateway, hcloud.ErrorCodeTimeout)
	}
	var netErr net.Error
	return errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary())
}

// IsUncertain reports whether a failed write may nonetheless have been
// applied: Hetzner answered with a server error, or never answered. A
// definitive refusal (4xx with an API error body: invalid input, forbidden,
// locked, not found, uniqueness, rate limit ...) is not uncertain.
func IsUncertain(err error) bool {
	if err == nil {
		return false
	}
	var api hcloud.Error
	if errors.As(err, &api) {
		switch api.Code {
		case hcloud.ErrorCodeServerError, hcloud.ErrorCodeBadGateway, hcloud.ErrorCodeTimeout,
			hcloud.ErrorCodeUnknownError, hcloud.ErrorCodeServiceError:
			return true
		}
		if resp := api.Response(); resp != nil && resp.StatusCode >= 500 {
			return true
		}
		return false
	}
	// No API error body (a bare status code, a dropped connection, a
	// timeout, an unreadable answer): the request may have been processed.
	return true
}
