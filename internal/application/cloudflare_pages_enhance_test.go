package application

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"

	"go.orx.me/apps/neo-box/internal/cloudflare/cftest"
	cfrepo "go.orx.me/apps/neo-box/internal/repo/cloudflare"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

const (
	kvSecretID = "kv-namespace-id-SECRET-4411"
	d1SecretID = "d1-database-id-SECRET-9921"
)

// pagesEnhanceFixture is a Pages project with a live and a failed
// production deployment, build logs, a validating domain, and Functions
// bindings whose settings must never be shown.
func pagesEnhanceFixture(t *testing.T) (*cfFixture, string) {
	f := newCFFixture(t)
	yes := true
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev", "www.alpha.com", "ok.alpha.com"},
		ProductionBranch: "main", BuildCommand: "npm run build", DestinationDir: "dist",
		DomainStatus: map[string]string{"www.alpha.com": "pending", "ok.alpha.com": "active"},
		DomainDetails: map[string]cftest.PagesDomainDetail{
			"www.alpha.com": {
				CertificateAuthority: "google", ValidationStatus: "pending", ValidationMethod: "txt",
				TXTName: "_acme-challenge.www.alpha.com", TXTValue: "token-abc", ValidationError: "waiting for TXT record",
				VerificationStatus: "error", VerificationError: "CNAME record not set",
			},
		},
		RetryStatus: map[string]string{"www.alpha.com": "active"},
		ProductionRuntime: cftest.PagesRuntime{
			CompatibilityDate: "2026-02-03", CompatibilityFlags: []string{"nodejs_compat"}, FailOpen: &yes,
			Bindings: map[string]map[string]map[string]any{
				"kv_namespaces": {"CACHE": {"namespace_id": kvSecretID}},
				"d1_databases":  {"DB": {"id": d1SecretID}},
				"ai_bindings":   {"AI": {}},
			},
		},
		PreviewRuntime: cftest.PagesRuntime{
			Bindings: map[string]map[string]map[string]any{"services": {"AUTH": {"service": "auth-worker"}}},
		},
		ProductionEnv: map[string]cftest.EnvVar{"TOKEN": {Type: "secret_text", Value: "pages-secret-0042"}},
	})
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{
		ID: "dpl-live", Environment: "production", Branch: "main",
		Logs: []string{"Cloning repository", "Installing dependencies", "Build complete"},
	})
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{
		ID: "dpl-bad", Environment: "production", Branch: "main", Status: "failure",
		Logs: []string{"npm ERR! build failed"},
	})
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: "dpl-prev", Environment: "preview", Branch: "feat", NoLogs: true})
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: "dpl-long", Environment: "preview", Branch: "long", LogsTotal: 5000})
	return f, f.connect(t, "u1", cfAccA, "full")
}

func TestCloudflarePagesDeploymentDetailAndLogs(t *testing.T) {
	f, conn := pagesEnhanceFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	// The live production deployment is marked in lists and in detail.
	list, err := srv.ListCloudflarePagesDeployments(ctx, &neoboxv1.ListCloudflarePagesDeploymentsRequest{ConnectionId: conn, Name: "site"})
	if err != nil {
		t.Fatal(err)
	}
	live := []string{}
	for _, d := range list.GetDeployments() {
		if d.GetIsLiveProduction() {
			live = append(live, d.GetId())
		}
	}
	if len(live) != 1 || live[0] != "dpl-live" {
		t.Fatalf("live deployments = %v", live)
	}
	proj, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if err != nil || proj.GetLiveDeploymentId() != "dpl-live" {
		t.Fatalf("project live id = %q, %v", proj.GetLiveDeploymentId(), err)
	}

	got, err := srv.GetCloudflarePagesDeployment(ctx, &neoboxv1.GetCloudflarePagesDeploymentRequest{ConnectionId: conn, Name: "site", DeploymentId: "dpl-live"})
	if err != nil {
		t.Fatal(err)
	}
	d := got.GetDeployment()
	if !d.GetIsLiveProduction() || len(d.GetStages()) != 5 || d.GetStages()[0].GetName() != "queued" || d.GetStages()[4].GetName() != "deploy" ||
		d.GetStages()[3].GetStatus() != "success" || d.GetStages()[4].GetStartedAt() == nil || d.GetStages()[4].GetEndedAt() == nil {
		t.Fatalf("live detail = %+v", d)
	}
	bad, err := srv.GetCloudflarePagesDeployment(ctx, &neoboxv1.GetCloudflarePagesDeploymentRequest{ConnectionId: conn, Name: "site", DeploymentId: "dpl-bad"})
	if err != nil || bad.GetDeployment().GetIsLiveProduction() || bad.GetDeployment().GetStages()[4].GetStatus() != "failure" {
		t.Fatalf("failed detail = %+v, %v", bad, err)
	}
	// A deployment of the same name in another environment is never "live".
	_, err = srv.GetCloudflarePagesDeployment(ctx, &neoboxv1.GetCloudflarePagesDeploymentRequest{ConnectionId: conn, Name: "site", DeploymentId: "nope"})
	wantCode(t, "missing deployment", err, connect.CodeNotFound)
	_, err = srv.GetCloudflarePagesDeployment(ctx, &neoboxv1.GetCloudflarePagesDeploymentRequest{ConnectionId: conn, Name: "nope", DeploymentId: "dpl-live"})
	wantCode(t, "missing project", err, connect.CodeNotFound)

	// Logs.
	logs := func(project, id string) (*neoboxv1.GetCloudflarePagesDeploymentLogsResponse, error) {
		return srv.GetCloudflarePagesDeploymentLogs(ctx, &neoboxv1.GetCloudflarePagesDeploymentLogsRequest{ConnectionId: conn, Name: project, DeploymentId: id})
	}
	l, err := logs("site", "dpl-live")
	if err != nil || len(l.GetLines()) != 3 || l.GetLines()[0].GetText() != "Cloning repository" || l.GetLines()[0].GetTime() == nil ||
		l.GetTotal() != 3 || l.GetTruncated() {
		t.Fatalf("logs = %+v, %v", l, err)
	}
	// A deployment without a log is an empty log, not an error.
	l, err = logs("site", "dpl-prev")
	if err != nil || len(l.GetLines()) != 0 || l.GetTotal() != 0 {
		t.Fatalf("no logs = %+v, %v", l, err)
	}
	// 404s tell a missing deployment from a missing project.
	_, err = logs("site", "nope")
	wantCode(t, "logs of a missing deployment", err, connect.CodeNotFound)
	if err == nil || !strings.Contains(err.Error(), "deployment") {
		t.Fatalf("missing deployment error = %v", err)
	}
	_, err = logs("nope", "dpl-live")
	wantCode(t, "logs of a missing project", err, connect.CodeNotFound)
	if !strings.Contains(err.Error(), "project") {
		t.Fatalf("missing project error = %v", err)
	}
	// Reads write nothing and log nothing.
	if len(f.cf.Writes()) != 0 || len(resourceOps(t, f, conn)) != 0 {
		t.Fatalf("reads changed something: %+v / %d operations", f.cf.Writes(), len(resourceOps(t, f, conn)))
	}

	// A token without Pages permissions is refused, and a rejected token is
	// not an Unauthenticated sign-out.
	zonesOnly := f.connect(t, "u1", cfAccA, "zones-only")
	_, err = srv.GetCloudflarePagesDeploymentLogs(ctx, &neoboxv1.GetCloudflarePagesDeploymentLogsRequest{ConnectionId: zonesOnly, Name: "site", DeploymentId: "dpl-live"})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Read") {
		t.Fatalf("logs without permission: %v", err)
	}
	f.cf.AddToken("short-lived", &cftest.Token{Accounts: []string{cfAccA}, Perms: []string{cftest.PermZoneRead, cftest.PermPagesRead}})
	short := f.connect(t, "u1", cfAccA, "short-lived")
	f.cf.AddToken("short-lived", &cftest.Token{Status: "disabled"})
	_, err = srv.GetCloudflarePagesDeploymentLogs(ctx, &neoboxv1.GetCloudflarePagesDeploymentLogsRequest{ConnectionId: short, Name: "site", DeploymentId: "dpl-live"})
	wantCode(t, "logs with a rejected token", err, connect.CodeFailedPrecondition)
}

func TestCloudflarePagesBuildLogsAreTruncatedToTheLastLines(t *testing.T) {
	f := newCFFixture(t)
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev"}, ProductionBranch: "main"})
	var lines []string
	for i := 0; i < 2500; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: "dpl-1", Environment: "production", Logs: lines})
	conn := f.connect(t, "u1", cfAccA, "full")
	l, err := f.srv.GetCloudflarePagesDeploymentLogs(asUser("u1"), &neoboxv1.GetCloudflarePagesDeploymentLogsRequest{ConnectionId: conn, Name: "site", DeploymentId: "dpl-1"})
	if err != nil || len(l.GetLines()) != 2000 || !l.GetTruncated() || l.GetTotal() != 2500 ||
		l.GetLines()[0].GetText() != "line 500" || l.GetLines()[1999].GetText() != "line 2499" {
		t.Fatalf("truncated logs: %d lines, truncated=%v total=%d, %v", len(l.GetLines()), l.GetTruncated(), l.GetTotal(), err)
	}
}

func TestCloudflarePagesBuildCache(t *testing.T) {
	f, conn := pagesEnhanceFixture(t)
	ctx := asUser("u1")
	srv := f.srv
	update := func(m *neoboxv1.UpdateCloudflarePagesProjectRequest) (*neoboxv1.CloudflareChangeResult, error) {
		m.ConnectionId, m.Name = conn, "site"
		r, err := srv.UpdateCloudflarePagesProject(ctx, m)
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	getCaching := func() bool {
		p, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
		if err != nil {
			t.Fatal(err)
		}
		return p.GetBuildConfig().GetBuildCaching()
	}
	if !getCaching() {
		t.Fatal("build caching should read as on")
	}

	off, on := false, true
	r, err := update(&neoboxv1.UpdateCloudflarePagesProjectRequest{BuildCaching: &off})
	if err != nil || !r.GetChanged() || r.GetOperation().GetAction() != "update_settings" {
		t.Fatalf("caching off = %+v, %v", r, err)
	}
	if st := f.cf.Project(cfAccA, "site"); st.BuildCaching == nil || *st.BuildCaching || st.BuildCommand != "npm run build" || st.DestDir != "dist" {
		t.Fatalf("after caching off = %+v", st)
	}
	if getCaching() {
		t.Fatal("build caching still reads as on")
	}
	ops := len(resourceOps(t, f, conn))
	if r, err := update(&neoboxv1.UpdateCloudflarePagesProjectRequest{BuildCaching: &off}); err != nil || r.GetChanged() || len(resourceOps(t, f, conn)) != ops {
		t.Fatalf("same value again = %+v, %v (%d operations)", r, err, len(resourceOps(t, f, conn)))
	}
	if r, err := update(&neoboxv1.UpdateCloudflarePagesProjectRequest{BuildCaching: &on}); err != nil || !r.GetChanged() || !getCaching() {
		t.Fatalf("caching on = %+v, %v", r, err)
	}

	// Purge: logged as purge_build_cache, never a no-op.
	purge := func() (*neoboxv1.CloudflareChangeResult, error) {
		r, err := srv.PurgeCloudflarePagesBuildCache(ctx, &neoboxv1.PurgeCloudflarePagesBuildCacheRequest{ConnectionId: conn, Name: "site"})
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	pr, err := purge()
	if err != nil || !pr.GetChanged() || pr.GetOperation().GetAction() != "purge_build_cache" || pr.GetOperation().GetResource() != "site" ||
		pr.GetOperation().GetStatus() != neoboxv1.CloudflareOperationStatus_CLOUDFLARE_OPERATION_STATUS_SUCCEEDED {
		t.Fatalf("purge = %+v, %v", pr, err)
	}
	if st := f.cf.Project(cfAccA, "site"); st.PurgedCaches != 1 {
		t.Fatalf("purges = %d", st.PurgedCaches)
	}
	_, err = srv.PurgeCloudflarePagesBuildCache(ctx, &neoboxv1.PurgeCloudflarePagesBuildCacheRequest{ConnectionId: conn, Name: "nope"})
	wantCode(t, "purge a missing project", err, connect.CodeNotFound)

	// A read-only token is refused, and the refusal is logged as failed.
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.PurgeCloudflarePagesBuildCache(ctx, &neoboxv1.PurgeCloudflarePagesBuildCacheRequest{ConnectionId: ro, Name: "site"})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Edit") {
		t.Fatalf("purge without permission: %v", err)
	}
	_, err = srv.UpdateCloudflarePagesProject(ctx, &neoboxv1.UpdateCloudflarePagesProjectRequest{ConnectionId: ro, Name: "site", BuildCaching: &off})
	wantCode(t, "caching without permission", err, connect.CodePermissionDenied)
	if st := f.cf.Project(cfAccA, "site"); st.PurgedCaches != 1 || st.BuildCaching == nil || !*st.BuildCaching {
		t.Fatalf("a refused change was made: %+v", st)
	}
	for _, op := range resourceOps(t, f, ro) {
		if op.Status != cfrepo.StatusFailed {
			t.Errorf("refused operation = %+v", op)
		}
	}
}

func TestCloudflarePagesDomainDiagnosticsRetryAndDNSCleanup(t *testing.T) {
	f, conn := pagesEnhanceFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	proj, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if err != nil {
		t.Fatal(err)
	}
	var www, ok *neoboxv1.CloudflarePagesDomain
	for _, d := range proj.GetDomains() {
		switch d.GetName() {
		case "www.alpha.com":
			www = d
		case "ok.alpha.com":
			ok = d
		}
	}
	if www == nil || ok == nil || www.GetStatus() != "pending" || www.GetCertificateAuthority() != "google" || www.GetCreatedAt() == nil ||
		www.GetValidation().GetMethod() != "txt" || www.GetValidation().GetTxtName() != "_acme-challenge.www.alpha.com" ||
		www.GetValidation().GetTxtValue() != "token-abc" || www.GetValidation().GetErrorMessage() != "waiting for TXT record" ||
		www.GetVerification().GetStatus() != "error" || www.GetVerification().GetErrorMessage() != "CNAME record not set" {
		t.Fatalf("domains = %+v / %+v", www, ok)
	}
	// A domain without details has none shown.
	if ok.GetValidation() != nil || ok.GetVerification() != nil || ok.GetStatus() != "active" {
		t.Fatalf("active domain = %+v", ok)
	}

	// Retry: an active domain is a no-op and logs nothing.
	retry := func(host string) (*neoboxv1.CloudflareChangeResult, error) {
		r, err := srv.RetryCloudflarePagesDomainValidation(ctx, &neoboxv1.RetryCloudflarePagesDomainValidationRequest{ConnectionId: conn, Name: "site", Hostname: host})
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	if r, err := retry("ok.alpha.com"); err != nil || r.GetChanged() || len(resourceOps(t, f, conn)) != 0 || f.cf.Project(cfAccA, "site").DomainRetries["ok.alpha.com"] != 0 {
		t.Fatalf("retry of an active domain = %+v, %v", r, err)
	}
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.RetryCloudflarePagesDomainValidation(ctx, &neoboxv1.RetryCloudflarePagesDomainValidationRequest{ConnectionId: ro, Name: "site", Hostname: "www.alpha.com"})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Edit") {
		t.Fatalf("retry without permission: %v", err)
	}
	if f.cf.Project(cfAccA, "site").DomainRetries["www.alpha.com"] != 0 {
		t.Fatal("a refused retry reached Cloudflare")
	}
	r, err := retry(" WWW.alpha.com ")
	if err != nil || !r.GetChanged() || r.GetOperation().GetAction() != "retry_domain_validation" || r.GetOperation().GetTarget() != "www.alpha.com" {
		t.Fatalf("retry = %+v, %v", r, err)
	}
	if st := f.cf.Project(cfAccA, "site"); st.DomainRetries["www.alpha.com"] != 1 || st.DomainStatus["www.alpha.com"] != "active" {
		t.Fatalf("after retry = %+v", st)
	}
	_, err = retry("site.pages.dev")
	wantCode(t, "retry the pages.dev domain", err, connect.CodeNotFound)
	_, err = retry("nope.alpha.com")
	wantCode(t, "retry a missing domain", err, connect.CodeNotFound)

	// Delete with DNS cleanup: only the CNAME to the project's pages.dev goes.
	cname := f.cf.AddRecord("za1", map[string]any{"type": "CNAME", "name": "www.alpha.com", "content": "site.pages.dev", "proxied": true})
	f.cf.AddRecord("za1", map[string]any{"type": "CNAME", "name": "ok.alpha.com", "content": "other.pages.dev"})
	f.cf.AddRecord("za1", map[string]any{"type": "TXT", "name": "www.alpha.com", "content": "v=keep"})
	del := func(host string, dns bool) (*neoboxv1.DeleteCloudflarePagesDomainResponse, error) {
		return srv.DeleteCloudflarePagesDomain(ctx, &neoboxv1.DeleteCloudflarePagesDomainRequest{ConnectionId: conn, Name: "site", Hostname: host, DeleteDns: dns})
	}
	resp, err := del("www.alpha.com", true)
	if err != nil || !resp.GetResult().GetChanged() ||
		resp.GetRecord().GetStatus() != neoboxv1.CloudflareTunnelRecordStatus_CLOUDFLARE_TUNNEL_RECORD_STATUS_DELETED || resp.GetRecord().GetRecordId() != cname {
		t.Fatalf("delete with DNS = %+v, %v", resp, err)
	}
	if recs := f.cf.Records("za1"); len(recs) != 2 {
		t.Fatalf("records after cleanup = %+v", recs)
	}
	for _, rec := range f.cf.Records("za1") {
		if rec["id"] == cname {
			t.Fatalf("the CNAME is still there: %+v", rec)
		}
	}
	if st := f.cf.Project(cfAccA, "site"); contains(st.Domains, "www.alpha.com") {
		t.Fatalf("domain not removed: %v", st.Domains)
	}
	// The DNS deletion is in the DNS operation log too.
	dnsOps, err := srv.ListCloudflareDNSOperations(ctx, &neoboxv1.ListCloudflareDNSOperationsRequest{ConnectionId: conn})
	if err != nil || len(dnsOps.GetOperations()) == 0 {
		t.Fatalf("DNS operations = %+v, %v", dnsOps, err)
	}

	// A record that points elsewhere is never deleted, and does not fail the
	// removal.
	resp, err = del("ok.alpha.com", true)
	if err != nil || !resp.GetResult().GetChanged() ||
		resp.GetRecord().GetStatus() != neoboxv1.CloudflareTunnelRecordStatus_CLOUDFLARE_TUNNEL_RECORD_STATUS_KEPT || f.cf.RecordCount("za1") != 2 {
		t.Fatalf("delete over a foreign CNAME = %+v, %v", resp, err)
	}
	if st := f.cf.Project(cfAccA, "site"); contains(st.Domains, "ok.alpha.com") {
		t.Fatalf("domain not removed: %v", st.Domains)
	}

	// Without delete_dns the record stays, and no zone is reported.
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "lone", Subdomain: "lone.pages.dev", Domains: []string{"lone.pages.dev", "x.nozone.org", "y.alpha.com"}})
	f.cf.AddRecord("za1", map[string]any{"type": "CNAME", "name": "y.alpha.com", "content": "lone.pages.dev"})
	before := f.cf.RecordCount("za1")
	resp, err = srv.DeleteCloudflarePagesDomain(ctx, &neoboxv1.DeleteCloudflarePagesDomainRequest{ConnectionId: conn, Name: "lone", Hostname: "y.alpha.com"})
	if err != nil || resp.GetRecord().GetStatus() != neoboxv1.CloudflareTunnelRecordStatus_CLOUDFLARE_TUNNEL_RECORD_STATUS_NOT_REQUESTED || f.cf.RecordCount("za1") != before {
		t.Fatalf("delete without DNS = %+v, %v", resp, err)
	}
	resp, err = srv.DeleteCloudflarePagesDomain(ctx, &neoboxv1.DeleteCloudflarePagesDomainRequest{ConnectionId: conn, Name: "lone", Hostname: "x.nozone.org", DeleteDns: true})
	if err != nil || !resp.GetResult().GetChanged() ||
		resp.GetRecord().GetStatus() != neoboxv1.CloudflareTunnelRecordStatus_CLOUDFLARE_TUNNEL_RECORD_STATUS_NO_ZONE {
		t.Fatalf("delete with no zone = %+v, %v", resp, err)
	}
	if st := f.cf.Project(cfAccA, "lone"); contains(st.Domains, "x.nozone.org") {
		t.Fatalf("domain not removed: %v", st.Domains)
	}
	_, err = del("nope.alpha.com", true)
	wantCode(t, "delete a missing domain", err, connect.CodeNotFound)
}

func TestCloudflarePagesDomainDNSFailureKeepsTheRemoval(t *testing.T) {
	f, _ := pagesEnhanceFixture(t)
	// "zones-only" can read Zones and edit DNS but not read DNS records... it
	// has no Pages permission, so use a token that edits Pages but not DNS.
	f.cf.AddToken("pages-no-dns", &cftest.Token{Accounts: []string{cfAccA}, Perms: []string{
		cftest.PermZoneRead, cftest.PermPagesRead, cftest.PermPagesEdit,
	}})
	conn := f.connect(t, "u1", cfAccA, "pages-no-dns")
	ctx := asUser("u1")
	f.cf.AddRecord("za1", map[string]any{"type": "CNAME", "name": "www.alpha.com", "content": "site.pages.dev"})
	resp, err := f.srv.DeleteCloudflarePagesDomain(ctx, &neoboxv1.DeleteCloudflarePagesDomainRequest{ConnectionId: conn, Name: "site", Hostname: "www.alpha.com", DeleteDns: true})
	if err != nil || !resp.GetResult().GetChanged() ||
		resp.GetRecord().GetStatus() != neoboxv1.CloudflareTunnelRecordStatus_CLOUDFLARE_TUNNEL_RECORD_STATUS_FAILED || resp.GetRecord().GetMessage() == "" {
		t.Fatalf("delete with DNS read refused = %+v, %v", resp, err)
	}
	if f.cf.RecordCount("za1") != 1 || contains(f.cf.Project(cfAccA, "site").Domains, "www.alpha.com") {
		t.Fatal("the domain should be gone and its record untouched")
	}
}

func TestCloudflarePagesRuntimeAndBindings(t *testing.T) {
	f, conn := pagesEnhanceFixture(t)
	ctx := asUser("u1")
	srv := f.srv
	prod := neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PRODUCTION
	preview := neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_PREVIEW

	proj, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if err != nil {
		t.Fatal(err)
	}
	pr := proj.GetProductionRuntime()
	if pr.GetCompatibilityDate() != "2026-02-03" || len(pr.GetCompatibilityFlags()) != 1 || pr.GetCompatibilityFlags()[0] != "nodejs_compat" ||
		pr.FailOpen == nil || !pr.GetFailOpen() || pr.AlwaysUseLatestCompatibilityDate != nil {
		t.Fatalf("production runtime = %+v", pr)
	}
	var got []string
	for _, b := range pr.GetBindings() {
		got = append(got, b.GetType()+":"+b.GetName())
	}
	if strings.Join(got, ",") != "kv_namespace:CACHE,d1:DB,ai:AI" {
		t.Fatalf("production bindings = %v", got)
	}
	pv := proj.GetPreviewRuntime()
	if len(pv.GetBindings()) != 1 || pv.GetBindings()[0].GetType() != "service" || pv.GetBindings()[0].GetName() != "AUTH" || pv.FailOpen != nil {
		t.Fatalf("preview runtime = %+v", pv)
	}
	// Neither binding settings nor secret variables leave in the response.
	raw, _ := protojson.Marshal(proj)
	for _, leak := range []string{kvSecretID, d1SecretID, "auth-worker", "pages-secret-0042"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("the project response leaks %q: %s", leak, raw)
		}
	}

	update := func(env neoboxv1.CloudflarePagesEnvironment, m *neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest) (*neoboxv1.CloudflareChangeResult, error) {
		m.ConnectionId, m.Name, m.Environment = conn, "site", env
		r, err := srv.UpdateCloudflarePagesRuntimeConfig(ctx, m)
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	date, no := "2026-05-06", false
	flags := &neoboxv1.CloudflarePagesCompatibilityFlags{Flags: []string{" nodejs_compat ", "nodejs_als", "nodejs_als", ""}}
	r, err := update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityDate: &date, CompatibilityFlags: flags, FailOpen: &no})
	if err != nil || !r.GetChanged() || r.GetOperation().GetAction() != "update_runtime_config" || r.GetOperation().GetTarget() != "production" {
		t.Fatalf("update runtime = %+v, %v", r, err)
	}
	st := f.cf.Project(cfAccA, "site")
	rt := st.ProductionRuntime
	if rt.CompatibilityDate != date || strings.Join(rt.CompatibilityFlags, ",") != "nodejs_compat,nodejs_als" || rt.FailOpen == nil || *rt.FailOpen {
		t.Fatalf("production runtime after = %+v", rt)
	}
	// Variables are untouched (and never sent), and so is the preview.
	if st.ProductionEnv["TOKEN"].Value != "pages-secret-0042" || len(st.ProductionEnv) != 1 || st.PreviewRuntime.CompatibilityDate != "" {
		t.Fatalf("something else changed: %+v", st)
	}
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodPatch && strings.Contains(fmt.Sprint(w.Body), "env_vars") {
			t.Fatalf("a runtime update sent environment variables: %+v", w)
		}
	}
	bindingsAfter, _ := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "site"})
	if len(bindingsAfter.GetProductionRuntime().GetBindings()) != 3 {
		t.Fatalf("bindings after = %+v", bindingsAfter.GetProductionRuntime().GetBindings())
	}

	// Same values again: nothing to do, nothing logged.
	ops := len(resourceOps(t, f, conn))
	same := &neoboxv1.CloudflarePagesCompatibilityFlags{Flags: []string{"nodejs_compat", "nodejs_als"}}
	if r, err := update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityDate: &date, CompatibilityFlags: same, FailOpen: &no}); err != nil || r.GetChanged() || len(resourceOps(t, f, conn)) != ops {
		t.Fatalf("same runtime again = %+v, %v", r, err)
	}
	// An empty list clears the flags; a partial change keeps the rest.
	if r, err := update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityFlags: &neoboxv1.CloudflarePagesCompatibilityFlags{}}); err != nil || !r.GetChanged() {
		t.Fatalf("clear flags = %+v, %v", r, err)
	}
	if rt := f.cf.Project(cfAccA, "site").ProductionRuntime; len(rt.CompatibilityFlags) != 0 || rt.CompatibilityDate != date || rt.FailOpen == nil || *rt.FailOpen {
		t.Fatalf("after clearing flags = %+v", rt)
	}
	yes := true
	if r, err := update(preview, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{FailOpen: &yes}); err != nil || !r.GetChanged() {
		t.Fatalf("preview fail_open = %+v, %v", r, err)
	}
	if st := f.cf.Project(cfAccA, "site"); st.PreviewRuntime.FailOpen == nil || !*st.PreviewRuntime.FailOpen || st.ProductionRuntime.CompatibilityDate != date {
		t.Fatalf("after preview change = %+v", st)
	}

	// Input checks.
	empty := ""
	_, err = update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityDate: &empty})
	wantCode(t, "clearing the date", err, connect.CodeInvalidArgument)
	badDate := "2026-13-45"
	_, err = update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityDate: &badDate})
	wantCode(t, "bad date", err, connect.CodeInvalidArgument)
	_, err = update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityFlags: &neoboxv1.CloudflarePagesCompatibilityFlags{Flags: []string{"Bad Flag"}}})
	wantCode(t, "bad flag", err, connect.CodeInvalidArgument)
	_, err = update(prod, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{})
	wantCode(t, "empty update", err, connect.CodeInvalidArgument)
	_, err = update(neoboxv1.CloudflarePagesEnvironment_CLOUDFLARE_PAGES_ENVIRONMENT_UNSPECIFIED, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{FailOpen: &yes})
	wantCode(t, "no environment", err, connect.CodeInvalidArgument)
	_, err = srv.UpdateCloudflarePagesRuntimeConfig(ctx, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{ConnectionId: conn, Name: "nope", Environment: prod, FailOpen: &yes})
	wantCode(t, "missing project", err, connect.CodeNotFound)

	// A read-only token is refused, logged as failed.
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err = srv.UpdateCloudflarePagesRuntimeConfig(ctx, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{ConnectionId: ro, Name: "site", Environment: prod, CompatibilityDate: &date, FailOpen: &yes})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Edit") {
		t.Fatalf("runtime update without permission: %v", err)
	}
	if rt := f.cf.Project(cfAccA, "site").ProductionRuntime; rt.FailOpen == nil || *rt.FailOpen {
		t.Fatal("a refused runtime change was made")
	}

	// The log never holds a binding setting or a variable value.
	logRaw := ""
	for _, op := range resourceOps(t, f, conn) {
		b, _ := protojson.Marshal(resourceOperationToProto(op))
		logRaw += string(b)
	}
	for _, leak := range []string{kvSecretID, d1SecretID, "auth-worker", "pages-secret-0042", "env_vars"} {
		if strings.Contains(logRaw, leak) {
			t.Fatalf("the log holds %q: %s", leak, logRaw)
		}
	}
	if !strings.Contains(logRaw, "update_runtime_config") {
		t.Fatalf("no runtime operation in the log: %s", logRaw)
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
