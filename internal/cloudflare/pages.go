package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Pages management: projects, deployments, domains and environment
// variables. Neo Box never uploads a deployment's files.

func pagesPath(accountID, project string) string {
	return "/accounts/" + esc(accountID) + "/pages/projects/" + esc(project)
}

// PagesBuildConfig is how a project builds. The fields after RootDir are
// read-only metadata: they are never sent back (see Patch), and the Web
// Analytics token is deliberately not decoded at all, so it cannot reach a
// response or the log whatever Cloudflare sends.
type PagesBuildConfig struct {
	BuildCaching   *bool  `json:"build_caching,omitempty"`
	BuildCommand   string `json:"build_command"`
	DestinationDir string `json:"destination_dir"`
	RootDir        string `json:"root_dir"`

	// BuildImageMajorVersion is 0 when Cloudflare does not say.
	BuildImageMajorVersion int `json:"build_image_major_version,omitempty"`
	// WebAnalyticsTag is the public beacon tag; empty when Web Analytics is
	// off.
	WebAnalyticsTag string `json:"web_analytics_tag,omitempty"`
}

// Patch is the build_config PATCH body: only the settings Neo Box edits, so
// the read-only metadata (build image, Web Analytics) is never sent back.
func (b PagesBuildConfig) Patch() map[string]any {
	out := map[string]any{
		"build_command": b.BuildCommand, "destination_dir": b.DestinationDir, "root_dir": b.RootDir,
	}
	if b.BuildCaching != nil {
		out["build_caching"] = *b.BuildCaching
	}
	return out
}

// PagesSource is the Git repository a project builds from; nil Source means
// a Direct Upload project.
type PagesSource struct {
	Type   string            `json:"type"`
	Config PagesSourceConfig `json:"config"`
}

// Preview deployment settings of a Git project.
const (
	PagesPreviewAll    = "all"
	PagesPreviewNone   = "none"
	PagesPreviewCustom = "custom"
)

// PagesSourceConfig is a Git project's repository and auto-build policy.
// The pointer and slice fields are nil when Cloudflare does not say. The
// raw config is kept so that a read-modify-write keeps every key Neo Box
// does not know.
type PagesSourceConfig struct {
	Owner            string
	RepoName         string
	ProductionBranch string

	DeploymentsEnabled           *bool
	ProductionDeploymentsEnabled *bool
	// PreviewDeploymentSetting is "all", "none" or "custom"; empty when
	// Cloudflare does not say.
	PreviewDeploymentSetting string
	PreviewBranchIncludes    []string
	PreviewBranchExcludes    []string
	PRCommentsEnabled        *bool
	PathIncludes             []string
	PathExcludes             []string

	raw map[string]json.RawMessage
}

type pagesSourceConfigWire struct {
	Owner                        string   `json:"owner"`
	RepoName                     string   `json:"repo_name"`
	ProductionBranch             string   `json:"production_branch"`
	DeploymentsEnabled           *bool    `json:"deployments_enabled"`
	ProductionDeploymentsEnabled *bool    `json:"production_deployments_enabled"`
	PreviewDeploymentSetting     string   `json:"preview_deployment_setting"`
	PreviewBranchIncludes        []string `json:"preview_branch_includes"`
	PreviewBranchExcludes        []string `json:"preview_branch_excludes"`
	PRCommentsEnabled            *bool    `json:"pr_comments_enabled"`
	PathIncludes                 []string `json:"path_includes"`
	PathExcludes                 []string `json:"path_excludes"`
}

func (c *PagesSourceConfig) UnmarshalJSON(b []byte) error {
	var w pagesSourceConfigWire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*c = PagesSourceConfig{
		Owner: w.Owner, RepoName: w.RepoName, ProductionBranch: w.ProductionBranch,
		DeploymentsEnabled: w.DeploymentsEnabled, ProductionDeploymentsEnabled: w.ProductionDeploymentsEnabled,
		PreviewDeploymentSetting: w.PreviewDeploymentSetting,
		PreviewBranchIncludes:    w.PreviewBranchIncludes, PreviewBranchExcludes: w.PreviewBranchExcludes,
		PRCommentsEnabled: w.PRCommentsEnabled, PathIncludes: w.PathIncludes, PathExcludes: w.PathExcludes,
		raw: raw,
	}
	return nil
}

// PatchBody is the whole source config as it should be sent after setting
// the given keys: every key Cloudflare returned stays, so a partial update
// cannot reset what it leaves out.
func (c PagesSourceConfig) PatchBody(set map[string]any) map[string]any {
	out := make(map[string]any, len(c.raw)+len(set))
	for k, v := range c.raw {
		out[k] = v
	}
	for k, v := range set {
		out[k] = v
	}
	return out
}

// PagesEnvVar is an environment variable. Value is empty for secrets:
// Neo Box never returns or logs a secret's value.
type PagesEnvVar struct {
	Type  string `json:"type"`
	Value string `json:"value,omitempty"`
}

const (
	PagesEnvPlainText = "plain_text"
	PagesEnvSecret    = "secret_text"
)

// PagesEnvironmentConfig is one environment's (production or preview)
// settings.
type PagesEnvironmentConfig struct {
	EnvVars            map[string]*PagesEnvVar `json:"env_vars"`
	CompatibilityDate  string                  `json:"compatibility_date"`
	CompatibilityFlags []string                `json:"compatibility_flags"`
	// AlwaysUseLatestCompatibilityDate and FailOpen are nil when Cloudflare
	// does not say.
	AlwaysUseLatestCompatibilityDate *bool `json:"always_use_latest_compatibility_date"`
	FailOpen                         *bool `json:"fail_open"`
	// Placement is nil when Cloudflare does not say; UsageModel is
	// read-only ("standard", "bundled", "unbound") and empty when unsaid.
	Placement  *PagesPlacement `json:"placement"`
	UsageModel string          `json:"usage_model"`
	// Read-only metadata that Cloudflare reports per environment: the
	// hash of a repository Wrangler config and the build image's major
	// version. They are only read (see PagesProject.WranglerManaged and
	// BuildImageMajorVersion) and never sent back or shown as is.
	WranglerConfigHash     string `json:"wrangler_config_hash"`
	BuildImageMajorVersion int    `json:"build_image_major_version"`

	// Functions bindings by kind. Only the names are ever read: a binding's
	// settings (IDs, targets) stay in these raw values and never leave the
	// package.
	KVNamespaces           map[string]json.RawMessage `json:"kv_namespaces"`
	D1Databases            map[string]json.RawMessage `json:"d1_databases"`
	R2Buckets              map[string]json.RawMessage `json:"r2_buckets"`
	DurableObjectNamespace map[string]json.RawMessage `json:"durable_object_namespaces"`
	Services               map[string]json.RawMessage `json:"services"`
	QueueProducers         map[string]json.RawMessage `json:"queue_producers"`
	AIBindings             map[string]json.RawMessage `json:"ai_bindings"`
	HyperdriveBindings     map[string]json.RawMessage `json:"hyperdrive_bindings"`
	VectorizeBindings      map[string]json.RawMessage `json:"vectorize_bindings"`
	AnalyticsEngine        map[string]json.RawMessage `json:"analytics_engine_datasets"`
	MTLSCertificates       map[string]json.RawMessage `json:"mtls_certificates"`
	Browsers               map[string]json.RawMessage `json:"browsers"`
}

// PagesPlacement is a Functions environment's placement setting.
type PagesPlacement struct {
	Mode string `json:"mode"`
}

// Placement modes Neo Box reads and writes. Cloudflare's default (no
// placement, or mode "off") is reported as PagesPlacementOff.
const (
	PagesPlacementOff   = ""
	PagesPlacementSmart = "smart"
)

// PlacementMode is "smart" or "" (default placement): any other value
// Cloudflare reports counts as the default.
func (e PagesEnvironmentConfig) PlacementMode() string {
	if e.Placement != nil && strings.EqualFold(strings.TrimSpace(e.Placement.Mode), PagesPlacementSmart) {
		return PagesPlacementSmart
	}
	return PagesPlacementOff
}

// NormalizePlacementMode checks a requested placement mode: "" and "off"
// turn Smart Placement off (returned as ""), "smart" turns it on.
func NormalizePlacementMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "off":
		return PagesPlacementOff, nil
	case PagesPlacementSmart:
		return PagesPlacementSmart, nil
	}
	return "", &FieldError{Field: "placement_mode", Message: `must be "smart", "off" or empty`}
}

// Binding kinds of a Pages Functions environment.
const (
	PagesBindingKV              = "kv_namespace"
	PagesBindingD1              = "d1"
	PagesBindingR2              = "r2_bucket"
	PagesBindingDurableObject   = "durable_object"
	PagesBindingService         = "service"
	PagesBindingQueue           = "queue"
	PagesBindingAI              = "ai"
	PagesBindingHyperdrive      = "hyperdrive"
	PagesBindingVectorize       = "vectorize"
	PagesBindingAnalyticsEngine = "analytics_engine"
	PagesBindingMTLS            = "mtls_certificate"
	PagesBindingBrowser         = "browser"
)

// PagesBinding is a Functions binding's name and kind; nothing else about
// it is exposed.
type PagesBinding struct {
	Name string
	Type string
}

// Bindings lists the environment's Functions bindings by kind, then name.
func (e PagesEnvironmentConfig) Bindings() []PagesBinding {
	var out []PagesBinding
	for _, g := range []struct {
		kind string
		m    map[string]json.RawMessage
	}{
		{PagesBindingKV, e.KVNamespaces}, {PagesBindingD1, e.D1Databases}, {PagesBindingR2, e.R2Buckets},
		{PagesBindingDurableObject, e.DurableObjectNamespace}, {PagesBindingService, e.Services},
		{PagesBindingQueue, e.QueueProducers}, {PagesBindingAI, e.AIBindings},
		{PagesBindingHyperdrive, e.HyperdriveBindings}, {PagesBindingVectorize, e.VectorizeBindings},
		{PagesBindingAnalyticsEngine, e.AnalyticsEngine}, {PagesBindingMTLS, e.MTLSCertificates},
		{PagesBindingBrowser, e.Browsers},
	} {
		names := make([]string, 0, len(g.m))
		for n := range g.m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, PagesBinding{Name: n, Type: g.kind})
		}
	}
	return out
}

type PagesDeploymentConfigs struct {
	Production PagesEnvironmentConfig `json:"production"`
	Preview    PagesEnvironmentConfig `json:"preview"`
}

// Environment returns "production" or "preview"'s config.
func (d PagesDeploymentConfigs) Environment(env string) PagesEnvironmentConfig {
	if env == "preview" {
		return d.Preview
	}
	return d.Production
}

// EditPagesSource sends a partial update of a Git project's source config
// (PATCH). The type goes along so that Cloudflare keeps the connection.
func (c *Client) EditPagesSource(ctx context.Context, accountID, project, sourceType string, config map[string]any) (*PagesProject, error) {
	return c.EditPagesProject(ctx, accountID, project, map[string]any{
		"source": map[string]any{"type": sourceType, "config": config},
	})
}

// TriggerPagesDeployment starts a new deployment of a Git project from the
// latest commit of a branch. Nothing is uploaded: Cloudflare pulls the
// commit itself.
func (c *Client) TriggerPagesDeployment(ctx context.Context, accountID, project, branch string) (*PagesDeployment, error) {
	var out PagesDeployment
	if err := c.sendForm(ctx, http.MethodPost, pagesPath(accountID, project)+"/deployments", map[string]string{"branch": branch}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetPagesProject(ctx context.Context, accountID, project string) (*PagesProject, error) {
	var out PagesProject
	if _, err := c.get(ctx, pagesPath(accountID, project), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePagesProject creates an empty Direct Upload project: no repository
// and no deployment yet.
func (c *Client) CreatePagesProject(ctx context.Context, accountID, name, productionBranch string) (*PagesProject, error) {
	body := map[string]any{"name": name, "production_branch": productionBranch}
	var out PagesProject
	if err := c.send(ctx, http.MethodPost, "/accounts/"+esc(accountID)+"/pages/projects", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EditPagesProject sends a partial update (PATCH). Keys left out are
// unchanged; an environment variable set to nil is deleted.
func (c *Client) EditPagesProject(ctx context.Context, accountID, project string, patch map[string]any) (*PagesProject, error) {
	var out PagesProject
	if err := c.send(ctx, http.MethodPatch, pagesPath(accountID, project), patch, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeletePagesProject deletes the project and its deployments.
func (c *Client) DeletePagesProject(ctx context.Context, accountID, project string) error {
	return c.send(ctx, http.MethodDelete, pagesPath(accountID, project), nil, nil)
}

// PagesStage is one build stage of a deployment.
type PagesStage struct {
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	StartedOn *time.Time `json:"started_on"`
	EndedOn   *time.Time `json:"ended_on"`
}

// PagesDeployment is one deployment of a project.
type PagesDeployment struct {
	ID          string    `json:"id"`
	ShortID     string    `json:"short_id"`
	ProjectName string    `json:"project_name"`
	URL         string    `json:"url"`
	Aliases     []string  `json:"aliases"`
	Environment string    `json:"environment"`
	CreatedOn   time.Time `json:"created_on"`
	IsSkipped   bool      `json:"is_skipped"`
	Trigger     struct {
		Type     string `json:"type"`
		Metadata struct {
			Branch        string `json:"branch"`
			CommitHash    string `json:"commit_hash"`
			CommitMessage string `json:"commit_message"`
		} `json:"metadata"`
	} `json:"deployment_trigger"`
	LatestStage PagesStage `json:"latest_stage"`
	// Stages are the build stages in order (queued, initialize, clone_repo,
	// build, deploy); a stage not reached has no times.
	Stages []PagesStage `json:"stages"`
	// IsLive is set by Neo Box, not Cloudflare: this is the production
	// deployment currently serving traffic.
	IsLive bool `json:"-"`
}

// Succeeded reports whether the deployment's last stage finished.
func (d PagesDeployment) Succeeded() bool {
	return d.LatestStage.Name == "deploy" && d.LatestStage.Status == "success"
}

func (c *Client) ListPagesDeployments(ctx context.Context, accountID, project, environment string, page, perPage int) ([]PagesDeployment, *PageInfo, error) {
	q := url.Values{}
	if environment != "" {
		q.Set("env", environment)
	}
	setPage(q, page, perPage)
	var out []PagesDeployment
	info, err := c.get(ctx, pagesPath(accountID, project)+"/deployments", q, &out)
	return out, info, err
}

func (c *Client) GetPagesDeployment(ctx context.Context, accountID, project, id string) (*PagesDeployment, error) {
	var out PagesDeployment
	if _, err := c.get(ctx, pagesPath(accountID, project)+"/deployments/"+esc(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RetryPagesDeployment builds the deployment again as a new deployment.
func (c *Client) RetryPagesDeployment(ctx context.Context, accountID, project, id string) (*PagesDeployment, error) {
	var out PagesDeployment
	if err := c.send(ctx, http.MethodPost, pagesPath(accountID, project)+"/deployments/"+esc(id)+"/retry", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RollbackPagesDeployment makes a successful earlier deployment the
// production one.
func (c *Client) RollbackPagesDeployment(ctx context.Context, accountID, project, id string) (*PagesDeployment, error) {
	var out PagesDeployment
	if err := c.send(ctx, http.MethodPost, pagesPath(accountID, project)+"/deployments/"+esc(id)+"/rollback", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeletePagesDeployment deletes one deployment. It never passes force, so
// Cloudflare refuses to delete the live production deployment.
func (c *Client) DeletePagesDeployment(ctx context.Context, accountID, project, id string) error {
	return c.send(ctx, http.MethodDelete, pagesPath(accountID, project)+"/deployments/"+esc(id), nil, nil)
}

func (c *Client) AddPagesDomain(ctx context.Context, accountID, project, hostname string) (*PagesDomain, error) {
	var out PagesDomain
	if err := c.send(ctx, http.MethodPost, pagesPath(accountID, project)+"/domains", map[string]string{"name": hostname}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeletePagesDomain(ctx context.Context, accountID, project, hostname string) error {
	return c.send(ctx, http.MethodDelete, pagesPath(accountID, project)+"/domains/"+esc(hostname), nil, nil)
}

// PurgePagesBuildCache clears the project's build cache.
func (c *Client) PurgePagesBuildCache(ctx context.Context, accountID, project string) error {
	return c.send(ctx, http.MethodPost, pagesPath(accountID, project)+"/purge_build_cache", nil, nil)
}

// RetryPagesDomainValidation asks Cloudflare to validate the domain again.
func (c *Client) RetryPagesDomainValidation(ctx context.Context, accountID, project, hostname string) (*PagesDomain, error) {
	var out PagesDomain
	if err := c.send(ctx, http.MethodPatch, pagesPath(accountID, project)+"/domains/"+esc(hostname), map[string]any{}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PagesLogLine is one line of a deployment's build log.
type PagesLogLine struct {
	Line string `json:"line"`
	// Ts is Cloudflare's timestamp text, RFC 3339 when it parses.
	Ts string `json:"ts"`
}

// PagesDeploymentLogs is a deployment's build log.
type PagesDeploymentLogs struct {
	Data                  []PagesLogLine `json:"data"`
	Total                 int            `json:"total"`
	IncludesContainerLogs bool           `json:"includes_container_logs"`
}

// GetPagesDeploymentLogs reads a deployment's build log.
func (c *Client) GetPagesDeploymentLogs(ctx context.Context, accountID, project, id string) (*PagesDeploymentLogs, error) {
	var out PagesDeploymentLogs
	if _, err := c.get(ctx, pagesPath(accountID, project)+"/deployments/"+esc(id)+"/history/logs", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
