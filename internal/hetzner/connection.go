package hetzner

// ProviderType is the provider key of Hetzner Cloud connections.
const ProviderType = "hetzner_cloud"

// ConnectionConfig is a Hetzner Cloud connection's non-secret settings. Both
// fields are optional, so connections stored before they existed keep
// working: no budget, alerts on.
type ConnectionConfig struct {
	// MonthlyBudgetEUR is the EUR net monthly cost above which an alert
	// fires; 0 turns the budget alert off.
	MonthlyBudgetEUR float64 `json:"monthly_budget_eur,omitempty"`
	// AlertsEnabled turns the background inspection's alerts on or off; nil
	// (never set) means on.
	AlertsEnabled *bool `json:"alerts_enabled,omitempty"`
}

// AlertsOn reports whether the connection's alerts are on.
func (c ConnectionConfig) AlertsOn() bool {
	return c.AlertsEnabled == nil || *c.AlertsEnabled
}

// ConnectionSecret is a Hetzner Cloud connection's secret settings.
type ConnectionSecret struct {
	APIToken string `json:"api_token"`
}
