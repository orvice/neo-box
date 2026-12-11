package hetzner

import (
	"net/http"

	"golang.org/x/time/rate"
)

type rateLimitedTransport struct {
	base    http.RoundTripper
	limiter *rate.Limiter
}

func (t *rateLimitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.limiter != nil {
		if err := t.limiter.Wait(req.Context()); err != nil {
			return nil, err
		}
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

func wrapLimiterTransport(base http.RoundTripper, lim *rate.Limiter) http.RoundTripper {
	if lim == nil {
		return base
	}
	return &rateLimitedTransport{base: base, limiter: lim}
}
