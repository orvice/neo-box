package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// Pages management: projects, deployments, domains and environment
// variables. Neo Box never uploads a deployment's files.

func pagesPath(accountID, project string) string {
	return "/accounts/" + esc(accountID) + "/pages/projects/" + esc(project)
}

// PagesBuildConfig is how a project builds.
type PagesBuildConfig struct {
	BuildCaching   *bool  `json:"build_caching,omitempty"`
	BuildCommand   string `json:"build_command"`
	DestinationDir string `json:"destination_dir"`
	RootDir        string `json:"root_dir"`
}

// PagesSource is the Git repository a project builds from; nil Source means
// a Direct Upload project.
type PagesSource struct {
	Type   string `json:"type"`
	Config struct {
		Owner            string `json:"owner"`
		RepoName         string `json:"repo_name"`
		ProductionBranch string `json:"production_branch"`
	} `json:"config"`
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
