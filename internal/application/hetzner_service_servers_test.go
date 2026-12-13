package application

import (
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/time/rate"

	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	connmemory "go.orx.me/apps/neo-box/internal/repo/connection/memory"
	hzmemory "go.orx.me/apps/neo-box/internal/repo/hetzner/memory"
	"go.orx.me/apps/neo-box/internal/secretbox"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

type hzServersFixture struct {
	*hzFixture
	now time.Time
}

func newHZServersFixture(t *testing.T) (*hzServersFixture, *neoboxv1.Connection) {
	t.Helper()
	now := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	api := hetznertest.New()
	t.Cleanup(api.Close)
	demo := hetznertest.DemoComputeServer()
	api.AddToken("tok-live", &hetznertest.Project{
		SSHKeys:        []hetznertest.SSHKey{{ID: 42, Name: "deploy", Fingerprint: "aa:bb", PublicKey: "ssh-rsa AAA"}},
		ComputeServers: append([]hetznertest.ComputeServer{demo}, hetznertest.PaginatedServerSet(55)...),
	})
	api.AddToken("tok-empty", &hetznertest.Project{ComputeServers: nil})

	cipher, _ := secretbox.NewCipher("0123456789abcdef0123456789abcdef")
	conns := connmemory.New()
	svc := connection.NewService(conns, cipher)
	m := hetzneracct.New(hetzneracct.Config{
		Endpoint:     api.URL(),
		RetryBackoff: func(int) time.Duration { return time.Millisecond },
		Limiter:      func() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) },
		Now:          func() time.Time { return now },
	}, hzmemory.New(), svc)
	svc.Register(m.ConnectionProvider())

	f := &hzFixture{api: api, conns: conns, svc: svc, connSrv: NewConnectionServiceServer(), srv: NewHetznerServiceServer()}
	f.connSrv.SetService(svc)
	f.srv.SetDeps(m, svc)
	conn := f.createConn(t, "u1", "Hetzner Main", "tok-live")
	return &hzServersFixture{hzFixture: f, now: now}, conn
}

func TestHetznerListServersPaginationAndMapping(t *testing.T) {
	f, conn := newHZServersFixture(t)
	ctx := asUser("u1")

	resp, err := f.srv.ListHetznerServers(ctx, &neoboxv1.ListHetznerServersRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("ListHetznerServers: %v", err)
	}
	if len(resp.GetServers()) != 56 {
		t.Fatalf("expected 56 servers across pages, got %d", len(resp.GetServers()))
	}
	var web *neoboxv1.HetznerServerSummary
	for _, s := range resp.GetServers() {
		if s.GetId() == "101" {
			web = s
			break
		}
	}
	if web == nil {
		t.Fatal("demo server 101 missing")
	}
	if web.GetStatus() != "running" || web.GetLocation() != "fsn1" || web.GetDatacenter() != "fsn1-dc14" {
		t.Fatalf("location mapping: %+v", web)
	}
	if web.GetIpv4() != "203.0.113.10" || web.GetIpv6() != "2001:db8::10" || len(web.GetPrivateIps()) != 1 { // ipv6 host from /64 CIDR
		t.Fatalf("ips: %+v", web)
	}
	if !web.GetBackupEnabled() || web.GetServerType().GetCores() != 2 || web.GetTraffic().GetIncludedBytes() == 0 {
		t.Fatalf("specs/traffic/backup: %+v", web)
	}
	if web.GetLabels()["env"] != "prod" {
		t.Fatalf("labels: %+v", web.GetLabels())
	}
}

func TestHetznerGetServerDetail(t *testing.T) {
	f, conn := newHZServersFixture(t)
	ctx := asUser("u1")

	detail, err := f.srv.GetHetznerServer(ctx, &neoboxv1.GetHetznerServerRequest{
		ConnectionId: conn.GetId(), ServerId: "101",
	})
	if err != nil {
		t.Fatalf("GetHetznerServer: %v", err)
	}
	s := detail.GetServer().GetServer()
	if s.GetImage().GetOsFlavor() != "ubuntu" || s.GetProtection().GetDelete() != true {
		t.Fatalf("detail: %+v", s)
	}
	if len(s.GetVolumeIds()) != 1 || s.GetVolumeIds()[0] != "5001" {
		t.Fatalf("volumes: %v", s.GetVolumeIds())
	}
	if len(s.GetFirewallIds()) != 1 || s.GetFirewallIds()[0] != "7001" {
		t.Fatalf("firewalls: %v", s.GetFirewallIds())
	}
	if len(s.GetNetworkIds()) != 1 || s.GetNetworkIds()[0] != "9001" {
		t.Fatalf("networks: %v", s.GetNetworkIds())
	}
}

func TestHetznerServerMetricsWindows(t *testing.T) {
	f, conn := newHZServersFixture(t)
	ctx := asUser("u1")

	cases := []struct {
		window neoboxv1.HetznerMetricsWindow
		step   int
		start  time.Time
	}{
		{neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_ONE_HOUR, 60, f.now.Add(-time.Hour)},
		{neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_TWENTY_FOUR_HOURS, 300, f.now.Add(-24 * time.Hour)},
		{neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_SEVEN_DAYS, 3600, f.now.Add(-7 * 24 * time.Hour)},
		{neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_THIRTY_DAYS, 7200, f.now.Add(-30 * 24 * time.Hour)},
	}
	for _, tc := range cases {
		f.api.ClearMetricsQueries()
		resp, err := f.srv.GetHetznerServerMetrics(ctx, &neoboxv1.GetHetznerServerMetricsRequest{
			ConnectionId: conn.GetId(), ServerId: "101", Window: tc.window,
		})
		if err != nil {
			t.Fatalf("window %v: %v", tc.window, err)
		}
		if len(resp.GetCpu()) == 0 || resp.GetCpu()[0].GetName() != "cpu" {
			t.Fatalf("cpu series: %+v", resp.GetCpu())
		}
		if !hasMetricSeries(resp.GetDisk(), "disk_read") {
			t.Fatalf("disk series: %+v", resp.GetDisk())
		}
		if !hasMetricSeries(resp.GetNetwork(), "network_in") {
			t.Fatalf("network series: %+v", resp.GetNetwork())
		}
		if resp.GetCpu()[0].GetPoints()[0].GetValue() != 12.5 {
			t.Fatalf("normalized value: %v", resp.GetCpu()[0].GetPoints()[0].GetValue())
		}
		q, ok := f.api.LastMetricsQueryFor(101)
		if !ok {
			t.Fatalf("metrics query not recorded for window %v", tc.window)
		}
		if !hetznertest.MetricsTypesSet(q.Types) || q.Step != tc.step {
			t.Fatalf("window %v: types=%v step=%d", tc.window, q.Types, q.Step)
		}
		if !q.Start.Equal(tc.start) || !q.End.Equal(f.now) {
			t.Fatalf("window %v: start=%v end=%v want start=%v end=%v", tc.window, q.Start, q.End, tc.start, f.now)
		}
	}
}

func hasMetricSeries(series []*neoboxv1.HetznerMetricsSeries, name string) bool {
	for _, s := range series {
		if s.GetName() == name {
			return true
		}
	}
	return false
}

func TestHetznerServersErrors(t *testing.T) {
	f, conn := newHZServersFixture(t)
	ctx := asUser("u1")

	_, err := f.srv.GetHetznerServerMetrics(ctx, &neoboxv1.GetHetznerServerMetricsRequest{
		ConnectionId: conn.GetId(), ServerId: "101",
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing window: %v", err)
	}

	_, err = f.srv.GetHetznerServer(ctx, &neoboxv1.GetHetznerServerRequest{
		ConnectionId: conn.GetId(), ServerId: "999999",
	})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown server: %v", err)
	}

	_, err = f.srv.GetHetznerServer(ctx, &neoboxv1.GetHetznerServerRequest{
		ConnectionId: conn.GetId(), ServerId: "abc",
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("bad server id: %v", err)
	}

	_, err = f.srv.GetHetznerServer(asUser("u2"), &neoboxv1.GetHetznerServerRequest{
		ConnectionId: conn.GetId(), ServerId: "101",
	})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user: %v", err)
	}

	f.api.RevokeToken("tok-live")
	_, err = f.srv.ListHetznerServers(ctx, &neoboxv1.ListHetznerServersRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("401: %v", err)
	}
	stored, _ := f.conns.Get(ctx, "u1", conn.GetId())
	if stored.Status != connrepo.StatusError {
		t.Fatalf("connection status: %+v", stored)
	}
}
