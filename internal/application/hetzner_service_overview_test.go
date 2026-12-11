package application

import (
	"slices"
	"testing"

	"connectrpc.com/connect/v2"

	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

func TestGetHetznerOverviewAggregation(t *testing.T) {
	f := newHZFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-overview", hetznertest.RichOverviewProject())
	conn := f.createConn(t, "u1", "Overview rich", "tok-overview")

	res, err := f.srv.GetHetznerOverview(ctx, &neoboxv1.GetHetznerOverviewRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("GetHetznerOverview: %v", err)
	}

	c := res.GetCounts()
	if c.GetServers() != 2 || c.GetVolumes() != 2 || c.GetImages() != 2 || c.GetFirewalls() != 1 ||
		c.GetNetworks() != 1 || c.GetLoadBalancers() != 1 || c.GetPrimaryIps() != 3 ||
		c.GetFloatingIps() != 2 || c.GetSshKeys() != 1 {
		t.Fatalf("counts: %+v", c)
	}

	cost := res.GetCostEstimate()
	if !cost.GetComplete() {
		t.Fatalf("cost not complete: %+v issues=%v", cost, res.GetIssues())
	}
	assertCost(t, cost.GetServersEurNet(), 9.80)
	assertCost(t, cost.GetBackupsEurNet(), 0.98)
	assertCost(t, cost.GetPrimaryIpv4EurNet(), 1.00)
	assertCost(t, cost.GetVolumesEurNet(), 7.50)
	assertCost(t, cost.GetSnapshotsEurNet(), 0.12)
	assertCost(t, cost.GetLoadBalancersEurNet(), 5.83)
	assertCost(t, cost.GetFloatingIpsEurNet(), 6.00)
	assertCost(t, cost.GetTotalEurNet(), 31.23)

	kinds := make([]neoboxv1.HetznerFindingKind, 0, len(res.GetFindings()))
	for _, finding := range res.GetFindings() {
		kinds = append(kinds, finding.GetKind())
	}
	for _, want := range []neoboxv1.HetznerFindingKind{
		neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_VOLUME,
		neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_PRIMARY_IP,
		neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_FLOATING_IP,
		neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_SERVER_TRAFFIC_QUOTA_HIGH,
		neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_SERVER_POWERED_OFF,
	} {
		if !slices.Contains(kinds, want) {
			t.Fatalf("missing finding %v in %+v", want, kinds)
		}
	}
}

func TestGetHetznerOverviewPartialVolumeFailure(t *testing.T) {
	f := newHZFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-partial", hetznertest.RichOverviewProject())
	f.api.SetFail("GET", "/volumes", 20, 500, "server_error")
	conn := f.createConn(t, "u1", "Partial", "tok-partial")

	res, err := f.srv.GetHetznerOverview(ctx, &neoboxv1.GetHetznerOverviewRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("GetHetznerOverview: %v", err)
	}
	if res.GetCostEstimate().GetComplete() {
		t.Fatalf("expected incomplete cost: %+v", res.GetCostEstimate())
	}
	var volIssue bool
	for _, is := range res.GetIssues() {
		if is.GetSource() == "volumes" {
			volIssue = true
		}
	}
	if !volIssue {
		t.Fatalf("expected volumes issue, got %+v", res.GetIssues())
	}
	if res.GetCounts().GetServers() != 2 {
		t.Fatalf("expected server counts despite volume failure: %+v", res.GetCounts())
	}
}

func TestGetHetznerOverviewPricingFailure(t *testing.T) {
	f := newHZFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-price", hetznertest.RichOverviewProject())
	f.api.SetFail("GET", "/pricing", 20, 500, "server_error")
	conn := f.createConn(t, "u1", "Pricing fail", "tok-price")

	res, err := f.srv.GetHetznerOverview(ctx, &neoboxv1.GetHetznerOverviewRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("GetHetznerOverview: %v", err)
	}
	if res.GetCostEstimate().GetComplete() {
		t.Fatal("expected incomplete cost when pricing fails")
	}
}

func TestGetHetznerOverviewUnauthorized(t *testing.T) {
	f := newHZFixture(t)
	ctx := asUser("u1")
	conn := f.createConn(t, "u1", "Auth", "tok-live")
	f.api.RevokeToken("tok-live")
	_, err := f.srv.GetHetznerOverview(ctx, &neoboxv1.GetHetznerOverviewRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("401 should be FailedPrecondition: %v", err)
	}
}

func TestGetHetznerOverviewCrossUserNotFound(t *testing.T) {
	f := newHZFixture(t)
	conn := f.createConn(t, "u1", "Mine", "tok-live")
	_, err := f.srv.GetHetznerOverview(asUser("u2"), &neoboxv1.GetHetznerOverviewRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user: %v", err)
	}
}

func assertCost(t *testing.T, got, want float64) {
	t.Helper()
	const eps = 0.01
	if got-want > eps || want-got > eps {
		t.Fatalf("cost %v want %v", got, want)
	}
}
