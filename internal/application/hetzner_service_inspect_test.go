package application

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
	"golang.org/x/time/rate"

	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
	"go.orx.me/apps/neo-box/internal/notify"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	connmemory "go.orx.me/apps/neo-box/internal/repo/connection/memory"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
	hzmemory "go.orx.me/apps/neo-box/internal/repo/hetzner/memory"
	"go.orx.me/apps/neo-box/internal/secretbox"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// hzInspectFixture is a Hetzner fake, a manager with a clock the test moves
// and a recording notifier.
type hzInspectFixture struct {
	*hzFixture
	repo  *hzmemory.Store
	mgr   *hetzneracct.Manager
	notif *recordingNotifier
	now   atomic.Int64 // unix seconds
}

func newHZInspectFixture(t *testing.T) *hzInspectFixture {
	t.Helper()
	api := hetznertest.New()
	t.Cleanup(api.Close)
	cipher, _ := secretbox.NewCipher("0123456789abcdef0123456789abcdef")
	conns := connmemory.New()
	svc := connection.NewService(conns, cipher)
	repo := hzmemory.New()
	f := &hzInspectFixture{repo: repo, notif: &recordingNotifier{}}
	f.now.Store(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC).Unix())
	f.mgr = hetzneracct.New(hetzneracct.Config{
		Endpoint:     api.URL(),
		RetryBackoff: func(int) time.Duration { return time.Millisecond },
		Limiter:      func() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) },
		Now:          func() time.Time { return time.Unix(f.now.Load(), 0).UTC() },
	}, repo, svc)
	svc.Register(f.mgr.ConnectionProvider())
	f.mgr.SetNotifier(f.notif)
	f.hzFixture = &hzFixture{api: api, conns: conns, svc: svc, connSrv: NewConnectionServiceServer(), srv: NewHetznerServiceServer()}
	f.connSrv.SetService(svc)
	f.srv.SetDeps(f.mgr, svc)
	return f
}

func (f *hzInspectFixture) advance(d time.Duration) { f.now.Add(int64(d / time.Second)) }

// create adds a connection; alerts nil leaves the default (on).
func (f *hzInspectFixture) create(t *testing.T, token string, budget float64, alerts *bool) string {
	t.Helper()
	res, err := f.connSrv.CreateConnection(asUser("u1"), &neoboxv1.CreateConnectionRequest{
		Name: "hz-" + token,
		Settings: &neoboxv1.CreateConnectionRequest_HetznerCloud{HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{
			ApiToken: token, MonthlyBudgetEur: budget, AlertsEnabled: alerts,
		}},
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	return res.GetConnection().GetId()
}

func (f *hzInspectFixture) inspect(t *testing.T, id string) error {
	t.Helper()
	c, err := f.conns.Get(context.Background(), "u1", id)
	if err != nil {
		t.Fatal(err)
	}
	return f.mgr.InspectConnection(context.Background(), c)
}

func (f *hzInspectFixture) project(token string, fn func(*hetznertest.OverviewData)) {
	f.api.WithProject(token, func(p *hetznertest.Project) { fn(p.Overview) })
}

func (f *hzInspectFixture) alerts(kind string) []notify.Alert {
	var out []notify.Alert
	for _, a := range f.notif.all() {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

func (f *hzInspectFixture) kinds() []string {
	var out []string
	for _, a := range f.notif.all() {
		out = append(out, a.Kind)
	}
	return out
}

func boolp(b bool) *bool { return &b }

func TestHetznerConnectionConfigRoundTrip(t *testing.T) {
	f := newHZInspectFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())

	id := f.create(t, "tok-a", 0, nil)
	got, err := f.connSrv.GetConnection(ctx, &neoboxv1.GetConnectionRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	cfg := got.GetConnection().GetHetznerCloud()
	if cfg.GetMonthlyBudgetEur() != 0 || !cfg.GetAlertsEnabled() {
		t.Fatalf("defaults: %+v", cfg)
	}

	upd, err := f.connSrv.UpdateConnection(ctx, &neoboxv1.UpdateConnectionRequest{
		Id: id, Name: "hz",
		Settings: &neoboxv1.UpdateConnectionRequest_HetznerCloud{HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{
			MonthlyBudgetEur: 49.999, AlertsEnabled: boolp(false),
		}},
	})
	if err != nil {
		t.Fatalf("UpdateConnection: %v", err)
	}
	cfg = upd.GetConnection().GetHetznerCloud()
	if cfg.GetMonthlyBudgetEur() != 50 || cfg.GetAlertsEnabled() {
		t.Fatalf("updated: %+v", cfg)
	}

	_, err = f.connSrv.UpdateConnection(ctx, &neoboxv1.UpdateConnectionRequest{
		Id: id, Name: "hz",
		Settings: &neoboxv1.UpdateConnectionRequest_HetznerCloud{HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{MonthlyBudgetEur: -1}},
	})
	hzWantCode(t, err, connect.CodeInvalidArgument)

	// A config stored before the settings existed reads as the defaults.
	c, _ := f.conns.Get(ctx, "u1", id)
	c.Config = []byte(`{}`)
	if err := f.conns.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ = f.connSrv.GetConnection(ctx, &neoboxv1.GetConnectionRequest{Id: id})
	if cfg := got.GetConnection().GetHetznerCloud(); cfg == nil || cfg.GetMonthlyBudgetEur() != 0 || !cfg.GetAlertsEnabled() {
		t.Fatalf("legacy config: %+v", cfg)
	}
}

func TestHetznerDailySnapshotSyncIsIdempotentAndTrends(t *testing.T) {
	f := newHZInspectFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	id := f.create(t, "tok-a", 0, nil)

	sync := func() *neoboxv1.HetznerDailySnapshot {
		t.Helper()
		res, err := f.srv.SyncHetznerDailySnapshot(ctx, &neoboxv1.SyncHetznerDailySnapshotRequest{ConnectionId: id})
		if err != nil {
			t.Fatalf("SyncHetznerDailySnapshot: %v", err)
		}
		return res.GetSnapshot()
	}
	list := func(days int32) []*neoboxv1.HetznerDailySnapshot {
		t.Helper()
		res, err := f.srv.ListHetznerDailySnapshots(ctx, &neoboxv1.ListHetznerDailySnapshotsRequest{ConnectionId: id, Days: days})
		if err != nil {
			t.Fatalf("ListHetznerDailySnapshots: %v", err)
		}
		return res.GetSnapshots()
	}

	s := sync()
	if s.GetDay() != "2026-06-01" || s.GetServers() != 2 || s.GetVolumes() != 2 || s.GetSnapshots() != 1 ||
		s.GetLoadBalancers() != 1 || s.GetPrimaryIps() != 3 || s.GetFloatingIps() != 2 {
		t.Fatalf("counts: %+v", s)
	}
	assertCost(t, s.GetTotalEurNet(), 31.23)
	assertCost(t, s.GetServersEurNet(), 9.80)
	assertCost(t, s.GetVolumesEurNet(), 7.50)
	assertCost(t, s.GetFloatingIpsEurNet(), 6.00)
	if want := int64((1 << 40) * 85 / 100); s.GetOutgoingTrafficBytes() != want {
		t.Fatalf("traffic = %d, want %d", s.GetOutgoingTrafficBytes(), want)
	}

	// Taking it again the same day replaces the row.
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.Volumes = o.Volumes[:1] })
	f.advance(time.Hour)
	s = sync()
	if got := list(30); len(got) != 1 || got[0].GetVolumes() != 1 || got[0].GetCapturedAt().AsTime().Hour() != 13 {
		t.Fatalf("after second sync: %+v", got)
	}
	assertCost(t, s.GetVolumesEurNet(), 5.00)

	// A new day adds a row; the list is oldest first and bounded by days.
	f.advance(24 * time.Hour)
	sync()
	got := list(30)
	if len(got) != 2 || got[0].GetDay() != "2026-06-01" || got[1].GetDay() != "2026-06-02" {
		t.Fatalf("trend: %+v", got)
	}
	if got := list(1); len(got) != 1 || got[0].GetDay() != "2026-06-02" {
		t.Fatalf("days=1: %+v", got)
	}
	if got := list(0); len(got) != 2 {
		t.Fatalf("default range: %+v", got)
	}
	f.advance(40 * 24 * time.Hour)
	if got := list(30); len(got) != 0 {
		t.Fatalf("old snapshots outside the range: %+v", got)
	}
	if got := list(90); len(got) != 2 {
		t.Fatalf("90 days: %+v", got)
	}

	_, err := f.srv.ListHetznerDailySnapshots(ctx, &neoboxv1.ListHetznerDailySnapshotsRequest{ConnectionId: id, Days: 400})
	hzWantCode(t, err, connect.CodeInvalidArgument)
	_, err = f.srv.ListHetznerDailySnapshots(asUser("u2"), &neoboxv1.ListHetznerDailySnapshotsRequest{ConnectionId: id})
	hzWantCode(t, err, connect.CodeNotFound)
	_, err = f.srv.SyncHetznerDailySnapshot(asUser("u2"), &neoboxv1.SyncHetznerDailySnapshotRequest{ConnectionId: id})
	hzWantCode(t, err, connect.CodeNotFound)
}

func TestHetznerDailySnapshotNotStoredWhenReadIsIncomplete(t *testing.T) {
	f := newHZInspectFixture(t)
	ctx := asUser("u1")
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	id := f.create(t, "tok-a", 0, nil)
	f.api.SetFail("GET", "/volumes", 20, 500, "server_error")

	_, err := f.srv.SyncHetznerDailySnapshot(ctx, &neoboxv1.SyncHetznerDailySnapshotRequest{ConnectionId: id})
	hzWantCode(t, err, connect.CodeUnavailable)
	if !strings.Contains(err.Error(), "volumes") {
		t.Fatalf("error should name the failed read: %v", err)
	}
	res, _ := f.srv.ListHetznerDailySnapshots(ctx, &neoboxv1.ListHetznerDailySnapshotsRequest{ConnectionId: id})
	if len(res.GetSnapshots()) != 0 {
		t.Fatalf("incomplete snapshot stored: %+v", res.GetSnapshots())
	}
	if err := f.inspect(t, id); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if _, err := f.repo.GetDailySnapshot(context.Background(), id, "2026-06-01"); err == nil {
		t.Fatal("inspection stored an incomplete snapshot")
	}
}

func TestHetznerInspectionStoresOneSnapshotPerDay(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	id := f.create(t, "tok-a", 0, boolp(false)) // alerts off: only the snapshot

	if err := f.inspect(t, id); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	snap, err := f.repo.GetDailySnapshot(context.Background(), id, "2026-06-01")
	if err != nil || snap.Servers != 2 || snap.UserID != "u1" {
		t.Fatalf("snapshot = %+v %v", snap, err)
	}
	// Alerts off and today's snapshot taken: the next run makes no request.
	reqs := len(f.api.Requests())
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatalf("inspect again: %v", err)
	}
	if got := len(f.api.Requests()); got != reqs {
		t.Fatalf("second inspection of the day made %d requests", got-reqs)
	}
	if len(f.notif.all()) != 0 {
		t.Fatalf("alerts raised with alerts off: %v", f.kinds())
	}
	f.advance(24 * time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.GetDailySnapshot(context.Background(), id, "2026-06-02"); err != nil {
		t.Fatalf("next day's snapshot: %v", err)
	}
}

func TestHetznerTrafficAlertsThresholdsAndKeys(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject()) // server 101 at 85% of 1 TiB
	id := f.create(t, "tok-a", 0, nil)

	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	a80 := f.alerts("traffic_80")
	if len(a80) != 1 || f.alerts("traffic_95") != nil {
		t.Fatalf("alerts = %v", f.kinds())
	}
	if a := a80[0]; a.UserID != "u1" || a.Source != "hetzner" || a.ConnectionID != id || a.Severity != notify.Warning ||
		a.Key != "hetzner:"+id+":traffic:101:2026-06:80" || !strings.Contains(a.Title, "web") ||
		a.Link != "/connections/"+id {
		t.Fatalf("80%% alert = %+v", a)
	}

	// The same state an hour later raises the same key, which notify drops.
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	a80 = f.alerts("traffic_80")
	if len(a80) != 2 || a80[0].Key != a80[1].Key {
		t.Fatalf("repeated alert keys differ: %+v", a80)
	}

	// 96%: the 95% alert, with its own key.
	f.project("tok-a", func(o *hetznertest.OverviewData) {
		v := uint64((1 << 40) * 96 / 100)
		o.Servers[0].OutgoingTraffic = &v
	})
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	a95 := f.alerts("traffic_95")
	if len(a95) != 1 || a95[0].Key != "hetzner:"+id+":traffic:101:2026-06:95" || a95[0].Severity != notify.Critical {
		t.Fatalf("95%% alert = %+v", a95)
	}
	if len(f.alerts("traffic_80")) != 2 {
		t.Fatalf("a server past 95%% also raised 80%%: %v", f.kinds())
	}

	// The next month counts again.
	f.advance(31 * 24 * time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	a95 = f.alerts("traffic_95")
	if len(a95) != 2 || a95[1].Key != "hetzner:"+id+":traffic:101:2026-07:95" {
		t.Fatalf("next month's 95%% alert: %+v", a95)
	}

	// Below 80% nothing is raised.
	f.project("tok-a", func(o *hetznertest.OverviewData) {
		v := uint64((1 << 40) * 10 / 100)
		o.Servers[0].OutgoingTraffic = &v
	})
	n := len(f.notif.all())
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	for _, a := range f.notif.all()[n:] {
		if strings.HasPrefix(a.Kind, "traffic") {
			t.Fatalf("traffic alert at 10%%: %+v", a)
		}
	}
}

func TestHetznerServerDownAlert(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject()) // 101 running, 102 off
	id := f.create(t, "tok-a", 0, nil)

	// The first inspection is the baseline: a server that is off already
	// is not news.
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	if len(f.alerts("server_down")) != 0 {
		t.Fatalf("baseline raised server_down: %v", f.kinds())
	}

	f.project("tok-a", func(o *hetznertest.OverviewData) { o.Servers[0].Status = "off" })
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	down := f.alerts("server_down")
	if len(down) != 1 || down[0].Severity != notify.Critical || !strings.Contains(down[0].Title, "web") ||
		!strings.HasPrefix(down[0].Key, "hetzner:"+id+":server_down:101:") {
		t.Fatalf("server_down = %+v", down)
	}

	// Still off: no new alert. Back up and down again an hour later: new key.
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	if len(f.alerts("server_down")) != 1 {
		t.Fatalf("a server that stays off alerts again: %v", f.kinds())
	}
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.Servers[0].Status = "running" })
	f.advance(time.Hour)
	_ = f.inspect(t, id)
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.Servers[0].Status = "unknown" })
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	down = f.alerts("server_down")
	if len(down) != 2 || down[0].Key == down[1].Key {
		t.Fatalf("second outage: %+v", down)
	}
}

func TestHetznerLoadBalancerUnhealthyAlert(t *testing.T) {
	f := newHZInspectFixture(t)
	proj := hetznertest.RichOverviewProject()
	target := func(status string) []schema.LoadBalancerTarget {
		srv := int64(101)
		return []schema.LoadBalancerTarget{{
			Type: "server", Server: &schema.LoadBalancerTargetServer{ID: srv},
			HealthStatus: []schema.LoadBalancerTargetHealthStatus{{ListenPort: 80, Status: status}},
		}}
	}
	proj.Overview.LoadBalancers[0].Targets = target("healthy")
	f.api.AddToken("tok-a", proj)
	id := f.create(t, "tok-a", 0, nil)

	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	if len(f.alerts("lb_unhealthy")) != 0 {
		t.Fatalf("healthy load balancer alerted: %v", f.kinds())
	}
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.LoadBalancers[0].Targets = target("unhealthy") })
	f.advance(time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	lb := f.alerts("lb_unhealthy")
	if len(lb) != 1 || !strings.Contains(lb[0].Title, "lb1") || !strings.HasPrefix(lb[0].Key, "hetzner:"+id+":lb_unhealthy:601:") {
		t.Fatalf("lb alert = %+v", lb)
	}
	// Staying unhealthy does not repeat; recovering and failing again does.
	f.advance(time.Hour)
	_ = f.inspect(t, id)
	if len(f.alerts("lb_unhealthy")) != 1 {
		t.Fatalf("persistent unhealthy target alerted again: %v", f.kinds())
	}
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.LoadBalancers[0].Targets = target("healthy") })
	f.advance(time.Hour)
	_ = f.inspect(t, id)
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.LoadBalancers[0].Targets = target("unhealthy") })
	f.advance(time.Hour)
	_ = f.inspect(t, id)
	if len(f.alerts("lb_unhealthy")) != 2 {
		t.Fatalf("second failure: %v", f.kinds())
	}
}

func TestHetznerBudgetAlert(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-over", hetznertest.RichOverviewProject()) // 31.23 EUR
	f.api.AddToken("tok-under", hetznertest.RichOverviewProject())
	f.api.AddToken("tok-none", hetznertest.RichOverviewProject())
	over := f.create(t, "tok-over", 25, nil)
	under := f.create(t, "tok-under", 100, nil)
	none := f.create(t, "tok-none", 0, nil)

	for _, id := range []string{over, under, none} {
		if err := f.inspect(t, id); err != nil {
			t.Fatal(err)
		}
	}
	got := f.alerts("budget_exceeded")
	if len(got) != 1 || got[0].ConnectionID != over || got[0].Key != "hetzner:"+over+":budget_exceeded:2026-06" ||
		!strings.Contains(got[0].Body, "31.23") || !strings.Contains(got[0].Body, "25.00") {
		t.Fatalf("budget alerts = %+v", got)
	}
	// Same month, same key; next month, new key.
	f.advance(time.Hour)
	_ = f.inspect(t, over)
	f.advance(31 * 24 * time.Hour)
	_ = f.inspect(t, over)
	got = f.alerts("budget_exceeded")
	if len(got) != 3 || got[0].Key != got[1].Key || got[2].Key != "hetzner:"+over+":budget_exceeded:2026-07" {
		t.Fatalf("budget keys: %+v", got)
	}
}

func TestHetznerAlertsOffRaisesNothing(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	id := f.create(t, "tok-a", 1, boolp(false))
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	f.project("tok-a", func(o *hetznertest.OverviewData) { o.Servers[0].Status = "off" })
	f.advance(24 * time.Hour)
	if err := f.inspect(t, id); err != nil {
		t.Fatal(err)
	}
	if len(f.notif.all()) != 0 {
		t.Fatalf("alerts with alerts off: %v", f.kinds())
	}
}

func TestHetznerIdleResourcesAlertOncePerWeek(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject()) // idle: volume orphan, ipv4 pip-free, fip-free
	id := f.create(t, "tok-a", 0, nil)

	inspect := func() {
		t.Helper()
		if err := f.inspect(t, id); err != nil {
			t.Fatal(err)
		}
	}
	inspect() // 2026-06-01: first seen idle
	f.advance(24 * time.Hour)
	inspect()
	if len(f.alerts("idle_resources")) != 0 {
		t.Fatalf("idle for one day already reported: %v", f.kinds())
	}
	f.advance(2 * 24 * time.Hour) // 06-04: idle for 3 days
	inspect()
	idle := f.alerts("idle_resources")
	if len(idle) != 1 || idle[0].Severity != notify.Info || idle[0].Key != "hetzner:"+id+":idle_resources:2026-W23" {
		t.Fatalf("idle alert = %+v", idle)
	}
	for _, want := range []string{`volume "orphan"`, `primary ip "pip-free"`, `floating ip "fip-free"`, "since 2026-06-01"} {
		if !strings.Contains(idle[0].Body, want) {
			t.Fatalf("body %q lacks %q", idle[0].Body, want)
		}
	}
	if strings.Contains(idle[0].Body, "pip6-free") || strings.Contains(idle[0].Body, "fip-used") {
		t.Fatalf("free IPv6 or used IP reported: %s", idle[0].Body)
	}
	// Same week: same key. Next week: a new one.
	f.advance(24 * time.Hour)
	inspect()
	f.advance(4 * 24 * time.Hour) // 06-09, ISO week 24
	inspect()
	idle = f.alerts("idle_resources")
	if len(idle) != 3 || idle[0].Key != idle[1].Key || idle[2].Key != "hetzner:"+id+":idle_resources:2026-W24" {
		t.Fatalf("weekly keys: %+v", idle)
	}

	// Attaching the volume takes it off the list.
	f.project("tok-a", func(o *hetznertest.OverviewData) {
		srv := int64(101)
		o.Volumes[1].Server = &srv
	})
	f.advance(24 * time.Hour)
	inspect()
	idle = f.alerts("idle_resources")
	if last := idle[len(idle)-1]; strings.Contains(last.Body, "orphan") {
		t.Fatalf("attached volume still reported: %s", last.Body)
	}
}

func TestHetznerInspectionRejectedTokenMarksConnectionError(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	f.api.AddToken("tok-b", hetznertest.RichOverviewProject())
	bad := f.create(t, "tok-a", 0, nil)
	good := f.create(t, "tok-b", 0, nil)

	f.api.RevokeToken("tok-a")
	f.mgr.InspectAll(context.Background())

	status := func(id string) connrepo.Status {
		c, err := f.conns.Get(context.Background(), "u1", id)
		if err != nil {
			t.Fatal(err)
		}
		return c.Status
	}
	if status(bad) != connrepo.StatusError {
		t.Fatalf("revoked connection status = %v", status(bad))
	}
	if status(good) != connrepo.StatusOK {
		t.Fatalf("healthy connection status = %v", status(good))
	}
	if _, err := f.repo.GetDailySnapshot(context.Background(), good, "2026-06-01"); err != nil {
		t.Fatalf("healthy connection was not inspected: %v", err)
	}
	if _, err := f.repo.GetDailySnapshot(context.Background(), bad, "2026-06-01"); err == nil {
		t.Fatal("snapshot stored for a revoked connection")
	}

	// A connection in error is skipped until it is fixed.
	reqs := len(f.api.Requests())
	f.advance(24 * time.Hour)
	f.mgr.InspectAll(context.Background())
	for _, r := range f.api.Requests()[reqs:] {
		if r.Token == "tok-a" {
			t.Fatalf("connection in error was inspected: %+v", r)
		}
	}

	// The single-connection call reports it too.
	f.api.AddToken("tok-c", hetznertest.RichOverviewProject())
	c3 := f.create(t, "tok-c", 0, nil)
	f.api.RevokeToken("tok-c")
	if err := f.inspect(t, c3); !hetzneracct.IsCredentialsRejected(err) {
		t.Fatalf("inspect error = %v", err)
	}
	if status(c3) != connrepo.StatusError {
		t.Fatalf("status after 401 = %v", status(c3))
	}
}

func TestHetznerDeleteConnectionClearsHistoryAndInspectionState(t *testing.T) {
	f := newHZInspectFixture(t)
	f.api.AddToken("tok-a", hetznertest.RichOverviewProject())
	f.api.AddToken("tok-b", hetznertest.RichOverviewProject())
	gone := f.create(t, "tok-a", 0, nil)
	kept := f.create(t, "tok-b", 0, nil)
	for _, id := range []string{gone, kept} {
		if err := f.inspect(t, id); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if _, err := f.repo.GetInspectionState(ctx, gone); err != nil {
		t.Fatalf("inspection state: %v", err)
	}

	if _, err := f.connSrv.DeleteConnection(asUser("u1"), &neoboxv1.DeleteConnectionRequest{Id: gone}); err != nil {
		t.Fatalf("DeleteConnection: %v", err)
	}
	if _, err := f.repo.GetDailySnapshot(ctx, gone, "2026-06-01"); err != hzrepo.ErrNotFound {
		t.Fatalf("daily snapshot after delete: %v", err)
	}
	if _, err := f.repo.GetInspectionState(ctx, gone); err != hzrepo.ErrNotFound {
		t.Fatalf("inspection state after delete: %v", err)
	}
	if _, err := f.repo.GetDailySnapshot(ctx, kept, "2026-06-01"); err != nil {
		t.Fatalf("another connection's snapshot deleted: %v", err)
	}
	if _, err := f.repo.GetInspectionState(ctx, kept); err != nil {
		t.Fatalf("another connection's state deleted: %v", err)
	}
}
