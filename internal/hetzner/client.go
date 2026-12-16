// Package hetzner is the Hetzner Cloud API client used by Neo Box, with
// per-connection rate limiting and configurable retry backoff for live reads.
// Writes use a second client that never retries (see Options.NoRetry).
//
// API: https://docs.hetzner.cloud/
package hetzner

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"golang.org/x/time/rate"
)

// DefaultEndpoint is the Hetzner Cloud API base URL.
const DefaultEndpoint = hcloud.Endpoint

const (
	defaultRPS          = 5
	defaultBurst        = 15
	defaultMaxRetries   = 5
	defaultHTTPTimeout  = 30 * time.Second
	defaultRetryBase    = 500 * time.Millisecond
	neoBoxUserAgentName = "neo-box"
)

// Client talks to the Hetzner Cloud API with one project API token.
type Client struct {
	HC *hcloud.Client
}

// Options configures a Client.
type Options struct {
	Endpoint    string
	Token       string
	HTTPClient  *http.Client
	Limiter     *rate.Limiter
	BackoffFunc hcloud.BackoffFunc
	MaxRetries  int
	// NoRetry makes the client send every request exactly once. Writes use
	// it so a change whose answer was lost is never sent twice; callers
	// retry only rate-limited (429) writes themselves.
	NoRetry bool
	// PollBackoff overrides how often an asynchronous action is polled.
	PollBackoff hcloud.BackoffFunc
}

// NewLimiter returns a token-bucket suited to Hetzner's ~3,600 req/hour project limit.
func NewLimiter() *rate.Limiter {
	return rate.NewLimiter(defaultRPS, defaultBurst)
}

// New builds a Hetzner Cloud API client.
func New(opts Options) (*Client, error) {
	token := strings.TrimSpace(opts.Token)
	if token == "" {
		return nil, errors.New("hetzner: api token is required")
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	lim := opts.Limiter
	if lim == nil {
		lim = NewLimiter()
	}
	transport := httpClient.Transport
	httpClient.Transport = wrapLimiterTransport(transport, lim)

	backoff := opts.BackoffFunc
	if backoff == nil {
		backoff = hcloud.ExponentialBackoffWithOpts(hcloud.ExponentialBackoffOpts{
			Base: defaultRetryBase, Multiplier: 2, Cap: 30 * time.Second, Jitter: false,
		})
	}
	maxRetries := opts.MaxRetries
	if opts.NoRetry {
		maxRetries = 0
	} else if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}

	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}

	hc := hcloud.NewClient(
		hcloud.WithEndpoint(endpoint),
		hcloud.WithHetznerEndpoint(endpoint),
		hcloud.WithToken(token),
		hcloud.WithHTTPClient(httpClient),
		hcloud.WithRetryOpts(hcloud.RetryOpts{BackoffFunc: backoff, MaxRetries: maxRetries}),
		hcloud.WithPollOpts(hcloud.PollOpts{BackoffFunc: opts.PollBackoff}),
		hcloud.WithApplication(neoBoxUserAgentName, ""),
	)
	return &Client{HC: hc}, nil
}

// Verify checks that the token can list servers (succeeds on an empty project).
func (c *Client) Verify(ctx context.Context) error {
	_, _, err := c.HC.Server.List(ctx, hcloud.ServerListOpts{
		ListOpts: hcloud.ListOpts{PerPage: 1},
	})
	return err
}
