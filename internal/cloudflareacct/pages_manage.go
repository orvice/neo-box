package cloudflareacct

import (
	"context"
	"encoding/json"
	"errors"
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
	// Only the editable settings go back: read-only metadata (build image,
	// Web Analytics) is never sent.
	patch["build_config"] = bc.Patch()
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
	// AlwaysUseLatestCompatibilityDate makes Cloudflare use the newest
	// compatibility date, ignoring CompatibilityDate.
	AlwaysUseLatestCompatibilityDate *bool
	// PlacementMode is "smart" to turn Smart Placement on, "" or "off" to
	// turn it off.
	PlacementMode *string
}

func (u PagesRuntimeUpdate) empty() bool {
	return u.CompatibilityDate == nil && u.CompatibilityFlags == nil && u.FailOpen == nil &&
		u.AlwaysUseLatestCompatibilityDate == nil && u.PlacementMode == nil
}

func runtimeOf(e cloudflare.PagesEnvironmentConfig) map[string]any {
	flags := make([]any, 0, len(e.CompatibilityFlags))
	for _, f := range e.CompatibilityFlags {
		flags = append(flags, f)
	}
	return map[string]any{
		"compatibility_date": e.CompatibilityDate, "compatibility_flags": flags,
		"fail_open":                            boolState(e.FailOpen),
		"always_use_latest_compatibility_date": boolState(e.AlwaysUseLatestCompatibilityDate),
		"placement_mode":                       e.PlacementMode(),
	}
}

// UpdatePagesRuntimeConfig changes one environment's compatibility date,
// compatibility flags, fail-open, "always use latest compatibility date" and
// Smart Placement settings. Only these keys are sent, so the environment's
// variables and bindings are never touched or logged.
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
	if in.PlacementMode != nil {
		m, err := cloudflare.NormalizePlacementMode(*in.PlacementMode)
		if err != nil {
			return nil, err
		}
		in.PlacementMode = &m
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
	if in.AlwaysUseLatestCompatibilityDate != nil {
		v := *in.AlwaysUseLatestCompatibilityDate
		next.AlwaysUseLatestCompatibilityDate = &v
	}
	if in.PlacementMode != nil {
		next.Placement = &cloudflare.PagesPlacement{Mode: *in.PlacementMode}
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
	if next.AlwaysUseLatestCompatibilityDate != nil {
		runtime["always_use_latest_compatibility_date"] = *next.AlwaysUseLatestCompatibilityDate
	}
	// Placement goes along only when it is on or being changed: an
	// untouched default is left out rather than written.
	if in.PlacementMode != nil || next.PlacementMode() != cloudflare.PagesPlacementOff {
		mode := next.PlacementMode()
		if mode == cloudflare.PagesPlacementOff {
			mode = "off"
		}
		runtime["placement"] = map[string]any{"mode": mode}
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

// --- Git build policy and manual deployments ---

// PagesGitBuildUpdate is a partial change to a Git project's auto-build
// policy: nil fields stay as they are. The repository and its production
// branch are never touched.
type PagesGitBuildUpdate struct {
	DeploymentsEnabled           *bool
	ProductionDeploymentsEnabled *bool
	PreviewDeploymentSetting     *string
	PreviewBranchIncludes        *[]string
	PreviewBranchExcludes        *[]string
	PRCommentsEnabled            *bool
	PathIncludes                 *[]string
	PathExcludes                 *[]string
}

func (u PagesGitBuildUpdate) empty() bool {
	return u.DeploymentsEnabled == nil && u.ProductionDeploymentsEnabled == nil && u.PreviewDeploymentSetting == nil &&
		u.PreviewBranchIncludes == nil && u.PreviewBranchExcludes == nil && u.PRCommentsEnabled == nil &&
		u.PathIncludes == nil && u.PathExcludes == nil
}

func boolState(v *bool) any {
	if v == nil {
		return nil
	}
	return *v
}

func listState(v []string) any {
	out := make([]any, len(v))
	for i, s := range v {
		out[i] = s
	}
	return out
}

// gitBuildOf is what the log keeps of a Git project's auto-build policy.
func gitBuildOf(c cloudflare.PagesSourceConfig) map[string]any {
	return map[string]any{
		"deployments_enabled":            boolState(c.DeploymentsEnabled),
		"production_deployments_enabled": boolState(c.ProductionDeploymentsEnabled),
		"preview_deployment_setting":     c.PreviewDeploymentSetting,
		"preview_branch_includes":        listState(c.PreviewBranchIncludes),
		"preview_branch_excludes":        listState(c.PreviewBranchExcludes),
		"pr_comments_enabled":            boolState(c.PRCommentsEnabled),
		"path_includes":                  listState(c.PathIncludes),
		"path_excludes":                  listState(c.PathExcludes),
	}
}

// UpdatePagesGitBuildConfig changes a Git project's auto-build policy: pause
// or resume builds, preview deployments and their branch filters, PR
// comments, and the paths that trigger a build. The whole source config is
// read and sent back with the change, so nothing else in it is lost, and the
// production branch is not touched. A Direct Upload project has no policy.
func (a *Account) UpdatePagesGitBuildConfig(ctx context.Context, actor Actor, project string, in PagesGitBuildUpdate) (*OperationResult, error) {
	if in.empty() {
		return nil, &cloudflare.FieldError{Field: "git_build", Message: "nothing to change"}
	}
	if in.PreviewDeploymentSetting != nil {
		v := strings.TrimSpace(*in.PreviewDeploymentSetting)
		in.PreviewDeploymentSetting = &v
		if err := cloudflare.ValidatePreviewDeploymentSetting(v); err != nil {
			return nil, err
		}
	}
	for _, l := range []struct {
		field string
		v     **[]string
	}{
		{"preview_branch_includes", &in.PreviewBranchIncludes}, {"preview_branch_excludes", &in.PreviewBranchExcludes},
		{"path_includes", &in.PathIncludes}, {"path_excludes", &in.PathExcludes},
	} {
		if *l.v == nil {
			continue
		}
		n, err := cloudflare.NormalizeGitPatterns(l.field, **l.v)
		if err != nil {
			return nil, err
		}
		*l.v = &n
	}

	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	if cur.Source == nil {
		return nil, ErrNotGitProject
	}
	cfg := cur.Source.Config
	next := cfg
	set := map[string]any{}
	if in.DeploymentsEnabled != nil {
		v := *in.DeploymentsEnabled
		next.DeploymentsEnabled, set["deployments_enabled"] = &v, v
	}
	if in.ProductionDeploymentsEnabled != nil {
		v := *in.ProductionDeploymentsEnabled
		next.ProductionDeploymentsEnabled, set["production_deployments_enabled"] = &v, v
	}
	if in.PreviewDeploymentSetting != nil {
		next.PreviewDeploymentSetting, set["preview_deployment_setting"] = *in.PreviewDeploymentSetting, *in.PreviewDeploymentSetting
	}
	if in.PreviewBranchIncludes != nil {
		next.PreviewBranchIncludes, set["preview_branch_includes"] = *in.PreviewBranchIncludes, *in.PreviewBranchIncludes
	}
	if in.PreviewBranchExcludes != nil {
		next.PreviewBranchExcludes, set["preview_branch_excludes"] = *in.PreviewBranchExcludes, *in.PreviewBranchExcludes
	}
	if in.PRCommentsEnabled != nil {
		v := *in.PRCommentsEnabled
		next.PRCommentsEnabled, set["pr_comments_enabled"] = &v, v
	}
	if in.PathIncludes != nil {
		next.PathIncludes, set["path_includes"] = *in.PathIncludes, *in.PathIncludes
	}
	if in.PathExcludes != nil {
		next.PathExcludes, set["path_excludes"] = *in.PathExcludes, *in.PathExcludes
	}
	before, after := gitBuildOf(cfg), gitBuildOf(next)
	if jsonEqual(before, after) {
		return noChange(), nil
	}
	sourceType := cur.Source.Type
	body := cfg.PatchBody(set)
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "update_git_build_config",
		before: before, requested: after,
		what: "change this Pages project's build triggers", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			p, err := a.api.EditPagesSource(ctx, a.ID, project, sourceType, body)
			if err != nil {
				return nil, err
			}
			if p.Source == nil {
				return after, nil
			}
			return gitBuildOf(p.Source.Config), nil
		},
	})
}

// PagesTriggerResult is a manually started deployment.
type PagesTriggerResult struct {
	*OperationResult
	Branch string
	// DeploymentID is the new deployment's ID, "" when Cloudflare sent none.
	DeploymentID string
}

// TriggerPagesDeployment starts a new build of a Git project from the
// latest commit of a branch (the production branch when branch is empty).
// Cloudflare pulls the commit itself: nothing is uploaded. A Direct Upload
// project is refused.
func (a *Account) TriggerPagesDeployment(ctx context.Context, actor Actor, project, branch string) (*PagesTriggerResult, error) {
	branch = strings.TrimSpace(branch)
	if branch != "" {
		if err := cloudflare.ValidateTriggerBranch(branch); err != nil {
			return nil, err
		}
	}
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	if cur.Source == nil {
		return nil, ErrNotGitProject
	}
	if branch == "" {
		branch = cur.ProductionBranch
	}
	if branch == "" {
		return nil, &cloudflare.FieldError{Field: "branch", Message: "is required: the project has no production branch"}
	}
	out := &PagesTriggerResult{Branch: branch}
	res, err := a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "trigger_deployment", target: branch,
		requested: map[string]any{"branch": branch, "production": branch == cur.ProductionBranch},
		what:      "start deployments of this Pages project", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			d, err := a.api.TriggerPagesDeployment(ctx, a.ID, project, branch)
			if err != nil {
				return nil, err
			}
			out.DeploymentID = d.ID
			return deploymentState(d), nil
		},
	})
	if err != nil {
		return nil, err
	}
	out.OperationResult = res
	return out, nil
}

// --- Bulk environment variables ---

// PagesEnvVarInput is one variable of a bulk write. Value is write-only.
type PagesEnvVarInput struct {
	Name   string
	Value  string
	Secret bool
}

func envVarType(secret bool) string {
	if secret {
		return cloudflare.PagesEnvSecret
	}
	return cloudflare.PagesEnvPlainText
}

// envVarsPatch is the PATCH body setting variables of one environment.
func envVarsPatch(env string, vars map[string]any) map[string]any {
	return map[string]any{"deployment_configs": map[string]any{env: map[string]any{"env_vars": vars}}}
}

// SetPagesEnvVars sets several variables of one environment in one write,
// each as plain text or as a secret. Every name and value is checked before
// anything is sent. The log keeps names, types and the count, never a
// value.
func (a *Account) SetPagesEnvVars(ctx context.Context, actor Actor, project, environment string, in []PagesEnvVarInput) (*OperationResult, error) {
	if err := validPagesEnv(environment); err != nil {
		return nil, err
	}
	if len(in) == 0 {
		return nil, &cloudflare.FieldError{Field: "variables", Message: "at least one variable is required"}
	}
	if len(in) > cloudflare.MaxPagesEnvVarsPerBatch {
		return nil, &cloudflare.FieldError{Field: "variables", Message: fmt.Sprintf("at most %d variables at a time", cloudflare.MaxPagesEnvVarsPerBatch)}
	}
	seen := map[string]bool{}
	for i := range in {
		in[i].Name = strings.TrimSpace(in[i].Name)
		if err := cloudflare.ValidateBindingName(in[i].Name); err != nil {
			return nil, &cloudflare.FieldError{Field: fmt.Sprintf("variables[%d].name", i), Message: err.(*cloudflare.FieldError).Message}
		}
		if seen[in[i].Name] {
			return nil, &cloudflare.FieldError{Field: fmt.Sprintf("variables[%d].name", i), Message: fmt.Sprintf("%s is listed twice", in[i].Name)}
		}
		seen[in[i].Name] = true
		if err := cloudflare.ValidateSecretValue(in[i].Value); err != nil {
			return nil, &cloudflare.FieldError{Field: fmt.Sprintf("variables[%d].value", i), Message: fmt.Sprintf("of %s: %s", in[i].Name, err.(*cloudflare.FieldError).Message)}
		}
	}
	sort.Slice(in, func(i, j int) bool { return in[i].Name < in[j].Name })

	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	existing := cur.DeploymentConfigs.Environment(environment).EnvVars
	patchVars := make(map[string]any, len(in))
	before := map[string]any{}
	vars := make([]any, 0, len(in))
	for _, v := range in {
		typ := envVarType(v.Secret)
		patchVars[v.Name] = cloudflare.PagesEnvVar{Type: typ, Value: v.Value}
		vars = append(vars, map[string]any{"name": v.Name, "type": typ})
		if old := existing[v.Name]; old != nil {
			before[v.Name] = old.Type
		}
	}
	requested := map[string]any{"environment": environment, "count": len(in), "variables": vars}
	return a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "set_env_vars", target: environment,
		before: map[string]any{"existing": before}, requested: requested,
		what: "change this Pages project's environment variables", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			_, err := a.api.EditPagesProject(ctx, a.ID, project, envVarsPatch(environment, patchVars))
			return requested, err
		},
	})
}

// PagesEnvVarSyncPlan is what copying one environment's plain text
// variables to the other adds and overwrites. Secrets are never copied.
type PagesEnvVarSyncPlan struct {
	Added       []string
	Overwritten []string
	// SkippedSecrets are the source's secrets; KeptSecrets are target
	// secrets that a plain text variable of the same name would replace
	// and that stay as they are.
	SkippedSecrets []string
	KeptSecrets    []string
	Unchanged      int

	values map[string]string
}

func planEnvVarSync(src, dst map[string]*cloudflare.PagesEnvVar) *PagesEnvVarSyncPlan {
	plan := &PagesEnvVarSyncPlan{values: map[string]string{}}
	names := make([]string, 0, len(src))
	for n := range src {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		v := src[n]
		if v == nil {
			continue
		}
		if v.Type != cloudflare.PagesEnvPlainText {
			plan.SkippedSecrets = append(plan.SkippedSecrets, n)
			continue
		}
		old := dst[n]
		switch {
		case old == nil:
			plan.Added = append(plan.Added, n)
		case old.Type != cloudflare.PagesEnvPlainText:
			plan.KeptSecrets = append(plan.KeptSecrets, n)
			continue
		case old.Value == v.Value:
			plan.Unchanged++
			continue
		default:
			plan.Overwritten = append(plan.Overwritten, n)
		}
		plan.values[n] = v.Value
	}
	return plan
}

// PagesEnvVarSyncResult is a sync that was planned and, unless it was a dry
// run, applied.
type PagesEnvVarSyncResult struct {
	*OperationResult
	Plan *PagesEnvVarSyncPlan
	// Applied is false for a dry run and when there was nothing to copy.
	Applied bool
}

// SyncPagesEnvVars copies the plain text variables of one environment to
// the other, adding the missing ones and overwriting the different ones;
// secrets are skipped (their values are unreadable) and a secret of the
// target is never replaced. With dryRun nothing is written or logged.
func (a *Account) SyncPagesEnvVars(ctx context.Context, actor Actor, project, from, to string, dryRun bool) (*PagesEnvVarSyncResult, error) {
	if err := validPagesEnv(from); err != nil {
		return nil, err
	}
	if err := validPagesEnv(to); err != nil {
		return nil, err
	}
	if from == to {
		return nil, &cloudflare.FieldError{Field: "environment", Message: "source and target must be different environments"}
	}
	defer a.pagesLock(project)()
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	plan := planEnvVarSync(cur.DeploymentConfigs.Environment(from).EnvVars, cur.DeploymentConfigs.Environment(to).EnvVars)
	out := &PagesEnvVarSyncResult{Plan: plan}
	changed := len(plan.Added) + len(plan.Overwritten)
	if dryRun || changed == 0 {
		out.OperationResult = noChange()
		return out, nil
	}
	patchVars := make(map[string]any, changed)
	for _, n := range append(append([]string{}, plan.Added...), plan.Overwritten...) {
		patchVars[n] = cloudflare.PagesEnvVar{Type: cloudflare.PagesEnvPlainText, Value: plan.values[n]}
	}
	requested := map[string]any{
		"from": from, "to": to, "count": changed,
		"added": toAny(plan.Added), "overwritten": toAny(plan.Overwritten), "skipped_secrets": toAny(plan.SkippedSecrets),
	}
	res, err := a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "sync_env_vars", target: from + "->" + to,
		requested: requested,
		what:      "change this Pages project's environment variables", permission: pagesEditPermission,
		send: func(ctx context.Context) (map[string]any, error) {
			_, err := a.api.EditPagesProject(ctx, a.ID, project, envVarsPatch(to, patchVars))
			return requested, err
		},
	})
	if err != nil {
		return nil, err
	}
	out.OperationResult, out.Applied = res, true
	return out, nil
}

// --- Bulk prune of deployments ---

const (
	// DefaultPagesPruneMax is how many deployments one prune deletes when
	// the caller does not say; MaxPagesPruneMax is the most it may ask for.
	DefaultPagesPruneMax = 20
	MaxPagesPruneMax     = 50

	// A prune looks at the newest deployments only: at most
	// pagesPruneMaxPages pages of pagesPrunePageSize, 125 deployments. When
	// there are more, the plan says it is truncated.
	pagesPrunePageSize = 25
	pagesPruneMaxPages = 5
)

// PagesPruneOptions says which deployments a prune may delete.
type PagesPruneOptions struct {
	// Environment is "", "production" or "preview" ("" is both).
	Environment string
	// OnlyFailedOrCanceled limits the prune to deployments whose build
	// failed, was canceled or was skipped.
	OnlyFailedOrCanceled bool
	// KeepLatest is how many of the newest deployments of each environment
	// are always kept, whatever their state.
	KeepLatest int
	// MaxDelete is the most deployments one prune deletes: 0 means
	// DefaultPagesPruneMax, the limit is MaxPagesPruneMax.
	MaxDelete int
	DryRun    bool
}

// PagesPrunePlan is what a prune would delete and why the rest stays.
type PagesPrunePlan struct {
	// Candidates are the deployments to delete, newest first.
	Candidates []cloudflare.PagesDeployment
	// Scanned is how many deployments were looked at; Truncated says there
	// are older ones that were not.
	Scanned   int
	Truncated bool
	// What was left alone, by reason. SkippedLive is the production
	// deployment serving traffic, which is never deleted.
	SkippedLive        int
	SkippedKept        int
	SkippedInProgress  int
	SkippedNotMatching int
	SkippedOverLimit   int
}

// PagesPruneFailure is a candidate that could not be deleted.
type PagesPruneFailure struct {
	ID      string
	ShortID string
	Error   string
}

// PagesPruneResult is a prune that was planned and, unless it was a dry run
// or there was nothing to delete, applied.
type PagesPruneResult struct {
	*OperationResult
	Plan *PagesPrunePlan
	// Deleted are the IDs that were deleted; Failures the ones that were
	// not. Both are empty unless Applied.
	Deleted  []string
	Failures []PagesPruneFailure
	// Applied is false for a dry run and when there was nothing to delete.
	Applied bool
}

// prunableFailure reports whether the deployment's build is over and went wrong:
// failed, canceled or skipped.
func prunableFailure(d *cloudflare.PagesDeployment) bool {
	if d.IsSkipped {
		return true
	}
	switch d.LatestStage.Status {
	case "failure", "canceled", "skipped":
		return true
	}
	return false
}

// buildFinished reports whether the deployment's build is over, one way or
// another. A deployment still building is never pruned.
func buildFinished(d *cloudflare.PagesDeployment) bool {
	if d.IsSkipped || prunableFailure(d) {
		return true
	}
	return d.LatestStage.Name == "deploy" && d.LatestStage.Status == "success"
}

// scanPagesDeployments reads the project's newest deployments, newest
// first, within the scan bound. truncated says more exist.
func (a *Account) scanPagesDeployments(ctx context.Context, project, environment string) (all []cloudflare.PagesDeployment, truncated bool, err error) {
	for page := 1; page <= pagesPruneMaxPages; page++ {
		list, info, err := a.api.ListPagesDeployments(ctx, a.ID, project, environment, page, pagesPrunePageSize)
		if err != nil {
			return nil, false, a.pagesError(ctx, err, "read this project's deployments", pagesReadPermission)
		}
		all = append(all, list...)
		switch {
		case len(list) < pagesPrunePageSize:
			return all, false, nil
		case info != nil && info.TotalCount > 0 && len(all) >= info.TotalCount:
			return all, false, nil
		case page == pagesPruneMaxPages:
			return all, true, nil
		}
	}
	return all, false, nil
}

// planPagesPrune decides which of the scanned deployments (newest first)
// a prune would delete. liveID is never deleted. The newest KeepLatest of
// each environment are kept; of the others, the oldest MaxDelete that
// qualify are the candidates.
func planPagesPrune(scanned []cloudflare.PagesDeployment, truncated bool, liveID string, opt PagesPruneOptions) *PagesPrunePlan {
	plan := &PagesPrunePlan{Scanned: len(scanned), Truncated: truncated}
	seen := map[string]int{} // deployments met per environment, newest first
	var eligible []cloudflare.PagesDeployment
	for i := range scanned {
		d := scanned[i]
		position := seen[d.Environment]
		seen[d.Environment]++
		switch {
		case liveID != "" && d.ID == liveID && d.Environment == PagesProduction:
			plan.SkippedLive++
		case position < opt.KeepLatest:
			plan.SkippedKept++
		case !buildFinished(&d):
			plan.SkippedInProgress++
		case opt.OnlyFailedOrCanceled && !prunableFailure(&d):
			plan.SkippedNotMatching++
		default:
			eligible = append(eligible, d)
		}
	}
	if over := len(eligible) - opt.MaxDelete; over > 0 {
		// The oldest go first; the newer ones wait for the next prune.
		plan.SkippedOverLimit = over
		eligible = eligible[over:]
	}
	plan.Candidates = eligible
	return plan
}

func pruneIDs(list []cloudflare.PagesDeployment) []any {
	out := make([]any, len(list))
	for i := range list {
		out[i] = list[i].ID
	}
	return out
}

// PrunePagesDeployments deletes old deployments of a project in bulk, with
// guardrails: the project is read first (a failed read refuses the prune,
// nothing is deleted blindly), the live production deployment is never
// deleted, delete is never forced, at most MaxPagesPruneMax are deleted at a
// time, and only the newest few pages of deployments are looked at. With
// DryRun nothing is deleted or logged and the plan is returned. Otherwise
// one operation is logged for the whole prune; deployments are deleted one
// after the other, a failure does not stop the rest and is reported, and an
// unclear answer is not sent again.
func (a *Account) PrunePagesDeployments(ctx context.Context, actor Actor, project string, opt PagesPruneOptions) (*PagesPruneResult, error) {
	if opt.Environment != "" {
		if err := validPagesEnv(opt.Environment); err != nil {
			return nil, err
		}
	}
	if opt.KeepLatest < 0 {
		return nil, &cloudflare.FieldError{Field: "keep_latest", Message: "must not be negative"}
	}
	switch {
	case opt.MaxDelete == 0:
		opt.MaxDelete = DefaultPagesPruneMax
	case opt.MaxDelete < 0 || opt.MaxDelete > MaxPagesPruneMax:
		return nil, &cloudflare.FieldError{Field: "max_delete", Message: fmt.Sprintf("must be between 1 and %d", MaxPagesPruneMax)}
	}

	if !opt.DryRun {
		defer a.pagesLock(project)()
	}
	// The live deployment must be known before anything is deleted.
	cur, err := a.api.GetPagesProject(ctx, a.ID, project)
	if err != nil {
		return nil, a.pagesError(ctx, err, "read this Pages project", pagesReadPermission)
	}
	liveID := ""
	if cur.CanonicalDeployment != nil {
		liveID = cur.CanonicalDeployment.ID
	}
	scanned, truncated, err := a.scanPagesDeployments(ctx, project, opt.Environment)
	if err != nil {
		return nil, err
	}
	plan := planPagesPrune(scanned, truncated, liveID, opt)
	out := &PagesPruneResult{Plan: plan, OperationResult: noChange()}
	if opt.DryRun || len(plan.Candidates) == 0 {
		return out, nil
	}

	requested := map[string]any{
		"environment": opt.Environment, "only_failed_or_canceled": opt.OnlyFailedOrCanceled,
		"keep_latest": opt.KeepLatest, "max_delete": opt.MaxDelete,
		"scanned": plan.Scanned, "truncated": plan.Truncated,
		"candidates": len(plan.Candidates), "deployment_ids": pruneIDs(plan.Candidates),
		"skipped_live": plan.SkippedLive, "skipped_kept": plan.SkippedKept,
		"skipped_in_progress": plan.SkippedInProgress, "skipped_not_matching": plan.SkippedNotMatching,
		"skipped_over_limit": plan.SkippedOverLimit,
	}
	target := opt.Environment
	if target == "" {
		target = "all"
	}
	res, err := a.operate(ctx, actor, resourceChange{
		kind: cfrepo.KindPages, resource: project, action: "prune_deployments", target: target,
		requested: requested,
		what:      "delete deployments of this Pages project", permission: pagesEditPermission,
		send: func(context.Context) (map[string]any, error) {
			// Each delete has its own time limit: the operation's covers
			// one write, and a prune is up to MaxPagesPruneMax of them.
			for i := range plan.Candidates {
				d := &plan.Candidates[i]
				dctx, cancel := writeContext(ctx)
				derr := a.api.DeletePagesDeployment(dctx, a.ID, project, d.ID)
				cancel()
				if derr == nil {
					out.Deleted = append(out.Deleted, d.ID)
					continue
				}
				out.Failures = append(out.Failures, PagesPruneFailure{ID: d.ID, ShortID: d.ShortID, Error: truncate(derr.Error(), maxErrorChars)})
				if cloudflare.IsAuthError(derr) || cloudflare.IsPermissionDenied(derr) {
					// The token cannot delete at all: stop here and let the
					// permission error be reported once.
					if len(out.Deleted) == 0 {
						return nil, derr
					}
					for _, rest := range plan.Candidates[i+1:] {
						out.Failures = append(out.Failures, PagesPruneFailure{ID: rest.ID, ShortID: rest.ShortID, Error: "not attempted: " + truncate(derr.Error(), maxErrorChars)})
					}
					break
				}
			}
			if len(out.Deleted) == 0 {
				return nil, errors.New("no deployment could be deleted: " + out.Failures[0].Error)
			}
			failed := make([]any, len(out.Failures))
			for i, f := range out.Failures {
				failed[i] = f.ID
			}
			return map[string]any{
				"deleted": len(out.Deleted), "failed": len(out.Failures),
				"deleted_ids": toAny(out.Deleted), "failed_ids": failed,
			}, nil
		},
	})
	out.Applied = true
	if err != nil {
		var perm *PermissionError
		var rejected *TokenRejectedError
		if len(out.Failures) == 0 || errors.As(err, &perm) || errors.As(err, &rejected) {
			return nil, err
		}
		// Every delete failed for its own reason: the answers are the
		// result, and the log shows the prune as failed.
		out.OperationResult = &OperationResult{}
		return out, nil
	}
	out.OperationResult = res
	return out, nil
}
