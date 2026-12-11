package hetzneracct

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// ServerSummary is a Hetzner server for list and detail views.
type ServerSummary struct {
	ID            int64
	Name          string
	Status        string
	ServerType    ServerTypeSpec
	Location      string
	Datacenter    string
	IPv4          string
	IPv6          string
	PrivateIPs    []string
	Traffic       ServerTraffic
	BackupEnabled bool
	Protection    ServerProtection
	Image         *ServerImage
	Labels        map[string]string
	VolumeIDs     []int64
	FirewallIDs   []int64
	NetworkIDs    []int64
	Created       time.Time
}

// ServerTypeSpec holds server type hardware fields.
type ServerTypeSpec struct {
	Name        string
	Description string
	Cores       int32
	MemoryMB    int64
	DiskGB      int64
}

// ServerProtection mirrors Hetzner protection flags.
type ServerProtection struct {
	Delete  bool
	Rebuild bool
}

// ServerTraffic holds byte counters for traffic quota UI.
type ServerTraffic struct {
	OutgoingBytes int64
	IngoingBytes  int64
	IncludedBytes int64
}

// ServerImage is the server's OS image metadata.
type ServerImage struct {
	ID          int64
	Name        string
	Description string
	OSFlavor    string
	OSVersion   string
}

// ListServersFilter carries optional list filters from the RPC request.
type ListServersFilter struct {
	Query      string
	Status     string
	Location   string
	LabelKey   string
	LabelValue string
}

// ListServers returns every server in the project, optionally filtered.
func (a *Account) ListServers(ctx context.Context, f ListServersFilter) ([]ServerSummary, error) {
	servers, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.Server, *hcloud.Response, error) {
		return a.api.HC.Server.List(ctx, hcloud.ServerListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	out := make([]ServerSummary, 0, len(servers))
	for _, s := range servers {
		if s == nil {
			continue
		}
		summary := mapServerSummary(s)
		if !serverMatchesFilter(summary, f) {
			continue
		}
		out = append(out, summary)
	}
	return out, nil
}

// GetServer loads one server by numeric id.
func (a *Account) GetServer(ctx context.Context, serverID int64) (ServerSummary, error) {
	srv, _, err := a.api.HC.Server.GetByID(ctx, serverID)
	if err != nil {
		return ServerSummary{}, a.classify(ctx, err)
	}
	if srv == nil {
		return ServerSummary{}, notFoundServerErr()
	}
	return mapServerSummary(srv), nil
}

// GetServerMetrics reads cpu, disk, and network metrics for one window.
func (a *Account) GetServerMetrics(ctx context.Context, serverID int64, window neoboxv1.HetznerMetricsWindow) (ServerMetricsBundle, error) {
	start, end, step, err := MetricsWindowRange(window, a.m.now())
	if err != nil {
		return ServerMetricsBundle{}, err
	}
	srv, _, err := a.api.HC.Server.GetByID(ctx, serverID)
	if err != nil {
		return ServerMetricsBundle{}, a.classify(ctx, err)
	}
	if srv == nil {
		return ServerMetricsBundle{}, notFoundServerErr()
	}
	m, _, err := a.api.HC.Server.GetMetrics(ctx, srv, hcloud.ServerGetMetricsOpts{
		Types: []hcloud.ServerMetricType{
			hcloud.ServerMetricCPU,
			hcloud.ServerMetricDisk,
			hcloud.ServerMetricNetwork,
		},
		Start: start,
		End:   end,
		Step:  step,
	})
	if err != nil {
		return ServerMetricsBundle{}, a.classify(ctx, err)
	}
	return NormalizeServerMetrics(m), nil
}

func notFoundServerErr() error {
	return hcloud.Error{Code: hcloud.ErrorCodeNotFound, Message: "server not found"}
}

// ParseServerID validates a decimal server id string.
func ParseServerID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid server id")
	}
	return id, nil
}

func mapServerSummary(s *hcloud.Server) ServerSummary {
	out := ServerSummary{
		ID:      s.ID,
		Name:    s.Name,
		Status:  string(s.Status),
		Labels:  s.Labels,
		Created: s.Created,
		Protection: ServerProtection{
			Delete:  s.Protection.Delete,
			Rebuild: s.Protection.Rebuild,
		},
		BackupEnabled: strings.TrimSpace(s.BackupWindow) != "",
		Traffic: ServerTraffic{
			OutgoingBytes: int64(s.OutgoingTraffic),
			IngoingBytes:  int64(s.IngoingTraffic),
			IncludedBytes: int64(s.IncludedTraffic),
		},
	}
	if s.ServerType != nil {
		out.ServerType = ServerTypeSpec{
			Name:        s.ServerType.Name,
			Description: s.ServerType.Description,
			Cores:       int32(s.ServerType.Cores),
			MemoryMB:    int64(s.ServerType.Memory * 1024),
			DiskGB:      int64(s.ServerType.Disk),
		}
	}
	if s.Location != nil {
		out.Location = s.Location.Name
		out.Datacenter = s.Location.Description
	}
	if ip := s.PublicNet.IPv4.IP; ip != nil && !s.PublicNet.IPv4.IsUnspecified() {
		out.IPv4 = ip.String()
	}
	if ip := s.PublicNet.IPv6.IP; ip != nil && !s.PublicNet.IPv6.IsUnspecified() {
		out.IPv6 = ip.String()
	}
	for _, pn := range s.PrivateNet {
		if pn.IP != nil && len(pn.IP) > 0 {
			out.PrivateIPs = append(out.PrivateIPs, pn.IP.String())
		}
		if pn.Network != nil {
			out.NetworkIDs = appendUniqueInt64(out.NetworkIDs, pn.Network.ID)
		}
	}
	for _, v := range s.Volumes {
		if v != nil {
			out.VolumeIDs = appendUniqueInt64(out.VolumeIDs, v.ID)
		}
	}
	for _, fw := range s.PublicNet.Firewalls {
		out.FirewallIDs = append(out.FirewallIDs, fw.Firewall.ID)
	}
	if s.Image != nil {
		out.Image = &ServerImage{
			ID: s.Image.ID, Name: s.Image.Name, Description: s.Image.Description,
			OSFlavor: s.Image.OSFlavor, OSVersion: s.Image.OSVersion,
		}
	}
	return out
}

func serverMatchesFilter(s ServerSummary, f ListServersFilter) bool {
	if st := strings.TrimSpace(f.Status); st != "" && !strings.EqualFold(s.Status, st) {
		return false
	}
	if loc := strings.TrimSpace(f.Location); loc != "" &&
		!strings.EqualFold(s.Location, loc) && !strings.EqualFold(s.Datacenter, loc) {
		return false
	}
	if key := strings.TrimSpace(f.LabelKey); key != "" {
		val, ok := s.Labels[key]
		if !ok {
			return false
		}
		if lv := strings.TrimSpace(f.LabelValue); lv != "" && val != lv {
			return false
		}
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(s.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(s.IPv4), q) || strings.Contains(strings.ToLower(s.IPv6), q) {
		return true
	}
	for _, ip := range s.PrivateIPs {
		if strings.Contains(strings.ToLower(ip), q) {
			return true
		}
	}
	return labelValuesContain(s.Labels, q)
}

// Now returns the manager clock (UTC).
func (a *Account) Now() time.Time {
	return a.m.now()
}

func appendUniqueInt64(dst []int64, id int64) []int64 {
	for _, v := range dst {
		if v == id {
			return dst
		}
	}
	return append(dst, id)
}
