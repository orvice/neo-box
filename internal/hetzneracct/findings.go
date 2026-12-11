package hetzneracct

import (
	"fmt"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

// Finding is one read-only overview finding computed in memory.
type Finding struct {
	Kind         string
	Title        string
	Detail       string
	ResourceID   string
	ResourceName string
}

const (
	FindingUnattachedVolume     = "unattached_volume"
	FindingUnattachedPrimaryIP  = "unattached_primary_ip"
	FindingUnattachedFloatingIP = "unattached_floating_ip"
	FindingServerTrafficQuotaHi = "server_traffic_quota_high"
	FindingServerPoweredOff     = "server_powered_off"
)

// ComputeFindings evaluates read-only waste and quota findings from loaded resources.
func ComputeFindings(servers []*hcloud.Server, volumes []*hcloud.Volume, primaryIPs []*hcloud.PrimaryIP, floatingIPs []*hcloud.FloatingIP) []Finding {
	var out []Finding

	for _, vol := range volumes {
		if vol == nil || vol.Server != nil {
			continue
		}
		out = append(out, Finding{
			Kind:         FindingUnattachedVolume,
			Title:        "Unattached volume",
			Detail:       fmt.Sprintf("Volume %q is not attached to a server but still incurs monthly storage charges.", vol.Name),
			ResourceID:   fmt.Sprintf("%d", vol.ID),
			ResourceName: vol.Name,
		})
	}

	for _, pip := range primaryIPs {
		if pip == nil || pip.AssigneeID != 0 {
			continue
		}
		out = append(out, Finding{
			Kind:         FindingUnattachedPrimaryIP,
			Title:        "Unattached primary IP",
			Detail:       fmt.Sprintf("Primary IP %q (%s) is not assigned to a server.", pip.Name, pip.IP.String()),
			ResourceID:   fmt.Sprintf("%d", pip.ID),
			ResourceName: pip.Name,
		})
	}

	for _, fip := range floatingIPs {
		if fip == nil || fip.Server != nil {
			continue
		}
		out = append(out, Finding{
			Kind:         FindingUnattachedFloatingIP,
			Title:        "Unattached floating IP",
			Detail:       fmt.Sprintf("Floating IP %q (%s) is not assigned to a server.", fip.Name, fip.IP.String()),
			ResourceID:   fmt.Sprintf("%d", fip.ID),
			ResourceName: fip.Name,
		})
	}

	for _, srv := range servers {
		if srv == nil {
			continue
		}
		id := fmt.Sprintf("%d", srv.ID)
		if srv.Status == hcloud.ServerStatusOff {
			out = append(out, Finding{
				Kind:         FindingServerPoweredOff,
				Title:        "Server powered off",
				Detail:       fmt.Sprintf("Server %q is powered off but still incurs monthly charges.", srv.Name),
				ResourceID:   id,
				ResourceName: srv.Name,
			})
		}
		if srv.IncludedTraffic > 0 && srv.OutgoingTraffic > uint64(float64(srv.IncludedTraffic)*0.8) {
			out = append(out, Finding{
				Kind:         FindingServerTrafficQuotaHi,
				Title:        "High outgoing traffic",
				Detail:       fmt.Sprintf("Server %q has used more than 80%% of its included monthly traffic.", srv.Name),
				ResourceID:   id,
				ResourceName: srv.Name,
			})
		}
	}
	return out
}
