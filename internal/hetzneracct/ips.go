package hetzneracct

import (
	"context"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// PrimaryIP is a Hetzner primary IP address.
type PrimaryIP struct {
	ID         int64
	Name       string
	IP         string
	Type       string
	Datacenter string
	ServerID   int64
	ServerName string
	DNSPtr     string
	AutoDelete bool
	Labels     map[string]string
}

// FloatingIP is a Hetzner floating IP address.
type FloatingIP struct {
	ID           int64
	Name         string
	IP           string
	Type         string
	HomeLocation string
	ServerID     int64
	ServerName   string
	DNSPtr       string
	Labels       map[string]string
}

// ListPrimaryIPs returns project primary IPs.
func (a *Account) ListPrimaryIPs(ctx context.Context, query string) ([]PrimaryIP, error) {
	ips, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.PrimaryIP, *hcloud.Response, error) {
		return a.api.HC.PrimaryIP.List(ctx, hcloud.PrimaryIPListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	serverIDs := make(map[int64]struct{})
	for _, ip := range ips {
		if ip != nil && ip.AssigneeType == "server" && ip.AssigneeID != 0 {
			serverIDs[ip.AssigneeID] = struct{}{}
		}
	}
	servers, err := a.fetchServersByID(ctx, serverIDs)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]PrimaryIP, 0, len(ips))
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		row := primaryIPFromHcloud(ip, servers)
		if q != "" && !primaryIPMatchesQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func primaryIPFromHcloud(ip *hcloud.PrimaryIP, servers map[int64]*hcloud.Server) PrimaryIP {
	row := PrimaryIP{
		ID: ip.ID, Name: ip.Name, Type: string(ip.Type),
		AutoDelete: ip.AutoDelete, Labels: ip.Labels,
	}
	if ip.IP != nil {
		row.IP = ip.IP.String()
		row.DNSPtr = primaryIPDNSPtr(ip.IP, ip.DNSPtr)
	}
	if ip.Location != nil {
		row.Datacenter = ip.Location.Name
	}
	if ip.AssigneeType == "server" && ip.AssigneeID != 0 {
		row.ServerID = ip.AssigneeID
		if s := servers[ip.AssigneeID]; s != nil {
			row.ServerName = s.Name
		}
	}
	return row
}

func primaryIPMatchesQuery(ip PrimaryIP, q string) bool {
	if strings.Contains(strings.ToLower(ip.Name), q) {
		return true
	}
	if strings.Contains(ip.IP, q) {
		return true
	}
	return labelValuesContain(ip.Labels, q)
}

// ListFloatingIPs returns project floating IPs.
func (a *Account) ListFloatingIPs(ctx context.Context, query string) ([]FloatingIP, error) {
	ips, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.FloatingIP, *hcloud.Response, error) {
		return a.api.HC.FloatingIP.List(ctx, hcloud.FloatingIPListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	serverIDs := make(map[int64]struct{})
	for _, ip := range ips {
		if ip != nil && ip.Server != nil && ip.Server.ID != 0 {
			serverIDs[ip.Server.ID] = struct{}{}
		}
	}
	servers, err := a.fetchServersByID(ctx, serverIDs)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]FloatingIP, 0, len(ips))
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		row := floatingIPFromHcloud(ip, servers)
		if q != "" && !floatingIPMatchesQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func floatingIPFromHcloud(ip *hcloud.FloatingIP, servers map[int64]*hcloud.Server) FloatingIP {
	row := FloatingIP{ID: ip.ID, Name: ip.Name, Type: string(ip.Type), Labels: ip.Labels}
	if ip.IP != nil {
		row.IP = ip.IP.String()
		row.DNSPtr = primaryIPDNSPtr(ip.IP, ip.DNSPtr)
	}
	if ip.HomeLocation != nil {
		row.HomeLocation = ip.HomeLocation.Name
	}
	if ip.Server != nil && ip.Server.ID != 0 {
		row.ServerID = ip.Server.ID
		if s := servers[ip.Server.ID]; s != nil {
			row.ServerName = s.Name
		}
	}
	return row
}

func floatingIPMatchesQuery(ip FloatingIP, q string) bool {
	if strings.Contains(strings.ToLower(ip.Name), q) {
		return true
	}
	if strings.Contains(ip.IP, q) {
		return true
	}
	return labelValuesContain(ip.Labels, q)
}
