package application

import (
	"fmt"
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
	analyticsToken = "web-analytics-TOKEN-7788"
	analyticsTag   = "beacon-tag-1234"
)

// metaFixture is a Git project that Wrangler manages, with Web Analytics
// (tag and secret token), a build image version and Functions placement.
func metaFixture(t *testing.T) (*cfFixture, string) {
	f := newCFFixture(t)
	yes, no := true, false
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "wrangled", Subdomain: "wrangled.pages.dev", Domains: []string{"wrangled.pages.dev"}, ProductionBranch: "main",
		Repo: "acme/site", BuildCommand: "npm run build", DestinationDir: "dist",
		UsesFunctions: &yes, BuildImageMajorVersion: 3,
		WebAnalyticsTag: analyticsTag, WebAnalyticsToken: analyticsToken, WranglerConfigHash: "hash-abc",
		ProductionRuntime: cftest.PagesRuntime{
			CompatibilityDate: "2026-02-03", AlwaysUseLatest: &no, PlacementMode: "smart", UsageModel: "standard",
			Bindings: map[string]map[string]map[string]any{"kv_namespaces": {"CACHE": {"namespace_id": kvSecretID}}},
		},
		PreviewRuntime: cftest.PagesRuntime{UsageModel: "bundled"},
		ProductionEnv:  map[string]cftest.EnvVar{"TOKEN": {Type: "secret_text", Value: "pages-secret-0042"}},
	})
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "plain", Subdomain: "plain.pages.dev", Domains: []string{"plain.pages.dev"}, ProductionBranch: "main"})
	return f, f.connect(t, "u1", cfAccA, "full")
}

func TestCloudflarePagesProjectMetadataAndWrangler(t *testing.T) {
	f, conn := metaFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	got, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "wrangled"})
	if err != nil {
		t.Fatal(err)
	}
	if !got.GetUsesFunctions() || got.GetBuildImageMajorVersion() != 3 || !got.GetWebAnalyticsEnabled() ||
		got.GetWebAnalyticsTag() != analyticsTag || !got.GetWranglerManaged() {
		t.Fatalf("metadata = %+v", got)
	}
	pr, pv := got.GetProductionRuntime(), got.GetPreviewRuntime()
	if pr.GetPlacementMode() != "smart" || pr.GetUsageModel() != "standard" || pr.AlwaysUseLatestCompatibilityDate == nil || pr.GetAlwaysUseLatestCompatibilityDate() ||
		pv.GetPlacementMode() != "" || pv.GetUsageModel() != "bundled" || pv.AlwaysUseLatestCompatibilityDate != nil {
		t.Fatalf("runtime metadata: production %+v, preview %+v", pr, pv)
	}
	// Neither the Web Analytics token, the Wrangler hash, binding settings
	// nor a secret value leave in the response.
	raw, _ := protojson.Marshal(got)
	noneOf(t, "the project response", raw, analyticsToken, "hash-abc", kvSecretID, "pages-secret-0042")

	// A project with none of it says so.
	plain, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "plain"})
	if err != nil || plain.GetUsesFunctions() || plain.GetBuildImageMajorVersion() != 0 || plain.GetWebAnalyticsEnabled() ||
		plain.GetWebAnalyticsTag() != "" || plain.GetWranglerManaged() || plain.GetProductionRuntime().GetPlacementMode() != "" {
		t.Fatalf("plain project = %+v, %v", plain, err)
	}

	// Changing build settings sends only the editable ones: the read-only
	// build image and Web Analytics values (token included) are not sent
	// back, and the log never holds them.
	cmd := "npm run build:prod"
	if _, err := srv.UpdateCloudflarePagesProject(ctx, &neoboxv1.UpdateCloudflarePagesProjectRequest{ConnectionId: conn, Name: "wrangled", BuildCommand: &cmd}); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodPatch {
			sent, _ = w.Body["build_config"].(map[string]any)
		}
	}
	if sent["build_command"] != cmd || sent["destination_dir"] != "dist" {
		t.Fatalf("sent build_config = %#v", sent)
	}
	for k := range sent {
		if strings.Contains(k, "web_analytics") || strings.Contains(k, "build_image") {
			t.Fatalf("read-only metadata sent back: %#v", sent)
		}
	}
	logRaw := ""
	for _, op := range resourceOps(t, f, conn) {
		b, _ := protojson.Marshal(resourceOperationToProto(op))
		logRaw += string(b)
	}
	noneOf(t, "the log", []byte(logRaw), analyticsToken, analyticsTag, "hash-abc")
}

func TestCloudflarePagesRuntimeAlwaysLatestAndSmartPlacement(t *testing.T) {
	f, conn := metaFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	update := func(env neoboxv1.CloudflarePagesEnvironment, m *neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest) (*neoboxv1.CloudflareChangeResult, error) {
		m.ConnectionId, m.Name, m.Environment = conn, "wrangled", env
		r, err := srv.UpdateCloudflarePagesRuntimeConfig(ctx, m)
		if err != nil {
			return nil, err
		}
		return r.GetResult(), nil
	}
	yes, off, smart := true, "off", "smart"

	// Turn "always latest" on and Smart Placement off, in production.
	r, err := update(envProd, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{AlwaysUseLatestCompatibilityDate: &yes, PlacementMode: &off})
	if err != nil || !r.GetChanged() || r.GetOperation().GetAction() != "update_runtime_config" || r.GetOperation().GetTarget() != "production" {
		t.Fatalf("update = %+v, %v", r, err)
	}
	st := f.cf.Project(cfAccA, "wrangled")
	rt := st.ProductionRuntime
	if rt.AlwaysUseLatest == nil || !*rt.AlwaysUseLatest || rt.PlacementMode != "off" || rt.CompatibilityDate != "2026-02-03" || rt.UsageModel != "standard" {
		t.Fatalf("production runtime after = %+v", rt)
	}
	// Variables and bindings were not sent, and are untouched.
	if st.ProductionEnv["TOKEN"].Value != "pages-secret-0042" || len(rt.Bindings["kv_namespaces"]) != 1 {
		t.Fatalf("something else changed: %+v", st)
	}
	var sent map[string]any
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodPatch {
			sent = w.Body["deployment_configs"].(map[string]any)["production"].(map[string]any)
		}
	}
	for _, k := range []string{"env_vars", "kv_namespaces", "usage_model"} {
		if _, has := sent[k]; has {
			t.Fatalf("a runtime update sent %s: %#v", k, sent)
		}
	}
	if pl, _ := sent["placement"].(map[string]any); pl["mode"] != "off" || sent["always_use_latest_compatibility_date"] != true {
		t.Fatalf("sent runtime = %#v", sent)
	}
	got, _ := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "wrangled"})
	if p := got.GetProductionRuntime(); p.GetPlacementMode() != "" || !p.GetAlwaysUseLatestCompatibilityDate() {
		t.Fatalf("read after = %+v", p)
	}
	op := lastOp(t, f, conn)
	if op.Before["placement_mode"] != "smart" || op.Requested["placement_mode"] != "" ||
		op.Before["always_use_latest_compatibility_date"] != false || op.Requested["always_use_latest_compatibility_date"] != true {
		t.Fatalf("operation = before %v, requested %v", op.Before, op.Requested)
	}

	// The same again, and "" for "off": nothing to do, nothing logged.
	ops := len(resourceOps(t, f, conn))
	empty := ""
	for _, pm := range []*string{&off, &empty} {
		if r, err := update(envProd, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{AlwaysUseLatestCompatibilityDate: &yes, PlacementMode: pm}); err != nil || r.GetChanged() {
			t.Fatalf("same runtime again = %+v, %v", r, err)
		}
	}
	// Preview has no placement: "off" is already so; "smart" turns it on.
	if r, err := update(envPreview, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{PlacementMode: &off}); err != nil || r.GetChanged() {
		t.Fatalf("preview off = %+v, %v", r, err)
	}
	if n := len(resourceOps(t, f, conn)); n != ops {
		t.Fatalf("no-ops were logged: %d operations, was %d", n, ops)
	}
	if r, err := update(envPreview, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{PlacementMode: &smart}); err != nil || !r.GetChanged() {
		t.Fatalf("preview smart = %+v, %v", r, err)
	}
	if st := f.cf.Project(cfAccA, "wrangled"); st.PreviewRuntime.PlacementMode != "smart" || st.PreviewRuntime.AlwaysUseLatest != nil || st.ProductionRuntime.PlacementMode != "off" {
		t.Fatalf("after preview change = %+v / %+v", st.PreviewRuntime, st.ProductionRuntime)
	}
	// Changing another setting keeps Smart Placement on.
	date := "2026-06-07"
	if _, err := update(envPreview, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{CompatibilityDate: &date}); err != nil {
		t.Fatal(err)
	}
	if st := f.cf.Project(cfAccA, "wrangled"); st.PreviewRuntime.PlacementMode != "smart" || st.PreviewRuntime.CompatibilityDate != date {
		t.Fatalf("preview after date change = %+v", st.PreviewRuntime)
	}

	// Other placement values are refused before anything is sent.
	writes := len(f.cf.Writes())
	for _, bad := range []string{"fast", "Smart Placement", "on"} {
		bad := bad
		_, err := update(envProd, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{PlacementMode: &bad})
		wantCode(t, "placement "+bad, err, connect.CodeInvalidArgument)
	}
	if len(f.cf.Writes()) != writes {
		t.Fatal("an invalid placement mode was sent")
	}
	// "SMART " is accepted as smart.
	loud := " SMART "
	if r, err := update(envProd, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{PlacementMode: &loud}); err != nil || !r.GetChanged() {
		t.Fatalf("SMART = %+v, %v", r, err)
	}
	if f.cf.Project(cfAccA, "wrangled").ProductionRuntime.PlacementMode != "smart" {
		t.Fatal("SMART was not stored as smart")
	}
}

// --- Prune ---

// pruneFixture is a project with production and preview deployments of
// every state. Added oldest first; the listing is newest first:
//
//	preview:    prev-7 ok, prev-6 building, prev-5 ok, prev-4 skipped,
//	            prev-3 canceled, prev-2 failed, prev-1 ok
//	production: prod-live ok (serving traffic), prod-fail failed, prod-old ok
func pruneFixture(t *testing.T, tweak func(id string, d *cftest.PagesDeployment)) (*cfFixture, string) {
	f := newCFFixture(t)
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev"}, ProductionBranch: "main"})
	for _, d := range []cftest.PagesDeployment{
		{ID: "prod-old", Environment: "production", Branch: "main"},
		{ID: "prod-fail", Environment: "production", Branch: "main", Status: "failure"},
		{ID: "prev-1", Environment: "preview", Branch: "a"},
		{ID: "prev-2", Environment: "preview", Branch: "b", Status: "failure"},
		{ID: "prev-3", Environment: "preview", Branch: "c", Status: "canceled"},
		{ID: "prev-4", Environment: "preview", Branch: "d", Status: "skipped", Skipped: true},
		{ID: "prev-5", Environment: "preview", Branch: "e"},
		{ID: "prev-6", Environment: "preview", Branch: "f", Status: "active"},
		{ID: "prod-live", Environment: "production", Branch: "main"},
		{ID: "prev-7", Environment: "preview", Branch: "g"},
	} {
		d := d
		if tweak != nil {
			tweak(d.ID, &d)
		}
		f.cf.AddDeployment(cfAccA, "site", &d)
	}
	return f, f.connect(t, "u1", cfAccA, "full")
}

func prune(f *cfFixture, conn string, m *neoboxv1.PruneCloudflarePagesDeploymentsRequest) (*neoboxv1.PruneCloudflarePagesDeploymentsResponse, error) {
	m.ConnectionId = conn
	if m.Name == "" {
		m.Name = "site"
	}
	return f.srv.PruneCloudflarePagesDeployments(asUser("u1"), m)
}

func candidateIDs(r *neoboxv1.PruneCloudflarePagesDeploymentsResponse) []string {
	var out []string
	for _, c := range r.GetCandidates() {
		out = append(out, c.GetId())
	}
	return out
}

func deleteRequests(f *cfFixture) []string {
	var out []string
	for _, w := range f.cf.Writes() {
		if w.Method == http.MethodDelete {
			out = append(out, w.Path+"?"+w.Query)
		}
	}
	return out
}

func TestCloudflarePagesPruneDryRunHasNoSideEffects(t *testing.T) {
	f, conn := pruneFixture(t, nil)
	before := f.cf.Project(cfAccA, "site").DeploymentIDs

	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 2, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	// Newest first: prev-7 and the building prev-6 are the newest two.
	if got := candidateIDs(r); !reflect.DeepEqual(got, []string{"prev-5", "prev-4", "prev-3", "prev-2", "prev-1"}) {
		t.Fatalf("candidates = %v", got)
	}
	if r.GetApplied() || r.GetResult() != nil || len(r.GetDeletedIds()) != 0 || r.GetScannedCount() != 7 || r.GetTruncated() ||
		r.GetSkippedKeptCount() != 2 || r.GetSkippedLiveCount() != 0 || r.GetSkippedNotMatchingCount() != 0 || r.GetSkippedOverLimitCount() != 0 {
		t.Fatalf("dry run = %+v", r)
	}
	c := r.GetCandidates()[1]
	if c.GetShortId() == "" || c.GetEnvironment() != envPreview || c.GetBranch() != "d" || c.GetStageStatus() != "skipped" || c.GetCreatedAt() == nil {
		t.Fatalf("candidate = %+v", c)
	}
	// Nothing was sent, deleted or logged.
	if w := f.cf.Writes(); len(w) != 0 {
		t.Fatalf("a dry run wrote: %+v", w)
	}
	if ops := resourceOps(t, f, conn); len(ops) != 0 {
		t.Fatalf("a dry run was logged: %+v", ops)
	}
	if after := f.cf.Project(cfAccA, "site").DeploymentIDs; !reflect.DeepEqual(after, before) {
		t.Fatalf("deployments changed: %v", after)
	}

	// A token that may only read can still preview.
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	if r, err := prune(f, ro, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, DryRun: true}); err != nil || len(r.GetCandidates()) == 0 {
		t.Fatalf("read-only dry run = %+v, %v", r, err)
	}
}

func TestCloudflarePagesPruneFiltersAndLimits(t *testing.T) {
	f, conn := pruneFixture(t, nil)
	dry := func(m *neoboxv1.PruneCloudflarePagesDeploymentsRequest) *neoboxv1.PruneCloudflarePagesDeploymentsResponse {
		t.Helper()
		m.DryRun = true
		r, err := prune(f, conn, m)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// Only failed, canceled or skipped builds; the rest is "not matching".
	r := dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, OnlyFailedOrCanceled: true})
	if got := candidateIDs(r); !reflect.DeepEqual(got, []string{"prev-4", "prev-3", "prev-2"}) || r.GetSkippedNotMatchingCount() != 3 || r.GetSkippedInProgressCount() != 1 {
		t.Fatalf("only failed: %v, %+v", candidateIDs(r), r)
	}

	// keep_latest counts the newest of each environment, whatever its state.
	r = dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 6, OnlyFailedOrCanceled: true})
	if got := candidateIDs(r); len(got) != 0 || r.GetSkippedNotMatchingCount() != 1 {
		t.Fatalf("keep 6 only failed: %v, %+v", got, r)
	}
	r = dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 6})
	if got := candidateIDs(r); !reflect.DeepEqual(got, []string{"prev-1"}) || r.GetSkippedKeptCount() != 6 {
		t.Fatalf("keep 6: %v, %+v", got, r)
	}
	r = dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 100})
	if len(r.GetCandidates()) != 0 || r.GetSkippedKeptCount() != 7 {
		t.Fatalf("keep all: %+v", r)
	}

	// max_delete takes the oldest and reports the rest.
	r = dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 2, MaxDelete: 2})
	if got := candidateIDs(r); !reflect.DeepEqual(got, []string{"prev-2", "prev-1"}) || r.GetSkippedOverLimitCount() != 3 {
		t.Fatalf("max 2: %v, %+v", got, r)
	}

	// Both environments: per-environment keep, the live deployment is
	// protected and a running build is never a candidate.
	r = dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{KeepLatest: 1})
	if got := candidateIDs(r); !reflect.DeepEqual(got, []string{"prev-5", "prev-4", "prev-3", "prev-2", "prev-1", "prod-fail", "prod-old"}) {
		t.Fatalf("both: %v", got)
	}
	if r.GetSkippedLiveCount() != 1 || r.GetSkippedInProgressCount() != 1 || r.GetSkippedKeptCount() != 1 {
		t.Fatalf("both skipped: %+v", r)
	}
	for _, id := range candidateIDs(r) {
		if id == "prod-live" || id == "prev-6" {
			t.Fatalf("%s must not be a candidate", id)
		}
	}

	// The default limit is 20; more than 50 and negative values are refused.
	if r := dry(&neoboxv1.PruneCloudflarePagesDeploymentsRequest{}); len(r.GetCandidates()) != 8 {
		t.Fatalf("defaults: %v", candidateIDs(r))
	}
	for name, m := range map[string]*neoboxv1.PruneCloudflarePagesDeploymentsRequest{
		"max 51":        {MaxDelete: 51},
		"max negative":  {MaxDelete: -1},
		"keep negative": {KeepLatest: -1},
		"bad env":       {Environment: neoboxv1.CloudflarePagesEnvironment(9)},
	} {
		m.DryRun = true
		_, err := prune(f, conn, m)
		wantCode(t, name, err, connect.CodeInvalidArgument)
	}
	if _, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Name: "nope", DryRun: true}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("missing project: %v", err)
	}
	if len(f.cf.Writes()) != 0 {
		t.Fatalf("something was written: %+v", f.cf.Writes())
	}
}

func TestCloudflarePagesPruneNeverDeletesTheLiveDeployment(t *testing.T) {
	f, conn := pruneFixture(t, nil)
	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envProd})
	if err != nil || !r.GetApplied() || !r.GetResult().GetChanged() {
		t.Fatalf("prune production = %+v, %v", r, err)
	}
	if !reflect.DeepEqual(r.GetDeletedIds(), []string{"prod-fail", "prod-old"}) || r.GetSkippedLiveCount() != 1 {
		t.Fatalf("production prune = %+v", r)
	}
	st := f.cf.Project(cfAccA, "site")
	if !contains(st.DeploymentIDs, "prod-live") || contains(st.DeploymentIDs, "prod-old") || st.CanonicalID != "prod-live" {
		t.Fatalf("deployments = %v (live %s)", st.DeploymentIDs, st.CanonicalID)
	}
	// Delete was never asked for the live deployment, and never forced.
	for _, d := range deleteRequests(f) {
		if strings.Contains(d, "prod-live") || strings.Contains(d, "force") {
			t.Fatalf("unsafe delete request %s", d)
		}
	}

	// Rolling back makes another deployment live: that one is protected now.
	f2, conn2 := pruneFixture(t, nil)
	if _, err := f2.srv.RollbackCloudflarePagesDeployment(asUser("u1"), &neoboxv1.RollbackCloudflarePagesDeploymentRequest{ConnectionId: conn2, Name: "site", DeploymentId: "prod-old"}); err != nil {
		t.Fatal(err)
	}
	r, err = prune(f2, conn2, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envProd})
	if err != nil || !reflect.DeepEqual(r.GetDeletedIds(), []string{"prod-live", "prod-fail"}) || r.GetSkippedLiveCount() != 1 {
		t.Fatalf("prune after rollback = %+v, %v", r, err)
	}
	if st := f2.cf.Project(cfAccA, "site"); !contains(st.DeploymentIDs, "prod-old") {
		t.Fatalf("the live deployment was deleted: %v", st.DeploymentIDs)
	}
}

func TestCloudflarePagesPruneRefusesWhenTheProjectCannotBeRead(t *testing.T) {
	f, conn := pruneFixture(t, nil)
	// The project read fails: nothing may be deleted blindly.
	f.cf.Intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pages/projects/site") {
			cftest.Fail(w, http.StatusInternalServerError, 10000, "boom")
			return true
		}
		return false
	}
	_, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{})
	if err == nil {
		t.Fatal("prune succeeded although the project could not be read")
	}
	if got := deleteRequests(f); len(got) != 0 {
		t.Fatalf("deleted blindly: %v", got)
	}
	if ops := resourceOps(t, f, conn); len(ops) != 0 {
		t.Fatalf("logged: %+v", ops)
	}
}

func TestCloudflarePagesPruneDeletesAndLogsOneSummary(t *testing.T) {
	f, conn := pruneFixture(t, nil)
	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 2, OnlyFailedOrCanceled: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"prev-4", "prev-3", "prev-2"}
	if !r.GetApplied() || !r.GetResult().GetChanged() || !reflect.DeepEqual(candidateIDs(r), want) ||
		!reflect.DeepEqual(r.GetDeletedIds(), want) || len(r.GetFailures()) != 0 {
		t.Fatalf("prune = %+v", r)
	}
	st := f.cf.Project(cfAccA, "site")
	if !reflect.DeepEqual(st.DeploymentIDs, []string{"prod-old", "prod-fail", "prev-1", "prev-5", "prev-6", "prod-live", "prev-7"}) {
		t.Fatalf("deployments left = %v", st.DeploymentIDs)
	}
	if got := deleteRequests(f); len(got) != 3 || strings.Contains(strings.Join(got, ","), "force") {
		t.Fatalf("delete requests = %v", got)
	}

	// One summary operation, with the filters and the IDs.
	ops := resourceOps(t, f, conn)
	if len(ops) != 1 {
		t.Fatalf("operations = %d, want one summary", len(ops))
	}
	op := ops[0]
	if op.Kind != cfrepo.KindPages || op.Action != "prune_deployments" || op.Resource != "site" || op.Target != "preview" ||
		op.Status != cfrepo.StatusSucceeded {
		t.Fatalf("operation = %+v", op)
	}
	if op.Requested["environment"] != "preview" || op.Requested["only_failed_or_canceled"] != true || op.Requested["keep_latest"] != float64(2) && op.Requested["keep_latest"] != 2 {
		t.Fatalf("requested = %#v", op.Requested)
	}
	if fmt.Sprint(op.Requested["deployment_ids"]) != "[prev-4 prev-3 prev-2]" || fmt.Sprint(op.After["deleted_ids"]) != "[prev-4 prev-3 prev-2]" ||
		fmt.Sprint(op.After["deleted"]) != "3" || fmt.Sprint(op.After["failed"]) != "0" || fmt.Sprint(op.Requested["skipped_not_matching"]) != "2" {
		t.Fatalf("operation details: requested %#v, after %#v", op.Requested, op.After)
	}

	// Nothing left to prune: no change, no new log entry, no write.
	writes := len(f.cf.Writes())
	r, err = prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, KeepLatest: 2, OnlyFailedOrCanceled: true})
	if err != nil || r.GetApplied() || r.GetResult() != nil || len(r.GetCandidates()) != 0 {
		t.Fatalf("second prune = %+v, %v", r, err)
	}
	if len(f.cf.Writes()) != writes || len(resourceOps(t, f, conn)) != 1 {
		t.Fatal("a prune with nothing to delete wrote or logged")
	}
}

func TestCloudflarePagesPrunePartialFailure(t *testing.T) {
	f, conn := pruneFixture(t, func(id string, d *cftest.PagesDeployment) {
		if id == "prev-3" {
			d.DeleteStatus = http.StatusBadRequest
		}
	})
	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, OnlyFailedOrCanceled: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.GetApplied() || !reflect.DeepEqual(r.GetDeletedIds(), []string{"prev-4", "prev-2"}) || len(r.GetFailures()) != 1 ||
		r.GetFailures()[0].GetId() != "prev-3" || r.GetFailures()[0].GetError() == "" || !r.GetResult().GetChanged() {
		t.Fatalf("partial prune = %+v", r)
	}
	// The one that failed did not stop the later ones, and was not retried.
	if got := deleteRequests(f); len(got) != 3 {
		t.Fatalf("delete requests = %v", got)
	}
	if st := f.cf.Project(cfAccA, "site"); !contains(st.DeploymentIDs, "prev-3") || contains(st.DeploymentIDs, "prev-2") {
		t.Fatalf("deployments = %v", st.DeploymentIDs)
	}
	op := lastOp(t, f, conn)
	if op.Status != cfrepo.StatusSucceeded || fmt.Sprint(op.After["deleted"]) != "2" || fmt.Sprint(op.After["failed_ids"]) != "[prev-3]" {
		t.Fatalf("operation = %+v", op)
	}
}

func TestCloudflarePagesPruneEveryDeleteFailing(t *testing.T) {
	f, conn := pruneFixture(t, func(id string, d *cftest.PagesDeployment) {
		if strings.HasPrefix(id, "prev-") {
			d.DeleteStatus = http.StatusBadRequest
		}
	})
	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview, OnlyFailedOrCanceled: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.GetApplied() || len(r.GetDeletedIds()) != 0 || len(r.GetFailures()) != 3 || r.GetResult() != nil {
		t.Fatalf("all failed = %+v", r)
	}
	if op := lastOp(t, f, conn); op.Status != cfrepo.StatusFailed || op.Action != "prune_deployments" {
		t.Fatalf("operation = %+v", op)
	}
}

func TestCloudflarePagesPruneNeedsPagesEdit(t *testing.T) {
	f, _ := pruneFixture(t, nil)
	ro := f.connect(t, "u1", cfAccA, "manage-read")
	_, err := prune(f, ro, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{Environment: envPreview})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Cloudflare Pages Edit") {
		t.Fatalf("prune without permission: %v", err)
	}
	if st := f.cf.Project(cfAccA, "site"); len(st.DeploymentIDs) != 10 {
		t.Fatalf("a refused prune deleted: %v", st.DeploymentIDs)
	}
	if got := deleteRequests(f); len(got) != 1 {
		t.Fatalf("the prune kept deleting after a permission error: %v", got)
	}
	if op := lastOp(t, f, ro); op.Status != cfrepo.StatusFailed {
		t.Fatalf("operation = %+v", op)
	}
}

func TestCloudflarePagesPruneScansAtMostFivePages(t *testing.T) {
	bulk := func(t *testing.T, n int) (*cfFixture, string) {
		f := newCFFixture(t)
		f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "site", Subdomain: "site.pages.dev", Domains: []string{"site.pages.dev"}, ProductionBranch: "main"})
		for i := 1; i <= n; i++ { // oldest first: pv-001 is the oldest
			f.cf.AddDeployment(cfAccA, "site", &cftest.PagesDeployment{ID: fmt.Sprintf("pv-%03d", i), Environment: "preview", Branch: "x"})
		}
		return f, f.connect(t, "u1", cfAccA, "full")
	}
	listCalls := func(f *cfFixture) int {
		n := 0
		for _, r := range f.cf.Requests() {
			if r.Method == http.MethodGet && strings.HasSuffix(r.Path, "/deployments") {
				n++
			}
		}
		return n
	}

	// 130 deployments: only the newest 125 are looked at.
	f, conn := bulk(t, 130)
	r, err := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{MaxDelete: 50, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.GetTruncated() || r.GetScannedCount() != 125 || len(r.GetCandidates()) != 50 || r.GetSkippedOverLimitCount() != 75 || listCalls(f) != 5 {
		t.Fatalf("130 deployments: truncated %v, scanned %d, candidates %d, over limit %d, list calls %d",
			r.GetTruncated(), r.GetScannedCount(), len(r.GetCandidates()), r.GetSkippedOverLimitCount(), listCalls(f))
	}
	// The oldest of the scanned go; the five never looked at stay out.
	ids := candidateIDs(r)
	if ids[0] != "pv-055" || ids[len(ids)-1] != "pv-006" {
		t.Fatalf("candidates = %v ... %v", ids[0], ids[len(ids)-1])
	}
	for _, id := range ids {
		if id < "pv-006" {
			t.Fatalf("%s was never scanned", id)
		}
	}

	// Exactly 125: nothing is left out. 40: two pages are enough.
	f, conn = bulk(t, 125)
	if r, _ := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{DryRun: true}); r.GetTruncated() || r.GetScannedCount() != 125 {
		t.Fatalf("125 deployments: %+v", r)
	}
	f, conn = bulk(t, 40)
	if r, _ := prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{DryRun: true}); r.GetTruncated() || r.GetScannedCount() != 40 || listCalls(f) != 2 {
		t.Fatalf("40 deployments: %+v (list calls %d)", r, listCalls(f))
	}

	// A real prune of 130 deletes at most 50, oldest scanned first.
	f, conn = bulk(t, 130)
	r, err = prune(f, conn, &neoboxv1.PruneCloudflarePagesDeploymentsRequest{MaxDelete: 50})
	if err != nil || len(r.GetDeletedIds()) != 50 || !r.GetTruncated() {
		t.Fatalf("real prune = %+v, %v", r, err)
	}
	if st := f.cf.Project(cfAccA, "site"); len(st.DeploymentIDs) != 80 || !contains(st.DeploymentIDs, "pv-001") || contains(st.DeploymentIDs, "pv-006") {
		t.Fatalf("deployments left = %d", len(st.DeploymentIDs))
	}
}

// envMetaFixture is a project as Cloudflare really reports it: the Wrangler
// hash and the build image version sit in deployment_configs, and
// uses_functions only on the canonical deployment.
func envMetaFixture(t *testing.T) (*cfFixture, string) {
	f := newCFFixture(t)
	yes := true
	f.cf.AddProject(cfAccA, &cftest.PagesProject{
		Name: "real", Subdomain: "real.pages.dev", Domains: []string{"real.pages.dev"}, ProductionBranch: "main",
		Repo: "acme/site", BuildCommand: "npm run build", DestinationDir: "dist",
		CanonicalUsesFunctions: &yes,
		ProductionRuntime:      cftest.PagesRuntime{CompatibilityDate: "2026-02-03", BuildImageMajorVersion: 3},
		PreviewRuntime:         cftest.PagesRuntime{WranglerConfigHash: "env-hash-9f3a", BuildImageMajorVersion: 2},
	})
	return f, f.connect(t, "u1", cfAccA, "full")
}

func TestCloudflarePagesMetadataFromDeploymentConfigs(t *testing.T) {
	f, conn := envMetaFixture(t)
	ctx := asUser("u1")
	srv := f.srv

	got, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "real"})
	if err != nil {
		t.Fatal(err)
	}
	// The preview environment's hash makes it Wrangler managed; the
	// production environment's version is the first one found; the canonical
	// deployment says it uses Functions.
	if !got.GetWranglerManaged() || got.GetBuildImageMajorVersion() != 3 || !got.GetUsesFunctions() {
		t.Fatalf("metadata = managed %v, image %d, functions %v", got.GetWranglerManaged(), got.GetBuildImageMajorVersion(), got.GetUsesFunctions())
	}
	raw, _ := protojson.Marshal(got)
	noneOf(t, "the project response", raw, "env-hash-9f3a")

	// A project that has none of it, in any place, says so.
	f.cf.AddProject(cfAccA, &cftest.PagesProject{Name: "bare", Subdomain: "bare.pages.dev", Domains: []string{"bare.pages.dev"}, ProductionBranch: "main"})
	bare, err := srv.GetCloudflarePagesProject(ctx, &neoboxv1.GetCloudflarePagesProjectRequest{ConnectionId: conn, Name: "bare"})
	if err != nil || bare.GetWranglerManaged() || bare.GetBuildImageMajorVersion() != 0 || bare.GetUsesFunctions() {
		t.Fatalf("bare project = %+v, %v", bare, err)
	}

	// Neither a project update nor a runtime update sends the hash or the
	// version back, whichever place they came from, and the log never holds
	// the hash.
	cmd := "npm run build:prod"
	if _, err := srv.UpdateCloudflarePagesProject(ctx, &neoboxv1.UpdateCloudflarePagesProjectRequest{ConnectionId: conn, Name: "real", BuildCommand: &cmd}); err != nil {
		t.Fatal(err)
	}
	yes, smart := true, "smart"
	for _, env := range []neoboxv1.CloudflarePagesEnvironment{envProd, envPreview} {
		if r, err := srv.UpdateCloudflarePagesRuntimeConfig(ctx, &neoboxv1.UpdateCloudflarePagesRuntimeConfigRequest{
			ConnectionId: conn, Name: "real", Environment: env, AlwaysUseLatestCompatibilityDate: &yes, PlacementMode: &smart,
		}); err != nil || !r.GetResult().GetChanged() {
			t.Fatalf("runtime update %v = %+v, %v", env, r, err)
		}
	}
	patches := 0
	for _, w := range f.cf.Writes() {
		if w.Method != http.MethodPatch {
			continue
		}
		patches++
		body := fmt.Sprint(w.Body)
		for _, banned := range []string{"wrangler_config_hash", "build_image_major_version", "env-hash-9f3a"} {
			if strings.Contains(body, banned) {
				t.Fatalf("a PATCH sent %q: %s", banned, body)
			}
		}
	}
	if patches != 3 {
		t.Fatalf("patches = %d, want 3", patches)
	}
	// What Cloudflare reports is unchanged, and the log has no hash.
	st := f.cf.Project(cfAccA, "real")
	if st.PreviewRuntime.WranglerConfigHash != "env-hash-9f3a" || st.ProductionRuntime.BuildImageMajorVersion != 3 || st.PreviewRuntime.BuildImageMajorVersion != 2 {
		t.Fatalf("metadata changed: %+v / %+v", st.ProductionRuntime, st.PreviewRuntime)
	}
	logRaw := ""
	for _, op := range resourceOps(t, f, conn) {
		b, _ := protojson.Marshal(resourceOperationToProto(op))
		logRaw += string(b)
	}
	noneOf(t, "the log", []byte(logRaw), "env-hash-9f3a", "wrangler_config_hash", "build_image_major_version")
}
