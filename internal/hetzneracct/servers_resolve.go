package hetzneracct

import (
	"context"
	"net"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

func (a *Account) fetchServersByID(ctx context.Context, ids map[int64]struct{}) (map[int64]*hcloud.Server, error) {
	if len(ids) == 0 {
		return map[int64]*hcloud.Server{}, nil
	}
	out := make(map[int64]*hcloud.Server, len(ids))
	for id := range ids {
		srv, _, err := a.api.HC.Server.GetByID(ctx, id)
		if err != nil {
			return nil, a.classify(ctx, err)
		}
		if srv != nil {
			out[id] = srv
		}
	}
	return out, nil
}

func serverPrivateIPOnNetwork(srv *hcloud.Server, networkID int64) string {
	if srv == nil {
		return ""
	}
	for _, pn := range srv.PrivateNet {
		if pn.Network != nil && pn.Network.ID == networkID && pn.IP != nil {
			return pn.IP.String()
		}
	}
	return ""
}

func primaryIPDNSPtr(ip net.IP, dns map[string]string) string {
	if ip == nil || len(dns) == 0 {
		return ""
	}
	return dns[ip.String()]
}
