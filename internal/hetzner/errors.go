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
