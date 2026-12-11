package hetzneracct

import (
	"net"
	"testing"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

func TestLoadBalancerFromHcloud_mapsPrivateNetIPs(t *testing.T) {
	lb := &hcloud.LoadBalancer{
		ID:   1,
		Name: "lb",
		PrivateNet: []hcloud.LoadBalancerPrivateNet{
			{IP: net.ParseIP("10.0.0.2")},
			{IP: net.ParseIP("10.0.0.3")},
		},
		PublicNet: hcloud.LoadBalancerPublicNet{
			IPv4: hcloud.LoadBalancerPublicNetIPv4{IP: net.ParseIP("203.0.113.1")},
		},
	}
	row := loadBalancerFromHcloud(lb)
	if len(row.PrivateIPs) != 2 {
		t.Fatalf("private IPs: got %v want 2 entries", row.PrivateIPs)
	}
	if row.PrivateIPs[0] != "10.0.0.2" || row.PrivateIPs[1] != "10.0.0.3" {
		t.Fatalf("private IP values: %v", row.PrivateIPs)
	}
	if len(row.IPv4) != 1 || row.IPv4[0] != "203.0.113.1" {
		t.Fatalf("public ipv4: %v", row.IPv4)
	}
}
