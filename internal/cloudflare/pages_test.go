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
