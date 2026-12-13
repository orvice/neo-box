package cloudflareacct

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.orx.me/apps/neo-box/internal/cloudflare"
	cfrepo "go.orx.me/apps/neo-box/internal/repo/cloudflare"
)

const (
	pagesReadPermission = "Cloudflare Pages Read"
	pagesEditPermission = "Cloudflare Pages Edit"
)

// Environments of a Pages project.
const (
	PagesProduction = "production"
	PagesPreview    = "preview"
)

// PagesDetail is one Pages project with its settings and custom domains.
// Secret environment variables carry no value.
type PagesDetail struct {
	Project *cloudflare.PagesProject
	// Domains are the custom domains with their status; nil when they
	// could not be read (see Issues).
	Domains []cloudflare.PagesDomain
	Issues  []AddressIssue
}

func (a *Account) pagesError(ctx context.Context, err error, what, permission string) error {
	if cloudflare.IsNotFound(err) {
		return ErrPagesProjectNotFound
	}
	return a.classify(ctx, err, what, permission)
}

// withoutSecrets drops the value of every secret environment variable, so
// that none can leave this package whatever Cloudflare sent.
func withoutSecrets(p *cloudflare.PagesProject) {
	for _, env := range []*cloudflare.PagesEnvironmentConfig{&p.DeploymentConfigs.Production, &p.DeploymentConfigs.Preview} {
		clean := make(map[string]*cloudflare.PagesEnvVar, len(env.EnvVars))
		for k, v := range env.EnvVars {
			if v == nil {
				continue
			}
			cp := *v
			if cp.Type != cloudflare.PagesEnvPlainText {
				cp.Value = ""
			}
			clean[k] = &cp
		}
		env.EnvVars = clean
		// A binding's settings are not shown, only its name and kind.
		for _, m := range []map[string]json.RawMessage{
			env.KVNamespaces, env.D1Databases, env.R2Buckets, env.DurableObjectNamespace, env.Services,
			env.QueueProducers, env.AIBindings, env.HyperdriveBindings, env.VectorizeBindings,
			env.AnalyticsEngine, env.MTLSCertificates, env.Browsers,
		} {
			for k := range m {
				m[k] = json.RawMessage("{}")
			}
		}
	}
}

// PagesProjectDetail reads one Pages project live.
func (a *Account) PagesProjectDetail(ctx context.Context, name string) (*PagesDetail, error) {
	p, err := a.api.GetPagesProject(ctx, a.ID, name)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	withoutSecrets(p)
	d := &PagesDetail{Project: p}
	var issues issueSet
	domains, err := a.api.ListPagesDomains(ctx, a.ID, name)
	if err != nil {
		issues.add("Pages custom domains", err)
	} else {
		d.Domains = domains
		sort.Slice(d.Domains, func(i, j int) bool { return d.Domains[i].Name < d.Domains[j].Name })
	}
	d.Issues = issues.list
	return d, nil
}

// PagesDeployments returns one page of a project's deployments, newest
// first. environment is "", "production" or "preview".
func (a *Account) PagesDeployments(ctx context.Context, project, environment string, page, perPage int) ([]cloudflare.PagesDeployment, *cloudflare.PageInfo, error) {
	if environment != "" && environment != PagesProduction && environment != PagesPreview {
		return nil, nil, &cloudflare.FieldError{Field: "environment", Message: "must be production or preview"}
	}
	list, info, err := a.api.ListPagesDeployments(ctx, a.ID, project, environment, page, perPage)
	if err != nil {
		return nil, nil, a.pagesError(ctx, err, "read this project's deployments", pagesReadPermission)
	}
	if liveID := a.liveDeploymentID(ctx, project); liveID != "" {
		for i := range list {
			markLive(&list[i], liveID)
		}
	}
	return list, info, nil
}

// liveDeploymentID is the ID of the production deployment serving traffic,
// "" when the project has none or it could not be read: the marker is a
// hint and must not fail the read it decorates.
func (a *Account) liveDeploymentID(ctx context.Context, project string) string {
	p, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil || p.CanonicalDeployment == nil {
		return ""
	}
	return p.CanonicalDeployment.ID
}

func markLive(d *cloudflare.PagesDeployment, liveID string) {
	d.IsLive = liveID != "" && d.ID == liveID && d.Environment == PagesProduction
}

// PagesDeploymentDetail reads one deployment with its build stages.
func (a *Account) PagesDeploymentDetail(ctx context.Context, project, id string) (*cloudflare.PagesDeployment, error) {
	d, err := a.pagesDeployment(ctx, project, id)
	if err != nil {
		return nil, err
	}
	markLive(d, a.liveDeploymentID(ctx, project))
	return d, nil
}

// maxLogLines is how many lines of a build log are returned: the last ones,
// where a failed build says why.
const maxLogLines = 2000

// PagesDeploymentLogs is a deployment's build log, newest lines last.
type PagesDeploymentLogs struct {
	Lines []PagesLogLine
	// Total is how many lines the deployment has; Truncated says the early
	// ones were left out.
	Total     int
	Truncated bool
}

// PagesLogLine is one build log line; Time is zero when Cloudflare's
// timestamp could not be read.
type PagesLogLine struct {
	Time time.Time
	Text string
}

// PagesDeploymentLogs reads a deployment's build log live. It needs Pages
// Read, stores nothing and logs nothing.
func (a *Account) PagesDeploymentLogs(ctx context.Context, project, id string) (*PagesDeploymentLogs, error) {
	raw, err := a.api.GetPagesDeploymentLogs(ctx, a.ID, project, id)
	if err != nil {
		if cloudflare.IsNotFound(err) {
			// A deployment without a log answers 404 like a missing one;
			// tell the cases apart.
			if _, derr := a.pagesDeployment(ctx, project, id); derr != nil {
				return nil, derr
			}
			return &PagesDeploymentLogs{}, nil
		}
		return nil, a.classify(ctx, err, "read this deployment's build logs", pagesReadPermission)
	}
	data := raw.Data
	out := &PagesDeploymentLogs{Total: max(raw.Total, len(data))}
	if len(data) > maxLogLines {
		data, out.Truncated = data[len(data)-maxLogLines:], true
	}
	for _, l := range data {
		line := PagesLogLine{Text: l.Line}
		if t, err := time.Parse(time.RFC3339Nano, l.Ts); err == nil {
			line.Time = t.UTC()
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

func (a *Account) pagesLock(project string) func() {
	return a.m.lockResource("pages/" + a.ID + "/" + project)
}

// CreatePagesProject creates an empty Direct Upload project.
func (a *Account) CreatePagesProject(ctx context.Context, actor Actor, name, productionBranch string) (*OperationResult, error) {
	name = strings.TrimSpace(name)
	productionBranch = strings.TrimSpace(productionBranch)
	if productionBranch == "" {
		productionBranch = "main"
	}
	if err := cloudflare.ValidatePagesProjectName(name); err != nil {
		return nil, err
	}
	if err := cloudflare.ValidateBranch(productionBranch); err != nil {
		return nil, err
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: name, action: "create_project",
		requested: map[string]any{"name": name, "production_branch": productionBranch},
		what:      "create Pages projects", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			p, err := a.api.CreatePagesProject(ctx, a.ID, name, productionBranch)
			if err != nil {
				return nil, err
			}
			return map[string]any{"name": p.Name, "subdomain": p.Subdomain, "production_branch": p.ProductionBranch}, nil
		},
	})
}

// PagesProjectUpdate is a partial change to a project's settings: nil
// fields stay as they are.
type PagesProjectUpdate struct {
	ProductionBranch *string
	BuildCommand     *string
	DestinationDir   *string
	RootDir          *string
	BuildCaching     *bool
}

func (u PagesProjectUpdate) empty() bool {
	return u.ProductionBranch == nil && u.BuildCommand == nil && u.DestinationDir == nil && u.RootDir == nil && u.BuildCaching == nil
}

func settingsOf(p *cloudflare.PagesProject) map[string]any {
	// build_caching is null while Cloudflare does not say.
	var caching any
	if p.BuildConfig.BuildCaching != nil {
		caching = *p.BuildConfig.BuildCaching
	}
	return map[string]any{
		"production_branch": p.ProductionBranch,
		"build_command":     p.BuildConfig.BuildCommand,
		"destination_dir":   p.BuildConfig.DestinationDir,
		"root_dir":          p.BuildConfig.RootDir,
		"build_caching":     caching,
	}
}

// UpdatePagesProject changes a project's production branch and build
// settings (including build caching). The production branch of a Git project belongs to its
// repository's settings and is refused here.
func (a *Account) UpdatePagesProject(ctx context.Context, actor Actor, name string, in PagesProjectUpdate) (*OperationResult, error) {
	if in.empty() {
		return nil, &cloudflare.FieldError{Field: "settings", Message: "nothing to change"}
	}
	if in.ProductionBranch != nil {
		b := strings.TrimSpace(*in.ProductionBranch)
		in.ProductionBranch = &b
		if err := cloudflare.ValidateBranch(b); err != nil {
			return nil, err
		}
	}
	defer a.pagesLock(name)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, name)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	if in.ProductionBranch != nil && cur.Source != nil && *in.ProductionBranch != cur.ProductionBranch {
		return nil, &cloudflare.FieldError{Field: "production_branch", Message: "is managed by the connected Git repository; change it in the Cloudflare dashboard"}
	}
	// A partial build_config may reset what it leaves out, so the current
	// settings go along with the change.
	bc := cur.BuildConfig
	next := settingsOf(cur)
	patch := map[string]any{}
	if in.ProductionBranch != nil {
		patch["production_branch"] = *in.ProductionBranch
		next["production_branch"] = *in.ProductionBranch
	}
	if in.BuildCommand != nil {
		bc.BuildCommand, next["build_command"] = *in.BuildCommand, *in.BuildCommand
	}
	if in.DestinationDir != nil {
		bc.DestinationDir, next["destination_dir"] = *in.DestinationDir, *in.DestinationDir
	}
	if in.RootDir != nil {
		bc.RootDir, next["root_dir"] = *in.RootDir, *in.RootDir
	}
	if in.BuildCaching != nil {
		v := *in.BuildCaching
		bc.BuildCaching, next["build_caching"] = &v, v
	}
	before := settingsOf(cur)
	same := true
	for k, v := range next {
		same = same && before[k] == v
	}
	if same {
		return noChange(), nil
	}
	patch["build_config"] = bc
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: name, action: "update_settings",
		before: before, requested: next,
		what: "change this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			p, err := a.api.EditPagesProject(ctx, a.ID, name, patch)
			if err != nil {
				return nil, err
			}
			return settingsOf(p), nil
		},
	})
}

// DeletePagesProject deletes the project and all its deployments.
func (a *Account) DeletePagesProject(ctx context.Context, actor Actor, name string) (*OperationResult, error) {
	p, err := a.api.GetPagesProject(ctx, a.ID, name)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: name, action: "delete_project",
		before: map[string]any{"name": name, "domains": toAny(p.Domains)},
		what:   "delete this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			return nil, a.api.DeletePagesProject(ctx, a.ID, name)
		},
	})
}

// PurgePagesBuildCache clears the project's build cache. The next build
// starts without it.
func (a *Account) PurgePagesBuildCache(ctx context.Context, actor Actor, name string) (*OperationResult, error) {
	if _, err := a.api.GetPagesProject(ctx, a.ID, name); err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: name, action: "purge_build_cache",
		what: "purge this Pages project's build cache", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			return nil, a.api.PurgePagesBuildCache(ctx, a.ID, name)
		},
	})
}

func (a *Account) pagesDeployment(ctx context.Context, project, id string) (*cloudflare.PagesDeployment, error) {
	d, err := a.api.GetPagesDeployment(ctx, a.ID, project, id)
	if err != nil {
		if cloudflare.IsNotFound(err) {
			// Cloudflare answers the same for a missing project and a
			// missing deployment; tell them apart.
			if _, perr := a.api.GetPagesProject(ctx, a.ID, project); perr != nil && cloudflare.IsNotFound(perr) {
				return nil, ErrPagesProjectNotFound
			}
			return nil, fmt.Errorf("%w: deployment %s", ErrDeploymentNotFound, id)
		}
		return nil, a.classify(ctx, err, "read this deployment", pagesReadPermission)
	}
	return d, nil
}

func deploymentState(d *cloudflare.PagesDeployment) map[string]any {
	return map[string]any{
		"id": d.ID, "environment": d.Environment, "branch": d.Trigger.Metadata.Branch,
		"stage": d.LatestStage.Name, "status": d.LatestStage.Status,
	}
}

// RetryPagesDeployment builds a deployment again as a new deployment.
func (a *Account) RetryPagesDeployment(ctx context.Context, actor Actor, project, id string) (*OperationResult, error) {
	d, err := a.pagesDeployment(ctx, project, id)
	if err != nil {
		return nil, err
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "retry_deployment", target: d.ID,
		before: deploymentState(d),
		what:   "retry deployments of this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			nd, err := a.api.RetryPagesDeployment(ctx, a.ID, project, d.ID)
			if err != nil {
				return nil, err
			}
			return deploymentState(nd), nil
		},
	})
}

// RollbackPagesDeployment makes an earlier successful production
// deployment the live one.
func (a *Account) RollbackPagesDeployment(ctx context.Context, actor Actor, project, id string) (*OperationResult, error) {
	d, err := a.pagesDeployment(ctx, project, id)
	if err != nil {
		return nil, err
	}
	if d.Environment != PagesProduction || !d.Succeeded() {
		return nil, &cloudflare.FieldError{Field: "deployment", Message: "must be a successful production deployment to roll back to"}
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "rollback_deployment", target: d.ID,
		before: deploymentState(d),
		what:   "roll back this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			nd, err := a.api.RollbackPagesDeployment(ctx, a.ID, project, d.ID)
			if err != nil {
				return nil, err
			}
			return deploymentState(nd), nil
		},
	})
}

// DeletePagesDeployment deletes one deployment. Cloudflare refuses to
// delete the live production deployment.
func (a *Account) DeletePagesDeployment(ctx context.Context, actor Actor, project, id string) (*OperationResult, error) {
	d, err := a.pagesDeployment(ctx, project, id)
	if err != nil {
		return nil, err
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "delete_deployment", target: d.ID,
		before: deploymentState(d),
		what:   "delete deployments of this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			return nil, a.api.DeletePagesDeployment(ctx, a.ID, project, d.ID)
		},
	})
}

// PagesDomainResult is a custom domain added to a project, and what became
// of its DNS record when one was asked for.
type PagesDomainResult struct {
	*OperationResult
	// DNS is nil when no record was asked for.
	DNS *RecordResult
}

// AddPagesDomain adds a custom domain to the project. With createDNS it
// also adds a proxied CNAME to the project's pages.dev address in the
// Account's Zone for the hostname, unless the hostname already has a
// record, which is never replaced.
func (a *Account) AddPagesDomain(ctx context.Context, actor Actor, project, hostname string, createDNS bool) (*PagesDomainResult, error) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if err := cloudflare.ValidateDomainName(hostname); err != nil {
		return nil, err
	}
	p, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	for _, d := range p.Domains {
		if strings.EqualFold(d, hostname) {
			return nil, &cloudflare.FieldError{Field: "hostname", Message: "is already a domain of this project"}
		}
	}
	res, err := a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "add_domain", target: hostname,
		requested: map[string]any{"hostname": hostname, "create_dns": createDNS},
		what:      "add custom domains to this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			d, err := a.api.AddPagesDomain(ctx, a.ID, project, hostname)
			if err != nil {
				return nil, err
			}
			return map[string]any{"hostname": d.Name, "status": d.Status}, nil
		},
	})
	if err != nil {
		return nil, err
	}
	out := &PagesDomainResult{OperationResult: res}
	if createDNS {
		target := p.Subdomain
		if target == "" {
			target = project + ".pages.dev"
		}
		dns := a.pointHostnameAt(ctx, actor, hostname, target, "this project")
		out.DNS = &dns
	}
	return out, nil
}

// pagesCustomDomain finds one of the project's custom domains (never its
// pages.dev one).
func (a *Account) pagesCustomDomain(ctx context.Context, project, hostname string) (*cloudflare.PagesDomain, error) {
	domains, err := a.api.ListPagesDomains(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this project's custom domains", pagesReadPermission)
	}
	for i := range domains {
		d := &domains[i]
		if strings.EqualFold(d.Name, hostname) && !strings.HasSuffix(d.Name, ".pages.dev") {
			return d, nil
		}
	}
	return nil, fmt.Errorf("%w: custom domain %s", ErrNotAttached, hostname)
}

// RetryPagesDomainValidation asks Cloudflare to validate a custom domain
// again. An active domain has nothing to retry.
func (a *Account) RetryPagesDomainValidation(ctx context.Context, actor Actor, project, hostname string) (*OperationResult, error) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	d, err := a.pagesCustomDomain(ctx, project, hostname)
	if err != nil {
		return nil, err
	}
	if d.Status == "active" {
		return noChange(), nil
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "retry_domain_validation", target: d.Name,
		before: map[string]any{"hostname": d.Name, "status": d.Status},
		what:   "retry validating custom domains of this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			nd, err := a.api.RetryPagesDomainValidation(ctx, a.ID, project, d.Name)
			if err != nil {
				return nil, err
			}
			return map[string]any{"hostname": nd.Name, "status": nd.Status}, nil
		},
	})
}

// DeletePagesDomain removes a custom domain from the project. With
// deleteDNS it then deletes the hostname's CNAME to the project's pages.dev
// address, and only that record; a DNS problem is reported beside the
// removal, which is not undone by it.
func (a *Account) DeletePagesDomain(ctx context.Context, actor Actor, project, hostname string, deleteDNS bool) (*PagesDomainResult, error) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	d, err := a.pagesCustomDomain(ctx, project, hostname)
	if err != nil {
		return nil, err
	}
	target := project + ".pages.dev"
	if deleteDNS {
		p, err := a.api.GetPagesProject(ctx, a.ID, project)
		if err != nil {
			return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
		}
		if p.Subdomain != "" {
			target = p.Subdomain
		}
	}
	res, err := a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "delete_domain", target: d.Name,
		before:    map[string]any{"hostname": d.Name, "status": d.Status},
		requested: map[string]any{"delete_dns": deleteDNS},
		what:      "remove custom domains from this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			return nil, a.api.DeletePagesDomain(ctx, a.ID, project, d.Name)
		},
	})
	if err != nil {
		return nil, err
	}
	out := &PagesDomainResult{OperationResult: res}
	if deleteDNS {
		dns := a.removeCNAMETo(ctx, actor, d.Name, target, "this project")
		out.DNS = &dns
	}
	return out, nil
}

// PagesRuntimeUpdate is a partial change to one environment's Functions
// runtime settings: nil fields stay as they are.
type PagesRuntimeUpdate struct {
	CompatibilityDate *string
	// CompatibilityFlags replaces the whole list when non-nil.
	CompatibilityFlags *[]string
	FailOpen           *bool
}

func (u PagesRuntimeUpdate) empty() bool {
	return u.CompatibilityDate == nil && u.CompatibilityFlags == nil && u.FailOpen == nil
}

func runtimeOf(e cloudflare.PagesEnvironmentConfig) map[string]any {
	flags := make([]any, 0, len(e.CompatibilityFlags))
	for _, f := range e.CompatibilityFlags {
		flags = append(flags, f)
	}
	var failOpen any
	if e.FailOpen != nil {
		failOpen = *e.FailOpen
	}
	return map[string]any{"compatibility_date": e.CompatibilityDate, "compatibility_flags": flags, "fail_open": failOpen}
}

// UpdatePagesRuntimeConfig changes one environment's compatibility date,
// compatibility flags and fail-open setting. Only these keys are sent, so
// the environment's variables and bindings are never touched or logged.
func (a *Account) UpdatePagesRuntimeConfig(ctx context.Context, actor Actor, project, environment string, in PagesRuntimeUpdate) (*OperationResult, error) {
	if err := validPagesEnv(environment); err != nil {
		return nil, err
	}
	if in.empty() {
		return nil, &cloudflare.FieldError{Field: "runtime", Message: "nothing to change"}
	}
	if in.CompatibilityDate != nil {
		d := strings.TrimSpace(*in.CompatibilityDate)
		in.CompatibilityDate = &d
		if d == "" {
			return nil, &cloudflare.FieldError{Field: "compatibility_date", Message: "is required: Cloudflare cannot clear it"}
		}
		if err := cloudflare.ValidateCompatibilityDate(d); err != nil {
			return nil, err
		}
	}
	if in.CompatibilityFlags != nil {
		flags, err := cloudflare.NormalizeCompatibilityFlags(*in.CompatibilityFlags)
		if err != nil {
			return nil, err
		}
		in.CompatibilityFlags = &flags
	}
	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	env := cur.DeploymentConfigs.Environment(environment)
	next := env
	if in.CompatibilityDate != nil {
		next.CompatibilityDate = *in.CompatibilityDate
	}
	if in.CompatibilityFlags != nil {
		next.CompatibilityFlags = *in.CompatibilityFlags
	}
	if in.FailOpen != nil {
		v := *in.FailOpen
		next.FailOpen = &v
	}
	before, after := runtimeOf(env), runtimeOf(next)
	if jsonEqual(before, after) {
		return noChange(), nil
	}
	// The whole runtime group goes along with the change: a partial
	// environment may reset what it leaves out. env_vars never do.
	runtime := map[string]any{"compatibility_flags": append([]string{}, next.CompatibilityFlags...)}
	if next.CompatibilityDate != "" {
		runtime["compatibility_date"] = next.CompatibilityDate
	}
	if next.FailOpen != nil {
		runtime["fail_open"] = *next.FailOpen
	}
	patch := map[string]any{"deployment_configs": map[string]any{environment: runtime}}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "update_runtime_config", target: environment,
		before: before, requested: after,
		what: "change this Pages project's runtime settings", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			p, err := a.api.EditPagesProject(ctx, a.ID, project, patch)
			if err != nil {
				return nil, err
			}
			return runtimeOf(p.DeploymentConfigs.Environment(environment)), nil
		},
	})
}

func jsonEqual(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func validPagesEnv(env string) error {
	if env != PagesProduction && env != PagesPreview {
		return &cloudflare.FieldError{Field: "environment", Message: "must be production or preview"}
	}
	return nil
}

func envPatch(env, name string, v any) map[string]any {
	return map[string]any{"deployment_configs": map[string]any{
		env: map[string]any{"env_vars": map[string]any{name: v}},
	}}
}

// SetPagesEnvVar sets an environment variable of one environment, as plain
// text or as a secret. Values reach Cloudflare only; neither the log nor
// any result holds one.
func (a *Account) SetPagesEnvVar(ctx context.Context, actor Actor, project, environment, name, value string, secret bool) (*OperationResult, error) {
	if err := validPagesEnv(environment); err != nil {
		return nil, err
	}
	if err := cloudflare.ValidateBindingName(name); err != nil {
		return nil, err
	}
	if err := cloudflare.ValidateSecretValue(value); err != nil {
		return nil, err
	}
	typ := cloudflare.PagesEnvPlainText
	if secret {
		typ = cloudflare.PagesEnvSecret
	}
	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	before := map[string]any{"exists": false}
	if old := cur.DeploymentConfigs.Environment(environment).EnvVars[name]; old != nil {
		before = map[string]any{"exists": true, "type": old.Type}
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "set_env_var", target: environment + ":" + name,
		before:    before,
		requested: map[string]any{"environment": environment, "name": name, "type": typ},
		what:      "change this Pages project's environment variables", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			_, err := a.api.EditPagesProject(ctx, a.ID, project, envPatch(environment, name, cloudflare.PagesEnvVar{Type: typ, Value: value}))
			return map[string]any{"environment": environment, "name": name, "type": typ}, err
		},
	})
}

// DeletePagesEnvVar removes an environment variable of one environment.
func (a *Account) DeletePagesEnvVar(ctx context.Context, actor Actor, project, environment, name string) (*OperationResult, error) {
	if err := validPagesEnv(environment); err != nil {
		return nil, err
	}
	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	old := cur.DeploymentConfigs.Environment(environment).EnvVars[name]
	if old == nil {
		return nil, fmt.Errorf("%w: environment variable %s", ErrNotAttached, name)
	}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "delete_env_var", target: environment + ":" + name,
		before: map[string]any{"environment": environment, "name": name, "type": old.Type},
		what:   "change this Pages project's environment variables", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			_, err := a.api.EditPagesProject(ctx, a.ID, project, envPatch(environment, name, nil))
			return nil, err
		},
	})
}
