package application

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/cloudflare"
	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/googleworkspace"
	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/nocodb"
	"go.orx.me/apps/neo-box/internal/porkbun"
	"go.orx.me/apps/neo-box/internal/repo/auth"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
	"go.orx.me/apps/neo-box/internal/wasabi"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// ConnectionServiceServer implements neoboxv1connect.ConnectionServiceHandler.
// The connection service is attached after bootstrap via SetService; until
// then every RPC fails with FailedPrecondition.
//
// Adding a provider means adding its settings to the proto oneofs and a case
// to settingsFromProto and configToProto.
type ConnectionServiceServer struct {
	mu  sync.RWMutex
	svc *connection.Service
}

func NewConnectionServiceServer() *ConnectionServiceServer {
	return &ConnectionServiceServer{}
}

func (s *ConnectionServiceServer) SetService(svc *connection.Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.svc = svc
}

func (s *ConnectionServiceServer) deps(ctx context.Context) (string, *connection.Service, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return "", nil, connect.NewError(connect.CodeUnauthenticated, "unauthenticated")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.svc == nil {
		return "", nil, connect.NewError(connect.CodeFailedPrecondition, "connections are not available")
	}
	return user.GetId(), s.svc, nil
}

func (s *ConnectionServiceServer) ListConnections(ctx context.Context, req *neoboxv1.ListConnectionsRequest) (*neoboxv1.ListConnectionsResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	filter := connrepo.Filter{UserID: userID}
	if p := req.GetProvider(); p != neoboxv1.Provider_PROVIDER_UNSPECIFIED {
		key, ok := providerKey(p)
		if !ok {
			return nil, connectx.InvalidArgument(ctx, "provider", "unknown provider")
		}
		filter.Provider = key
	}
	conns, err := svc.List(ctx, filter)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	out := make([]*neoboxv1.Connection, 0, len(conns))
	for _, c := range conns {
		out = append(out, connectionToProto(c))
	}
	return &neoboxv1.ListConnectionsResponse{Connections: out}, nil
}

func (s *ConnectionServiceServer) GetConnection(ctx context.Context, req *neoboxv1.GetConnectionRequest) (*neoboxv1.GetConnectionResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	c, err := loadConnection(ctx, svc, userID, req.GetId())
	if err != nil {
		return nil, err
	}
	return &neoboxv1.GetConnectionResponse{Connection: connectionToProto(c)}, nil
}

func (s *ConnectionServiceServer) CreateConnection(ctx context.Context, req *neoboxv1.CreateConnectionRequest) (*neoboxv1.CreateConnectionResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, connectx.RequiredArgument(ctx, "name")
	}
	settings, err := createSettings(ctx, req)
	if err != nil {
		return nil, err
	}
	if settings.secret == nil {
		return nil, connectx.RequiredArgument(ctx, settings.secretField)
	}
	c, err := svc.Create(ctx, userID, settings.provider, name, settings.config, settings.secret)
	if err != nil {
		return nil, mapConnectionErr(err)
	}
	return &neoboxv1.CreateConnectionResponse{Connection: connectionToProto(c)}, nil
}

func (s *ConnectionServiceServer) UpdateConnection(ctx context.Context, req *neoboxv1.UpdateConnectionRequest) (*neoboxv1.UpdateConnectionResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	c, err := loadConnection(ctx, svc, userID, req.GetId())
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, connectx.RequiredArgument(ctx, "name")
	}
	settings, err := updateSettings(ctx, req)
	if err != nil {
		return nil, err
	}
	if settings.provider != c.Provider {
		return nil, connectx.InvalidArgument(ctx, "settings", "must be for the connection's provider")
	}
	if c.Provider == googleworkspace.ProviderType {
		var before googleworkspace.ConnectionConfig
		if err := json.Unmarshal(c.Config, &before); err != nil {
			return nil, connectx.InternalWith(err)
		}
		if before != settings.config.(googleworkspace.ConnectionConfig) {
			return nil, connectx.InvalidArgument(ctx, "service_account_json", "key rotation must keep the same Service Account; create another connection for a different identity")
		}
	}
	// A nil secret keeps the stored one.
	if err := svc.Update(ctx, c, name, settings.config, settings.secret); err != nil {
		return nil, mapConnectionErr(err)
	}
	return &neoboxv1.UpdateConnectionResponse{Connection: connectionToProto(c)}, nil
}

func (s *ConnectionServiceServer) DeleteConnection(ctx context.Context, req *neoboxv1.DeleteConnectionRequest) (*neoboxv1.DeleteConnectionResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	c, err := loadConnection(ctx, svc, userID, req.GetId())
	if err != nil {
		return nil, err
	}
	if err := svc.Delete(ctx, c); err != nil {
		return nil, mapConnectionErr(err)
	}
	return &neoboxv1.DeleteConnectionResponse{}, nil
}

func (s *ConnectionServiceServer) TestConnection(ctx context.Context, req *neoboxv1.TestConnectionRequest) (*neoboxv1.TestConnectionResponse, error) {
	userID, svc, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	c, err := loadConnection(ctx, svc, userID, req.GetId())
	if err != nil {
		return nil, err
	}
	if err := svc.Test(ctx, c); err != nil {
		return nil, mapConnectionErr(err)
	}
	return &neoboxv1.TestConnectionResponse{Connection: connectionToProto(c)}, nil
}

// --- provider settings ---

// providerSettings is one provider's settings decoded from a request.
// secret is nil when the request left it empty.
type providerSettings struct {
	provider    string
	config      any
	secret      any
	secretField string
}

func createSettings(ctx context.Context, m *neoboxv1.CreateConnectionRequest) (*providerSettings, error) {
	switch v := m.GetSettings().(type) {
	case *neoboxv1.CreateConnectionRequest_Nocodb:
		return nocodbSettings(ctx, v.Nocodb)
	case *neoboxv1.CreateConnectionRequest_Wasabi:
		return wasabiSettings(ctx, v.Wasabi)
	case *neoboxv1.CreateConnectionRequest_GoogleWorkspace:
		return workspaceSettings(ctx, v.GoogleWorkspace)
	case *neoboxv1.CreateConnectionRequest_Cloudflare:
		return cloudflareSettings(ctx, v.Cloudflare)
	case *neoboxv1.CreateConnectionRequest_Porkbun:
		return porkbunSettings(ctx, v.Porkbun)
	case *neoboxv1.CreateConnectionRequest_HetznerCloud:
		return hetznerSettings(ctx, v.HetznerCloud)
	}
	return nil, connectx.RequiredArgument(ctx, "settings")
}

func updateSettings(ctx context.Context, m *neoboxv1.UpdateConnectionRequest) (*providerSettings, error) {
	switch v := m.GetSettings().(type) {
	case *neoboxv1.UpdateConnectionRequest_Nocodb:
		return nocodbSettings(ctx, v.Nocodb)
	case *neoboxv1.UpdateConnectionRequest_Wasabi:
		return wasabiSettings(ctx, v.Wasabi)
	case *neoboxv1.UpdateConnectionRequest_GoogleWorkspace:
		return workspaceSettings(ctx, v.GoogleWorkspace)
	case *neoboxv1.UpdateConnectionRequest_Cloudflare:
		return cloudflareSettings(ctx, v.Cloudflare)
	case *neoboxv1.UpdateConnectionRequest_Porkbun:
		return porkbunSettings(ctx, v.Porkbun)
	case *neoboxv1.UpdateConnectionRequest_HetznerCloud:
		return hetznerSettings(ctx, v.HetznerCloud)
	}
	return nil, connectx.RequiredArgument(ctx, "settings")
}

func nocodbSettings(ctx context.Context, in *neoboxv1.NocoDBConnectionSettings) (*providerSettings, error) {
	baseURL, err := nocodb.NormalizeBaseURL(in.GetBaseUrl())
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "base_url", "must be an http(s) URL")
	}
	rps := in.GetRequestsPerSecond()
	if rps < 0 || rps > 1000 || math.IsNaN(rps) {
		return nil, connectx.InvalidArgument(ctx, "requests_per_second", "must be between 0 and 1000")
	}
	out := &providerSettings{
		provider:    nocodb.ProviderType,
		config:      nocodb.ConnectionConfig{BaseURL: baseURL, RequestsPerSecond: rps},
		secretField: "api_token",
	}
	if token := strings.TrimSpace(in.GetApiToken()); token != "" {
		out.secret = nocodb.ConnectionSecret{APIToken: token}
	}
	return out, nil
}

func wasabiSettings(ctx context.Context, in *neoboxv1.WasabiConnectionSettings) (*providerSettings, error) {
	keyID := strings.TrimSpace(in.GetAccessKeyId())
	if keyID == "" {
		return nil, connectx.RequiredArgument(ctx, "access_key_id")
	}
	price := in.GetPricePerTbMonth()
	if price < 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return nil, connectx.InvalidArgument(ctx, "price_per_tb_month", "must be a non-negative number")
	}
	budget := in.GetBudgetUsd()
	if budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
		return nil, connectx.InvalidArgument(ctx, "budget_usd", "must be a non-negative number")
	}
	cfg := wasabi.ConnectionConfig{
		AccessKeyID:         keyID,
		PricePerTBMonth:     price,
		BillingCycleAnchor:  strings.TrimSpace(in.GetBillingCycleAnchor()),
		CostEstimateEnabled: in.GetCostEstimateEnabled(),
		BudgetUSD:           budget,
	}
	anchor, err := cfg.Anchor()
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "billing_cycle_anchor", "must be a YYYY-MM-DD day")
	}
	if anchor.After(time.Now()) {
		return nil, connectx.InvalidArgument(ctx, "billing_cycle_anchor", "must not be in the future")
	}
	out := &providerSettings{provider: wasabi.ProviderType, config: cfg, secretField: "secret_key"}
	if sk := strings.TrimSpace(in.GetSecretKey()); sk != "" {
		out.secret = wasabi.ConnectionSecret{SecretKey: sk}
	}
	return out, nil
}

func cloudflareSettings(ctx context.Context, in *neoboxv1.CloudflareConnectionSettings) (*providerSettings, error) {
	if strings.TrimSpace(in.GetAccountId()) == "" {
		return nil, connectx.RequiredArgument(ctx, "account_id")
	}
	accountID, err := cloudflare.NormalizeAccountID(in.GetAccountId())
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "account_id", "must be 32 hexadecimal characters (Account ID in the Cloudflare dashboard)")
	}
	out := &providerSettings{
		provider:    cloudflare.ProviderType,
		config:      cloudflare.ConnectionConfig{AccountID: accountID},
		secretField: "api_token",
	}
	if token := strings.TrimSpace(in.GetApiToken()); token != "" {
		out.secret = cloudflare.ConnectionSecret{APIToken: token}
	}
	return out, nil
}

func hetznerSettings(ctx context.Context, in *neoboxv1.HetznerCloudConnectionSettings) (*providerSettings, error) {
	budget := in.GetMonthlyBudgetEur()
	if budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
		return nil, connectx.InvalidArgument(ctx, "monthly_budget_eur", "must be a non-negative number")
	}
	cfg := hetzner.ConnectionConfig{MonthlyBudgetEUR: math.Round(budget*100) / 100}
	if in.AlertsEnabled != nil {
		on := in.GetAlertsEnabled()
		cfg.AlertsEnabled = &on
	}
	out := &providerSettings{
		provider:    hetzner.ProviderType,
		config:      cfg,
		secretField: "api_token",
	}
	if token := strings.TrimSpace(in.GetApiToken()); token != "" {
		out.secret = hetzner.ConnectionSecret{APIToken: token}
	}
	return out, nil
}

func porkbunSettings(ctx context.Context, in *neoboxv1.PorkbunConnectionSettings) (*providerSettings, error) {
	if strings.TrimSpace(in.GetApiKey()) == "" {
		return nil, connectx.RequiredArgument(ctx, "api_key")
	}
	apiKey, err := porkbun.NormalizeAPIKey(in.GetApiKey())
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "api_key", err.Error())
	}
	out := &providerSettings{
		provider:    porkbun.ProviderType,
		config:      porkbun.ConnectionConfig{APIKey: apiKey, IsSandbox: porkbun.IsSandboxKey(apiKey)},
		secretField: "secret_api_key",
	}
	if secret := strings.TrimSpace(in.GetSecretApiKey()); secret != "" {
		out.secret = porkbun.ConnectionSecret{SecretAPIKey: secret}
	}
	return out, nil
}

func configToProto(c *connrepo.Connection, out *neoboxv1.Connection) {
	switch c.Provider {
	case googleworkspace.ProviderType:
		var cfg googleworkspace.ConnectionConfig
		if json.Unmarshal(c.Config, &cfg) == nil {
			out.Config = &neoboxv1.Connection_GoogleWorkspace{GoogleWorkspace: &neoboxv1.GoogleWorkspaceConnectionConfig{ServiceAccountEmail: cfg.ServiceAccountEmail, ClientId: cfg.ClientID}}
		}
	case nocodb.ProviderType:
		var cfg nocodb.ConnectionConfig
		if json.Unmarshal(c.Config, &cfg) == nil {
			out.Config = &neoboxv1.Connection_Nocodb{Nocodb: &neoboxv1.NocoDBConnectionConfig{
				BaseUrl: cfg.BaseURL, RequestsPerSecond: cfg.RateLimit(),
			}}
		}
	case wasabi.ProviderType:
		var cfg wasabi.ConnectionConfig
		if json.Unmarshal(c.Config, &cfg) == nil {
			out.Config = &neoboxv1.Connection_Wasabi{Wasabi: &neoboxv1.WasabiConnectionConfig{
				AccessKeyId: cfg.AccessKeyID, PricePerTbMonth: cfg.Price(),
				BillingCycleAnchor: cfg.BillingCycleAnchor, CostEstimateEnabled: cfg.CostEstimateEnabled,
				BudgetUsd: cfg.BudgetUSD,
			}}
		}
	case cloudflare.ProviderType:
		var cfg cloudflare.ConnectionConfig
		if json.Unmarshal(c.Config, &cfg) == nil {
			out.Config = &neoboxv1.Connection_Cloudflare{Cloudflare: &neoboxv1.CloudflareConnectionConfig{AccountId: cfg.AccountID}}
		}
	case porkbun.ProviderType:
		var cfg porkbun.ConnectionConfig
		if json.Unmarshal(c.Config, &cfg) == nil {
			out.Config = &neoboxv1.Connection_Porkbun{Porkbun: &neoboxv1.PorkbunConnectionConfig{
				ApiKey:    cfg.APIKey,
				IsSandbox: cfg.IsSandbox || porkbun.IsSandboxKey(cfg.APIKey),
			}}
		}
	case hetzner.ProviderType:
		var cfg hetzner.ConnectionConfig
		_ = json.Unmarshal(c.Config, &cfg) // an empty or old config means the defaults
		out.Config = &neoboxv1.Connection_HetznerCloud{HetznerCloud: &neoboxv1.HetznerCloudConnectionConfig{
			MonthlyBudgetEur: cfg.MonthlyBudgetEUR, AlertsEnabled: cfg.AlertsOn(),
		}}
	}
}

func providerKey(p neoboxv1.Provider) (string, bool) {
	switch p {
	case neoboxv1.Provider_PROVIDER_GOOGLE_WORKSPACE:
		return googleworkspace.ProviderType, true
	case neoboxv1.Provider_PROVIDER_NOCODB:
		return nocodb.ProviderType, true
	case neoboxv1.Provider_PROVIDER_WASABI:
		return wasabi.ProviderType, true
	case neoboxv1.Provider_PROVIDER_CLOUDFLARE:
		return cloudflare.ProviderType, true
	case neoboxv1.Provider_PROVIDER_PORKBUN:
		return porkbun.ProviderType, true
	case neoboxv1.Provider_PROVIDER_HETZNER_CLOUD:
		return hetzner.ProviderType, true
	}
	return "", false
}

func providerToProto(key string) neoboxv1.Provider {
	switch key {
	case googleworkspace.ProviderType:
		return neoboxv1.Provider_PROVIDER_GOOGLE_WORKSPACE
	case nocodb.ProviderType:
		return neoboxv1.Provider_PROVIDER_NOCODB
	case wasabi.ProviderType:
		return neoboxv1.Provider_PROVIDER_WASABI
	case cloudflare.ProviderType:
		return neoboxv1.Provider_PROVIDER_CLOUDFLARE
	case porkbun.ProviderType:
		return neoboxv1.Provider_PROVIDER_PORKBUN
	case hetzner.ProviderType:
		return neoboxv1.Provider_PROVIDER_HETZNER_CLOUD
	}
	return neoboxv1.Provider_PROVIDER_UNSPECIFIED
}

// --- helpers ---

func loadConnection(ctx context.Context, svc *connection.Service, userID, id string) (*connrepo.Connection, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, connectx.RequiredArgument(ctx, "id")
	}
	c, err := svc.Get(ctx, userID, id)
	if err != nil {
		return nil, mapConnectionErr(err)
	}
	return c, nil
}

func mapConnectionErr(err error) error {
	var verr *connection.VerifyError
	switch {
	case errors.As(err, &verr):
		return connect.NewError(connect.CodeInvalidArgument, verr.Error()).WithCause(verr)
	case errors.Is(err, connection.ErrNoCipher), errors.Is(err, connection.ErrBusy):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	case errors.Is(err, connrepo.ErrNotFound):
		return connectx.NotFound("connection not found")
	}
	return connectx.InternalWith(err)
}

// connectionToProto never includes the secret.
func connectionToProto(c *connrepo.Connection) *neoboxv1.Connection {
	out := &neoboxv1.Connection{
		Id: c.ID, Name: c.Name, Provider: providerToProto(c.Provider),
		Status: statusToProto(c.Status), StatusMessage: c.StatusMessage,
		CreatedAt: timestamppb.New(c.CreatedAt), UpdatedAt: timestamppb.New(c.UpdatedAt),
	}
	if !c.StatusCheckedAt.IsZero() {
		out.StatusCheckedAt = timestamppb.New(c.StatusCheckedAt)
	}
	configToProto(c, out)
	return out
}

func statusToProto(s connrepo.Status) neoboxv1.ConnectionStatus {
	switch s {
	case connrepo.StatusOK:
		return neoboxv1.ConnectionStatus_CONNECTION_STATUS_OK
	case connrepo.StatusError:
		return neoboxv1.ConnectionStatus_CONNECTION_STATUS_ERROR
	}
	return neoboxv1.ConnectionStatus_CONNECTION_STATUS_UNSPECIFIED
}

func workspaceSettings(ctx context.Context, in *neoboxv1.GoogleWorkspaceConnectionSettings) (*providerSettings, error) {
	cfg := googleworkspace.ConnectionConfig{ServiceAccountEmail: strings.TrimSpace(in.GetServiceAccountEmail()), ClientID: strings.TrimSpace(in.GetClientId())}
	out := &providerSettings{provider: googleworkspace.ProviderType, secretField: "service_account_json"}
	if raw := strings.TrimSpace(in.GetServiceAccountJson()); raw != "" {
		metadata, _, err := googleworkspace.ParseKey(raw)
		if err != nil {
			return nil, connectx.InvalidArgument(ctx, "service_account_json", err.Error())
		}
		cfg = *metadata
		out.secret = googleworkspace.ConnectionSecret{ServiceAccountJSON: raw}
	}
	if !googleworkspace.ValidEmail(cfg.ServiceAccountEmail) || cfg.ClientID == "" {
		return nil, connectx.InvalidArgument(ctx, "settings", "Service Account email and Client ID are required")
	}
	out.config = cfg
	return out, nil
}
