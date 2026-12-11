package application

import (
	"context"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// GetHetznerOverview returns live resource counts, EUR net cost estimate, findings, and partial-read issues.
func (s *HetznerServiceServer) GetHetznerOverview(ctx context.Context, req *neoboxv1.GetHetznerOverviewRequest) (*neoboxv1.GetHetznerOverviewResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	ov, err := a.Overview(ctx)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.GetHetznerOverviewResponse{
		Counts:       hetznerResourceCountsToProto(ov.Counts),
		CostEstimate: hetznerCostToProto(ov.Cost),
		Findings:     hetznerFindingsToProto(ov.Findings),
		Issues:       hetznerIssuesToProto(ov.Issues),
	}, nil
}

func hetznerResourceCountsToProto(c hetzneracct.ResourceCounts) *neoboxv1.HetznerResourceCounts {
	return &neoboxv1.HetznerResourceCounts{
		Servers:       int32(c.Servers),
		Volumes:       int32(c.Volumes),
		Images:        int32(c.Images),
		Firewalls:     int32(c.Firewalls),
		Networks:      int32(c.Networks),
		LoadBalancers: int32(c.LoadBalancers),
		PrimaryIps:    int32(c.PrimaryIPs),
		FloatingIps:   int32(c.FloatingIPs),
		SshKeys:       int32(c.SSHKeys),
	}
}

func hetznerCostToProto(c hetzneracct.MonthlyCostEstimate) *neoboxv1.HetznerMonthlyCostEstimate {
	return &neoboxv1.HetznerMonthlyCostEstimate{
		Complete:            c.Complete,
		TotalEurNet:         c.TotalEURNet,
		ServersEurNet:       c.ServersEURNet,
		BackupsEurNet:       c.BackupsEURNet,
		PrimaryIpv4EurNet:   c.PrimaryIPv4EUR,
		VolumesEurNet:       c.VolumesEURNet,
		SnapshotsEurNet:     c.SnapshotsEURNet,
		LoadBalancersEurNet: c.LoadBalancersEUR,
		FloatingIpsEurNet:   c.FloatingIPsEUR,
	}
}

func hetznerFindingsToProto(in []hetzneracct.Finding) []*neoboxv1.HetznerFinding {
	if len(in) == 0 {
		return nil
	}
	out := make([]*neoboxv1.HetznerFinding, 0, len(in))
	for i := range in {
		f := &in[i]
		out = append(out, &neoboxv1.HetznerFinding{
			Kind:         hetznerFindingKindToProto(f.Kind),
			Title:        f.Title,
			Detail:       f.Detail,
			ResourceId:   f.ResourceID,
			ResourceName: f.ResourceName,
		})
	}
	return out
}

func hetznerFindingKindToProto(kind string) neoboxv1.HetznerFindingKind {
	switch kind {
	case hetzneracct.FindingUnattachedVolume:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_VOLUME
	case hetzneracct.FindingUnattachedPrimaryIP:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_PRIMARY_IP
	case hetzneracct.FindingUnattachedFloatingIP:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNATTACHED_FLOATING_IP
	case hetzneracct.FindingServerTrafficQuotaHi:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_SERVER_TRAFFIC_QUOTA_HIGH
	case hetzneracct.FindingServerPoweredOff:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_SERVER_POWERED_OFF
	default:
		return neoboxv1.HetznerFindingKind_HETZNER_FINDING_KIND_UNSPECIFIED
	}
}

func hetznerIssuesToProto(in []hetzneracct.ReadIssue) []*neoboxv1.HetznerReadIssue {
	if len(in) == 0 {
		return nil
	}
	out := make([]*neoboxv1.HetznerReadIssue, 0, len(in))
	for i := range in {
		is := &in[i]
		out = append(out, &neoboxv1.HetznerReadIssue{Source: is.Source, Message: is.Message})
	}
	return out
}
