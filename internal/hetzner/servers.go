package hetzner

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// ServerListItem is a Hetzner server with an optional datacenter name from API JSON
// (the official SDK no longer maps the deprecated datacenter object on Server).
type ServerListItem struct {
	Server         *hcloud.Server
	DatacenterName string
}

type serverJSON struct {
	schema.Server
	Datacenter *schema.Datacenter `json:"datacenter"`
}

type serversListResponse struct {
	Servers []serverJSON `json:"servers"`
}

type serverGetResponse struct {
	Server serverJSON `json:"server"`
}

// ListServersAll pages through GET /servers and preserves datacenter.name when present.
func ListServersAll(ctx context.Context, c *Client) ([]*ServerListItem, error) {
	if c == nil || c.HC == nil {
		return nil, fmt.Errorf("hetzner: client is required")
	}
	return AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*ServerListItem, *hcloud.Response, error) {
		return listServersPage(ctx, c, page, perPage)
	})
}

func listServersPage(ctx context.Context, c *Client, page, perPage int) ([]*ServerListItem, *hcloud.Response, error) {
	req, err := c.HC.NewRequest(ctx, http.MethodGet, fmt.Sprintf("/servers?page=%d&per_page=%d", page, perPage), nil)
	if err != nil {
		return nil, nil, err
	}
	var body serversListResponse
	resp, err := c.HC.Do(req, &body)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*ServerListItem, 0, len(body.Servers))
	for _, raw := range body.Servers {
		srv := hcloud.ServerFromSchema(raw.Server)
		dc := ""
		if raw.Datacenter != nil {
			dc = raw.Datacenter.Name
		}
		out = append(out, &ServerListItem{Server: srv, DatacenterName: dc})
	}
	return out, resp, nil
}

// GetServer loads one server and preserves datacenter.name when present in API JSON.
func GetServer(ctx context.Context, c *Client, id int64) (ServerListItem, error) {
	if c == nil || c.HC == nil {
		return ServerListItem{}, fmt.Errorf("hetzner: client is required")
	}
	if id <= 0 {
		return ServerListItem{}, fmt.Errorf("hetzner: invalid server id")
	}
	req, err := c.HC.NewRequest(ctx, http.MethodGet, fmt.Sprintf("/servers/%d", id), nil)
	if err != nil {
		return ServerListItem{}, err
	}
	var body serverGetResponse
	if _, err := c.HC.Do(req, &body); err != nil {
		return ServerListItem{}, err
	}
	dc := ""
	if body.Server.Datacenter != nil {
		dc = body.Server.Datacenter.Name
	}
	return ServerListItem{
		Server:         hcloud.ServerFromSchema(body.Server.Server),
		DatacenterName: dc,
	}, nil
}
