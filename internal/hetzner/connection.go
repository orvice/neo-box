package hetzner

// ProviderType is the provider key of Hetzner Cloud connections.
const ProviderType = "hetzner_cloud"

// ConnectionConfig is a Hetzner Cloud connection's non-secret settings (empty).
type ConnectionConfig struct{}

// ConnectionSecret is a Hetzner Cloud connection's secret settings.
type ConnectionSecret struct {
	APIToken string `json:"api_token"`
}
