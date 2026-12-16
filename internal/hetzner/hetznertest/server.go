// Package hetznertest provides a stateful in-memory fake Hetzner Cloud REST API
// for client, manager, and Connect service tests.
package hetznertest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// SSHKey is a fake project SSH key.
type SSHKey struct {
	ID          int64
	Name        string
	Fingerprint string
	PublicKey   string
	Labels      map[string]string
}

// Project is the state visible to one API token.
type Project struct {
	SSHKeys []SSHKey

	// Overview holds schema-shaped fixtures for overview RPC tests when per-resource
	// fixtures below are empty.
	Overview *OverviewData

	// ComputeServers backs list/detail/metrics for server RPC tests.
	ComputeServers []ComputeServer
	// ServerRefs backs minimal GET /servers/{id} for name/private-net resolution.
	ServerRefs []ServerFixture

	Volumes       []VolumeFixture
	Images        []ImageFixture
	Firewalls     []FirewallFixture
	Networks      []NetworkFixture
	LoadBalancers []LoadBalancerFixture
	PrimaryIPs    []PrimaryIPFixture
	FloatingIPs   []FloatingIPFixture
	Pricing       *schema.Pricing

	// ReadOnly makes the token a Read-only token: every write answers 403.
	ReadOnly bool
}

// Server is a stateful fake Hetzner Cloud API server.
type Server struct {
	HTTP *httptest.Server

	mu       sync.Mutex
	projects map[string]*Project
	revoked  map[string]struct{}

	// FailRemaining maps "METHOD path" (without query) to how many more times to fail.
	failRemaining map[string]*atomic.Int32
	failStatus    map[string]int
	failCode      map[string]string

	server503Remaining *atomic.Int32
	rateLimitRemaining *atomic.Int32

	metrics        *MetricsRecorder
	imageListTypes map[string][]string

	// reqMu serialises request handling, so tests may read and change
	// fixture state (WithProject) while the server is in use.
	reqMu sync.Mutex
	// writes (writes.go)
	requests     []Request
	actions      map[int64]*fakeAction
	nextActionID int64
	actionMode   ActionMode
	nextID       int64
	clock        int
}

// New starts a fake Hetzner Cloud API server. Call Close when done.
func New() *Server {
	s := &Server{
		projects:      make(map[string]*Project),
		revoked:       make(map[string]struct{}),
		failRemaining: make(map[string]*atomic.Int32),
		failStatus:    make(map[string]int),
		failCode:      make(map[string]string),
	}
	s.HTTP = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func (s *Server) Close() { s.HTTP.Close() }

func (s *Server) URL() string { return s.HTTP.URL }

// AddToken registers a token with an optional initial project state.
func (s *Server) AddToken(token string, p *Project) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p == nil {
		p = &Project{}
	}
	cp := *p
	s.projects[token] = &cp
}

// RevokeToken makes the token return 401 on every call.
func (s *Server) RevokeToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked[token] = struct{}{}
}

// SetFail sets the next n responses for method+path to the given HTTP status and error code.
func (s *Server) SetFail(method, path string, n int, status int, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.ToUpper(method) + " " + path
	c := &atomic.Int32{}
	c.Store(int32(n))
	s.failRemaining[key] = c
	s.failStatus[key] = status
	s.failCode[key] = code
}

// SetServerList503 fails GET /servers with 503 for the next n calls, then succeeds.
func (s *Server) SetServerList503(n int) {
	s.server503Remaining = &atomic.Int32{}
	s.server503Remaining.Store(int32(n))
}

// SetRateLimitOnce responds with 429 once on GET /ssh_keys, then succeeds.
func (s *Server) SetRateLimitOnce() {
	s.rateLimitRemaining = &atomic.Int32{}
	s.rateLimitRemaining.Store(1)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r.Header.Get("Authorization"))
	if token == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "unable to authenticate")
		return
	}
	s.mu.Lock()
	if _, bad := s.revoked[token]; bad {
		s.mu.Unlock()
		writeError(w, http.StatusUnauthorized, "unauthorized", "unable to authenticate")
		return
	}
	proj, ok := s.projects[token]
	s.mu.Unlock()
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "unable to authenticate")
		return
	}

	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	path := r.URL.Path
	if s.recordAndGuard(w, r, proj, token) {
		return
	}
	if r.Method != http.MethodGet {
		if s.consumeFail(r.Method, path) {
			s.writeConfiguredFail(w, r.Method, path)
			return
		}
		if !s.serveMutation(w, r, proj) {
			writeError(w, http.StatusNotFound, "not_found", "resource not found")
		}
		return
	}
	switch {
	case s.serveWriteSupportGet(w, r, proj):
		return
	case r.Method == http.MethodGet && path == "/servers":
		if s.consumeCounter(s.server503Remaining) {
			writeError(w, http.StatusBadGateway, "bad_gateway", "temporary error")
			return
		}
		if s.consumeFail("GET", "/servers") {
			s.writeConfiguredFail(w, "GET", "/servers")
			return
		}
		s.listServers(w, r, proj)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/servers/"):
		s.serveServerSubresource(w, r, path, proj)
	case r.Method == http.MethodGet && path == "/ssh_keys":
		if s.consumeCounter(s.rateLimitRemaining) {
			w.Header().Set("Retry-After", "0")
			writeError(w, http.StatusTooManyRequests, "rate_limit_exceeded", "rate limit exceeded")
			return
		}
		if s.consumeFail("GET", "/ssh_keys") {
			s.writeConfiguredFail(w, "GET", "/ssh_keys")
			return
		}
		s.listSSHKeys(w, r, proj)
	case r.Method == http.MethodGet && path == "/pricing":
		if s.consumeFail("GET", "/pricing") {
			s.writeConfiguredFail(w, "GET", "/pricing")
			return
		}
		s.listPricing(w, proj)
	case r.Method == http.MethodGet && path == "/volumes":
		if s.consumeFail("GET", "/volumes") {
			s.writeConfiguredFail(w, "GET", "/volumes")
			return
		}
		s.listVolumes(w, r, proj)
	case r.Method == http.MethodGet && path == "/images":
		if s.consumeFail("GET", "/images") {
			s.writeConfiguredFail(w, "GET", "/images")
			return
		}
		s.listImages(w, r, proj, token)
	case r.Method == http.MethodGet && path == "/firewalls":
		if s.consumeFail("GET", "/firewalls") {
			s.writeConfiguredFail(w, "GET", "/firewalls")
			return
		}
		s.listFirewalls(w, r, proj)
	case r.Method == http.MethodGet && path == "/networks":
		if s.consumeFail("GET", "/networks") {
			s.writeConfiguredFail(w, "GET", "/networks")
			return
		}
		s.listNetworks(w, r, proj)
	case r.Method == http.MethodGet && path == "/load_balancers":
		if s.consumeFail("GET", "/load_balancers") {
			s.writeConfiguredFail(w, "GET", "/load_balancers")
			return
		}
		s.listLoadBalancers(w, r, proj)
	case r.Method == http.MethodGet && path == "/primary_ips":
		if s.consumeFail("GET", "/primary_ips") {
			s.writeConfiguredFail(w, "GET", "/primary_ips")
			return
		}
		s.listPrimaryIPs(w, r, proj)
	case r.Method == http.MethodGet && path == "/floating_ips":
		if s.consumeFail("GET", "/floating_ips") {
			s.writeConfiguredFail(w, "GET", "/floating_ips")
			return
		}
		s.listFloatingIPs(w, r, proj)
	default:
		writeError(w, http.StatusNotFound, "not_found", "resource not found")
	}
}

func (s *Server) consumeCounter(c *atomic.Int32) bool {
	if c == nil {
		return false
	}
	for {
		left := c.Load()
		if left <= 0 {
			return false
		}
		if c.CompareAndSwap(left, left-1) {
			return true
		}
	}
}

func (s *Server) consumeFail(method, path string) bool {
	s.mu.Lock()
	key := strings.ToUpper(method) + " " + path
	c, ok := s.failRemaining[key]
	s.mu.Unlock()
	if !ok || c == nil {
		return false
	}
	for {
		left := c.Load()
		if left <= 0 {
			return false
		}
		if c.CompareAndSwap(left, left-1) {
			return true
		}
	}
}

func (s *Server) writeConfiguredFail(w http.ResponseWriter, method, path string) {
	s.mu.Lock()
	key := strings.ToUpper(method) + " " + path
	status := s.failStatus[key]
	code := s.failCode[key]
	s.mu.Unlock()
	if status == 0 {
		status = http.StatusInternalServerError
	}
	if code == "" {
		code = "server_error"
	}
	writeError(w, status, code, "injected failure")
}

func (s *Server) listSSHKeys(w http.ResponseWriter, r *http.Request, proj *Project) {
	page, perPage := pageParams(r)
	keys := proj.SSHKeys
	start := (page - 1) * perPage
	if start > len(keys) {
		start = len(keys)
	}
	end := start + perPage
	if end > len(keys) {
		end = len(keys)
	}
	slice := keys[start:end]
	out := make([]schema.SSHKey, 0, len(slice))
	created := time.Date(2023, 5, 1, 12, 0, 0, 0, time.UTC)
	for _, k := range slice {
		out = append(out, schema.SSHKey{
			ID: k.ID, Name: k.Name, Fingerprint: k.Fingerprint,
			PublicKey: k.PublicKey, Labels: k.Labels, Created: created,
		})
	}
	next := 0
	last := 1
	if end < len(keys) {
		next = page + 1
		last = (len(keys) + perPage - 1) / perPage
	}
	meta := map[string]any{
		"pagination": map[string]any{
			"page":          page,
			"per_page":      perPage,
			"previous_page": max(1, page-1),
			"next_page":     next,
			"last_page":     last,
			"total_entries": len(keys),
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{"ssh_keys": out, "meta": meta})
}

func pageParams(r *http.Request) (page, perPage int) {
	page = 1
	perPage = 50
	if v := r.URL.Query().Get("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}
	if v := r.URL.Query().Get("per_page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			perPage = n
		}
	}
	return page, perPage
}

func bearerToken(h string) string {
	const p = "Bearer "
	if !strings.HasPrefix(h, p) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(h, p))
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, schema.ErrorResponse{Error: schema.Error{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
