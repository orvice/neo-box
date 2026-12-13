package application

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"

	"go.orx.me/apps/neo-box/internal/cloudflare/cftest"
	cfrepo "go.orx.me/apps/neo-box/internal/repo/cloudflare"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

const (
	envProd    = neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PRODUCTION
	envPreview = neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PREVIEW
)

// gitPagesFixture is a Git project ("site") with an auto-build policy and a
// config key Neo Box does not know, and a Direct Upload project ("upload").
func gitPagesFixture(t *testing.T) (*cfFixture, string) {
	f := newCFFixture(t)
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev"}, ProductionBranch: "main",
		Repo: "acme/site",
		SourceConfig: map[string]any{
			"deployments_enabled": true, "preview_deployment_setting": "all", "pr_comments_enabled": true,
			"path_includes": []any{"*"}, "repo_id": "repo-123",
		},
		ProductionEnv: map[string]cftest.EnvVar{
			"API_URL": {Type: "plain_text", Value: "https://api.example.com"},
			"MODE":    {Type: "plain_text", Value: "prod"},
			"TOKEN":   {Type: "secret_text", Value: "prod-secret-0042"},
		},
		PreviewEnv: map[string]cftest.EnvVar{
			"API_URL": {Type: "plain_text", Value: "https://staging.example.com"},
			"MODE":    {Type: "plain_text", Value: "prod"},
			"TOKEN":   {Type: "plain_text", Value: "not-a-secret"},
			"PREV":    {Type: "secret_text", Value: "preview-secret-0077"},
		},
	})
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: "dpl-live", Environment: "production", Branch: "main"})
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "upload", Subdomain: "upload.pages.dev", Domains: []string{"upload.pages.dev"}, ProductionBranch: "main"})
	return f, f.connect(t, "u1", cfAccA, "full")
}

func lastOp(t *testing.T, f *cfFixture, conn string) *cfrepo.ResourceOperation {
	t.Helper()
	ops := resourceOps(t, f, conn)
	if len(ops) == 0 {
		t.Fatal("no operations")
	}
	return ops[0]
}

// noneOf fails when a value shows up in the log, a response or a Cloudflare
// request body other than the write that carries it.
func noneOf(t *testing.T, where string, haystack []byte, values ...string) {
	t.Helper()
	for _, v := range values {
		if strings.Contains(string(haystack), v) {
			t.Errorf("%s holds the value %q: %s", where, v, haystack)
		}
	}
}

func TestCloudflarePagesGitBuildPolicy(t *testing.T) {
	f, conn := gitPagesFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	got, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if err != nil {
		t.Fatal(err)
	}
	gb := got.GetGitBuild()
	if gb == nil || !gb.GetDeploymentsEnabled() || gb.ProductionDeploymentsEnabled != nil || gb.GetPreviewDeploymentSetting() != "all" ||
		!gb.GetPrCommentsEnabled() || !reflect.DeepEqual(gb.GetPathIncludes(), []string{"*"}) {
		t.Fatalf("git build = %+v", gb)
	}
	up, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "upload"})
	if err != nil || up.GetGitBuild() != nil {
		t.Fatalf("direct upload git build = %+v, %v", up.GetGitBuild(), err)
	}

	update := func(m *neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest) (*neoboxv1.CloudflareChangeResult, error) {
		m.ConnectionId = conn
		if m.Name == "" {
			m.Name = "site"
		}
		r, err := srv.UpdateCloudflarePagesGitBuildConfig(ctx, m)
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	off, custom := false, "custom"
	r, err := update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{
		DeploymentsEnabled: &off, PreviewDeploymentSetting: &custom,
		PreviewBranchIncludes: &neoboxv1.CloudflarePagesStringList{Values: []string{" feat/* ", "feat/*", "", "dev"}},
		PathExcludes:          &neoboxv1.CloudflarePagesStringList{Values: []string{"docs/*"}},
	})
	if err != nil || !r.GetChanged() || r.GetOperation().GetAction() != "update_git_build_config" || r.GetOperation().GetResource() != "site" ||
		r.GetOperation().GetStatus() != neoboxv1.CloudflareOperationStatus_CLOUDFLARE_OPERATION_STATUS_SUCCEEDED {
		t.Fatalf("update = %+v, %v", r, err)
	}
	st := f.cf.Project(cfAccA, "site")
	want := map[string]any{
		"deployments_enabled": false, "preview_deployment_setting": "custom", "pr_comments_enabled": true,
		"path_includes": []any{"*"}, "repo_id": "repo-123",
		"preview_branch_includes": []any{"feat/*", "dev"}, "path_excludes": []any{"docs/*"},
	}
	if !reflect.DeepEqual(st.SourceConfig, want) || st.ProductionBranch != "main" {
		t.Fatalf("source config = %#v (branch %s)", st.SourceConfig, st.ProductionBranch)
	}
	// The whole config went along, and the production branch is the same.
	var sent map[string]any
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodPatch && w.Body["source"] != nil {
			sent = w.Body["source"].(map[string]any)["config"].(map[string]any)
		}
	}
	if sent["owner"] != "acme" || sent["repo_name"] != "site" || sent["production_branch"] != "main" || sent["repo_id"] != "repo-123" || sent["pr_comments_enabled"] != true {
		t.Fatalf("sent config = %#v", sent)
	}
	op := lastOp(t, f, conn)
	if op.Action != "update_git_build_config" || op.Before["deployments_enabled"] != true || op.Requested["deployments_enabled"] != false {
		t.Fatalf("operation = %+v", op)
	}

	// Reads show it, and the same update again is a no-op.
	got, _ = srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if gb := got.GetGitBuild(); gb.GetDeploymentsEnabled() || gb.GetPreviewDeploymentSetting() != "custom" ||
		!reflect.DeepEqual(gb.GetPreviewBranchIncludes(), []string{"feat/*", "dev"}) || !reflect.DeepEqual(gb.GetPathExcludes(), []string{"docs/*"}) {
		t.Fatalf("git build after = %+v", gb)
	}
	ops := len(resourceOps(t, f, conn))
	if r, err := update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{DeploymentsEnabled: &off}); err != nil || r.GetChanged() || len(resourceOps(t, f, conn)) != ops {
		t.Fatalf("same value again = %+v, %v", r, err)
	}
	// A list can be emptied.
	if r, err := update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{PreviewBranchIncludes: &neoboxv1.CloudflarePagesStringList{}}); err != nil || !r.GetChanged() {
		t.Fatalf("empty a list = %+v, %v", r, err)
	}

	// Refusals: nothing to change, bad values, Direct Upload, no permission.
	if _, err := update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty update: %v", err)
	}
	bad := "sometimes"
	_, err = update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{PreviewDeploymentSetting: &bad})
	wantCode(t, "bad preview setting", err, connect.CodeInvalidArgument)
	_, err = update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{PathIncludes: &neoboxv1.CloudflarePagesStringList{Values: []string{"has space"}}})
	wantCode(t, "bad pattern", err, connect.CodeInvalidArgument)
	writes := len(f.cf.Writes())
	_, err = update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{Name: "upload", DeploymentsEnabled: &off})
	wantCode(t, "direct upload project", err, connect.CodeFailedPrecondition)
	if !strings.Contains(err.Error(), "Git") || len(f.cf.Writes()) != writes {
		t.Fatalf("direct upload refusal = %v (%d writes)", err, len(f.cf.Writes())-writes)
	}
	_, err = update(&neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{Name: "nope", DeploymentsEnabled: &off})
	wantCode(t, "missing project", err, connect.CodeNotFound)
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.UpdateCloudflarePagesGitBuildConfig(ctx, &neoboxv1.UpdateCloudflarePagesGitBuildConfigRequest{ConnectionId: ro, Name: "site", PrCommentsEnabled: &off})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Edit") {
		t.Fatalf("without permission: %v", err)
	}
}

func TestCloudflarePagesTriggerDeployment(t *testing.T) {
	f, conn := gitPagesFixture(t)
	ctx := asUser("u1")
	srv := f.srv
	trigger := func(name, branch string) (*neoboxv1.TriggerCloudflarePagesDeploymentResponse, error) {
		return srv.TriggerCloudflarePagesDeployment(ctx, &neoboxv1.TriggerCloudflarePagesDeploymentRequest{ConnectionId: conn, Name: name, Branch: branch})
	}

	// No branch builds the production branch.
	r, err := trigger("site", "")
	if err != nil || !r.GetResult().GetChanged() || r.GetBranch() != "main" || r.GetDeploymentId() == "" ||
		r.GetResult().GetOperation().GetAction() != "trigger_deployment" || r.GetResult().GetOperation().GetTarget() != "main" {
		t.Fatalf("trigger production = %+v, %v", r, err)
	}
	r2, err := trigger("site", " feat/x ")
	if err != nil || r2.GetBranch() != "feat/x" || r2.GetDeploymentId() == r.GetDeploymentId() {
		t.Fatalf("trigger branch = %+v, %v", r2, err)
	}
	if st := f.cf.Project(cfAccA, "site"); !reflect.DeepEqual(st.Triggered, []string{"main", "feat/x"}) {
		t.Fatalf("triggered = %v", st.Triggered)
	}
	op := lastOp(t, f, conn)
	if op.Action != "trigger_deployment" || op.Requested["branch"] != "feat/x" || op.Requested["production"] != false || op.After["id"] != r2.GetDeploymentId() {
		t.Fatalf("operation = %+v", op)
	}
	// The new deployment shows in the list as a build in progress.
	list, err := srv.ListCloudflarePagesDeployments(ctx, &neoboxv1.ListCloudflarePagesDeploymentsRequest{ConnectionId: conn, Name: "site"})
	if err != nil || list.GetDeployments()[0].GetId() != r2.GetDeploymentId() || list.GetDeployments()[0].GetStage() != "build" {
		t.Fatalf("deployments = %+v, %v", list, err)
	}

	// Direct Upload is refused before anything is sent or logged.
	writes, ops := len(f.cf.Writes()), len(resourceOps(t, f, conn))
	_, err = trigger("upload", "")
	wantCode(t, "direct upload project", err, connect.CodeFailedPrecondition)
	if !strings.Contains(err.Error(), "Direct Upload") || len(f.cf.Writes()) != writes || len(resourceOps(t, f, conn)) != ops {
		t.Fatalf("direct upload refusal = %v", err)
	}
	_, err = trigger("site", "bad branch")
	wantCode(t, "bad branch", err, connect.CodeInvalidArgument)
	_, err = trigger("nope", "")
	wantCode(t, "missing project", err, connect.CodeNotFound)
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.TriggerCloudflarePagesDeployment(ctx, &neoboxv1.TriggerCloudflarePagesDeploymentRequest{ConnectionId: ro, Name: "site"})
	wantCode(t, "without permission", err, connect.CodePermissionDenied)
	if st := f.cf.Project(cfAccA, "site"); len(st.Triggered) != 2 {
		t.Fatalf("a refused trigger was made: %v", st.Triggered)
	}
}

func TestCloudflarePagesBulkEnvVarsNeverLeakValues(t *testing.T) {
	f, conn := gitPagesFixture(t)
	ctx := asUser("u1")
	srv := f.srv
	const (
		plainValue  = "https://new.example.com"
		secretValue = "bulk-secret-4417"
	)
	set := func(env neoboxv1.CloudflarePagesEnvironment, vars ...*neoboxv1.CloudflarePagesEnvVarInput) (*neoboxv1.SetCloudflarePagesEnvVarsResponse, error) {
		return srv.SetCloudflarePagesEnvVars(ctx, &neoboxv1.SetCloudflarePagesEnvVarsRequest{ConnectionId: conn, Name: "site", Environment: env, Variables: vars})
	}
	in := func(name, value string, secret bool) *neoboxv1.CloudflarePagesEnvVarInput {
		return &neoboxv1.CloudflarePagesEnvVarInput{Name: name, Value: value, Secret: secret}
	}

	r, err := set(envPreview, in("NEW_URL", plainValue, false), in("NEW_KEY", secretValue, true), in("MODE", "preview-mode-value", false))
	if err != nil || !r.GetResult().GetChanged() || r.GetResult().GetOperation().GetAction() != "set_env_vars" || r.GetResult().GetOperation().GetTarget() != "preview" {
		t.Fatalf("set = %+v, %v", r, err)
	}
	st := f.cf.Project(cfAccA, "site")
	if st.PreviewEnv["NEW_URL"] != (cftest.EnvVar{Type: "plain_text", Value: plainValue}) ||
		st.PreviewEnv["NEW_KEY"] != (cftest.EnvVar{Type: "secret_text", Value: secretValue}) ||
		st.PreviewEnv["MODE"].Value != "preview-mode-value" || st.PreviewEnv["PREV"].Value != "preview-secret-0077" || len(st.PreviewEnv) != 6 {
		t.Fatalf("preview env = %+v", st.PreviewEnv)
	}
	// One write carried every variable.
	patches := 0
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodPatch {
			patches++
		}
	}
	if patches != 1 {
		t.Fatalf("%d patches for one batch", patches)
	}

	// The log holds names, types and the count; no value anywhere.
	op := lastOp(t, f, conn)
	logged, _ := json.Marshal(op)
	noneOf(t, "operation log", logged, plainValue, secretValue, "preview-mode-value")
	if op.Requested["count"] != float64(3) && op.Requested["count"] != 3 {
		t.Fatalf("requested = %+v", op.Requested)
	}
	for _, name := range []string{"NEW_URL", "NEW_KEY", "MODE", "secret_text", "plain_text"} {
		if !strings.Contains(string(logged), name) {
			t.Errorf("log lacks %s: %s", name, logged)
		}
	}
	// Neither the response nor a later read shows a secret.
	raw, _ := protojson.Marshal(r)
	noneOf(t, "response", raw, plainValue, secretValue)
	got, _ := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	raw, _ = protojson.Marshal(got)
	noneOf(t, "project response", raw, secretValue, "preview-secret-0077", "prod-secret-0042")
	ops, _ := protojson.Marshal(&neoboxv1.ListCloudflareResourceOperationsResponse{Operations: opsToProto(resourceOps(t, f, conn))})
	noneOf(t, "operations list", ops, secretValue)

	// Validation: every problem is refused before anything is sent.
	writes, nops := len(f.cf.Writes()), len(resourceOps(t, f, conn))
	big := strings.Repeat("x", 5*1024+1)
	many := make([]*neoboxv1.CloudflarePagesEnvVarInput, 0, 101)
	for i := 0; i < 101; i++ {
		many = append(many, in("V"+strings.Repeat("A", i), "v", false))
	}
	for name, vars := range map[string][]*neoboxv1.CloudflarePagesEnvVarInput{
		"bad name":     {in("OK", "v", false), in("1bad", "v", false)},
		"empty value":  {in("OK", "", false)},
		"too big":      {in("OK", "v", false), in("BIG", big, true)},
		"duplicate":    {in("OK", "a", false), in("OK", "b", true)},
		"no variables": nil,
		"too many":     many,
	} {
		_, err := set(envProd, vars...)
		if err == nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		noneOf(t, name+" error", []byte(err.Error()), big, "OK-value")
	}
	_, err = set(neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_UNSPECIFIED, in("OK", "v", false))
	wantCode(t, "no environment", err, connect.CodeInvalidArgument)
	if len(f.cf.Writes()) != writes || len(resourceOps(t, f, conn)) != nops {
		t.Fatalf("a refused batch was sent or logged")
	}
	if _, err := srv.SetCloudflarePagesEnvVars(ctx, &neoboxv1.SetCloudflarePagesEnvVarsRequest{
		ConnectionId: conn, Name: "nope", Environment: envProd, Variables: []*neoboxv1.CloudflarePagesEnvVarInput{in("OK", "v", false)},
	}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("missing project: %v", err)
	}
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.SetCloudflarePagesEnvVars(ctx, &neoboxv1.SetCloudflarePagesEnvVarsRequest{
		ConnectionId: ro, Name: "site", Environment: envProd, Variables: []*neoboxv1.CloudflarePagesEnvVarInput{in("OK", secretValue, true)},
	})
	wantCode(t, "without permission", err, connect.CodePermissionDenied)
	for _, op := range resourceOps(t, f, ro) {
		b, _ := json.Marshal(op)
		noneOf(t, "refused operation", b, secretValue)
	}
}

func opsToProto(ops []*cfrepo.ResourceOperation) []*neoboxv1.CloudflareResourceOperation {
	out := make([]*neoboxv1.CloudflareResourceOperation, 0, len(ops))
	for _, op := range ops {
		out = append(out, resourceOperationToProto(op))
	}
	return out
}

func TestCloudflarePagesSyncEnvVarsSkipsSecrets(t *testing.T) {
	f, conn := gitPagesFixture(t)
	ctx := asUser("u1")
	srv := f.srv
	sync := func(from, to neoboxv1.CloudflarePagesEnvironment, dry bool) (*neoboxv1.SyncCloudflarePagesEnvVarsResponse, error) {
		return srv.SyncCloudflarePagesEnvVars(ctx, &neoboxv1.SyncCloudflarePagesEnvVarsRequest{
			ConnectionId: conn, Name: "site", FromEnvironment: from, ToEnvironment: to, DryRun: dry,
		})
	}

	// production -> preview: API_URL differs (overwritten), MODE is equal,
	// TOKEN is a secret in production (skipped).
	writes, ops := len(f.cf.Writes()), len(resourceOps(t, f, conn))
	plan, err := sync(envProd, envPreview, true)
	if err != nil || plan.GetApplied() || plan.GetResult() != nil ||
		!reflect.DeepEqual(plan.GetOverwrittenNames(), []string{"API_URL"}) || len(plan.GetAddedNames()) != 0 ||
		!reflect.DeepEqual(plan.GetSkippedSecretNames(), []string{"TOKEN"}) || plan.GetUnchangedCount() != 1 {
		t.Fatalf("dry run = %+v, %v", plan, err)
	}
	if len(f.cf.Writes()) != writes || len(resourceOps(t, f, conn)) != ops {
		t.Fatal("a dry run wrote or logged")
	}

	r, err := sync(envProd, envPreview, false)
	if err != nil || !r.GetApplied() || !r.GetResult().GetChanged() || r.GetResult().GetOperation().GetAction() != "sync_env_vars" ||
		r.GetResult().GetOperation().GetTarget() != "production->preview" {
		t.Fatalf("sync = %+v, %v", r, err)
	}
	st := f.cf.Project(cfAccA, "site")
	if st.PreviewEnv["API_URL"].Value != "https://api.example.com" ||
		st.PreviewEnv["TOKEN"] != (cftest.EnvVar{Type: "plain_text", Value: "not-a-secret"}) || // never touched
		st.PreviewEnv["PREV"].Value != "preview-secret-0077" || len(st.PreviewEnv) != 4 {
		t.Fatalf("preview after sync = %+v", st.PreviewEnv)
	}
	op := lastOp(t, f, conn)
	logged, _ := json.Marshal(op)
	noneOf(t, "sync log", logged, "https://api.example.com", "https://staging.example.com", "prod-secret-0042", "not-a-secret")
	if !strings.Contains(string(logged), "API_URL") || !strings.Contains(string(logged), "TOKEN") {
		t.Fatalf("sync log lacks names: %s", logged)
	}
	raw, _ := protojson.Marshal(r)
	noneOf(t, "sync response", raw, "https://api.example.com", "prod-secret-0042")

	// Again: nothing to copy, nothing sent.
	writes, ops = len(f.cf.Writes()), len(resourceOps(t, f, conn))
	again, err := sync(envProd, envPreview, false)
	if err != nil || again.GetApplied() || again.GetResult() != nil || len(f.cf.Writes()) != writes || len(resourceOps(t, f, conn)) != ops {
		t.Fatalf("second sync = %+v, %v", again, err)
	}

	// preview -> production: NEW is added; a secret of the target is kept
	// even when the source has a plain variable of that name; PREV (a
	// secret) is skipped.
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "rev", Subdomain: "rev.pages.dev", Repo: "acme/rev",
		ProductionEnv: map[string]cftest.EnvVar{"TOKEN": {Type: "secret_text", Value: "rev-secret"}},
		PreviewEnv: map[string]cftest.EnvVar{
			"TOKEN": {Type: "plain_text", Value: "plain"}, "NEW": {Type: "plain_text", Value: "n"}, "HIDDEN": {Type: "secret_text", Value: "h"},
		},
	})
	rev, err := srv.SyncCloudflarePagesEnvVars(ctx, &neoboxv1.SyncCloudflarePagesEnvVarsRequest{
		ConnectionId: conn, Name: "rev", FromEnvironment: envPreview, ToEnvironment: envProd,
	})
	if err != nil || !rev.GetApplied() || !reflect.DeepEqual(rev.GetAddedNames(), []string{"NEW"}) || !reflect.DeepEqual(rev.GetKeptSecretNames(), []string{"TOKEN"}) ||
		!reflect.DeepEqual(rev.GetSkippedSecretNames(), []string{"HIDDEN"}) {
		t.Fatalf("reverse sync = %+v, %v", rev, err)
	}
	if st := f.cf.Project(cfAccA, "rev"); st.ProductionEnv["TOKEN"].Type != "secret_text" || st.ProductionEnv["NEW"].Value != "n" || len(st.ProductionEnv) != 2 {
		t.Fatalf("rev production = %+v", st.ProductionEnv)
	}

	_, err = sync(envProd, envProd, false)
	wantCode(t, "same environment", err, connect.CodeInvalidArgument)
	_, err = sync(neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_UNSPECIFIED, envProd, false)
	wantCode(t, "no source", err, connect.CodeInvalidArgument)
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "diff", Subdomain: "diff.pages.dev", Repo: "acme/diff",
		ProductionEnv: map[string]cftest.EnvVar{"A": {Type: "plain_text", Value: "1"}},
	})
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.SyncCloudflarePagesEnvVars(ctx, &neoboxv1.SyncCloudflarePagesEnvVarsRequest{
		ConnectionId: ro, Name: "diff", FromEnvironment: envProd, ToEnvironment: envPreview,
	})
	wantCode(t, "without permission", err, connect.CodePermissionDenied)
}

func TestCloudflarePagesListShowsSourceBranchAndLatestDeploymentWithoutExtraCalls(t *testing.T) {
	f, conn := gitPagesFixture(t)
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: "dpl-bad", Environment: "production", Branch: "main", Status: "failure"})
	ctx := asUser("u1")

	list, err := f.srv.ListCloudflarePagesProjects(ctx, &neoboxv1.ListCloudflarePagesProjectsRequest{ConnectionId: conn})
	if err != nil || len(list.GetProjects()) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	var site, upload *neoboxv1.CloudflarePagesProject
	for _, p := range list.GetProjects() {
		switch p.GetName() {
		case "site":
			site = p
		case "upload":
			upload = p
		}
	}
	if site.GetSourceType() != "git" || site.GetGitRepository() != "acme/site" || site.GetProductionBranch() != "main" {
		t.Fatalf("site = %+v", site)
	}
	l := site.GetLatestProductionDeployment()
	if l.GetId() != "dpl-live" || l.GetStage() != "deploy" || l.GetStatus() != "success" || l.GetCreatedAt() == nil {
		t.Fatalf("site latest = %+v", l)
	}
	if upload.GetSourceType() != "direct_upload" || upload.GetGitRepository() != "" || upload.GetProductionBranch() != "main" || upload.GetLatestProductionDeployment() != nil {
		t.Fatalf("upload = %+v", upload)
	}

	// Only the list and the per-project domains are read: no project or
	// deployment GET per row.
	for _, r := range f.cf.Requests() {
		if r.Method != http.MethodGet {
			t.Errorf("list wrote: %+v", r)
		}
		if strings.Contains(r.Path, "/deployments") || strings.HasSuffix(r.Path, "/pages/projects/site") || strings.HasSuffix(r.Path, "/pages/projects/upload") {
			t.Errorf("list made an extra call: %s", r.Path)
		}
	}
}
