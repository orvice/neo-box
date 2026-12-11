package application

import (
	"math"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"

	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

func ptrInt64(v int64) *int64 { return &v }

func storageNetworkingProject() *hetznertest.Project {
	srvID := int64(7)
	port := "443"
	inDesc := "https"
	fwRules := []schema.FirewallRule{
		{
			Direction: "in", Protocol: "tcp", Port: &port,
			SourceIPs: []string{"0.0.0.0/0"}, DestinationIPs: []string{},
			Description: &inDesc,
		},
		{
			Direction: "out", Protocol: "icmp",
			SourceIPs: []string{}, DestinationIPs: []string{"0.0.0.0/0"},
		},
	}
	sel := "role=web"
	fwApplied := []schema.FirewallResource{
		{Type: "server", Server: &schema.FirewallResourceServer{ID: srvID}},
		{Type: "label_selector", LabelSelector: &schema.FirewallResourceLabelSelector{Selector: sel}},
	}
	created := time.Date(2024, 6, 1, 8, 0, 0, 0, time.UTC)
	assignee := srvID
	return &hetznertest.Project{
		ServerRefs: []hetznertest.ServerFixture{
			{ID: srvID, Name: "app-1", PrivateNets: []hetznertest.ServerPrivateNetFixture{{NetworkID: 55, IP: "10.0.1.4"}}},
		},
		Volumes: []hetznertest.VolumeFixture{
			{ID: 1, Name: "data-a", Size: 100, Location: "fsn1", Status: "available", LinuxDevice: "", Labels: map[string]string{"env": "prod"}},
			{ID: 2, Name: "data-b", Size: 50, Location: "fsn1", Status: "available", ServerID: ptrInt64(srvID), Format: strPtr("ext4"), LinuxDevice: "/dev/disk/by-id/scsi-0HC_Volume_2"},
			{ID: 3, Name: "page-three", Size: 10, Location: "nbg1", Status: "available"},
		},
		Images: []hetznertest.ImageFixture{
			{
				ID: 101, Name: "snap-app", Description: "app snapshot", Type: "snapshot",
				ImageSize: 2.5, DiskSize: 40, Status: "available",
				Created: created, CreatedFrom: &schema.ImageCreatedFrom{ID: srvID, Name: "app-1"},
				Labels: map[string]string{"tier": "gold"},
			},
			{ID: 102, Name: "nightly", Type: "backup", ImageSize: 3, DiskSize: 40, Status: "available", Created: created},
			{ID: 999, Name: "ubuntu-22", Type: "system", ImageSize: 1, DiskSize: 5, Status: "available"},
		},
		Firewalls: []hetznertest.FirewallFixture{
			{ID: 11, Name: "edge", Labels: map[string]string{"tier": "edge"}, Rules: fwRules, AppliedTo: fwApplied},
		},
		Networks: []hetznertest.NetworkFixture{
			{
				ID: 55, Name: "private-a", IPRange: "10.0.0.0/16",
				Subnets: []schema.NetworkSubnet{{Type: "cloud", IPRange: "10.0.1.0/24", NetworkZone: "eu-central", Gateway: "10.0.0.1"}},
				Routes:  []schema.NetworkRoute{{Destination: "0.0.0.0/0", Gateway: "10.0.0.1"}},
				Servers: []int64{srvID},
			},
		},
		LoadBalancers: []hetznertest.LoadBalancerFixture{{
			LB: schema.LoadBalancer{
				ID: 21, Name: "public-lb",
				Location:         hetznertest.DefaultLocation("fsn1"),
				LoadBalancerType: schema.LoadBalancerType{ID: 1, Name: "lb11"},
				Algorithm:        schema.LoadBalancerAlgorithm{Type: "round_robin"},
				PublicNet: schema.LoadBalancerPublicNet{
					Enabled: true,
					IPv4:    schema.LoadBalancerPublicNetIPv4{IP: "203.0.113.10"},
					IPv6:    schema.LoadBalancerPublicNetIPv6{IP: "2001:db8::1"},
				},
				PrivateNet: []schema.LoadBalancerPrivateNet{
					{Network: 55, IP: "10.0.0.5"},
				},
				Services: []schema.LoadBalancerService{{
					Protocol: "http", ListenPort: 80, DestinationPort: 8080,
					HealthCheck: &schema.LoadBalancerServiceHealthCheck{
						Protocol: "http", Port: 8080, Interval: 15, Timeout: 10, Retries: 3,
						HTTP: &schema.LoadBalancerServiceHealthCheckHTTP{Domain: "app.local", Path: "/health"},
					},
				}},
				Targets: []schema.LoadBalancerTarget{{
					Type: "server", Server: &schema.LoadBalancerTargetServer{ID: srvID},
					HealthStatus: []schema.LoadBalancerTargetHealthStatus{{Status: "healthy", ListenPort: 80}},
				}},
				IncludedTraffic: 1_000_000_000, OutgoingTraffic: ptrUint64(200), IngoingTraffic: ptrUint64(100),
				Labels: map[string]string{"role": "lb"},
			},
		}},
		PrimaryIPs: []hetznertest.PrimaryIPFixture{{
			IP: schema.PrimaryIP{
				ID: 31, Name: "primary-v4", IP: "203.0.113.5", Type: "ipv4",
				Location:   hetznertest.DefaultLocation("fsn1"),
				AssigneeID: &assignee, AssigneeType: "server", AutoDelete: true,
				DNSPtr: []schema.PrimaryIPDNSPTR{{IP: "203.0.113.5", DNSPtr: "app.example.com"}},
				Labels: map[string]string{"role": "primary"},
			},
		}},
		FloatingIPs: []hetznertest.FloatingIPFixture{{
			IP: schema.FloatingIP{
				ID: 41, Name: "float-1", IP: "198.51.100.9", Type: "ipv4",
				HomeLocation: hetznertest.DefaultLocation("fsn1"), Server: &srvID,
				DNSPtr: []schema.FloatingIPDNSPtr{{IP: "198.51.100.9", DNSPtr: "float.example.com"}},
			},
		}},
	}
}

func ptrUint64(v uint64) *uint64 { return &v }

func newStorageFixture(t *testing.T) (*hzFixture, *neoboxv1.Connection) {
	t.Helper()
	f := newHZFixture(t)
	api := f.api
	api.AddToken("tok-storage", storageNetworkingProject())
	conn := f.createConn(t, "u1", "Storage net", "tok-storage")
	return f, conn
}

func TestHetznerListVolumesAndImages(t *testing.T) {
	f, conn := newStorageFixture(t)
	ctx := asUser("u1")

	vols, err := f.srv.ListHetznerVolumes(ctx, &neoboxv1.ListHetznerVolumesRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("ListHetznerVolumes: %v", err)
	}
	if len(vols.GetVolumes()) != 3 {
		t.Fatalf("expected 3 volumes across pages, got %d", len(vols.GetVolumes()))
	}
	var attached *neoboxv1.HetznerVolume
	for _, v := range vols.GetVolumes() {
		if v.GetId() == "2" {
			attached = v
			break
		}
	}
	if attached == nil || attached.GetServerId() != "7" || attached.GetServerName() != "app-1" ||
		attached.GetFormat() != "ext4" || attached.GetLinuxDevice() == "" {
		t.Fatalf("attached volume mapping: %+v", attached)
	}
	wantCost := 100.0 * 0.05
	if math.Abs(attached.GetEstimatedMonthlyEurNet()-50*0.05) > 1e-9 {
		t.Fatalf("attached volume cost: got %v want %v", attached.GetEstimatedMonthlyEurNet(), 50*0.05)
	}
	for _, v := range vols.GetVolumes() {
		if v.GetId() == "1" && math.Abs(v.GetEstimatedMonthlyEurNet()-wantCost) > 1e-9 {
			t.Fatalf("volume 1 cost: got %v want %v", v.GetEstimatedMonthlyEurNet(), wantCost)
		}
	}

	imgs, err := f.srv.ListHetznerImages(ctx, &neoboxv1.ListHetznerImagesRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("ListHetznerImages: %v", err)
	}
	if len(imgs.GetImages()) != 2 {
		t.Fatalf("images: got %d", len(imgs.GetImages()))
	}
	types := f.api.LastImageListTypes("tok-storage")
	if !slices.Contains(types, "snapshot") || !slices.Contains(types, "backup") {
		t.Fatalf("image list type filters: %v", types)
	}
	for _, img := range imgs.GetImages() {
		if img.GetType() == neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_UNSPECIFIED {
			t.Fatalf("unexpected image type for %s", img.GetId())
		}
	}
	snap := imgs.GetImages()[0]
	if snap.GetId() != "101" || snap.GetSourceServerId() != "7" || snap.GetSourceServerName() != "app-1" ||
		snap.GetCreatedAt() == nil {
		t.Fatalf("snapshot fields: %+v", snap)
	}

	_, err = f.srv.ListHetznerVolumes(asUser("u2"), &neoboxv1.ListHetznerVolumesRequest{ConnectionId: conn.GetId()})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user volumes: %v", err)
	}
}

func TestHetznerListNetworkingResources(t *testing.T) {
	f, conn := newStorageFixture(t)
	ctx := asUser("u1")

	fws, err := f.srv.ListHetznerFirewalls(ctx, &neoboxv1.ListHetznerFirewallsRequest{ConnectionId: conn.GetId()})
	if err != nil || len(fws.GetFirewalls()) != 1 {
		t.Fatalf("firewalls: %+v err=%v", fws, err)
	}
	fw := fws.GetFirewalls()[0]
	if len(fw.GetRules()) != 2 || fw.GetAppliedTo().GetServerIds()[0] != "7" {
		t.Fatalf("firewall rules/applied: %+v", fw)
	}
	if fw.GetRules()[0].GetDirection() != neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_INBOUND {
		t.Fatalf("rule direction: %+v", fw.GetRules()[0])
	}

	nets, err := f.srv.ListHetznerNetworks(ctx, &neoboxv1.ListHetznerNetworksRequest{ConnectionId: conn.GetId()})
	if err != nil || len(nets.GetNetworks()) != 1 {
		t.Fatalf("networks: %+v err=%v", nets, err)
	}
	net := nets.GetNetworks()[0]
	if net.GetIpRange() != "10.0.0.0/16" || len(net.GetSubnets()) != 1 || len(net.GetRoutes()) != 1 {
		t.Fatalf("network layout: %+v", net)
	}
	if net.GetServers()[0].GetName() != "app-1" || net.GetServers()[0].GetIp() != "10.0.1.4" {
		t.Fatalf("network server: %+v", net.GetServers()[0])
	}

	lbs, err := f.srv.ListHetznerLoadBalancers(ctx, &neoboxv1.ListHetznerLoadBalancersRequest{ConnectionId: conn.GetId()})
	if err != nil || len(lbs.GetLoadBalancers()) != 1 {
		t.Fatalf("load balancers: %+v err=%v", lbs, err)
	}
	lb := lbs.GetLoadBalancers()[0]
	if lb.GetAlgorithm() != "round_robin" || len(lb.GetIpv4()) != 1 || lb.GetPrivateIps()[0] != "10.0.0.5" ||
		lb.GetTargets()[0].GetHealthStatus() != neoboxv1.HetznerLoadBalancerHealthStatus_HETZNER_LOAD_BALANCER_HEALTH_STATUS_HEALTHY {
		t.Fatalf("lb fields: %+v", lb)
	}
	if lb.GetServices()[0].GetHealthCheck().GetHttpPath() != "/health" {
		t.Fatalf("lb health check: %+v", lb.GetServices()[0])
	}

	pips, err := f.srv.ListHetznerPrimaryIPs(ctx, &neoboxv1.ListHetznerPrimaryIPsRequest{ConnectionId: conn.GetId()})
	if err != nil || len(pips.GetPrimaryIps()) != 1 {
		t.Fatalf("primary ips: %+v err=%v", pips, err)
	}
	pip := pips.GetPrimaryIps()[0]
	if !pip.GetAutoDelete() || pip.GetDnsPtr() != "app.example.com" || pip.GetServerName() != "app-1" {
		t.Fatalf("primary ip: %+v", pip)
	}

	hips, err := f.srv.ListHetznerFloatingIPs(ctx, &neoboxv1.ListHetznerFloatingIPsRequest{ConnectionId: conn.GetId()})
	if err != nil || len(hips.GetFloatingIps()) != 1 {
		t.Fatalf("floating ips: %+v err=%v", hips, err)
	}
	hip := hips.GetFloatingIps()[0]
	if hip.GetHomeLocation() != "fsn1" || hip.GetServerName() != "app-1" || hip.GetDnsPtr() != "float.example.com" {
		t.Fatalf("floating ip: %+v", hip)
	}

	cfID := seedCloudflareConnection(t, f.conns, "u1")
	_, err = f.srv.ListHetznerFirewalls(ctx, &neoboxv1.ListHetznerFirewallsRequest{ConnectionId: cfID})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("wrong provider: %v", err)
	}
}

func TestHetznerSSHKeyFieldsAndVolumePricingDegrade(t *testing.T) {
	f, conn := newStorageFixture(t)
	ctx := asUser("u1")

	keys, err := f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("ssh keys: %v", err)
	}
	// tok-storage project has no SSH keys in fixture; use tok-live from base fixture via separate conn
	conn2 := f.createConn(t, "u1", "Live keys", "tok-live")
	keys, err = f.srv.ListHetznerSSHKeys(ctx, &neoboxv1.ListHetznerSSHKeysRequest{ConnectionId: conn2.GetId()})
	if err != nil || keys.GetSshKeys()[0].GetCreatedAt() == nil || keys.GetSshKeys()[0].GetPublicKey() == "" {
		t.Fatalf("ssh key fields: %+v err=%v", keys, err)
	}
	_ = conn

	f.api.SetFail("GET", "/pricing", 10, 500, "server_error")
	vols, err := f.srv.ListHetznerVolumes(ctx, &neoboxv1.ListHetznerVolumesRequest{ConnectionId: conn.GetId()})
	if err != nil {
		t.Fatalf("volumes after pricing fail: %v", err)
	}
	for _, v := range vols.GetVolumes() {
		if v.GetEstimatedMonthlyEurNet() != 0 {
			t.Fatalf("expected zero cost when pricing fails, got %v on %s", v.GetEstimatedMonthlyEurNet(), v.GetId())
		}
	}
}

func TestHetznerVolumesPagination(t *testing.T) {
	f := newHZFixture(t)
	vols := make([]hetznertest.VolumeFixture, 0, 51)
	for i := 1; i <= 51; i++ {
		vols = append(vols, hetznertest.VolumeFixture{ID: int64(i), Name: "vol", Size: 1, Location: "fsn1", Status: "available"})
	}
	f.api.AddToken("tok-pages", &hetznertest.Project{Volumes: vols})
	conn := f.createConn(t, "u1", "Paged", "tok-pages")
	res, err := f.srv.ListHetznerVolumes(asUser("u1"), &neoboxv1.ListHetznerVolumesRequest{ConnectionId: conn.GetId()})
	if err != nil || len(res.GetVolumes()) != 51 {
		t.Fatalf("pagination: len=%d err=%v", len(res.GetVolumes()), err)
	}
}
