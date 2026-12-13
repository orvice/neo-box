package cloudflare_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.orx.me/apps/neo-box/internal/cloudflare"
	"go.orx.me/apps/neo-box/internal/cloudflare/cftest"
)

func pagesClient(t *testing.T, perms ...string) (*cftest.Server, *cloudflare.Client) {
	t.Helper()
	f := cftest.New()
	t.Cleanup(f.Close)
	f.AddAccount(accA, "A")
	f.AddToken("tok", &cftest.Token{Accounts: []string{accA}, Perms: perms})
	f.AddProject(accA, &cftest.PagesProject{Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev", "www.a.com"}, ProductionBranch: "main",
		DomainStatus: map[string]string{"www.a.com": "pending"},
		DomainDetails: map[string]cftest.PagesDomainDetail{"www.a.com": {
			CertificateAuthority: "lets_encrypt", ValidationStatus: "pending", ValidationMethod: "http", ValidationError: "not yet",
			VerificationStatus: "pending", NoVerification: true,
		}},
		ProductionRuntime: cftest.PagesRuntime{Bindings: map[string]map[string]map[string]any{
			"r2_buckets": {"B": {"name": "bucket-secret"}}, "kv_namespaces": {"A": {"namespace_id": "id"}, "Z": {"namespace_id": "id2"}},
			"queue_producers": {"Q": {"name": "q"}},
		}},
	})
	f.AddDeployment(accA, "site", &cftest.PagesDeployment{ID: "dpl-1", Environment: "production", Branch: "main", Logs: []string{"a", "b"}})
	return f, newClient(t, f.URL, "tok")
}

func TestPagesDeploymentStagesLogsAndLiveID(t *testing.T) {
	_, c := pagesClient(t, cftest.PermPagesRead)
	ctx := context.Background()

	d, err := c.GetPagesDeployment(ctx, accA, "site", "dpl-1")
	if err != nil || len(d.Stages) != 5 || d.Stages[0].Name != "queued" || d.Stages[4].Name != "deploy" ||
		d.Stages[3].StartedOn == nil || d.Stages[3].EndedOn == nil || !d.Succeeded() {
		t.Fatalf("deployment = %+v, %v", d, err)
	}
	p, err := c.GetPagesProject(ctx, accA, "site")
	if err != nil || p.CanonicalDeployment == nil || p.CanonicalDeployment.ID != "dpl-1" {
		t.Fatalf("project canonical = %+v, %v", p.CanonicalDeployment, err)
	}
	logs, err := c.GetPagesDeploymentLogs(ctx, accA, "site", "dpl-1")
	if err != nil || len(logs.Data) != 2 || logs.Data[1].Line != "b" || logs.Total != 2 || logs.Data[0].Ts == "" {
		t.Fatalf("logs = %+v, %v", logs, err)
	}
	if _, err := c.GetPagesDeploymentLogs(ctx, accA, "site", "nope"); !cloudflare.IsNotFound(err) {
		t.Fatalf("logs of a missing deployment: %v", err)
	}
	if _, err := c.GetPagesDeploymentLogs(ctx, accA, "nope", "dpl-1"); !cloudflare.IsNotFound(err) {
		t.Fatalf("logs of a missing project: %v", err)
	}
}

func TestPagesBindingsNamesOnly(t *testing.T) {
	_, c := pagesClient(t, cftest.PermPagesRead)
	p, err := c.GetPagesProject(context.Background(), accA, "site")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range p.DeploymentConfigs.Production.Bindings() {
		got = append(got, b.Type+":"+b.Name)
	}
	if strings.Join(got, ",") != "kv_namespace:A,kv_namespace:Z,r2_bucket:B,queue:Q" {
		t.Fatalf("bindings = %v", got)
	}
	if b := p.DeploymentConfigs.Preview.Bindings(); len(b) != 0 {
		t.Fatalf("preview bindings = %v", b)
	}
}

func TestPagesDomainDiagnosticsDecode(t *testing.T) {
	_, c := pagesClient(t, cftest.PermPagesRead)
	domains, err := c.ListPagesDomains(context.Background(), accA, "site")
	if err != nil || len(domains) != 1 {
		t.Fatalf("domains = %+v, %v", domains, err)
	}
	d := domains[0]
	if d.Status != "pending" || d.CertificateAuthority != "lets_encrypt" || d.CreatedOn.IsZero() ||
		d.ValidationData == nil || d.ValidationData.Method != "http" || d.ValidationData.ErrorMessage != "not yet" || d.VerificationData != nil {
		t.Fatalf("domain = %+v", d)
	}
}

func TestPagesWritesNeedEditAndAreSentOnce(t *testing.T) {
	f, c := pagesClient(t, cftest.PermPagesRead)
	ctx := context.Background()
	for name, err := range map[string]error{
		"purge": c.PurgePagesBuildCache(ctx, accA, "site"),
		"retry": func() error { _, err := c.RetryPagesDomainValidation(ctx, accA, "site", "www.a.com"); return err }(),
	} {
		if !cloudflare.IsPermissionDenied(err) {
			t.Errorf("%s with a read token: %v", name, err)
		}
	}
	if st := f.Project(accA, "site"); st.PurgedCaches != 0 || st.DomainRetries["www.a.com"] != 0 {
		t.Fatalf("a refused write was applied: %+v", st)
	}

	f.AddToken("edit", &cftest.Token{Accounts: []string{accA}, Perms: []string{cftest.PermPagesRead, cftest.PermPagesEdit}})
	e := newClient(t, f.URL, "edit")
	if err := e.PurgePagesBuildCache(ctx, accA, "site"); err != nil {
		t.Fatal(err)
	}
	d, err := e.RetryPagesDomainValidation(ctx, accA, "site", "www.a.com")
	if err != nil || d.Name != "www.a.com" {
		t.Fatalf("retry = %+v, %v", d, err)
	}
	if err := e.PurgePagesBuildCache(ctx, accA, "nope"); !cloudflare.IsNotFound(err) {
		t.Fatalf("purge of a missing project: %v", err)
	}
	raw, _ := json.Marshal(f.Writes())
	if strings.Count(string(raw), "purge_build_cache") < 1 {
		t.Fatalf("writes = %s", raw)
	}
}

func TestPagesSourceConfigKeepsUnknownKeysForPatch(t *testing.T) {
	var src cloudflare.PagesSource
	raw := `{"type":"github","config":{"owner":"acme","repo_name":"site","production_branch":"main","repo_id":"r1","deployments_enabled":true,"path_includes":["*"]}}`
	if err := json.Unmarshal([]byte(raw), &src); err != nil {
		t.Fatal(err)
	}
	c := src.Config
	if c.Owner != "acme" || c.RepoName != "site" || c.DeploymentsEnabled == nil || !*c.DeploymentsEnabled ||
		c.ProductionDeploymentsEnabled != nil || len(c.PathIncludes) != 1 {
		t.Fatalf("config = %+v", c)
	}
	body, _ := json.Marshal(c.PatchBody(map[string]any{"deployments_enabled": false}))
	var got map[string]any
	_ = json.Unmarshal(body, &got)
	if got["repo_id"] != "r1" || got["owner"] != "acme" || got["production_branch"] != "main" || got["deployments_enabled"] != false {
		t.Fatalf("patch body = %s", body)
	}
}

func TestNormalizeGitPatterns(t *testing.T) {
	got, err := cloudflare.NormalizeGitPatterns("path_includes", []string{" src/* ", "src/*", "", "docs/**"})
	if err != nil || len(got) != 2 || got[0] != "src/*" || got[1] != "docs/**" {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := cloudflare.NormalizeGitPatterns("path_includes", []string{"a b"}); err == nil {
		t.Fatal("a pattern with a space is accepted")
	}
	if _, err := cloudflare.NormalizeGitPatterns("path_includes", []string{strings.Repeat("x", 256)}); err == nil {
		t.Fatal("a long pattern is accepted")
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = strings.Repeat("a", i+1)
	}
	if _, err := cloudflare.NormalizeGitPatterns("path_includes", many); err == nil {
		t.Fatal("101 patterns are accepted")
	}
	if cloudflare.ValidatePreviewDeploymentSetting("custom") != nil || cloudflare.ValidatePreviewDeploymentSetting("x") == nil {
		t.Fatal("preview setting validation")
	}
}

func TestPagesProjectMetadataDecodeNeverKeepsTheAnalyticsToken(t *testing.T) {
	raw := `{"name":"site","uses_functions":true,"wrangler_config_hash":"h1",
	  "build_config":{"build_command":"b","destination_dir":"d","root_dir":"","build_caching":true,
	    "build_image_major_version":3,"web_analytics_tag":"tag-1","web_analytics_token":"SECRET-TOKEN"},
	  "deployment_configs":{"production":{"placement":{"mode":"smart"},"usage_model":"standard"},
	    "preview":{"placement":{"mode":"off"}}}}`
	var p cloudflare.PagesProject
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if p.UsesFunctions == nil || !*p.UsesFunctions || !p.WranglerManaged() || !p.WebAnalyticsEnabled() ||
		p.BuildConfig.BuildImageMajorVersion != 3 || p.BuildConfig.WebAnalyticsTag != "tag-1" {
		t.Fatalf("project = %+v", p)
	}
	if got := p.DeploymentConfigs.Production.PlacementMode(); got != "smart" || p.DeploymentConfigs.Production.UsageModel != "standard" {
		t.Fatalf("production placement %q, usage %q", got, p.DeploymentConfigs.Production.UsageModel)
	}
	if got := p.DeploymentConfigs.Preview.PlacementMode(); got != "" {
		t.Fatalf("preview placement %q", got)
	}
	// The token is not decoded, so it cannot be marshaled or logged, and a
	// PATCH body holds only the editable settings.
	for _, v := range []any{p, p.BuildConfig.Patch()} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "SECRET-TOKEN") {
			t.Fatalf("the token is kept: %s", b)
		}
	}
	patch := p.BuildConfig.Patch()
	if len(patch) != 4 || patch["build_caching"] != true || patch["build_command"] != "b" {
		t.Fatalf("patch = %#v", patch)
	}

	var bare cloudflare.PagesProject
	_ = json.Unmarshal([]byte(`{"name":"x","wrangler_config_hash":"  "}`), &bare)
	if bare.WranglerManaged() || bare.WebAnalyticsEnabled() || bare.UsesFunctions != nil || bare.DeploymentConfigs.Production.PlacementMode() != "" {
		t.Fatalf("bare project = %+v", bare)
	}
}

func TestNormalizePlacementMode(t *testing.T) {
	for in, want := range map[string]string{"": "", " off ": "", "OFF": "", "smart": "smart", " Smart": "smart"} {
		if got, err := cloudflare.NormalizePlacementMode(in); err != nil || got != want {
			t.Errorf("NormalizePlacementMode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"on", "fast", "smart placement"} {
		if _, err := cloudflare.NormalizePlacementMode(in); err == nil {
			t.Errorf("NormalizePlacementMode(%q) is accepted", in)
		}
	}
}

// Cloudflare reports the Wrangler hash and the build image version on the
// project, in build_config or per environment of deployment_configs, and
// uses_functions on the project or its canonical deployment: every place is
// read, in a fixed order, and only ever as a fact.
func TestPagesProjectMetadataLocations(t *testing.T) {
	for name, tc := range map[string]struct {
		raw       string
		wrangler  bool
		image     int
		functions bool
	}{
		"nothing": {`{"name":"x"}`, false, 0, false},
		"top level and build_config": {
			`{"wrangler_config_hash":"h","uses_functions":true,"build_config":{"build_image_major_version":2}}`, true, 2, true},
		"production environment": {
			`{"deployment_configs":{"production":{"wrangler_config_hash":"h","build_image_major_version":3}}}`, true, 3, false},
		"preview environment": {
			`{"deployment_configs":{"preview":{"wrangler_config_hash":"h","build_image_major_version":1}}}`, true, 1, false},
		"blank hash is not managed": {
			`{"wrangler_config_hash":" ","deployment_configs":{"production":{"wrangler_config_hash":""}}}`, false, 0, false},
		"build_config wins over production over preview": {
			`{"build_config":{"build_image_major_version":3},"deployment_configs":{"production":{"build_image_major_version":2},"preview":{"build_image_major_version":1}}}`, false, 3, false},
		"production wins over preview": {
			`{"deployment_configs":{"production":{"build_image_major_version":2},"preview":{"build_image_major_version":1}}}`, false, 2, false},
		"production zero falls through to preview": {
			`{"deployment_configs":{"production":{"build_image_major_version":0},"preview":{"build_image_major_version":1}}}`, false, 1, false},
		"canonical deployment uses functions": {
			`{"canonical_deployment":{"id":"d","uses_functions":true}}`, false, 0, true},
		"project false wins over canonical true": {
			`{"uses_functions":false,"canonical_deployment":{"id":"d","uses_functions":true}}`, false, 0, false},
		"canonical without the answer": {
			`{"canonical_deployment":{"id":"d"}}`, false, 0, false},
	} {
		var p cloudflare.PagesProject
		if err := json.Unmarshal([]byte(tc.raw), &p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := p.WranglerManaged(); got != tc.wrangler {
			t.Errorf("%s: WranglerManaged = %v, want %v", name, got, tc.wrangler)
		}
		if got := p.BuildImageMajorVersion(); got != tc.image {
			t.Errorf("%s: BuildImageMajorVersion = %d, want %d", name, got, tc.image)
		}
		if got := p.UsesFunctionsEnabled(); got != tc.functions {
			t.Errorf("%s: UsesFunctionsEnabled = %v, want %v", name, got, tc.functions)
		}
	}
}
