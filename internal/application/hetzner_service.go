package application

import (
	"context"
	"strings"
	"sync"

	"connectrpc.com/connect/v2"

	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
	"go.orx.me/apps/neo-box/internal/repo/auth"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
	"go.orx.me/apps/neo-box/pkg/proto/neobox/v1/neoboxv1connect"
)

// HetznerServiceServer implements neoboxv1connect.HetznerServiceHandler: live
// reads of a Hetzner Cloud project plus the logged Day-2 changes.
type HetznerServiceServer struct {
	neoboxv1connect.UnimplementedHetznerServiceHandler

	mu      sync.RWMutex
	manager *hetzneracct.Manager
	conns   *connection.Service
}

// NewHetznerServiceServer creates a HetznerServiceServer.
func NewHetznerServiceServer() *HetznerServiceServer {
	return &HetznerServiceServer{}
}

// SetDeps wires the manager and connection service after bootstrap.
func (s *HetznerServiceServer) SetDeps(m *hetzneracct.Manager, conns *connection.Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manager, s.conns = m, conns
}

type hetznerDeps struct {
	manager *hetzneracct.Manager
	conns   *connection.Service
	userID  string
	actor   hetzneracct.Actor
}

func (s *HetznerServiceServer) deps(ctx context.Context) (*hetznerDeps, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, "unauthenticated")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.manager == nil || s.conns == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "hetzner is not available")
	}
	name := user.GetDisplayName()
	if name == "" {
		name = user.GetUsername()
	}
	return &hetznerDeps{
		manager: s.manager, conns: s.conns, userID: user.GetId(),
		actor: hetzneracct.Actor{ID: user.GetId(), Name: name},
	}, nil
}

// load returns the caller's Hetzner connection; other users or providers are not found.
func (d *hetznerDeps) load(ctx context.Context, connectionID string) (*connrepo.Connection, error) {
	id := strings.TrimSpace(connectionID)
	if id == "" {
		return nil, connectx.RequiredArgument(ctx, "connection_id")
	}
	c, err := d.conns.Get(ctx, d.userID, id)
	if err != nil {
		return nil, mapConnectionErr(err)
	}
	if c.Provider != hetzner.ProviderType {
		return nil, connectx.NotFound("connection not found")
	}
	return c, nil
}

// open is load plus a rate-limited API account handle.
func (d *hetznerDeps) open(ctx context.Context, connectionID string) (*hetzneracct.Account, error) {
	c, err := d.load(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	a, err := d.manager.Open(c)
	if err != nil {
		return nil, mapConnectionErr(err)
	}
	return a, nil
}
