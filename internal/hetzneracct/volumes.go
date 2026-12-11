package hetzneracct

import (
	"context"
	"strconv"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// Volume is one block volume in a Hetzner project.
type Volume struct {
	ID                     int64
	Name                   string
	SizeGB                 int64
	Location               string
	Status                 string
	ServerID               int64
	ServerName             string
	Format                 string
	LinuxDevice            string
	Labels                 map[string]string
	EstimatedMonthlyEURNet float64
}

// ListVolumes returns project volumes with optional query substring filtering.
func (a *Account) ListVolumes(ctx context.Context, query string) ([]Volume, error) {
	pricePerGB, priced := a.volumePricePerGBMonth(ctx)

	vols, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.Volume, *hcloud.Response, error) {
		return a.api.HC.Volume.List(ctx, hcloud.VolumeListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	serverIDs := make(map[int64]struct{})
	for _, v := range vols {
		if v != nil && v.Server != nil && v.Server.ID != 0 {
			serverIDs[v.Server.ID] = struct{}{}
		}
	}
	servers, err := a.fetchServersByID(ctx, serverIDs)
	if err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Volume, 0, len(vols))
	for _, v := range vols {
		if v == nil {
			continue
		}
		loc := ""
		if v.Location != nil {
			loc = v.Location.Name
		}
		var serverID int64
		var serverName string
		if v.Server != nil {
			serverID = v.Server.ID
			if s := servers[serverID]; s != nil {
				serverName = s.Name
			}
		}
		fmtStr := ""
		if v.Format != nil {
			fmtStr = *v.Format
		}
		row := Volume{
			ID: v.ID, Name: v.Name, SizeGB: int64(v.Size), Location: loc,
			Status: string(v.Status), ServerID: serverID, ServerName: serverName,
			Format: fmtStr, LinuxDevice: v.LinuxDevice, Labels: v.Labels,
		}
		if priced {
			row.EstimatedMonthlyEURNet = float64(v.Size) * pricePerGB
		}
		if q != "" && !volumeMatchesQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func volumeMatchesQuery(v Volume, q string) bool {
	if strings.Contains(strings.ToLower(v.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(v.Location), q) {
		return true
	}
	if strings.Contains(strconv.FormatInt(v.ServerID, 10), q) {
		return true
	}
	if strings.Contains(strings.ToLower(v.ServerName), q) {
		return true
	}
	return labelValuesContain(v.Labels, q)
}
