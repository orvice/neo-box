package hetzneracct

import (
	"context"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// LoadBalancerService models one LB listener/service.
type LoadBalancerService struct {
	Protocol          string
	ListenPort        int32
	DestinationPort   int32
	Proxyprotocol     bool
	HTTPRedirectHTTPS bool
	HealthCheck       *LoadBalancerHealthCheck
}

// LoadBalancerHealthCheck is the health check configuration for a service.
type LoadBalancerHealthCheck struct {
	Protocol   string
	Port       int32
	Interval   string
	Timeout    string
	Retries    int32
	HTTPDomain string
	HTTPPath   string
}

// LoadBalancerTarget is one load balancer target.
type LoadBalancerTarget struct {
	Type          string
	ServerID      string
	LabelSelector string
	IP            string
	HealthStatus  string
}

// LoadBalancer is a Hetzner load balancer.
type LoadBalancer struct {
	ID               int64
	Name             string
	LoadBalancerType string
	Location         string
	IPv4             []string
	IPv6             []string
	Algorithm        string
	Services         []LoadBalancerService
	Targets          []LoadBalancerTarget
	OutgoingBytes    int64
	IngoingBytes     int64
	IncludedBytes    int64
	Labels           map[string]string
}

// ListLoadBalancers returns project load balancers.
func (a *Account) ListLoadBalancers(ctx context.Context, query string) ([]LoadBalancer, error) {
	lbs, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.LoadBalancer, *hcloud.Response, error) {
		return a.api.HC.LoadBalancer.List(ctx, hcloud.LoadBalancerListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	serverIDs := make(map[int64]struct{})
	for _, lb := range lbs {
		if lb == nil {
			continue
		}
		for _, t := range lb.Targets {
			if t.Server != nil && t.Server.Server != nil && t.Server.Server.ID != 0 {
				serverIDs[t.Server.Server.ID] = struct{}{}
			}
		}
	}
	if _, err := a.fetchServersByID(ctx, serverIDs); err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]LoadBalancer, 0, len(lbs))
	for _, lb := range lbs {
		if lb == nil {
			continue
		}
		row := loadBalancerFromHcloud(lb)
		if q != "" && !strings.Contains(strings.ToLower(row.Name), q) &&
			!labelValuesContain(row.Labels, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func loadBalancerFromHcloud(lb *hcloud.LoadBalancer) LoadBalancer {
	row := LoadBalancer{
		ID: lb.ID, Name: lb.Name, Algorithm: string(lb.Algorithm.Type),
		OutgoingBytes: int64(lb.OutgoingTraffic), IngoingBytes: int64(lb.IngoingTraffic),
		IncludedBytes: int64(lb.IncludedTraffic), Labels: lb.Labels,
	}
	if lb.Location != nil {
		row.Location = lb.Location.Name
	}
	if lb.LoadBalancerType != nil {
		row.LoadBalancerType = lb.LoadBalancerType.Name
	}
	if lb.PublicNet.IPv4.IP != nil {
		row.IPv4 = append(row.IPv4, lb.PublicNet.IPv4.IP.String())
	}
	if lb.PublicNet.IPv6.IP != nil {
		row.IPv6 = append(row.IPv6, lb.PublicNet.IPv6.IP.String())
	}
	for _, svc := range lb.Services {
		row.Services = append(row.Services, loadBalancerServiceFromHcloud(svc))
	}
	for _, tgt := range lb.Targets {
		row.Targets = append(row.Targets, flattenLoadBalancerTarget(tgt)...)
	}
	return row
}

func loadBalancerServiceFromHcloud(svc hcloud.LoadBalancerService) LoadBalancerService {
	out := LoadBalancerService{
		Protocol:          string(svc.Protocol),
		ListenPort:        int32(svc.ListenPort),
		DestinationPort:   int32(svc.DestinationPort),
		Proxyprotocol:     svc.Proxyprotocol,
		HTTPRedirectHTTPS: svc.HTTP.RedirectHTTP,
	}
	hc := svc.HealthCheck
	out.HealthCheck = &LoadBalancerHealthCheck{
		Protocol: string(hc.Protocol),
		Port:     int32(hc.Port),
		Interval: durationLabel(hc.Interval),
		Timeout:  durationLabel(hc.Timeout),
		Retries:  int32(hc.Retries),
	}
	if hc.HTTP != nil {
		out.HealthCheck.HTTPDomain = hc.HTTP.Domain
		out.HealthCheck.HTTPPath = hc.HTTP.Path
	}
	return out
}

func durationLabel(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return d.String()
}

func flattenLoadBalancerTarget(t hcloud.LoadBalancerTarget) []LoadBalancerTarget {
	switch t.Type {
	case hcloud.LoadBalancerTargetTypeServer:
		row := LoadBalancerTarget{Type: string(t.Type), HealthStatus: targetHealthStatus(t.HealthStatus)}
		if t.Server != nil && t.Server.Server != nil {
			row.ServerID = formatID(t.Server.Server.ID)
		}
		return []LoadBalancerTarget{row}
	case hcloud.LoadBalancerTargetTypeLabelSelector:
		row := LoadBalancerTarget{Type: string(t.Type), HealthStatus: targetHealthStatus(t.HealthStatus)}
		if t.LabelSelector != nil {
			row.LabelSelector = t.LabelSelector.Selector
		}
		for _, child := range t.Targets {
			row.HealthStatus = targetHealthStatus(child.HealthStatus)
		}
		return []LoadBalancerTarget{row}
	case hcloud.LoadBalancerTargetTypeIP:
		row := LoadBalancerTarget{Type: string(t.Type), HealthStatus: targetHealthStatus(t.HealthStatus)}
		if t.IP != nil {
			row.IP = t.IP.IP
		}
		return []LoadBalancerTarget{row}
	default:
		return nil
	}
}

func targetHealthStatus(statuses []hcloud.LoadBalancerTargetHealthStatus) string {
	if len(statuses) == 0 {
		return "unknown"
	}
	return string(statuses[0].Status)
}
