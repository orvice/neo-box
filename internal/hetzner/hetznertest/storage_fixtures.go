package hetznertest

import (
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// VolumeFixture is fake volume state.
type VolumeFixture struct {
	ID          int64
	Name        string
	Size        int
	Location    string
	Status      string
	ServerID    *int64
	Format      *string
	LinuxDevice string
	Labels      map[string]string
}

// ImageFixture is fake image state.
type ImageFixture struct {
	ID          int64
	Name        string
	Description string
	Type        string
	ImageSize   float32
	DiskSize    float32
	Created     time.Time
	CreatedFrom *schema.ImageCreatedFrom
	Status      string
	Labels      map[string]string
}

// ServerFixture is fake server detail for name / private-net resolution.
type ServerFixture struct {
	ID          int64
	Name        string
	PrivateNets []ServerPrivateNetFixture
}

// ServerPrivateNetFixture maps a server to a private network IP.
type ServerPrivateNetFixture struct {
	NetworkID int64
	IP        string
}

// FirewallFixture is fake firewall state.
type FirewallFixture struct {
	ID        int64
	Name      string
	Labels    map[string]string
	Rules     []schema.FirewallRule
	AppliedTo []schema.FirewallResource
}

// NetworkFixture is fake private network state.
type NetworkFixture struct {
	ID      int64
	Name    string
	IPRange string
	Subnets []schema.NetworkSubnet
	Routes  []schema.NetworkRoute
	Servers []int64
	Labels  map[string]string
}

// LoadBalancerFixture is fake load balancer state.
type LoadBalancerFixture struct {
	LB schema.LoadBalancer
}

// PrimaryIPFixture is fake primary IP state.
type PrimaryIPFixture struct {
	IP schema.PrimaryIP
}

// FloatingIPFixture is fake floating IP state.
type FloatingIPFixture struct {
	IP schema.FloatingIP
}

// DefaultLocation is reused across fixtures.
func DefaultLocation(name string) schema.Location {
	if name == "" {
		name = "fsn1"
	}
	return schema.Location{Name: name, NetworkZone: "eu-central"}
}

// DefaultPricing returns a minimal pricing payload for volume cost tests.
func DefaultPricing() schema.Pricing {
	return schema.Pricing{
		Currency: "EUR",
		Volume: schema.PricingVolume{
			PricePerGBPerMonth: schema.Price{Net: "0.05", Gross: "0.0595"},
		},
	}
}
