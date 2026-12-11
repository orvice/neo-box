package hetzneracct

import (
	"context"
	"fmt"

	"go.orx.me/apps/neo-box/internal/hetzner"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
)

// Client returns an authenticated, rate-limited API client for the user's Hetzner connection.
// The connection must belong to userID and have provider hetzner_cloud.
func (m *Manager) Client(ctx context.Context, userID, connectionID string) (*hetzner.Client, *connrepo.Connection, error) {
	c, err := m.conns.Get(ctx, userID, connectionID)
	if err != nil {
		return nil, nil, err
	}
	if c.Provider != hetzner.ProviderType {
		return nil, nil, connrepo.ErrNotFound
	}
	a, err := m.Open(c)
	if err != nil {
		return nil, nil, err
	}
	return a.api, c, nil
}

// recordRejected marks the connection health as error when Hetzner rejects the token.
func (m *Manager) recordRejected(ctx context.Context, connectionID string, err error) {
	m.conns.RecordStatus(context.WithoutCancel(ctx), connectionID,
		fmt.Errorf("Hetzner Cloud no longer accepts the API token: %w", err))
}
