package application

import (
	"context"
	"sort"
	"strings"

	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/cloudflare"
	"go.orx.me/apps/neo-box/internal/cloudflareacct"
	cfrepo "go.orx.me/apps/neo-box/internal/repo/cloudflare"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// --- Workers and Pages management ---

const defaultDeploymentListSize = 25

// change opens the caller's connection and runs one logged change on it.
func (s *CloudflareServiceServer) change(
	ctx context.Context, connectionID string,
	run func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error),
) (*neoboxv1.CloudflareChangeResult, error) {
	d, a, err := s.openAccount(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	res, err := run(a, d.user)
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	return changeResultToProto(res), nil
}

func changeResultToProto(r *cloudflareacct.OperationResult) *neoboxv1.CloudflareChangeResult {
	out := &neoboxv1.CloudflareChangeResult{}
	if r == nil || r.Operation == nil {
		return out
	}
	out.Changed = true
	out.Operation = resourceOperationToProto(r.Operation)
	if r.LogErr != nil {
		out.OperationLogError = "the change was made, but its outcome could not be added to the operation log, which shows it as pending: " + r.LogErr.Error()
	}
	return out
}

func resourceOperationToProto(op *cfrepo.ResourceOperation) *neoboxv1.CloudflareResourceOperation {
	out := &neoboxv1.CloudflareResourceOperation{
		Id: op.ID, ConnectionId: op.ConnectionID, AccountId: op.AccountID,
		Kind: resourceKindToProto(op.Kind), Resource: op.Resource, Action: op.Action, Target: op.Target,
		Status: dnsStatusToProto(op.Status), Error: op.Error,
		ActorId: op.ActorID, ActorName: op.ActorName, CreatedAt: timestamppb.New(op.CreatedAt),
	}
	if !op.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(op.FinishedAt)
	}
	// A body that doesn't fit a Struct is left out rather than failing the
	// whole list.
	for _, f := range []struct {
		in  map[string]any
		out **structpb.Struct
	}{{op.Before, &out.Before}, {op.After, &out.After}, {op.Requested, &out.Requested}} {
		if f.in == nil {
			continue
		}
		if st, err := structpb.NewStruct(f.in); err == nil {
			*f.out = st
		}
	}
	return out
}

func resourceKindToProto(k cfrepo.ResourceKind) neoboxv1.CloudflareResourceKind {
	switch k {
	case cfrepo.KindWorker:
		return neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_WORKER
	case cfrepo.KindPages:
		return neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_PAGES
	case cfrepo.KindEmailRouting:
		return neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_EMAIL_ROUTING
	case cfrepo.KindZoneRules:
		return neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_ZONE_RULES
	}
	return neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_UNSPECIFIED
}

func (s *CloudflareServiceServer) ListCloudflareResourceOperations(ctx context.Context, req *neoboxv1.ListCloudflareResourceOperationsRequest) (*neoboxv1.ListCloudflareResourceOperationsResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	c, err := d.load(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	var kind cfrepo.ResourceKind
	switch req.GetKind() {
	case neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_WORKER:
		kind = cfrepo.KindWorker
	case neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_PAGES:
		kind = cfrepo.KindPages
	case neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_EMAIL_ROUTING:
		kind = cfrepo.KindEmailRouting
	case neoboxv1.CloudflareResourceKind_CLOUDFLARE_RESOURCE_KIND_ZONE_RULES:
		kind = cfrepo.KindZoneRules
	}
	page, size := pageArgs(req.GetPage(), req.GetPageSize(), defaultOperationsSize, 1, maxOperationsSize)
	ops, total, err := d.repo.ListResourceOperations(ctx, cfrepo.ResourceFilter{
		UserID: d.user.ID, ConnectionID: c.ID, Kind: kind, Resource: strings.TrimSpace(req.GetResource()),
		Offset: (page - 1) * size, Limit: size,
	})
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	out := make([]*neoboxv1.CloudflareResourceOperation, 0, len(ops))
	for _, op := range ops {
		out = append(out, resourceOperationToProto(op))
	}
	return &neoboxv1.ListCloudflareResourceOperationsResponse{Operations: out, PageInfo: pageInfoOf(page, size, total)}, nil
}

// --- Workers ---

func (s *CloudflareServiceServer) GetCloudflareWorker(ctx context.Context, req *neoboxv1.GetCloudflareWorkerRequest) (*neoboxv1.GetCloudflareWorkerResponse, error) {
	_, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	w, err := a.Worker(ctx, strings.TrimSpace(req.GetName()))
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	out := &neoboxv1.GetCloudflareWorkerResponse{
		Name: w.Name, WorkersDevSubdomain: w.Subdomain, Issues: readIssuesToProto(w.Issues),
	}
	if !w.CreatedOn.IsZero() {
		out.CreatedAt = timestamppb.New(w.CreatedOn)
	}
	if !w.ModifiedOn.IsZero() {
		out.ModifiedAt = timestamppb.New(w.ModifiedOn)
	}
	if w.WorkersDev != nil {
		out.WorkersDevEnabled = &w.WorkersDev.Enabled
	}
	for _, d := range w.Domains {
		out.Domains = append(out.Domains, &neoboxv1.CloudflareWorkerDomain{
			Hostname: d.Hostname, ZoneId: d.ZoneID, ZoneName: d.ZoneName, Enabled: d.Enabled == nil || *d.Enabled,
		})
	}
	for _, r := range w.Routes {
		out.Routes = append(out.Routes, &neoboxv1.CloudflareWorkerRoute{Id: r.ID, Pattern: r.Pattern, ZoneId: r.ZoneID, ZoneName: r.ZoneName})
	}
	for _, c := range w.Schedules {
		out.Crons = append(out.Crons, c.Cron)
	}
	for _, sec := range w.Secrets {
		out.Secrets = append(out.Secrets, &neoboxv1.CloudflareWorkerSecret{Name: sec.Name, Type: sec.Type})
	}
	if st := w.Settings; st != nil {
		out.CompatibilityDate, out.CompatibilityFlags = st.CompatibilityDate, st.CompatibilityFlags
		for _, b := range st.Bindings {
			out.Bindings = append(out.Bindings, &neoboxv1.CloudflareWorkerBinding{Name: b.Name, Type: b.Type})
		}
	}
	for _, d := range w.Deployments {
		pd := &neoboxv1.CloudflareWorkerDeployment{
			Id: d.ID, Source: d.Source, Message: d.Message(), AuthorEmail: d.AuthorEmail,
		}
		if !d.CreatedOn.IsZero() {
			pd.CreatedAt = timestamppb.New(d.CreatedOn)
		}
		for _, v := range d.Versions {
			pd.Versions = append(pd.Versions, &neoboxv1.CloudflareWorkerDeploymentVersion{VersionId: v.VersionID, Percentage: v.Percentage})
		}
		out.Deployments = append(out.Deployments, pd)
	}
	for _, v := range w.Versions {
		pv := &neoboxv1.CloudflareWorkerVersion{Id: v.ID, Number: int32(v.Number), Source: v.Metadata.Source, AuthorEmail: v.Metadata.AuthorEmail}
		if !v.Metadata.CreatedOn.IsZero() {
			pv.CreatedAt = timestamppb.New(v.Metadata.CreatedOn)
		}
		out.Versions = append(out.Versions, pv)
	}
	return out, nil
}

func trim(s string) string { return strings.TrimSpace(s) }

func (s *CloudflareServiceServer) SetCloudflareWorkerWorkersDev(ctx context.Context, req *neoboxv1.SetCloudflareWorkerWorkersDevRequest) (*neoboxv1.SetCloudflareWorkerWorkersDevResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.SetWorkersDev(ctx, actor, trim(req.GetName()), req.GetEnabled())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.SetCloudflareWorkerWorkersDevResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) AttachCloudflareWorkerDomain(ctx context.Context, req *neoboxv1.AttachCloudflareWorkerDomainRequest) (*neoboxv1.AttachCloudflareWorkerDomainResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.AttachWorkerDomain(ctx, actor, trim(req.GetName()), req.GetHostname())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.AttachCloudflareWorkerDomainResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DetachCloudflareWorkerDomain(ctx context.Context, req *neoboxv1.DetachCloudflareWorkerDomainRequest) (*neoboxv1.DetachCloudflareWorkerDomainResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DetachWorkerDomain(ctx, actor, trim(req.GetName()), req.GetHostname())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DetachCloudflareWorkerDomainResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) AddCloudflareWorkerRoute(ctx context.Context, req *neoboxv1.AddCloudflareWorkerRouteRequest) (*neoboxv1.AddCloudflareWorkerRouteResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.AddWorkerRoute(ctx, actor, trim(req.GetName()), req.GetPattern())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.AddCloudflareWorkerRouteResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflareWorkerRoute(ctx context.Context, req *neoboxv1.DeleteCloudflareWorkerRouteRequest) (*neoboxv1.DeleteCloudflareWorkerRouteResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeleteWorkerRoute(ctx, actor, trim(req.GetName()), trim(req.GetZoneId()), trim(req.GetRouteId()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflareWorkerRouteResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) AddCloudflareWorkerCron(ctx context.Context, req *neoboxv1.AddCloudflareWorkerCronRequest) (*neoboxv1.AddCloudflareWorkerCronResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.AddWorkerSchedule(ctx, actor, trim(req.GetName()), req.GetCron())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.AddCloudflareWorkerCronResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflareWorkerCron(ctx context.Context, req *neoboxv1.DeleteCloudflareWorkerCronRequest) (*neoboxv1.DeleteCloudflareWorkerCronResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeleteWorkerSchedule(ctx, actor, trim(req.GetName()), req.GetCron())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflareWorkerCronResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) PutCloudflareWorkerSecret(ctx context.Context, req *neoboxv1.PutCloudflareWorkerSecretRequest) (*neoboxv1.PutCloudflareWorkerSecretResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.PutWorkerSecret(ctx, actor, trim(req.GetName()), trim(req.GetSecretName()), req.GetValue())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.PutCloudflareWorkerSecretResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflareWorkerSecret(ctx context.Context, req *neoboxv1.DeleteCloudflareWorkerSecretRequest) (*neoboxv1.DeleteCloudflareWorkerSecretResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeleteWorkerSecret(ctx, actor, trim(req.GetName()), trim(req.GetSecretName()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflareWorkerSecretResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) RollbackCloudflareWorker(ctx context.Context, req *neoboxv1.RollbackCloudflareWorkerRequest) (*neoboxv1.RollbackCloudflareWorkerResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.RollbackWorker(ctx, actor, trim(req.GetName()), req.GetVersionId())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.RollbackCloudflareWorkerResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflareWorker(ctx context.Context, req *neoboxv1.DeleteCloudflareWorkerRequest) (*neoboxv1.DeleteCloudflareWorkerResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeleteWorker(ctx, actor, trim(req.GetName()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflareWorkerResponse{Result: r}, nil
}

// --- Pages ---

func pagesEnvToProto(e string) neoboxv1.CloudflarePagesEnvironment {
	switch e {
	case cloudflareacct.PagesProduction:
		return neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PRODUCTION
	case cloudflareacct.PagesPreview:
		return neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PREVIEW
	}
	return neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_UNSPECIFIED
}

// pagesEnvFromProto turns the enum into the environment name, "" for
// unspecified and an InvalidArgument for a value that does not exist.
func pagesEnvFromProto(ctx context.Context, e neoboxv1.CloudflarePagesEnvironment) (string, error) {
	switch e {
	case neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_UNSPECIFIED:
		return "", nil
	case neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PRODUCTION:
		return cloudflareacct.PagesProduction, nil
	case neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PREVIEW:
		return cloudflareacct.PagesPreview, nil
	}
	return "", connectx.InvalidArgument(ctx, "environment", "must be production or preview")
}

// requiredPagesEnv is pagesEnvFromProto for requests that need one.
func requiredPagesEnv(ctx context.Context, e neoboxv1.CloudflarePagesEnvironment) (string, error) {
	env, err := pagesEnvFromProto(ctx, e)
	if err == nil && env == "" {
		err = connectx.InvalidArgument(ctx, "environment", "is required")
	}
	return env, err
}

func envVarsToProto(vars map[string]*cloudflare.PagesEnvVar) []*neoboxv1.CloudflarePagesEnvVar {
	names := make([]string, 0, len(vars))
	for n := range vars {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]*neoboxv1.CloudflarePagesEnvVar, 0, len(names))
	for _, n := range names {
		v := vars[n]
		pv := &neoboxv1.CloudflarePagesEnvVar{Name: n, Type: neoboxv1.CloudflarePagesEnvVarType_CLOUDFLARE_PAGES_ENV_VAR_TYPE_SECRET}
		if v.Type == cloudflare.PagesEnvPlainText {
			pv.Type, pv.Value = neoboxv1.CloudflarePagesEnvVarType_CLOUDFLARE_PAGES_ENV_VAR_TYPE_PLAIN_TEXT, v.Value
		}
		out = append(out, pv)
	}
	return out
}

func (s *CloudflareServiceServer) GetCloudflarePagesProject(ctx context.Context, req *neoboxv1.GetCloudflarePagesProjectRequest) (*neoboxv1.GetCloudflarePagesProjectResponse, error) {
	_, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	d, err := a.PagesProjectDetail(ctx, trim(req.GetName()))
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	p := d.Project
	out := &neoboxv1.GetCloudflarePagesProjectResponse{
		Name: p.Name, Subdomain: p.Subdomain, ProductionBranch: p.ProductionBranch,
		BuildConfig: &neoboxv1.CloudflarePagesBuildConfig{
			BuildCommand: p.BuildConfig.BuildCommand, DestinationDir: p.BuildConfig.DestinationDir, RootDir: p.BuildConfig.RootDir,
			BuildCaching: p.BuildConfig.BuildCaching != nil && *p.BuildConfig.BuildCaching,
		},
		ProductionEnvVars: envVarsToProto(p.DeploymentConfigs.Production.EnvVars),
		PreviewEnvVars:    envVarsToProto(p.DeploymentConfigs.Preview.EnvVars),
		Issues:            readIssuesToProto(d.Issues),
	}
	if !p.CreatedOn.IsZero() {
		out.CreatedAt = timestamppb.New(p.CreatedOn)
	}
	if p.Source != nil {
		out.GitBuild = gitBuildToProto(p.Source.Config)
		out.GitProvider = p.Source.Type
		out.GitRepository = strings.Trim(p.Source.Config.Owner+"/"+p.Source.Config.RepoName, "/")
	}
	for i := range d.Domains {
		out.Domains = append(out.Domains, pagesDomainToProto(&d.Domains[i]))
	}
	out.ProductionRuntime = pagesRuntimeToProto(p.DeploymentConfigs.Production)
	out.PreviewRuntime = pagesRuntimeToProto(p.DeploymentConfigs.Preview)
	if p.CanonicalDeployment != nil {
		out.LiveDeploymentId = p.CanonicalDeployment.ID
	}
	// Read-only metadata. The Web Analytics token is never decoded; only
	// the public beacon tag is shown.
	out.UsesFunctions = p.UsesFunctions != nil && *p.UsesFunctions
	out.BuildImageMajorVersion = int32(p.BuildConfig.BuildImageMajorVersion)
	out.WebAnalyticsEnabled = p.WebAnalyticsEnabled()
	if out.WebAnalyticsEnabled {
		out.WebAnalyticsTag = strings.TrimSpace(p.BuildConfig.WebAnalyticsTag)
	}
	out.WranglerManaged = p.WranglerManaged()
	return out, nil
}

func pagesDomainToProto(d *cloudflare.PagesDomain) *neoboxv1.CloudflarePagesDomain {
	out := &neoboxv1.CloudflarePagesDomain{Name: d.Name, Status: d.Status, CertificateAuthority: d.CertificateAuthority}
	if !d.CreatedOn.IsZero() {
		out.CreatedAt = timestamppb.New(d.CreatedOn)
	}
	if v := d.ValidationData; v != nil {
		out.Validation = &neoboxv1.CloudflarePagesDomainValidation{
			Status: v.Status, Method: v.Method, TxtName: v.TXTName, TxtValue: v.TXTValue, ErrorMessage: v.ErrorMessage,
		}
	}
	if v := d.VerificationData; v != nil {
		out.Verification = &neoboxv1.CloudflarePagesDomainVerification{Status: v.Status, ErrorMessage: v.ErrorMessage}
	}
	return out
}

// pagesRuntimeToProto is an environment's runtime settings and the names and
// kinds of its bindings; a binding's settings are never copied.
func pagesRuntimeToProto(e cloudflare.PagesEnvironmentConfig) *neoboxv1.CloudflarePagesRuntime {
	out := &neoboxv1.CloudflarePagesRuntime{
		CompatibilityDate: e.CompatibilityDate, CompatibilityFlags: e.CompatibilityFlags,
		AlwaysUseLatestCompatibilityDate: e.AlwaysUseLatestCompatibilityDate, FailOpen: e.FailOpen,
		PlacementMode: e.PlacementMode(), UsageModel: e.UsageModel,
	}
	for _, b := range e.Bindings() {
		out.Bindings = append(out.Bindings, &neoboxv1.CloudflarePagesBinding{Name: b.Name, Type: b.Type})
	}
	return out
}

func deploymentToProto(d *cloudflare.PagesDeployment) *neoboxv1.CloudflarePagesDeployment {
	out := &neoboxv1.CloudflarePagesDeployment{
		Id: d.ID, ShortId: d.ShortID, Url: d.URL, Environment: pagesEnvToProto(d.Environment),
		Branch: d.Trigger.Metadata.Branch, CommitHash: d.Trigger.Metadata.CommitHash, CommitMessage: d.Trigger.Metadata.CommitMessage,
		Stage: d.LatestStage.Name, StageStatus: d.LatestStage.Status, IsSkipped: d.IsSkipped, Aliases: d.Aliases,
		IsLiveProduction: d.IsLive,
	}
	if !d.CreatedOn.IsZero() {
		out.CreatedAt = timestamppb.New(d.CreatedOn)
	}
	for _, st := range d.Stages {
		ps := &neoboxv1.CloudflarePagesStage{Name: st.Name, Status: st.Status}
		if st.StartedOn != nil {
			ps.StartedAt = timestamppb.New(*st.StartedOn)
		}
		if st.EndedOn != nil {
			ps.EndedAt = timestamppb.New(*st.EndedOn)
		}
		out.Stages = append(out.Stages, ps)
	}
	return out
}

func (s *CloudflareServiceServer) GetCloudflarePagesDeployment(ctx context.Context, req *neoboxv1.GetCloudflarePagesDeploymentRequest) (*neoboxv1.GetCloudflarePagesDeploymentResponse, error) {
	_, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	d, err := a.PagesDeploymentDetail(ctx, trim(req.GetName()), trim(req.GetDeploymentId()))
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	return &neoboxv1.GetCloudflarePagesDeploymentResponse{Deployment: deploymentToProto(d)}, nil
}

func (s *CloudflareServiceServer) GetCloudflarePagesDeploymentLogs(ctx context.Context, req *neoboxv1.GetCloudflarePagesDeploymentLogsRequest) (*neoboxv1.GetCloudflarePagesDeploymentLogsResponse, error) {
	_, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	logs, err := a.PagesDeploymentLogs(ctx, trim(req.GetName()), trim(req.GetDeploymentId()))
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	out := &neoboxv1.GetCloudflarePagesDeploymentLogsResponse{Total: int32(logs.Total), Truncated: logs.Truncated}
	for _, l := range logs.Lines {
		pl := &neoboxv1.CloudflarePagesLogLine{Text: l.Text}
		if !l.Time.IsZero() {
			pl.Time = timestamppb.New(l.Time)
		}
		out.Lines = append(out.Lines, pl)
	}
	return out, nil
}

func (s *CloudflareServiceServer) PurgeCloudflarePagesBuildCache(ctx context.Context, req *neoboxv1.PurgeCloudflarePagesBuildCacheRequest) (*neoboxv1.PurgeCloudflarePagesBuildCacheResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.PurgePagesBuildCache(ctx, actor, trim(req.GetName()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.PurgeCloudflarePagesBuildCacheResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) RetryCloudflarePagesDomainValidation(ctx context.Context, req *neoboxv1.RetryCloudflarePagesDomainValidationRequest) (*neoboxv1.RetryCloudflarePagesDomainValidationResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.RetryPagesDomainValidation(ctx, actor, trim(req.GetName()), req.GetHostname())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.RetryCloudflarePagesDomainValidationResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) UpdateCloudflarePagesRuntimeConfig(ctx context.Context, req *neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest) (*neoboxv1.UpdateCloudflarePagesRuntimeConfigResponse, error) {
	env, err := requiredPagesEnv(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	in := cloudflareacct.PagesRuntimeUpdate{
		CompatibilityDate: req.CompatibilityDate, FailOpen: req.FailOpen,
		AlwaysUseLatestCompatibilityDate: req.AlwaysUseLatestCompatibilityDate, PlacementMode: req.PlacementMode,
	}
	if req.CompatibilityFlags != nil {
		flags := append([]string{}, req.GetCompatibilityFlags().GetFlags()...)
		in.CompatibilityFlags = &flags
	}
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.UpdatePagesRuntimeConfig(ctx, actor, trim(req.GetName()), env, in)
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.UpdateCloudflarePagesRuntimeConfigResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) ListCloudflarePagesDeployments(ctx context.Context, req *neoboxv1.ListCloudflarePagesDeploymentsRequest) (*neoboxv1.ListCloudflarePagesDeploymentsResponse, error) {
	env, err := pagesEnvFromProto(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	_, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	page, size := pageArgs(req.GetPage(), req.GetPageSize(), defaultDeploymentListSize, 1, maxOperationsSize)
	list, info, err := a.PagesDeployments(ctx, trim(req.GetName()), env, page, size)
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	out := &neoboxv1.ListCloudflarePagesDeploymentsResponse{PageInfo: cfPageInfoToProto(info, page, size)}
	for i := range list {
		out.Deployments = append(out.Deployments, deploymentToProto(&list[i]))
	}
	return out, nil
}

func (s *CloudflareServiceServer) CreateCloudflarePagesProject(ctx context.Context, req *neoboxv1.CreateCloudflarePagesProjectRequest) (*neoboxv1.CreateCloudflarePagesProjectResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.CreatePagesProject(ctx, actor, req.GetName(), req.GetProductionBranch())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.CreateCloudflarePagesProjectResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) UpdateCloudflarePagesProject(ctx context.Context, req *neoboxv1.UpdateCloudflarePagesProjectRequest) (*neoboxv1.UpdateCloudflarePagesProjectResponse, error) {
	m := req
	r, err := s.change(ctx, m.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.UpdatePagesProject(ctx, actor, trim(m.GetName()), cloudflareacct.PagesProjectUpdate{
			ProductionBranch: m.ProductionBranch, BuildCommand: m.BuildCommand, DestinationDir: m.DestinationDir, RootDir: m.RootDir,
			BuildCaching: m.BuildCaching,
		})
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.UpdateCloudflarePagesProjectResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflarePagesProject(ctx context.Context, req *neoboxv1.DeleteCloudflarePagesProjectRequest) (*neoboxv1.DeleteCloudflarePagesProjectResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeletePagesProject(ctx, actor, trim(req.GetName()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflarePagesProjectResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) RetryCloudflarePagesDeployment(ctx context.Context, req *neoboxv1.RetryCloudflarePagesDeploymentRequest) (*neoboxv1.RetryCloudflarePagesDeploymentResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.RetryPagesDeployment(ctx, actor, trim(req.GetName()), trim(req.GetDeploymentId()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.RetryCloudflarePagesDeploymentResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) RollbackCloudflarePagesDeployment(ctx context.Context, req *neoboxv1.RollbackCloudflarePagesDeploymentRequest) (*neoboxv1.RollbackCloudflarePagesDeploymentResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.RollbackPagesDeployment(ctx, actor, trim(req.GetName()), trim(req.GetDeploymentId()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.RollbackCloudflarePagesDeploymentResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflarePagesDeployment(ctx context.Context, req *neoboxv1.DeleteCloudflarePagesDeploymentRequest) (*neoboxv1.DeleteCloudflarePagesDeploymentResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeletePagesDeployment(ctx, actor, trim(req.GetName()), trim(req.GetDeploymentId()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflarePagesDeploymentResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) AddCloudflarePagesDomain(ctx context.Context, req *neoboxv1.AddCloudflarePagesDomainRequest) (*neoboxv1.AddCloudflarePagesDomainResponse, error) {
	d, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	res, err := a.AddPagesDomain(ctx, d.user, trim(req.GetName()), req.GetHostname(), req.GetCreateDns())
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	dns := cloudflareacct.RecordResult{Status: cloudflareacct.RecordNotRequested}
	if res.DNS != nil {
		dns = *res.DNS
	}
	return &neoboxv1.AddCloudflarePagesDomainResponse{
		Result: changeResultToProto(res.OperationResult), Record: recordResultToProto(dns),
	}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflarePagesDomain(ctx context.Context, req *neoboxv1.DeleteCloudflarePagesDomainRequest) (*neoboxv1.DeleteCloudflarePagesDomainResponse, error) {
	d, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	res, err := a.DeletePagesDomain(ctx, d.user, trim(req.GetName()), req.GetHostname(), req.GetDeleteDns())
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	dns := cloudflareacct.RecordResult{Status: cloudflareacct.RecordNotRequested}
	if res.DNS != nil {
		dns = *res.DNS
	}
	return &neoboxv1.DeleteCloudflarePagesDomainResponse{
		Result: changeResultToProto(res.OperationResult), Record: recordResultToProto(dns),
	}, nil
}

func (s *CloudflareServiceServer) SetCloudflarePagesEnvVar(ctx context.Context, req *neoboxv1.SetCloudflarePagesEnvVarRequest) (*neoboxv1.SetCloudflarePagesEnvVarResponse, error) {
	env, err := requiredPagesEnv(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.SetPagesEnvVar(ctx, actor, trim(req.GetName()), env, trim(req.GetVarName()), req.GetValue(), req.GetSecret())
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.SetCloudflarePagesEnvVarResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) DeleteCloudflarePagesEnvVar(ctx context.Context, req *neoboxv1.DeleteCloudflarePagesEnvVarRequest) (*neoboxv1.DeleteCloudflarePagesEnvVarResponse, error) {
	env, err := requiredPagesEnv(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.DeletePagesEnvVar(ctx, actor, trim(req.GetName()), env, trim(req.GetVarName()))
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.DeleteCloudflarePagesEnvVarResponse{Result: r}, nil
}

// --- Git build policy, manual deployments, bulk environment variables ---

func gitBuildToProto(c cloudflare.PagesSourceConfig) *neoboxv1.CloudflarePagesGitBuildConfig {
	return &neoboxv1.CloudflarePagesGitBuildConfig{
		DeploymentsEnabled:           c.DeploymentsEnabled,
		ProductionDeploymentsEnabled: c.ProductionDeploymentsEnabled,
		PreviewDeploymentSetting:     c.PreviewDeploymentSetting,
		PreviewBranchIncludes:        c.PreviewBranchIncludes,
		PreviewBranchExcludes:        c.PreviewBranchExcludes,
		PrCommentsEnabled:            c.PRCommentsEnabled,
		PathIncludes:                 c.PathIncludes,
		PathExcludes:                 c.PathExcludes,
	}
}

func stringListOf(l *neoboxv1.CloudflarePagesStringList) *[]string {
	if l == nil {
		return nil
	}
	v := append([]string{}, l.GetValues()...)
	return &v
}

func (s *CloudflareServiceServer) UpdateCloudflarePagesGitBuildConfig(ctx context.Context, req *neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest) (*neoboxv1.UpdateCloudflarePagesGitBuildConfigResponse, error) {
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.UpdatePagesGitBuildConfig(ctx, actor, trim(req.GetName()), cloudflareacct.PagesGitBuildUpdate{
			DeploymentsEnabled:           req.DeploymentsEnabled,
			ProductionDeploymentsEnabled: req.ProductionDeploymentsEnabled,
			PreviewDeploymentSetting:     req.PreviewDeploymentSetting,
			PreviewBranchIncludes:        stringListOf(req.PreviewBranchIncludes),
			PreviewBranchExcludes:        stringListOf(req.PreviewBranchExcludes),
			PRCommentsEnabled:            req.PrCommentsEnabled,
			PathIncludes:                 stringListOf(req.PathIncludes),
			PathExcludes:                 stringListOf(req.PathExcludes),
		})
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.UpdateCloudflarePagesGitBuildConfigResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) TriggerCloudflarePagesDeployment(ctx context.Context, req *neoboxv1.TriggerCloudflarePagesDeploymentRequest) (*neoboxv1.TriggerCloudflarePagesDeploymentResponse, error) {
	d, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	res, err := a.TriggerPagesDeployment(ctx, d.user, trim(req.GetName()), req.GetBranch())
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	return &neoboxv1.TriggerCloudflarePagesDeploymentResponse{
		Result: changeResultToProto(res.OperationResult), Branch: res.Branch, DeploymentId: res.DeploymentID,
	}, nil
}

func (s *CloudflareServiceServer) SetCloudflarePagesEnvVars(ctx context.Context, req *neoboxv1.SetCloudflarePagesEnvVarsRequest) (*neoboxv1.SetCloudflarePagesEnvVarsResponse, error) {
	env, err := requiredPagesEnv(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	in := make([]cloudflareacct.PagesEnvVarInput, 0, len(req.GetVariables()))
	for _, v := range req.GetVariables() {
		in = append(in, cloudflareacct.PagesEnvVarInput{Name: v.GetName(), Value: v.GetValue(), Secret: v.GetSecret()})
	}
	r, err := s.change(ctx, req.GetConnectionId(), func(a *cloudflareacct.Account, actor cloudflareacct.Actor) (*cloudflareacct.OperationResult, error) {
		return a.SetPagesEnvVars(ctx, actor, trim(req.GetName()), env, in)
	})
	if err != nil {
		return nil, err
	}
	return &neoboxv1.SetCloudflarePagesEnvVarsResponse{Result: r}, nil
}

func (s *CloudflareServiceServer) SyncCloudflarePagesEnvVars(ctx context.Context, req *neoboxv1.SyncCloudflarePagesEnvVarsRequest) (*neoboxv1.SyncCloudflarePagesEnvVarsResponse, error) {
	from, err := requiredPagesEnv(ctx, req.GetFromEnvironment())
	if err != nil {
		return nil, err
	}
	to, err := requiredPagesEnv(ctx, req.GetToEnvironment())
	if err != nil {
		return nil, err
	}
	d, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	res, err := a.SyncPagesEnvVars(ctx, d.user, trim(req.GetName()), from, to, req.GetDryRun())
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	out := &neoboxv1.SyncCloudflarePagesEnvVarsResponse{
		AddedNames: res.Plan.Added, OverwrittenNames: res.Plan.Overwritten,
		SkippedSecretNames: res.Plan.SkippedSecrets, KeptSecretNames: res.Plan.KeptSecrets,
		UnchangedCount: int32(res.Plan.Unchanged), Applied: res.Applied,
	}
	if res.Applied {
		out.Result = changeResultToProto(res.OperationResult)
	}
	return out, nil
}

func (s *CloudflareServiceServer) PruneCloudflarePagesDeployments(ctx context.Context, req *neoboxv1.PruneCloudflarePagesDeploymentsRequest) (*neoboxv1.PruneCloudflarePagesDeploymentsResponse, error) {
	env, err := pagesEnvFromProto(ctx, req.GetEnvironment())
	if err != nil {
		return nil, err
	}
	d, a, err := s.openAccount(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	res, err := a.PrunePagesDeployments(ctx, d.user, trim(req.GetName()), cloudflareacct.PagesPruneOptions{
		Environment: env, OnlyFailedOrCanceled: req.GetOnlyFailedOrCanceled(),
		KeepLatest: int(req.GetKeepLatest()), MaxDelete: int(req.GetMaxDelete()), DryRun: req.GetDryRun(),
	})
	if err != nil {
		return nil, mapCloudflareErr(ctx, err)
	}
	p := res.Plan
	out := &neoboxv1.PruneCloudflarePagesDeploymentsResponse{
		ScannedCount: int32(p.Scanned), Truncated: p.Truncated,
		SkippedLiveCount: int32(p.SkippedLive), SkippedKeptCount: int32(p.SkippedKept),
		SkippedInProgressCount:  int32(p.SkippedInProgress),
		SkippedNotMatchingCount: int32(p.SkippedNotMatching),
		SkippedOverLimitCount:   int32(p.SkippedOverLimit),
		Applied:                 res.Applied,
		DeletedIds:              res.Deleted,
	}
	for i := range p.Candidates {
		out.Candidates = append(out.Candidates, deploymentToProto(&p.Candidates[i]))
	}
	for _, f := range res.Failures {
		out.Failures = append(out.Failures, &neoboxv1.CloudflarePagesPruneFailure{Id: f.ID, ShortId: f.ShortID, Error: f.Error})
	}
	if res.Applied && res.OperationResult != nil && res.Operation != nil {
		out.Result = changeResultToProto(res.OperationResult)
	}
	return out, nil
}
