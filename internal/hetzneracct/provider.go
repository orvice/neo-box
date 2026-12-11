package hetzneracct

import (
	"context"
	"encoding/json"
	"fmt"

	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/hetzner"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
)

// ConnectionProvider returns the hetzner_cloud connection provider.
func (m *Manager) ConnectionProvider() connection.Provider {
	return provider{m: m}
}

type provider struct {
	m *Manager
}

func (provider) Type() string { return hetzner.ProviderType }

// Verify checks via GET /servers?per_page=1 that the token is valid (empty projects succeed).
func (p provider) Verify(ctx context.Context, config, secret json.RawMessage) error {
	var (
		cfg hetzner.ConnectionConfig
		sec hetzner.ConnectionSecret
	)
	if len(config) > 0 && string(config) != "null" {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return fmt.Errorf("decode config: %w", err)
		}
	}
	if err := json.Unmarshal(secret, &sec); err != nil {
		return fmt.Errorf("decode secret: %w", err)
	}
	api, err := p.m.newAPIClient(sec.APIToken, nil)
	if err != nil {
		return err
	}
	if err := api.Verify(ctx); err != nil {
		if hetzner.IsAuthError(err) {
			return fmt.Errorf("Hetzner Cloud does not accept this API token (invalid or revoked): %w", err)
		}
		if hetzner.IsPermissionDenied(err) {
			return fmt.Errorf("Hetzner Cloud rejected this API token (check permissions): %w", err)
		}
		return fmt.Errorf("cannot verify Hetzner Cloud API token: %w", err)
	}
	return nil
}

// Cleanup drops the in-memory rate limiter. Nothing changes at Hetzner.
func (p provider) Cleanup(_ context.Context, c *connrepo.Connection) error {
	p.m.forget(c.ID)
	return nil
}
