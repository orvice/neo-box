package application

import (
	"context"
	"strconv"
	"strings"
	"sync"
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
	connmemory "go.orx.me/apps/neo-box/internal/repo/connection/memory"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
	hzmemory "go.orx.me/apps/neo-box/internal/repo/hetzner/memory"
	"go.orx.me/apps/neo-box/internal/secretbox"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

const (
	testPubKey  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl user@example"
	testPubKey2 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGoOnjZXk8mcKAkXS3dQvTC0FjHYpwk1r5PHdjtZk8YM other@example"
)

type recordingNotifier struct {
	mu     sync.Mutex
	alerts []notify.Alert
}

func (n *recordingNotifier) Notify(_ context.Context, a notify.Alert) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.alerts = append(n.alerts, a)
}

func (n *recordingNotifier) all() []notify.Alert {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]notify.Alert(nil), n.alerts...)
}

type hzWriteFixture struct {
	*hzFixture
	repo   *hzmemory.Store
	mgr    *hetzneracct.Manager
	notif  *recordingNotifier
	rw, ro string // connection ids: Read & Write token, Read-only token
}

func strp(s string) *string { return &s }

func demoProject(readOnly bool) *hetznertest.Project {
	srvID := int64(101)
	return &hetznertest.Project{
		ReadOnly: readOnly,
		ComputeServers: []hetznertest.ComputeServer{
			{
				ID: 101, Name: "web-01", Status: "running", Location: "fsn1", Datacenter: "fsn1-dc14",
				ServerTypeName: "cx22", Cores: 2, MemoryGB: 4, DiskGB: 40, IPv4: "203.0.113.10",
				Labels: map[string]string{"env": "prod"},
			},
			{ID: 102, Name: "db-01", Status: "off", Location: "fsn1", ServerTypeName: "cx22", Cores: 2, MemoryGB: 4, DiskGB: 40},
		},
		SSHKeys: []hetznertest.SSHKey{{ID: 42, Name: "deploy", Fingerprint: "aa:bb", PublicKey: testPubKey2}},
		Firewalls: []hetznertest.FirewallFixture{{
			ID: 7001, Name: "web-fw",
			Rules: []schema.FirewallRule{
				{Direction: "in", Protocol: "tcp", Port: strp("22"), SourceIPs: []string{"10.0.0.0/8"}, Description: strp("ssh")},
				{Direction: "in", Protocol: "tcp", Port: strp("443"), SourceIPs: []string{"0.0.0.0/0", "::/0"}, Description: strp("https")},
				{Direction: "out", Protocol: "icmp", DestinationIPs: []string{"0.0.0.0/0"}},
			},
		}},
		Volumes: []hetznertest.VolumeFixture{
			{ID: 5001, Name: "data", Size: 10, Location: "fsn1", Status: "available"},
			{ID: 5002, Name: "logs", Size: 20, Location: "fsn1", Status: "available", ServerID: &srvID},
		},
		Images: []hetznertest.ImageFixture{
			{ID: 31, Type: "snapshot", Description: "manual before upgrade", Status: "available", ImageSize: 2, DiskSize: 40,
				CreatedFrom: &schema.ImageCreatedFrom{ID: 101, Name: "web-01"}},
			{ID: 32, Type: "backup", Description: "auto backup", Status: "available", ImageSize: 2, DiskSize: 40,
				CreatedFrom: &schema.ImageCreatedFrom{ID: 101, Name: "web-01"}},
		},
	}
}

func newHZWriteFixture(t *testing.T) *hzWriteFixture {
	t.Helper()
	api := hetznertest.New()
	t.Cleanup(api.Close)
	api.AddToken("tok-rw", demoProject(false))
	api.AddToken("tok-ro", demoProject(true))

	cipher, _ := secretbox.NewCipher("0123456789abcdef0123456789abcdef")
	conns := connmemory.New()
	svc := connection.NewService(conns, cipher)
	repo := hzmemory.New()
	var tick atomic.Int64
	m := hetzneracct.New(hetzneracct.Config{
		Endpoint:               api.URL(),
		RetryBackoff:           func(int) time.Duration { return time.Millisecond },
		PollBackoff:            func(int) time.Duration { return time.Millisecond },
		Limiter:                func() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) },
		ActionTimeout:          300 * time.Millisecond,
		ScheduledActionTimeout: 2 * time.Second,
		Now: func() time.Time {
			return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(tick.Add(1)) * time.Second)
		},
	}, repo, svc)
	svc.Register(m.ConnectionProvider())
	notif := &recordingNotifier{}
	m.SetNotifier(notif)

	base := &hzFixture{api: api, conns: conns, svc: svc, connSrv: NewConnectionServiceServer(), srv: NewHetznerServiceServer()}
	base.connSrv.SetService(svc)
	base.srv.SetDeps(m, svc)
	f := &hzWriteFixture{hzFixture: base, repo: repo, mgr: m, notif: notif}
	f.rw = base.createConn(t, "u1", "rw", "tok-rw").GetId()
	f.ro = base.createConn(t, "u1", "ro", "tok-ro").GetId()
	return f
}

func (f *hzWriteFixture) ops(t *testing.T, connID string) []*neoboxv1.HetznerResourceOperation {
	t.Helper()
	res, err := f.srv.ListHetznerResourceOperations(asUser("u1"), &neoboxv1.ListHetznerResourceOperationsRequest{ConnectionId: connID, Limit: 200})
	if err != nil {
		t.Fatalf("ListHetznerResourceOperations: %v", err)
	}
	return res.GetOperations()
}

func (f *hzWriteFixture) server(t *testing.T, id string) *neoboxv1.HetznerServerSummary {
	t.Helper()
	res, err := f.srv.GetHetznerServer(asUser("u1"), &neoboxv1.GetHetznerServerRequest{ConnectionId: f.rw, ServerId: id})
	if err != nil {
		t.Fatalf("GetHetznerServer: %v", err)
	}
	return res.GetServer().GetServer()
}

func (f *hzWriteFixture) project(token string) (p hetznertest.Project) {
	f.api.WithProject(token, func(pp *hetznertest.Project) { p = *pp })
	return p
}

func (f *hzWriteFixture) power(t *testing.T, id string, a neoboxv1.HetznerServerPowerAction) (*neoboxv1.HetznerOperationResult, error) {
	t.Helper()
	res, err := f.srv.PowerHetznerServer(asUser("u1"), &neoboxv1.PowerHetznerServerRequest{ConnectionId: f.rw, ServerId: id, Action: a})
	return res.GetResult(), err
}

func hzWantCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Fatalf("error = %v (code %v), want %v", err, connect.CodeOf(err), code)
	}
}

func TestHetznerReadOnlyTokenWriteIsPermissionDenied(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")

	_, err := f.srv.PowerHetznerServer(ctx, &neoboxv1.PowerHetznerServerRequest{
		ConnectionId: f.ro, ServerId: "101", Action: neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_OFF,
	})
	hzWantCode(t, err, connect.CodePermissionDenied)
	if !strings.Contains(err.Error(), "read-only") || !strings.Contains(err.Error(), "Read & Write") {
		t.Fatalf("error should tell the token is read-only: %v", err)
	}

	// Reads keep working, the connection is not marked as failing, and the
	// refused attempt is in the log as failed.
	if _, err := f.srv.ListHetznerServers(ctx, &neoboxv1.ListHetznerServersRequest{ConnectionId: f.ro}); err != nil {
		t.Fatalf("read with read-only token: %v", err)
	}
	conn, err := f.svc.Get(ctx, "u1", f.ro)
	if err != nil || conn.Status != "ok" {
		t.Fatalf("connection after refused write: %+v err=%v", conn, err)
	}
	ops := f.ops(t, f.ro)
	if len(ops) != 1 || ops[0].GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_FAILED ||
		ops[0].GetAction() != "power_off" || !strings.Contains(ops[0].GetError(), "insufficient permissions") {
		t.Fatalf("operations = %+v", ops)
	}
	if got := f.project("tok-ro").ComputeServers[0].Status; got != "running" {
		t.Fatalf("server changed despite 403: %s", got)
	}
}

func TestHetznerPowerOperationsAreLogged(t *testing.T) {
	f := newHZWriteFixture(t)
	P := neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_ON

	// Server 101 runs: power on is a no-change and logs nothing.
	res, err := f.power(t, "101", P)
	if err != nil || !res.GetNoChange() || res.GetOperation() != nil || len(f.ops(t, f.rw)) != 0 {
		t.Fatalf("power on a running server: %+v err=%v ops=%v", res, err, f.ops(t, f.rw))
	}

	res, err = f.power(t, "101", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_OFF)
	if err != nil || !res.GetCompleted() {
		t.Fatalf("power off: %+v err=%v", res, err)
	}
	op := res.GetOperation()
	if op.GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_SUCCEEDED ||
		op.GetResourceKind() != neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SERVER ||
		op.GetResourceId() != "101" || op.GetResourceName() != "web-01" || op.GetActorId() != "u1" ||
		op.GetBefore()["status"] != "running" || op.GetAfter()["status"] != "off" ||
		op.GetHetznerActionId() == "" || op.GetFinishedAt() == nil || !strings.Contains(op.GetRequestedSummary(), "web-01") {
		t.Fatalf("operation = %+v", op)
	}
	if st := f.server(t, "101").GetStatus(); st != "off" {
		t.Fatalf("server status = %s", st)
	}

	if _, err := f.power(t, "101", P); err != nil {
		t.Fatalf("power on: %v", err)
	}
	for _, a := range []neoboxv1.HetznerServerPowerAction{
		neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_REBOOT,
		neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_RESET,
		neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_SHUTDOWN,
	} {
		if res, err := f.power(t, "101", a); err != nil || !res.GetCompleted() {
			t.Fatalf("power %v: %+v %v", a, res, err)
		}
	}
	if st := f.server(t, "101").GetStatus(); st != "off" {
		t.Fatalf("server status after shutdown = %s", st)
	}
	actions := []string{}
	for _, o := range f.ops(t, f.rw) {
		actions = append(actions, o.GetAction())
	}
	if strings.Join(actions, ",") != "shutdown,reset,reboot,power_on,power_off" {
		t.Fatalf("logged actions (newest first) = %v", actions)
	}

	_, err = f.power(t, "101", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_UNSPECIFIED)
	hzWantCode(t, err, connect.CodeInvalidArgument)
	_, err = f.power(t, "999", P)
	hzWantCode(t, err, connect.CodeNotFound)
	_, err = f.srv.PowerHetznerServer(asUser("u2"), &neoboxv1.PowerHetznerServerRequest{ConnectionId: f.rw, ServerId: "101", Action: P})
	hzWantCode(t, err, connect.CodeNotFound)
}

func TestHetznerWriteLogFirstAndNeverBlindRetried(t *testing.T) {
	f := newHZWriteFixture(t)
	reboot := neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_REBOOT
	const path = "/servers/101/actions/reboot"

	// No log row, nothing sent.
	f.repo.FailCreate = true
	_, err := f.power(t, "101", reboot)
	f.repo.FailCreate = false
	hzWantCode(t, err, connect.CodeUnavailable)
	if n := len(f.api.WriteRequests()); n != 0 {
		t.Fatalf("%d write requests sent without a log entry", n)
	}

	// A server error is not retried: logged unknown, sent once.
	f.api.SetFail("POST", path, 5, 500, "server_error")
	_, err = f.power(t, "101", reboot)
	hzWantCode(t, err, connect.CodeUnknown)
	if n := f.api.CountRequests("POST", path); n != 1 {
		t.Fatalf("reboot sent %d times after a 500, want 1", n)
	}
	ops := f.ops(t, f.rw)
	if len(ops) != 1 || ops[0].GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_UNKNOWN ||
		ops[0].GetError() == "" || ops[0].GetAfter() != nil {
		t.Fatalf("operations = %+v", ops)
	}

	// A 429 is the one retried failure.
	f.api.SetFail("POST", path, 2, 429, "rate_limit_exceeded")
	res, err := f.power(t, "101", reboot)
	if err != nil || !res.GetCompleted() {
		t.Fatalf("reboot after 429s: %+v %v", res, err)
	}
	if n := f.api.CountRequests("POST", path); n != 1+3 {
		t.Fatalf("reboot requests = %d, want 4 (1 earlier + 2x 429 + success)", n)
	}

	// A definitive refusal is failed, with Hetzner's reason.
	f.api.SetFail("POST", path, 1, 423, "locked")
	_, err = f.power(t, "101", reboot)
	hzWantCode(t, err, connect.CodeFailedPrecondition)
	ops = f.ops(t, f.rw)
	if ops[0].GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_FAILED {
		t.Fatalf("locked operation = %+v", ops[0])
	}
}

func TestHetznerActionPollingTimeoutAndFailure(t *testing.T) {
	f := newHZWriteFixture(t)
	off := neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_OFF

	// The action finishes after a few polls.
	f.api.SetActionMode(hetznertest.ActionMode{Polls: 3})
	res, err := f.power(t, "101", off)
	if err != nil || !res.GetCompleted() || res.GetOperation().GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_SUCCEEDED {
		t.Fatalf("polled action: %+v %v", res, err)
	}

	// It never finishes: unknown, with a refresh hint, not an RPC error.
	f.api.SetActionMode(hetznertest.ActionMode{Never: true})
	res, err = f.power(t, "102", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_ON)
	if err != nil {
		t.Fatalf("timeout should not be an error: %v", err)
	}
	if res.GetCompleted() || res.GetOperation().GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_UNKNOWN ||
		!strings.Contains(res.GetOperation().GetError(), "refresh") || res.GetOperation().GetHetznerActionId() == "" {
		t.Fatalf("timed-out action: %+v", res)
	}

	// It ends with an error: failed.
	f.api.SetActionMode(hetznertest.ActionMode{FailMessage: "boot failed"})
	_, err = f.power(t, "102", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_ON)
	hzWantCode(t, err, connect.CodeFailedPrecondition)
	if !strings.Contains(err.Error(), "boot failed") {
		t.Fatalf("error = %v", err)
	}
	if ops := f.ops(t, f.rw); ops[0].GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_FAILED ||
		!strings.Contains(ops[0].GetError(), "boot failed") {
		t.Fatalf("failed action op = %+v", ops[0])
	}
}

func TestHetznerServerBackupsProtectionAndMetadata(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")

	res, err := f.srv.SetHetznerServerBackups(ctx, &neoboxv1.SetHetznerServerBackupsRequest{ConnectionId: f.rw, ServerId: "101", Enabled: true})
	if err != nil || !res.GetResult().GetCompleted() || !f.server(t, "101").GetBackupEnabled() {
		t.Fatalf("enable backups: %+v %v", res, err)
	}
	res, err = f.srv.SetHetznerServerBackups(ctx, &neoboxv1.SetHetznerServerBackupsRequest{ConnectionId: f.rw, ServerId: "101", Enabled: true})
	if err != nil || !res.GetResult().GetNoChange() {
		t.Fatalf("enable backups twice: %+v %v", res, err)
	}
	if _, err := f.srv.SetHetznerServerBackups(ctx, &neoboxv1.SetHetznerServerBackupsRequest{ConnectionId: f.rw, ServerId: "101"}); err != nil || f.server(t, "101").GetBackupEnabled() {
		t.Fatalf("disable backups: %v", err)
	}

	if _, err := f.srv.SetHetznerServerProtection(ctx, &neoboxv1.SetHetznerServerProtectionRequest{ConnectionId: f.rw, ServerId: "101", Delete: true, Rebuild: true}); err != nil {
		t.Fatalf("set protection: %v", err)
	}
	if p := f.server(t, "101").GetProtection(); !p.GetDelete() || !p.GetRebuild() {
		t.Fatalf("protection = %+v", p)
	}
	_, err = f.srv.SetHetznerServerProtection(ctx, &neoboxv1.SetHetznerServerProtectionRequest{ConnectionId: f.rw, ServerId: "101", Delete: true})
	hzWantCode(t, err, connect.CodeInvalidArgument)

	upd := func(name string, labels map[string]string) (*neoboxv1.UpdateHetznerServerResponse, error) {
		return f.srv.UpdateHetznerServer(ctx, &neoboxv1.UpdateHetznerServerRequest{ConnectionId: f.rw, ServerId: "101", Name: name, Labels: labels})
	}
	res2, err := upd("web-02", map[string]string{"env": "staging", "team": "core"})
	if err != nil || res2.GetResult().GetOperation().GetBefore()["name"] != "web-01" || res2.GetResult().GetOperation().GetAfter()["name"] != "web-02" {
		t.Fatalf("update: %+v %v", res2, err)
	}
	if s := f.server(t, "101"); s.GetName() != "web-02" || s.GetLabels()["team"] != "core" || len(s.GetLabels()) != 2 {
		t.Fatalf("server after update = %+v", s)
	}
	if res2, err := upd("web-02", map[string]string{"env": "staging", "team": "core"}); err != nil || !res2.GetResult().GetNoChange() {
		t.Fatalf("same update: %+v %v", res2, err)
	}
	_, err = upd("bad name!", nil)
	hzWantCode(t, err, connect.CodeInvalidArgument)
	_, err = upd("web-02", map[string]string{"bad key!": "x"})
	hzWantCode(t, err, connect.CodeInvalidArgument)
	// Labels are replaced as a whole.
	if _, err := upd("web-02", nil); err != nil || len(f.server(t, "101").GetLabels()) != 0 {
		t.Fatalf("clear labels: %v %+v", err, f.server(t, "101"))
	}
}

func rule(dir neoboxv1.HetznerFirewallDirection, proto, port, desc string, src, dst []string) *neoboxv1.HetznerFirewallRule {
	return &neoboxv1.HetznerFirewallRule{Direction: dir, Protocol: proto, Port: port, Description: desc, SourceIps: src, DestinationIps: dst}
}

const (
	dirIn  = neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_INBOUND
	dirOut = neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_OUTBOUND

	chAdd = neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_ADD
	chUpd = neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_UPDATE
	chDel = neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_DELETE
)

func (f *hzWriteFixture) firewall(t *testing.T) *neoboxv1.HetznerFirewall {
	t.Helper()
	res, err := f.srv.ListHetznerFirewalls(asUser("u1"), &neoboxv1.ListHetznerFirewallsRequest{ConnectionId: f.rw})
	if err != nil || len(res.GetFirewalls()) != 1 {
		t.Fatalf("ListHetznerFirewalls: %v %+v", err, res)
	}
	return res.GetFirewalls()[0]
}

func TestHetznerFirewallRulesReadModifyWrite(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	edit := func(changes ...*neoboxv1.HetznerFirewallRuleChange) (*neoboxv1.EditHetznerFirewallRulesResponse, error) {
		return f.srv.EditHetznerFirewallRules(ctx, &neoboxv1.EditHetznerFirewallRulesRequest{ConnectionId: f.rw, FirewallId: "7001", Changes: changes})
	}
	before := f.firewall(t)
	ssh, https := before.GetRules()[0], before.GetRules()[1]

	// Add one rule: the existing three come back exactly as they were.
	added := rule(dirIn, "tcp", "8080-8090", "app", []string{"192.0.2.7"}, nil)
	res, err := edit(&neoboxv1.HetznerFirewallRuleChange{Kind: chAdd, Rule: added})
	if err != nil {
		t.Fatalf("add rule: %v", err)
	}
	fw := f.firewall(t)
	if len(fw.GetRules()) != 4 || len(res.GetRules()) != 4 {
		t.Fatalf("rules = %d", len(fw.GetRules()))
	}
	for i := 0; i < 3; i++ {
		if got, want := fw.GetRules()[i].String(), before.GetRules()[i].String(); got != want {
			t.Fatalf("rule %d changed: %s != %s", i, got, want)
		}
	}
	if got := fw.GetRules()[3]; got.GetSourceIps()[0] != "192.0.2.7/32" || got.GetPort() != "8080-8090" {
		t.Fatalf("added rule = %v (bare IP should become /32)", got)
	}
	op := res.GetResult().GetOperation()
	if op.GetAction() != "set_rules" || op.GetResourceKind() != neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_FIREWALL ||
		op.GetBefore()["rule_count"] != "3" || op.GetAfter()["rule_count"] != "4" {
		t.Fatalf("operation = %+v", op)
	}

	// Update the https rule and delete the ssh rule in one request.
	res, err = edit(
		&neoboxv1.HetznerFirewallRuleChange{Kind: chUpd, Index: 1, Expected: https,
			Rule: rule(dirIn, "tcp", "443", "https only", []string{"0.0.0.0/0"}, nil)},
		&neoboxv1.HetznerFirewallRuleChange{Kind: chDel, Index: 0, Expected: ssh},
	)
	if err != nil {
		t.Fatalf("update+delete: %v", err)
	}
	fw = f.firewall(t)
	if len(fw.GetRules()) != 3 || fw.GetRules()[0].GetDescription() != "https only" ||
		fw.GetRules()[1].GetProtocol() != "icmp" || fw.GetRules()[2].GetPort() != "8080-8090" {
		t.Fatalf("rules after update+delete = %v", fw.GetRules())
	}
	if len(res.GetRules()) != 3 {
		t.Fatalf("response rules = %v", res.GetRules())
	}

	// A stale expected rule is Aborted and writes nothing.
	writes := len(f.api.WriteRequests())
	_, err = edit(&neoboxv1.HetznerFirewallRuleChange{Kind: chDel, Index: 0, Expected: ssh})
	hzWantCode(t, err, connect.CodeAborted)
	if len(f.api.WriteRequests()) != writes {
		t.Fatal("a stale edit sent a write")
	}

	// Validation.
	for name, ch := range map[string]*neoboxv1.HetznerFirewallRuleChange{
		"tcp without port":     {Kind: chAdd, Rule: rule(dirIn, "tcp", "", "", []string{"10.0.0.0/8"}, nil)},
		"bad port":             {Kind: chAdd, Rule: rule(dirIn, "tcp", "70000", "", []string{"10.0.0.0/8"}, nil)},
		"icmp with port":       {Kind: chAdd, Rule: rule(dirIn, "icmp", "80", "", []string{"10.0.0.0/8"}, nil)},
		"inbound without src":  {Kind: chAdd, Rule: rule(dirIn, "tcp", "80", "", nil, nil)},
		"inbound with dst":     {Kind: chAdd, Rule: rule(dirIn, "tcp", "80", "", []string{"10.0.0.0/8"}, []string{"10.0.0.0/8"})},
		"bad cidr":             {Kind: chAdd, Rule: rule(dirIn, "tcp", "80", "", []string{"10.0.0.0/99"}, nil)},
		"unspecified dir":      {Kind: chAdd, Rule: rule(0, "tcp", "80", "", []string{"10.0.0.0/8"}, nil)},
		"update without exp":   {Kind: chUpd, Index: 0, Rule: rule(dirIn, "tcp", "80", "", []string{"10.0.0.0/8"}, nil)},
		"unspecified change":   {Rule: rule(dirIn, "tcp", "80", "", []string{"10.0.0.0/8"}, nil)},
		"add without the rule": {Kind: chAdd},
	} {
		if _, err := edit(ch); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}
	if len(f.api.WriteRequests()) != writes {
		t.Fatal("invalid edits sent writes")
	}

	// Deleting every rule is allowed; an unchanged edit is a no-change.
	cur := f.firewall(t).GetRules()
	res, err = edit(
		&neoboxv1.HetznerFirewallRuleChange{Kind: chDel, Index: 0, Expected: cur[0]},
		&neoboxv1.HetznerFirewallRuleChange{Kind: chDel, Index: 1, Expected: cur[1]},
		&neoboxv1.HetznerFirewallRuleChange{Kind: chDel, Index: 2, Expected: cur[2]},
	)
	if err != nil || len(f.firewall(t).GetRules()) != 0 {
		t.Fatalf("delete all: %v", err)
	}
	if res, err := edit(&neoboxv1.HetznerFirewallRuleChange{Kind: chUpd, Index: 0, Expected: ssh, Rule: ssh}); err == nil {
		t.Fatalf("update of a missing rule = %+v", res)
	}
}

func TestHetznerFirewallApplyAndRemove(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	apply := func(targets ...*neoboxv1.HetznerFirewallTarget) (*neoboxv1.ApplyHetznerFirewallResponse, error) {
		return f.srv.ApplyHetznerFirewall(ctx, &neoboxv1.ApplyHetznerFirewallRequest{ConnectionId: f.rw, FirewallId: "7001", Targets: targets})
	}
	remove := func(targets ...*neoboxv1.HetznerFirewallTarget) (*neoboxv1.RemoveHetznerFirewallResponse, error) {
		return f.srv.RemoveHetznerFirewall(ctx, &neoboxv1.RemoveHetznerFirewallRequest{ConnectionId: f.rw, FirewallId: "7001", Targets: targets})
	}
	srv := &neoboxv1.HetznerFirewallTarget{ServerId: "101"}
	sel := &neoboxv1.HetznerFirewallTarget{LabelSelector: "env=prod"}

	if _, err := apply(srv, sel); err != nil {
		t.Fatalf("apply: %v", err)
	}
	at := f.firewall(t).GetAppliedTo()
	if len(at.GetServerIds()) != 1 || at.GetServerIds()[0] != "101" || len(at.GetLabelSelectors()) != 1 || at.GetLabelSelectors()[0].GetSelector() != "env=prod" {
		t.Fatalf("applied_to = %+v", at)
	}
	if res, err := apply(srv, sel); err != nil || !res.GetResult().GetNoChange() {
		t.Fatalf("apply again: %+v %v", res, err)
	}
	if _, err := remove(srv); err != nil {
		t.Fatalf("remove: %v", err)
	}
	at = f.firewall(t).GetAppliedTo()
	if len(at.GetServerIds()) != 0 || len(at.GetLabelSelectors()) != 1 {
		t.Fatalf("applied_to after remove = %+v", at)
	}
	if res, err := remove(srv); err != nil || !res.GetResult().GetNoChange() {
		t.Fatalf("remove again: %+v %v", res, err)
	}
	_, err := apply(&neoboxv1.HetznerFirewallTarget{ServerId: "101", LabelSelector: "env=prod"})
	hzWantCode(t, err, connect.CodeInvalidArgument)
	_, err = apply()
	hzWantCode(t, err, connect.CodeInvalidArgument)
	_, err = apply(&neoboxv1.HetznerFirewallTarget{ServerId: "abc"})
	hzWantCode(t, err, connect.CodeInvalidArgument)
}

func (f *hzWriteFixture) imageIDs(t *testing.T) map[string]*neoboxv1.HetznerImage {
	t.Helper()
	res, err := f.srv.ListHetznerImages(asUser("u1"), &neoboxv1.ListHetznerImagesRequest{ConnectionId: f.rw})
	if err != nil {
		t.Fatalf("ListHetznerImages: %v", err)
	}
	out := map[string]*neoboxv1.HetznerImage{}
	for _, img := range res.GetImages() {
		out[img.GetId()] = img
	}
	return out
}

func TestHetznerSnapshotCreateAndDelete(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")

	res, err := f.srv.CreateHetznerSnapshot(ctx, &neoboxv1.CreateHetznerSnapshotRequest{
		ConnectionId: f.rw, ServerId: "101", Description: "before deploy", Labels: map[string]string{"purpose": "deploy"},
	})
	if err != nil || !res.GetResult().GetCompleted() || res.GetResult().GetResourceId() == "" {
		t.Fatalf("create snapshot: %+v %v", res, err)
	}
	id := res.GetResult().GetResourceId()
	img := f.imageIDs(t)[id]
	if img == nil || img.GetDescription() != "before deploy" || img.GetLabels()["purpose"] != "deploy" ||
		img.GetType() != neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_SNAPSHOT || img.GetSourceServerId() != "101" {
		t.Fatalf("image = %+v", img)
	}
	op := res.GetResult().GetOperation()
	if op.GetAction() != "create_snapshot" || op.GetResourceId() != "101" || op.GetAfter()["snapshot_id"] != id {
		t.Fatalf("operation = %+v", op)
	}

	// Reserved labels, long descriptions.
	_, err = f.srv.CreateHetznerSnapshot(ctx, &neoboxv1.CreateHetznerSnapshotRequest{
		ConnectionId: f.rw, ServerId: "101", Labels: map[string]string{hetzneracct.ScheduledSnapshotLabel: "true"},
	})
	hzWantCode(t, err, connect.CodeInvalidArgument)

	// Delete: the new snapshot and a manual one yes, a backup no.
	if _, err := f.srv.DeleteHetznerSnapshot(ctx, &neoboxv1.DeleteHetznerSnapshotRequest{ConnectionId: f.rw, ImageId: id}); err != nil {
		t.Fatalf("delete snapshot: %v", err)
	}
	if _, ok := f.imageIDs(t)[id]; ok {
		t.Fatal("snapshot still exists")
	}
	_, err = f.srv.DeleteHetznerSnapshot(ctx, &neoboxv1.DeleteHetznerSnapshotRequest{ConnectionId: f.rw, ImageId: "32"})
	hzWantCode(t, err, connect.CodeFailedPrecondition)
	if _, ok := f.imageIDs(t)["32"]; !ok {
		t.Fatal("backup image was deleted")
	}
	if n := f.api.CountRequests("DELETE", "/images/32"); n != 0 {
		t.Fatalf("DELETE for a backup was sent %d times", n)
	}
	_, err = f.srv.DeleteHetznerSnapshot(ctx, &neoboxv1.DeleteHetznerSnapshotRequest{ConnectionId: f.rw, ImageId: "9999"})
	hzWantCode(t, err, connect.CodeNotFound)
}

func (f *hzWriteFixture) volume(t *testing.T, id string) *neoboxv1.HetznerVolume {
	t.Helper()
	res, err := f.srv.ListHetznerVolumes(asUser("u1"), &neoboxv1.ListHetznerVolumesRequest{ConnectionId: f.rw})
	if err != nil {
		t.Fatalf("ListHetznerVolumes: %v", err)
	}
	for _, v := range res.GetVolumes() {
		if v.GetId() == id {
			return v
		}
	}
	t.Fatalf("volume %s not found", id)
	return nil
}

func TestHetznerVolumeAttachDetachResize(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")

	res, err := f.srv.AttachHetznerVolume(ctx, &neoboxv1.AttachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001", ServerId: "101", Automount: true})
	if err != nil || !res.GetResult().GetCompleted() || f.volume(t, "5001").GetServerId() != "101" {
		t.Fatalf("attach: %+v %v", res, err)
	}
	if !strings.Contains(f.api.WriteRequests()[0].Body, `"automount":true`) {
		t.Fatalf("attach body = %s", f.api.WriteRequests()[0].Body)
	}
	if res, err := f.srv.AttachHetznerVolume(ctx, &neoboxv1.AttachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001", ServerId: "101"}); err != nil || !res.GetResult().GetNoChange() {
		t.Fatalf("attach again: %+v %v", res, err)
	}
	_, err = f.srv.AttachHetznerVolume(ctx, &neoboxv1.AttachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001", ServerId: "102"})
	hzWantCode(t, err, connect.CodeInvalidArgument)

	if _, err := f.srv.DetachHetznerVolume(ctx, &neoboxv1.DetachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001"}); err != nil || f.volume(t, "5001").GetServerId() != "" {
		t.Fatalf("detach: %v", err)
	}
	if res, err := f.srv.DetachHetznerVolume(ctx, &neoboxv1.DetachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001"}); err != nil || !res.GetResult().GetNoChange() {
		t.Fatalf("detach again: %+v %v", res, err)
	}

	resize := func(size int64) error {
		_, err := f.srv.ResizeHetznerVolume(ctx, &neoboxv1.ResizeHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5001", SizeGb: size})
		return err
	}
	if err := resize(50); err != nil || f.volume(t, "5001").GetSizeGb() != 50 {
		t.Fatalf("resize: %v", err)
	}
	for _, size := range []int64{50, 20, 0, -5} {
		hzWantCode(t, resize(size), connect.CodeInvalidArgument)
	}
	hzWantCode(t, resize(10241), connect.CodeInvalidArgument)
	if f.api.CountRequests("POST", "/volumes/5001/actions/resize") != 1 {
		t.Fatal("rejected resizes reached Hetzner")
	}
	ops := f.ops(t, f.rw)
	if ops[0].GetAction() != "resize" || ops[0].GetBefore()["size_gb"] != "10" || ops[0].GetAfter()["size_gb"] != "50" {
		t.Fatalf("resize op = %+v", ops[0])
	}
}

func TestHetznerSSHKeyCreateAndDelete(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")

	res, err := f.srv.CreateHetznerSSHKey(ctx, &neoboxv1.CreateHetznerSSHKeyRequest{
		ConnectionId: f.rw, Name: "laptop", PublicKey: testPubKey, Labels: map[string]string{"owner": "me"},
	})
	if err != nil || res.GetSshKey().GetName() != "laptop" || res.GetSshKey().GetLabels()["owner"] != "me" || res.GetResult().GetResourceId() == "" {
		t.Fatalf("create ssh key: %+v %v", res, err)
	}
	op := res.GetResult().GetOperation()
	if op.GetResourceId() != res.GetSshKey().GetId() || op.GetResourceName() != "laptop" || !strings.Contains(op.GetRequestedSummary(), "SHA256:") {
		t.Fatalf("operation = %+v", op)
	}
	keys, err := f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: f.rw})
	if err != nil || len(keys.GetSshKeys()) != 2 {
		t.Fatalf("keys = %+v %v", keys, err)
	}

	for name, req := range map[string]*neoboxv1.CreateHetznerSSHKeyRequest{
		"garbage":     {Name: "x", PublicKey: "not a key"},
		"private key": {Name: "x", PublicKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----"},
		"multi line":  {Name: "x", PublicKey: testPubKey + "\n" + testPubKey2},
		"no name":     {Name: "  ", PublicKey: testPubKey},
	} {
		req.ConnectionId = f.rw
		if _, err := f.srv.CreateHetznerSSHKey(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}
	if n := f.api.CountRequests("POST", "/ssh_keys"); n != 1 {
		t.Fatalf("invalid keys reached Hetzner: %d POSTs", n)
	}
	_, err = f.srv.CreateHetznerSSHKey(ctx, &neoboxv1.CreateHetznerSSHKeyRequest{ConnectionId: f.rw, Name: "laptop2", PublicKey: testPubKey})
	hzWantCode(t, err, connect.CodeAlreadyExists)

	if _, err := f.srv.DeleteHetznerSSHKey(ctx, &neoboxv1.DeleteHetznerSSHKeyRequest{ConnectionId: f.rw, SshKeyId: res.GetSshKey().GetId()}); err != nil {
		t.Fatalf("delete ssh key: %v", err)
	}
	keys, _ = f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: f.rw})
	if len(keys.GetSshKeys()) != 1 {
		t.Fatalf("keys after delete = %+v", keys)
	}
	_, err = f.srv.DeleteHetznerSSHKey(ctx, &neoboxv1.DeleteHetznerSSHKeyRequest{ConnectionId: f.rw, SshKeyId: "999"})
	hzWantCode(t, err, connect.CodeNotFound)

	// The key material is not in the log beyond the fingerprint.
	for _, o := range f.ops(t, f.rw) {
		if strings.Contains(o.String(), "AAAAC3NzaC1lZDI1NTE5") {
			t.Fatalf("public key stored in the log: %v", o)
		}
	}
}

func TestHetznerSnapshotPolicyCRUD(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	if err := f.mgr.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	upsert := func(server, cron string, retention int32, enabled bool) (*neoboxv1.UpsertHetznerSnapshotPolicyResponse, error) {
		return f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
			ConnectionId: f.rw, ServerId: server, Enabled: enabled, CronExpr: cron, RetentionCount: retention, DescriptionPrefix: "web",
		})
	}

	if res, err := f.srv.GetHetznerSnapshotPolicy(ctx, &neoboxv1.GetHetznerSnapshotPolicyRequest{ConnectionId: f.rw, ServerId: "101"}); err != nil || res.GetPolicy() != nil {
		t.Fatalf("no policy yet: %+v %v", res, err)
	}
	res, err := upsert("101", "0 3 * * *", 3, true)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	p := res.GetPolicy()
	if p.GetServerId() != "101" || !p.GetEnabled() || p.GetCronExpr() != "0 3 * * *" || p.GetRetentionCount() != 3 ||
		p.GetDescriptionPrefix() != "web" || p.GetNextRunAt() == nil || p.GetUpdatedAt() == nil {
		t.Fatalf("policy = %+v", p)
	}
	// Update; disabling removes the schedule.
	res, err = upsert("101", "@daily", 5, false)
	if err != nil || res.GetPolicy().GetRetentionCount() != 5 || res.GetPolicy().GetNextRunAt() != nil || res.GetPolicy().GetEnabled() {
		t.Fatalf("update policy: %+v %v", res, err)
	}
	if _, err := upsert("102", "30 2 * * 1", 2, true); err != nil {
		t.Fatalf("upsert 102: %v", err)
	}
	list, err := f.srv.ListHetznerSnapshotPolicies(ctx, &neoboxv1.ListHetznerSnapshotPoliciesRequest{ConnectionId: f.rw})
	if err != nil || len(list.GetPolicies()) != 2 || list.GetPolicies()[0].GetServerId() != "101" {
		t.Fatalf("list = %+v %v", list, err)
	}

	for name, args := range map[string]struct {
		server, cron string
		retention    int32
	}{
		"bad cron":            {"101", "every day", 3},
		"too frequent":        {"101", "*/5 * * * *", 3},
		"zero retention":      {"101", "@daily", 0},
		"retention too large": {"101", "@daily", 51},
		"bad server id":       {"x", "@daily", 3},
	} {
		if _, err := upsert(args.server, args.cron, args.retention, true); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v, want InvalidArgument", name, err)
		}
	}
	_, err = upsert("999", "@daily", 3, true)
	hzWantCode(t, err, connect.CodeNotFound)

	if _, err := f.srv.DeleteHetznerSnapshotPolicy(ctx, &neoboxv1.DeleteHetznerSnapshotPolicyRequest{ConnectionId: f.rw, ServerId: "102"}); err != nil {
		t.Fatalf("delete policy: %v", err)
	}
	list, _ = f.srv.ListHetznerSnapshotPolicies(ctx, &neoboxv1.ListHetznerSnapshotPoliciesRequest{ConnectionId: f.rw})
	if len(list.GetPolicies()) != 1 {
		t.Fatalf("policies after delete = %+v", list)
	}
	if _, err := f.srv.ListHetznerSnapshotPolicies(asUser("u2"), &neoboxv1.ListHetznerSnapshotPoliciesRequest{ConnectionId: f.rw}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user list: %v", err)
	}
}

func TestHetznerScheduledSnapshotsKeepLastNAndSpareManualOnes(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	f.api.WithProject("tok-rw", func(p *hetznertest.Project) {
		// A manual snapshot that looks like a scheduled one, and a scheduled
		// snapshot of another server: neither may ever be deleted.
		p.Images = append(p.Images,
			hetznertest.ImageFixture{ID: 40, Type: "snapshot", Description: "web 2020-01-01 00:00 UTC", Status: "available",
				CreatedFrom: &schema.ImageCreatedFrom{ID: 101, Name: "web-01"}},
			hetznertest.ImageFixture{ID: 41, Type: "snapshot", Description: "web 2020-01-02 00:00 UTC", Status: "available",
				Labels:      map[string]string{hetzneracct.ScheduledSnapshotLabel: "true", hetzneracct.ScheduledServerLabel: "102"},
				CreatedFrom: &schema.ImageCreatedFrom{ID: 102, Name: "db-01"}},
		)
	})
	if _, err := f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
		ConnectionId: f.rw, ServerId: "101", Enabled: true, CronExpr: "0 3 * * *", RetentionCount: 2, DescriptionPrefix: "web",
	}); err != nil {
		t.Fatal(err)
	}

	scheduled := func() []string {
		var ids []string
		for id, img := range f.imageIDs(t) {
			if img.GetLabels()[hetzneracct.ScheduledSnapshotLabel] == "true" && img.GetLabels()[hetzneracct.ScheduledServerLabel] == "101" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	for i := 1; i <= 4; i++ {
		if err := f.mgr.RunSnapshotPolicy(ctx, f.rw, "101"); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		want := i
		if want > 2 {
			want = 2
		}
		if got := scheduled(); len(got) != want {
			t.Fatalf("after run %d: %d scheduled snapshots %v, want %d", i, len(got), got, want)
		}
	}
	// The two newest remain; every manual snapshot and the other server's
	// scheduled snapshot are untouched.
	got := f.imageIDs(t)
	for _, id := range []string{"31", "32", "40", "41"} {
		if got[id] == nil {
			t.Fatalf("image %s was deleted; images: %v", id, got)
		}
	}
	ids := scheduled()
	if len(ids) != 2 {
		t.Fatalf("scheduled = %v", ids)
	}
	var nums []int
	for _, id := range ids {
		n, _ := strconv.Atoi(id)
		nums = append(nums, n)
	}
	if !(nums[0] >= 9003 && nums[1] >= 9003) {
		t.Fatalf("kept the wrong snapshots: %v (want the two newest, ids 9003 and 9004)", nums)
	}
	for _, id := range ids {
		if img := got[id]; !strings.HasPrefix(img.GetDescription(), "web ") {
			t.Fatalf("description = %q", img.GetDescription())
		}
	}
	for _, p := range f.api.WriteRequests() {
		if p.Method == "DELETE" && !strings.HasPrefix(p.Path, "/images/") {
			t.Fatalf("unexpected delete %s", p.Path)
		}
		if p.Path == "/images/31" || p.Path == "/images/32" || p.Path == "/images/40" || p.Path == "/images/41" {
			t.Fatalf("protected image touched: %s %s", p.Method, p.Path)
		}
	}

	pol, _ := f.srv.GetHetznerSnapshotPolicy(ctx, &neoboxv1.GetHetznerSnapshotPolicyRequest{ConnectionId: f.rw, ServerId: "101"})
	if pol.GetPolicy().GetLastStatus() != "succeeded" || pol.GetPolicy().GetLastError() != "" || pol.GetPolicy().GetLastRunAt() == nil {
		t.Fatalf("policy after runs = %+v", pol.GetPolicy())
	}
	var scheduler, prune int
	for _, o := range f.ops(t, f.rw) {
		if o.GetActorId() != "scheduler" {
			continue
		}
		switch o.GetAction() {
		case "scheduled_snapshot":
			scheduler++
		case "prune_scheduled_snapshot":
			prune++
		}
	}
	if scheduler != 4 || prune != 2 {
		t.Fatalf("scheduler ops: %d snapshots, %d prunes", scheduler, prune)
	}
	if a := f.notif.all(); len(a) != 0 {
		t.Fatalf("unexpected alerts: %+v", a)
	}
}

func TestHetznerScheduledSnapshotFailureRecordsAndAlerts(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	if _, err := f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
		ConnectionId: f.ro, ServerId: "101", Enabled: true, CronExpr: "@daily", RetentionCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.mgr.RunSnapshotPolicy(ctx, f.ro, "101"); err == nil {
		t.Fatal("scheduled snapshot with a read-only token succeeded")
	}
	pol, _ := f.srv.GetHetznerSnapshotPolicy(ctx, &neoboxv1.GetHetznerSnapshotPolicyRequest{ConnectionId: f.ro, ServerId: "101"})
	if pol.GetPolicy().GetLastStatus() != "failed" || !strings.Contains(pol.GetPolicy().GetLastError(), "read-only") {
		t.Fatalf("policy = %+v", pol.GetPolicy())
	}
	alerts := f.notif.all()
	if len(alerts) != 1 || alerts[0].UserID != "u1" || alerts[0].Source != "hetzner" || alerts[0].ConnectionID != f.ro ||
		alerts[0].Kind != "snapshot_failed" || !strings.Contains(alerts[0].Title, "101") {
		t.Fatalf("alerts = %+v", alerts)
	}
	if ops := f.ops(t, f.ro); len(ops) != 1 || ops[0].GetStatus() != neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_FAILED ||
		ops[0].GetActorId() != "scheduler" {
		t.Fatalf("operations = %+v", ops)
	}
	// A disabled policy does nothing.
	if _, err := f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
		ConnectionId: f.rw, ServerId: "101", Enabled: false, CronExpr: "@daily", RetentionCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.mgr.RunSnapshotPolicy(ctx, f.rw, "101"); err != nil || len(f.ops(t, f.rw)) != 0 {
		t.Fatalf("disabled policy ran: %v", err)
	}
}

func TestHetznerDeleteConnectionRemovesOperationsAndPolicies(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	if _, err := f.power(t, "101", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_OFF); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
		ConnectionId: f.rw, ServerId: "101", Enabled: true, CronExpr: "@daily", RetentionCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	// The other connection's data stays.
	if _, err := f.srv.UpsertHetznerSnapshotPolicy(ctx, &neoboxv1.UpsertHetznerSnapshotPolicyRequest{
		ConnectionId: f.ro, ServerId: "101", Enabled: true, CronExpr: "@daily", RetentionCount: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.connSrv.DeleteConnection(ctx, &neoboxv1.DeleteConnectionRequest{Id: f.rw}); err != nil {
		t.Fatalf("DeleteConnection: %v", err)
	}
	ops, total, err := f.repo.ListOperations(ctx, hzrepo.OperationFilter{UserID: "u1", ConnectionID: f.rw})
	if err != nil || total != 0 || len(ops) != 0 {
		t.Fatalf("operations left: %d %v", total, err)
	}
	if _, err := f.repo.GetPolicy(ctx, f.rw, "101"); err == nil {
		t.Fatal("policy left after deleting the connection")
	}
	if _, err := f.repo.GetPolicy(ctx, f.ro, "101"); err != nil {
		t.Fatalf("other connection's policy gone: %v", err)
	}
}

func TestHetznerListOperationsFiltersAndPages(t *testing.T) {
	f := newHZWriteFixture(t)
	ctx := asUser("u1")
	for i := 0; i < 3; i++ {
		if _, err := f.power(t, "101", neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_REBOOT); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.srv.SetHetznerServerBackups(ctx, &neoboxv1.SetHetznerServerBackupsRequest{ConnectionId: f.rw, ServerId: "102", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.DetachHetznerVolume(ctx, &neoboxv1.DetachHetznerVolumeRequest{ConnectionId: f.rw, VolumeId: "5002"}); err != nil {
		t.Fatal(err)
	}

	list := func(kind neoboxv1.HetznerResourceKind, resourceID string, offset, limit int32) *neoboxv1.ListHetznerResourceOperationsResponse {
		res, err := f.srv.ListHetznerResourceOperations(ctx, &neoboxv1.ListHetznerResourceOperationsRequest{
			ConnectionId: f.rw, ResourceKind: kind, ResourceId: resourceID, Offset: offset, Limit: limit,
		})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		return res
	}
	if all := list(0, "", 0, 0); all.GetTotal() != 5 || len(all.GetOperations()) != 5 || all.GetOperations()[0].GetAction() != "detach" {
		t.Fatalf("all = %d/%d first=%s", len(all.GetOperations()), all.GetTotal(), all.GetOperations()[0].GetAction())
	}
	if p := list(0, "", 1, 2); p.GetTotal() != 5 || len(p.GetOperations()) != 2 || p.GetOperations()[0].GetAction() != "enable_backups" {
		t.Fatalf("page = %+v", p)
	}
	if v := list(neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_VOLUME, "", 0, 0); v.GetTotal() != 1 {
		t.Fatalf("volumes = %+v", v)
	}
	if s := list(neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SERVER, "101", 0, 0); s.GetTotal() != 3 {
		t.Fatalf("server 101 = %+v", s)
	}
	if other := f.ops(t, f.ro); len(other) != 0 {
		t.Fatalf("operations leaked to the other connection: %v", other)
	}
	_, err := f.srv.ListHetznerResourceOperations(asUser("u2"), &neoboxv1.ListHetznerResourceOperationsRequest{ConnectionId: f.rw})
	hzWantCode(t, err, connect.CodeNotFound)
	_, err = f.srv.ListHetznerResourceOperations(ctx, &neoboxv1.ListHetznerResourceOperationsRequest{ConnectionId: f.rw, Offset: -1})
	hzWantCode(t, err, connect.CodeInvalidArgument)
}
