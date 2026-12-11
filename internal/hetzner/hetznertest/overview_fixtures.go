package hetznertest

import (
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// OverviewData holds fake project resources for overview integration tests.
type OverviewData struct {
	Pricing       schema.Pricing
	Servers       []schema.Server
	Volumes       []schema.Volume
	Images        []schema.Image
	Firewalls     []schema.Firewall
	Networks      []schema.Network
	LoadBalancers []schema.LoadBalancer
	PrimaryIPs    []schema.PrimaryIP
	FloatingIPs   []schema.FloatingIP
}

// locFSN1 is a shared test location.
func locFSN1() schema.Location {
	return schema.Location{ID: 1, Name: "fsn1", City: "Falkenstein", Country: "DE", NetworkZone: "eu-central"}
}

func locHEL1() schema.Location {
	return schema.Location{ID: 2, Name: "hel1", City: "Helsinki", Country: "FI", NetworkZone: "eu-central"}
}

// DefaultOverviewPricing returns EUR net prices used by overview tests.
func DefaultOverviewPricing() schema.Pricing {
	return schema.Pricing{
		Currency: "EUR",
		VATRate:  "19.00",
		ServerBackup: schema.PricingServerBackup{
			Percentage: "20",
		},
		Volume: schema.PricingVolume{
			PricePerGBPerMonth: schema.Price{Net: "0.0500", Gross: "0.0595"},
		},
		Image: schema.PricingImage{
			PricePerGBMonth: schema.Price{Net: "0.0120", Gross: "0.0143"},
		},
		PrimaryIPs: []schema.PricingPrimaryIP{
			{
				Type: "ipv4",
				Prices: []schema.PricingPrimaryIPTypePrice{
					{Location: "fsn1", PriceMonthly: schema.Price{Net: "0.5000", Gross: "0.5950"}},
				},
			},
			{
				Type: "ipv6",
				Prices: []schema.PricingPrimaryIPTypePrice{
					{Location: "fsn1", PriceMonthly: schema.Price{Net: "0", Gross: "0"}},
				},
			},
		},
		FloatingIPs: []schema.PricingFloatingIPType{
			{
				Type: "ipv4",
				Prices: []schema.PricingFloatingIPTypePrice{
					{Location: "fsn1", PriceMonthly: schema.Price{Net: "3.0000", Gross: "3.5700"}},
				},
			},
		},
		ServerTypes: []schema.PricingServerType{
			{
				ID: 22, Name: "cx22",
				Prices: []schema.PricingServerTypePrice{
					{Location: "fsn1", PriceMonthly: schema.Price{Net: "4.9000", Gross: "5.8310"}, IncludedTraffic: 1 << 40},
					{Location: "hel1", PriceMonthly: schema.Price{Net: "5.5000", Gross: "6.5450"}, IncludedTraffic: 1 << 40},
				},
			},
		},
		LoadBalancerTypes: []schema.PricingLoadBalancerType{
			{
				ID: 1, Name: "lb11",
				Prices: []schema.PricingLoadBalancerTypePrice{
					{Location: "fsn1", PriceMonthly: schema.Price{Net: "5.8300", Gross: "6.9377"}},
				},
			},
		},
	}
}

// RichOverviewProject builds a project that exercises counts, cost, and findings.
func RichOverviewProject() *Project {
	backupWin := "22-06"
	attachedVol := int64(101)
	outTraffic := uint64((1 << 40) * 85 / 100)
	imgSize := float32(10)
	now := time.Now().UTC().Truncate(time.Second)

	servers := []schema.Server{
		{
			ID: 101, Name: "web", Status: "running", Created: now,
			ServerType:      schema.ServerType{ID: 22, Name: "cx22", Cores: 2, Memory: 4, Disk: 40},
			Location:        locFSN1(),
			BackupWindow:    &backupWin,
			IncludedTraffic: 1 << 40,
			OutgoingTraffic: &outTraffic,
		},
		{
			ID: 102, Name: "idle", Status: "off", Created: now,
			ServerType: schema.ServerType{ID: 22, Name: "cx22", Cores: 2, Memory: 4, Disk: 40},
			Location:   locFSN1(),
		},
	}

	snapName := "snap-a"
	backupName := "backup-a"

	overview := &OverviewData{
		Pricing: DefaultOverviewPricing(),
		Servers: servers,
		Volumes: []schema.Volume{
			{ID: 201, Name: "data", Size: 100, Status: "available", Location: locFSN1(), Server: &attachedVol, Created: now},
			{ID: 202, Name: "orphan", Size: 50, Status: "available", Location: locFSN1(), Created: now},
		},
		Images: []schema.Image{
			{ID: 301, Type: "snapshot", Status: "available", Description: "snap-a", Name: &snapName, ImageSize: &imgSize, DiskSize: 10, Created: &now},
			{ID: 302, Type: "backup", Status: "available", Description: "backup-a", Name: &backupName, ImageSize: &imgSize, DiskSize: 10, Created: &now},
			{ID: 303, Type: "system", Status: "available", Description: "ubuntu", DiskSize: 5},
		},
		Firewalls:     []schema.Firewall{{ID: 401, Name: "fw1"}},
		Networks:      []schema.Network{{ID: 501, Name: "net1", IPRange: "10.0.0.0/16"}},
		LoadBalancers: []schema.LoadBalancer{{ID: 601, Name: "lb1", Location: locFSN1(), LoadBalancerType: schema.LoadBalancerType{ID: 1, Name: "lb11"}}},
		PrimaryIPs: []schema.PrimaryIP{
			{ID: 701, Name: "pip-used", IP: "203.0.113.1", Type: "ipv4", Location: locFSN1(), AssigneeID: ptrInt64(101), AssigneeType: "server"},
			{ID: 702, Name: "pip-free", IP: "203.0.113.2", Type: "ipv4", Location: locFSN1()},
			{ID: 703, Name: "pip6-free", IP: "2001:db8::1", Type: "ipv6", Location: locFSN1()},
		},
		FloatingIPs: []schema.FloatingIP{
			{ID: 801, Name: "fip-used", IP: "198.51.100.1", Type: "ipv4", HomeLocation: locFSN1(), Server: ptrInt64(101)},
			{ID: 802, Name: "fip-free", IP: "198.51.100.2", Type: "ipv4", HomeLocation: locFSN1()},
		},
	}

	return &Project{
		SSHKeys:  []SSHKey{{ID: 1, Name: "main", Fingerprint: "fp", PublicKey: "ssh-rsa main"}},
		Overview: overview,
	}
}

func ptrInt64(v int64) *int64 { return &v }
