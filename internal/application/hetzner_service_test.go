package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/time/rate"
	"google.golang.org/protobuf/encoding/protojson"

	"go.orx.me/apps/neo-box/internal/cloudflare"
	"go.orx.me/apps/neo-box/internal/connection"
	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	connmemory "go.orx.me/apps/neo-box/internal/repo/connection/memory"
	hzmemory "go.orx.me/apps/neo-box/internal/repo/hetzner/memory"
	"go.orx.me/apps/neo-box/internal/secretbox"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

type hzFixture struct {
	api     *hetznertest.Server
	conns   *connmemory.Store
	svc     *connection.Service
	connSrv *ConnectionServiceServer
	srv     *HetznerServiceServer
}

func newHZFixture(t *testing.T) *hzFixture {
	t.Helper()
	api := hetznertest.New()
	t.Cleanup(api.Close)
	api.AddToken("tok-live", &hetznertest.Project{
		SSHKeys: []hetznertest.SSHKey{
			{ID: 42, Name: "deploy", Fingerprint: "aa:bb", PublicKey: "ssh-rsa AAA"},
		},
	})
	api.AddToken("tok-empty", nil)
	api.AddToken("tok-rotate-new", &hetznertest.Project{
		SSHKeys: []hetznertest.SSHKey{
			{ID: 42, Name: "deploy", Fingerprint: "aa:bb", PublicKey: "ssh-rsa AAA"},
		},
	})

	cipher, _ := secretbox.NewCipher("0123456789abcdef0123456789abcdef")
	conns := connmemory.New()
	svc := connection.NewService(conns, cipher)
	m := hetzneracct.New(hetzneracct.Config{
		Endpoint:     api.URL(),
		RetryBackoff: func(int) time.Duration { return time.Millisecond },
		Limiter:      func() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) },
	}, hzmemory.New(), svc)
	svc.Register(m.ConnectionProvider())

	f := &hzFixture{api: api, conns: conns, svc: svc, connSrv: NewConnectionServiceServer(), srv: NewHetznerServiceServer()}
	f.connSrv.SetService(svc)
	f.srv.SetDeps(m, svc)
	return f
}

func (f *hzFixture) createConn(t *testing.T, user, name, token string) *neoboxv1.Connection {
	t.Helper()
	res, err := f.connSrv.CreateConnection(asUser(user), &neoboxv1.CreateConnectionRequest{
		Name: name,
		Settings: &neoboxv1.CreateConnectionRequest_HetznerCloud{
			HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{ApiToken: token},
		},
	})
	if err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	return res.GetConnection()
}

func TestHetznerConnectionLifecycleAndSSHKeys(t *testing.T) {
	f := newHZFixture(t)
	ctx := asUser("u1")

	_, err := f.connSrv.CreateConnection(ctx, &neoboxv1.CreateConnectionRequest{
		Name: "bad",
		Settings: &neoboxv1.CreateConnectionRequest_HetznerCloud{
			HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{ApiToken: "tok-unknown"},
		},
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("bad token on create: %v", err)
	}

	conn := f.createConn(t, "u1", "Hetzner Main", "tok-live")
	if conn.GetProvider() != neoboxv1.Provider_PROVIDER_HETZNER_CLOUD ||
		conn.GetStatus() != neoboxv1.ConnectionStatus_CONNECTION_STATUS_OK {
		t.Fatalf("unexpected connection: %+v", conn)
	}
	raw, _ := protojson.Marshal(conn)
	if strings.Contains(string(raw), "tok-live") {
		t.Fatalf("response leaks token: %s", raw)
	}

	f.createConn(t, "u1", "Empty project", "tok-empty")

	upd, err := f.connSrv.UpdateConnection(ctx, &neoboxv1.UpdateConnectionRequest{
		Id: conn.GetId(), Name: "Renamed",
		Settings: &neoboxv1.UpdateConnectionRequest_HetznerCloud{
			HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{},
		},
	})
	if err != nil || upd.GetConnection().GetName() != "Renamed" {
		t.Fatalf("rename without token: %v %+v", err, upd)
	}

	rot, err := f.connSrv.UpdateConnection(ctx, &neoboxv1.UpdateConnectionRequest{
		Id: conn.GetId(), Name: "Renamed",
		Settings: &neoboxv1.UpdateConnectionRequest_HetznerCloud{
			HetznerCloud: &neoboxv1.HetznerCloudConnectionSettings{ApiToken: "tok-rotate-new"},
		},
	})
	if err != nil {
		t.Fatalf("rotate token: %v", err)
	}
	f.api.RevokeToken("tok-live")
	test, err := f.connSrv.TestConnection(ctx, &neoboxv1.TestConnectionRequest{Id: rot.GetConnection().GetId()})
	if err != nil || test.GetConnection().GetStatus() != neoboxv1.ConnectionStatus_CONNECTION_STATUS_OK {
		t.Fatalf("TestConnection after rotate: %v %+v", err, test)
	}

	keys, err := f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: conn.GetId()})
	if err != nil || len(keys.GetSshKeys()) != 1 || keys.GetSshKeys()[0].GetName() != "deploy" {
		t.Fatalf("ListHetznerSSHKeys: %+v err=%v", keys, err)
	}

	_, err = f.srv.ListHetznerSSHKeys(asUser("u2"), &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user: %v", err)
	}

	cfID := seedCloudflareConnection(t, f.conns, "u1")
	_, err = f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: cfID})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("wrong provider: %v", err)
	}

	f.api.RevokeToken("tok-rotate-new")
	_, err = f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("live 401: %v", err)
	}
	stored, err := f.conns.Get(ctx, "u1", conn.GetId())
	if err != nil || stored.Status != connrepo.StatusError {
		t.Fatalf("connection status after 401: %+v err=%v", stored, err)
	}

	_, err = f.connSrv.DeleteConnection(ctx, &neoboxv1.DeleteConnectionRequest{Id: conn.GetId()})
	if err != nil {
		t.Fatalf("DeleteConnection: %v", err)
	}
}

func seedCloudflareConnection(t *testing.T, store *connmemory.Store, user string) string {
	t.Helper()
	cfg, err := json.Marshal(cloudflare.ConnectionConfig{AccountID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"})
	if err != nil {
		t.Fatal(err)
	}
	c := &connrepo.Connection{
		ID: "cf-seed-1", UserID: user, Provider: cloudflare.ProviderType, Name: "cf",
		Config: cfg, SecretCiphertext: "{}", Status: connrepo.StatusOK,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Create(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c.ID
}
