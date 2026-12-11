package application

import (
	"context"
	"strconv"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

func (s *HetznerServiceServer) ListHetznerFirewalls(ctx context.Context, req *neoboxv1.ListHetznerFirewallsRequest) (*neoboxv1.ListHetznerFirewallsResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	fws, err := a.ListFirewalls(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerFirewall, 0, len(fws))
	for i := range fws {
		out = append(out, hetznerFirewallToProto(&fws[i]))
	}
	return &neoboxv1.ListHetznerFirewallsResponse{Firewalls: out}, nil
}

func hetznerFirewallToProto(fw *hetzneracct.Firewall) *neoboxv1.HetznerFirewall {
	if fw == nil {
		return nil
	}
	p := &neoboxv1.HetznerFirewall{
		Id: strconv.FormatInt(fw.ID, 10), Name: fw.Name, Labels: fw.Labels,
		AppliedTo: &neoboxv1.HetznerFirewallAppliedTo{
			ServerIds: fw.AppliedTo.ServerIDs,
		},
	}
	for _, sel := range fw.AppliedTo.LabelSelectors {
		p.AppliedTo.LabelSelectors = append(p.AppliedTo.LabelSelectors, &neoboxv1.HetznerFirewallLabelSelector{Selector: sel})
	}
	for _, r := range fw.Rules {
		rule := &neoboxv1.HetznerFirewallRule{
			Protocol: r.Protocol, Port: r.Port, Description: r.Description,
			SourceIps: r.SourceIPs, DestinationIps: r.DestinationIPs,
		}
		switch r.Direction {
		case "inbound", "in":
			rule.Direction = neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_INBOUND
		case "outbound", "out":
			rule.Direction = neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_OUTBOUND
		}
		p.Rules = append(p.Rules, rule)
	}
	return p
}

func (s *HetznerServiceServer) ListHetznerNetworks(ctx context.Context, req *neoboxv1.ListHetznerNetworksRequest) (*neoboxv1.ListHetznerNetworksResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	nets, err := a.ListNetworks(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerNetwork, 0, len(nets))
	for i := range nets {
		out = append(out, hetznerNetworkToProto(&nets[i]))
	}
	return &neoboxv1.ListHetznerNetworksResponse{Networks: out}, nil
}

func hetznerNetworkToProto(n *hetzneracct.Network) *neoboxv1.HetznerNetwork {
	if n == nil {
		return nil
	}
	p := &neoboxv1.HetznerNetwork{
		Id: strconv.FormatInt(n.ID, 10), Name: n.Name, IpRange: n.IPRange, Labels: n.Labels,
	}
	for _, sn := range n.Subnets {
		p.Subnets = append(p.Subnets, &neoboxv1.HetznerNetworkSubnet{
			Type: sn.Type, IpRange: sn.IPRange, NetworkZone: sn.NetworkZone, Gateway: sn.Gateway,
		})
	}
	for _, rt := range n.Routes {
		p.Routes = append(p.Routes, &neoboxv1.HetznerNetworkRoute{
			Destination: rt.Destination, Gateway: rt.Gateway,
		})
	}
	for _, s := range n.Servers {
		p.Servers = append(p.Servers, &neoboxv1.HetznerNetworkServer{
			Id: s.ID, Name: s.Name, Ip: s.IP,
		})
	}
	return p
}

func (s *HetznerServiceServer) ListHetznerLoadBalancers(ctx context.Context, req *neoboxv1.ListHetznerLoadBalancersRequest) (*neoboxv1.ListHetznerLoadBalancersResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	lbs, err := a.ListLoadBalancers(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerLoadBalancer, 0, len(lbs))
	for i := range lbs {
		out = append(out, hetznerLoadBalancerToProto(&lbs[i]))
	}
	return &neoboxv1.ListHetznerLoadBalancersResponse{LoadBalancers: out}, nil
}

func hetznerLoadBalancerToProto(lb *hetzneracct.LoadBalancer) *neoboxv1.HetznerLoadBalancer {
	if lb == nil {
		return nil
	}
	p := &neoboxv1.HetznerLoadBalancer{
		Id: strconv.FormatInt(lb.ID, 10), Name: lb.Name,
		LoadBalancerType: lb.LoadBalancerType, Location: lb.Location,
		Ipv4: lb.IPv4, Ipv6: lb.IPv6, PrivateIps: append([]string(nil), lb.PrivateIPs...),
		Algorithm: lb.Algorithm, Labels: lb.Labels,
		OutgoingBytes: lb.OutgoingBytes, IngoingBytes: lb.IngoingBytes, IncludedBytes: lb.IncludedBytes,
	}
	for _, svc := range lb.Services {
		ps := &neoboxv1.HetznerLoadBalancerService{
			Protocol: svc.Protocol, ListenPort: svc.ListenPort, DestinationPort: svc.DestinationPort,
			Proxyprotocol: svc.Proxyprotocol, HttpRedirectHttps: svc.HTTPRedirectHTTPS,
		}
		if svc.HealthCheck != nil {
			ps.HealthCheck = &neoboxv1.HetznerLoadBalancerServiceHealthCheck{
				Protocol: svc.HealthCheck.Protocol, Port: svc.HealthCheck.Port,
				Interval: svc.HealthCheck.Interval, Timeout: svc.HealthCheck.Timeout, Retries: svc.HealthCheck.Retries,
				HttpDomain: svc.HealthCheck.HTTPDomain, HttpPath: svc.HealthCheck.HTTPPath,
			}
		}
		p.Services = append(p.Services, ps)
	}
	for _, t := range lb.Targets {
		pt := &neoboxv1.HetznerLoadBalancerTarget{
			Type: t.Type, ServerId: t.ServerID, LabelSelector: t.LabelSelector, Ip: t.IP,
			HealthStatus: hetznerLBHealthToProto(t.HealthStatus),
		}
		p.Targets = append(p.Targets, pt)
	}
	return p
}

func hetznerLBHealthToProto(status string) neoboxv1.HetznerLoadBalancerHealthStatus {
	switch status {
	case "healthy":
		return neoboxv1.HetznerLoadBalancerHealthStatus_HETZNER_LOAD_BALANCER_HEALTH_STATUS_HEALTHY
	case "unhealthy":
		return neoboxv1.HetznerLoadBalancerHealthStatus_HETZNER_LOAD_BALANCER_HEALTH_STATUS_UNHEALTHY
	case "unknown":
		return neoboxv1.HetznerLoadBalancerHealthStatus_HETZNER_LOAD_BALANCER_HEALTH_STATUS_UNKNOWN
	default:
		return neoboxv1.HetznerLoadBalancerHealthStatus_HETZNER_LOAD_BALANCER_HEALTH_STATUS_UNSPECIFIED
	}
}

func (s *HetznerServiceServer) ListHetznerPrimaryIPs(ctx context.Context, req *neoboxv1.ListHetznerPrimaryIPsRequest) (*neoboxv1.ListHetznerPrimaryIPsResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	ips, err := a.ListPrimaryIPs(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerPrimaryIp, 0, len(ips))
	for i := range ips {
		out = append(out, hetznerPrimaryIPToProto(&ips[i]))
	}
	return &neoboxv1.ListHetznerPrimaryIPsResponse{PrimaryIps: out}, nil
}

func hetznerPrimaryIPToProto(ip *hetzneracct.PrimaryIP) *neoboxv1.HetznerPrimaryIp {
	if ip == nil {
		return nil
	}
	p := &neoboxv1.HetznerPrimaryIp{
		Id: strconv.FormatInt(ip.ID, 10), Name: ip.Name, Ip: ip.IP,
		Datacenter: ip.Datacenter, DnsPtr: ip.DNSPtr, AutoDelete: ip.AutoDelete, Labels: ip.Labels,
	}
	switch ip.Type {
	case "ipv4":
		p.Type = neoboxv1.HetznerIpType_HETZNER_IP_TYPE_IPV4
	case "ipv6":
		p.Type = neoboxv1.HetznerIpType_HETZNER_IP_TYPE_IPV6
	}
	if ip.ServerID != 0 {
		p.ServerId = strconv.FormatInt(ip.ServerID, 10)
		p.ServerName = ip.ServerName
	}
	return p
}

func (s *HetznerServiceServer) ListHetznerFloatingIPs(ctx context.Context, req *neoboxv1.ListHetznerFloatingIPsRequest) (*neoboxv1.ListHetznerFloatingIPsResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	ips, err := a.ListFloatingIPs(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerFloatingIp, 0, len(ips))
	for i := range ips {
		out = append(out, hetznerFloatingIPToProto(&ips[i]))
	}
	return &neoboxv1.ListHetznerFloatingIPsResponse{FloatingIps: out}, nil
}

func hetznerFloatingIPToProto(ip *hetzneracct.FloatingIP) *neoboxv1.HetznerFloatingIp {
	if ip == nil {
		return nil
	}
	p := &neoboxv1.HetznerFloatingIp{
		Id: strconv.FormatInt(ip.ID, 10), Name: ip.Name, Ip: ip.IP,
		HomeLocation: ip.HomeLocation, DnsPtr: ip.DNSPtr, Labels: ip.Labels,
	}
	switch ip.Type {
	case "ipv4":
		p.Type = neoboxv1.HetznerIpType_HETZNER_IP_TYPE_IPV4
	case "ipv6":
		p.Type = neoboxv1.HetznerIpType_HETZNER_IP_TYPE_IPV6
	}
	if ip.ServerID != 0 {
		p.ServerId = strconv.FormatInt(ip.ServerID, 10)
		p.ServerName = ip.ServerName
	}
	return p
}
