package hetzneracct_test

import (
	"testing"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner/hetznertest"
	"go.orx.me/apps/neo-box/internal/hetzneracct"
)

func TestEstimateMonthlyCostFromFixturePricing(t *testing.T) {
	p := hetznertest.DefaultOverviewPricing()
	pricing := hcloud.Pricing{
		Currency:     p.Currency,
		ServerBackup: hcloud.ServerBackupPricing{Percentage: p.ServerBackup.Percentage},
		Volume:       hcloud.VolumePricing{PerGBMonthly: hcloud.Price{Net: p.Volume.PricePerGBPerMonth.Net}},
		Image:        hcloud.ImagePricing{PerGBMonth: hcloud.Price{Net: p.Image.PricePerGBMonth.Net}},
		PrimaryIPs: []hcloud.PrimaryIPPricing{
			{Type: "ipv4", Pricings: []hcloud.PrimaryIPTypePricing{
				{Location: "fsn1", Monthly: hcloud.PrimaryIPPrice{Net: "0.5000"}},
			}},
		},
		FloatingIPs: []hcloud.FloatingIPTypePricing{
			{Type: hcloud.FloatingIPTypeIPv4, Pricings: []hcloud.FloatingIPTypeLocationPricing{
				{Location: &hcloud.Location{Name: "fsn1"}, Monthly: hcloud.Price{Net: "3.0000"}},
			}},
		},
		ServerTypes: []hcloud.ServerTypePricing{
			{ServerType: &hcloud.ServerType{Name: "cx22"}, Pricings: []hcloud.ServerTypeLocationPricing{
				{Location: &hcloud.Location{Name: "fsn1"}, Monthly: hcloud.Price{Net: "4.9000"}},
				{Location: &hcloud.Location{Name: "hel1"}, Monthly: hcloud.Price{Net: "5.5000"}},
			}},
		},
		LoadBalancerTypes: []hcloud.LoadBalancerTypePricing{
			{LoadBalancerType: &hcloud.LoadBalancerType{Name: "lb11"}, Pricings: []hcloud.LoadBalancerTypeLocationPricing{
				{Location: &hcloud.Location{Name: "fsn1"}, Monthly: hcloud.Price{Net: "5.8300"}},
			}},
		},
	}

	fsn1 := &hcloud.Location{Name: "fsn1"}
	outTraffic := uint64((1 << 40) * 85 / 100)
	servers := []*hcloud.Server{
		{ID: 1, Name: "web", Location: fsn1, ServerType: &hcloud.ServerType{Name: "cx22"}, BackupWindow: "22-06", IncludedTraffic: 1 << 40, OutgoingTraffic: outTraffic},
		{ID: 2, Name: "idle", Location: fsn1, ServerType: &hcloud.ServerType{Name: "cx22"}, Status: hcloud.ServerStatusOff},
	}
	volumes := []*hcloud.Volume{
		{ID: 1, Name: "data", Size: 100, Server: servers[0]},
		{ID: 2, Name: "orphan", Size: 50},
	}
	snapshots := []*hcloud.Image{{ID: 1, Type: hcloud.ImageTypeSnapshot, ImageSize: 10}}
	primary := []*hcloud.PrimaryIP{
		{ID: 1, Type: hcloud.PrimaryIPTypeIPv4, Location: fsn1, AssigneeID: 1},
		{ID: 2, Type: hcloud.PrimaryIPTypeIPv4, Location: fsn1},
		{ID: 3, Type: hcloud.PrimaryIPTypeIPv6, Location: fsn1},
	}
	floating := []*hcloud.FloatingIP{
		{ID: 1, Type: hcloud.FloatingIPTypeIPv4, HomeLocation: fsn1, Server: servers[0]},
		{ID: 2, Type: hcloud.FloatingIPTypeIPv4, HomeLocation: fsn1},
	}
	lbs := []*hcloud.LoadBalancer{{ID: 1, Location: fsn1, LoadBalancerType: &hcloud.LoadBalancerType{Name: "lb11"}}}

	e := hetzneracct.EstimateMonthlyCost(pricing, hetzneracct.OverviewBillableInputs{
		Servers: servers, Volumes: volumes, SnapshotImages: snapshots,
		PrimaryIPs: primary, FloatingIPs: floating, LoadBalancers: lbs,
	})

	assertFloat(t, "servers", e.ServersEURNet, 9.80)
	assertFloat(t, "backups", e.BackupsEURNet, 0.98)
	assertFloat(t, "primary ipv4", e.PrimaryIPv4EUR, 1.00)
	assertFloat(t, "volumes", e.VolumesEURNet, 7.50)
	assertFloat(t, "snapshots", e.SnapshotsEURNet, 0.12)
	assertFloat(t, "load balancers", e.LoadBalancersEUR, 5.83)
	assertFloat(t, "floating", e.FloatingIPsEUR, 6.00)
	assertFloat(t, "total", e.TotalEURNet, 31.23)
	if !e.Complete {
		t.Fatal("expected complete estimate")
	}
}

func assertFloat(t *testing.T, label string, got, want float64) {
	t.Helper()
	const eps = 0.001
	if got-want > eps || want-got > eps {
		t.Fatalf("%s: got %v want %v", label, got, want)
	}
}
