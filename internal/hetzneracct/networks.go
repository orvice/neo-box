package hetzneracct

import (
	"context"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// NetworkSubnet is a private network subnet.
type NetworkSubnet struct {
	Type        string
	IPRange     string
	NetworkZone string
	Gateway     string
}

// NetworkRoute is a private network route.
type NetworkRoute struct {
	Destination string
	Gateway     string
}

// NetworkServer is a server attached to a private network.
type NetworkServer struct {
	ID   string
	Name string
	IP   string
}

// Network is a Hetzner private network.
type Network struct {
	ID      int64
	Name    string
	IPRange string
	Subnets []NetworkSubnet
	Routes  []NetworkRoute
	Servers []NetworkServer
	Labels  map[string]string
}

// ListNetworks returns project private networks.
func (a *Account) ListNetworks(ctx context.Context, query string) ([]Network, error) {
	nets, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.Network, *hcloud.Response, error) {
		return a.api.HC.Network.List(ctx, hcloud.NetworkListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	serverIDs := make(map[int64]struct{})
	for _, n := range nets {
		if n == nil {
			continue
		}
		for _, s := range n.Servers {
			if s != nil && s.ID != 0 {
				serverIDs[s.ID] = struct{}{}
			}
		}
	}
	servers, err := a.fetchServersByID(ctx, serverIDs)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Network, 0, len(nets))
	for _, n := range nets {
		if n == nil {
			continue
		}
		row := networkFromHcloud(n, servers)
		if q != "" && !strings.Contains(strings.ToLower(row.Name), q) &&
			!strings.Contains(strings.ToLower(row.IPRange), q) &&
			!labelValuesContain(row.Labels, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func networkFromHcloud(n *hcloud.Network, servers map[int64]*hcloud.Server) Network {
	row := Network{ID: n.ID, Name: n.Name, Labels: n.Labels}
	if n.IPRange != nil {
		row.IPRange = n.IPRange.String()
	}
	for _, sn := range n.Subnets {
		sub := NetworkSubnet{Type: string(sn.Type), NetworkZone: string(sn.NetworkZone)}
		if sn.IPRange != nil {
			sub.IPRange = sn.IPRange.String()
		}
		if sn.Gateway != nil {
			sub.Gateway = sn.Gateway.String()
		}
		row.Subnets = append(row.Subnets, sub)
	}
	for _, rt := range n.Routes {
		route := NetworkRoute{}
		if rt.Destination != nil {
			route.Destination = rt.Destination.String()
		}
		if rt.Gateway != nil {
			route.Gateway = rt.Gateway.String()
		}
		row.Routes = append(row.Routes, route)
	}
	for _, s := range n.Servers {
		if s == nil {
			continue
		}
		ns := NetworkServer{ID: formatID(s.ID)}
		if full := servers[s.ID]; full != nil {
			ns.Name = full.Name
			ns.IP = serverPrivateIPOnNetwork(full, n.ID)
		}
		row.Servers = append(row.Servers, ns)
	}
	return row
}
