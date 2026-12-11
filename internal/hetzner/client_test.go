package hetzner_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	"golang.org/x/time/rate"
)

func newTestClient(t *testing.T, fake *hetznertest.Server, token string, lim *rate.Limiter) *hetzner.Client {
	t.Helper()
	c, err := hetzner.New(hetzner.Options{
		Endpoint: fake.URL(),
		Token:    token,
		Limiter:  lim,
		BackoffFunc: func(retries int) time.Duration {
			return time.Millisecond
		},
		MaxRetries: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestVerifySucceedsOnEmptyProject(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", nil)

	c := newTestClient(t, fake, "tok-good", rate.NewLimiter(rate.Inf, 1))
	if err := c.Verify(context.Background()); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestAuthErrorClassification(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", nil)

	c := newTestClient(t, fake, "tok-bad", rate.NewLimiter(rate.Inf, 1))
	err := c.Verify(context.Background())
	if !hetzner.IsAuthError(err) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestReadRetriesOn503(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", nil)
	fake.SetServerList503(2)

	c := newTestClient(t, fake, "tok-good", rate.NewLimiter(rate.Inf, 1))
	if err := c.Verify(context.Background()); err != nil {
		t.Fatalf("Verify after retries: %v", err)
	}
}

func TestReadRetriesOn429(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", &hetznertest.Project{})
	fake.SetRateLimitOnce()

	c := newTestClient(t, fake, "tok-good", rate.NewLimiter(rate.Inf, 1))
	keys, err := hetzner.AllPages(context.Background(), 50, func(ctx context.Context, page, perPage int) ([]*hcloud.SSHKey, *hcloud.Response, error) {
		return c.HC.SSHKey.List(ctx, hcloud.SSHKeyListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		t.Fatalf("AllPages ssh keys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys, got %d", len(keys))
	}
}

func TestRateLimiterThrottlesRequests(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", nil)

	var hits atomic.Int32
	base := http.DefaultTransport
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		return base.RoundTrip(r)
	})
	httpClient := &http.Client{Transport: rt, Timeout: 10 * time.Second}
	lim := rate.NewLimiter(rate.Limit(5), 1)

	c, err := hetzner.New(hetzner.Options{
		Endpoint: fake.URL(), Token: "tok-good",
		HTTPClient: httpClient, Limiter: lim,
		BackoffFunc: hcloud.ConstantBackoff(0), MaxRetries: 0,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := c.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := c.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Fatalf("second request was not rate limited, waited only %v", d)
	}
	if hits.Load() < 2 {
		t.Fatalf("expected at least 2 HTTP round trips, got %d", hits.Load())
	}
}

func TestAllPagesSSHKeys(t *testing.T) {
	fake := hetznertest.New()
	t.Cleanup(fake.Close)
	fake.AddToken("tok-good", &hetznertest.Project{
		SSHKeys: []hetznertest.SSHKey{
			{ID: 1, Name: "a", Fingerprint: "fp1", PublicKey: "ssh-rsa a"},
			{ID: 2, Name: "b", Fingerprint: "fp2", PublicKey: "ssh-rsa b"},
			{ID: 3, Name: "c", Fingerprint: "fp3", PublicKey: "ssh-rsa c"},
		},
	})
	c := newTestClient(t, fake, "tok-good", rate.NewLimiter(rate.Inf, 1))
	keys, err := hetzner.AllPages(context.Background(), 2, func(ctx context.Context, page, perPage int) ([]*hcloud.SSHKey, *hcloud.Response, error) {
		return c.HC.SSHKey.List(ctx, hcloud.SSHKeyListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 {
		t.Fatalf("expected 3 keys across pages, got %d", len(keys))
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
