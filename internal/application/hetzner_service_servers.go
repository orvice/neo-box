package application

import (
	"context"
	"strconv"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// ListHetznerServers lists servers in a Hetzner Cloud project.
func (s *HetznerServiceServer) ListHetznerServers(ctx context.Context, req *neoboxv1.ListHetznerServersRequest) (*neoboxv1.ListHetznerServersResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	servers, err := a.ListServers(ctx, hetzneracct.ListServersFilter{
		Query: req.GetQuery(), Status: req.GetStatus(), Location: req.GetLocation(),
		LabelKey: req.GetLabelKey(), LabelValue: req.GetLabelValue(),
	})
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerServerSummary, 0, len(servers))
	for i := range servers {
		out = append(out, hetznerServerSummaryToProto(&servers[i]))
	}
	return &neoboxv1.ListHetznerServersResponse{Servers: out}, nil
}

// GetHetznerServer returns one server with linked resource ids.
func (s *HetznerServiceServer) GetHetznerServer(ctx context.Context, req *neoboxv1.GetHetznerServerRequest) (*neoboxv1.GetHetznerServerResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	serverID, err := hetzneracct.ParseServerID(req.GetServerId())
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "server_id", "is invalid")
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	srv, err := a.GetServer(ctx, serverID)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.GetHetznerServerResponse{
		Server: &neoboxv1.HetznerServerDetail{
			Server:    hetznerServerSummaryToProto(&srv),
			CreatedAt: timestamppb.New(srv.Created),
		},
	}, nil
}

// GetHetznerServerMetrics returns normalized cpu, disk, and network time series.
func (s *HetznerServiceServer) GetHetznerServerMetrics(ctx context.Context, req *neoboxv1.GetHetznerServerMetricsRequest) (*neoboxv1.GetHetznerServerMetricsResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetWindow() == neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_UNSPECIFIED {
		return nil, connectx.InvalidArgument(ctx, "window", "is required")
	}
	serverID, err := hetzneracct.ParseServerID(req.GetServerId())
	if err != nil {
		return nil, connectx.InvalidArgument(ctx, "server_id", "is invalid")
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	if _, _, _, err := hetzneracct.MetricsWindowRange(req.GetWindow(), a.Now()); err != nil {
		return nil, connectx.InvalidArgument(ctx, "window", "is invalid")
	}
	metrics, err := a.GetServerMetrics(ctx, serverID, req.GetWindow())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.GetHetznerServerMetricsResponse{
		Cpu:     hetzneracct.MetricsSeriesToProto(metrics.CPU),
		Disk:    hetzneracct.MetricsSeriesToProto(metrics.Disk),
		Network: hetzneracct.MetricsSeriesToProto(metrics.Network),
	}, nil
}

func hetznerServerSummaryToProto(s *hetzneracct.ServerSummary) *neoboxv1.HetznerServerSummary {
	if s == nil {
		return nil
	}
	p := &neoboxv1.HetznerServerSummary{
		Id:            strconv.FormatInt(s.ID, 10),
		Name:          s.Name,
		Status:        s.Status,
		Location:      s.Location,
		Datacenter:    s.Datacenter,
		Ipv4:          s.IPv4,
		Ipv6:          s.IPv6,
		PrivateIps:    append([]string(nil), s.PrivateIPs...),
		BackupEnabled: s.BackupEnabled,
		Labels:        s.Labels,
		ServerType: &neoboxv1.HetznerServerType{
			Name:        s.ServerType.Name,
			Description: s.ServerType.Description,
			Cores:       s.ServerType.Cores,
			MemoryMb:    s.ServerType.MemoryMB,
			DiskGb:      s.ServerType.DiskGB,
		},
		Traffic: &neoboxv1.HetznerServerTraffic{
			OutgoingBytes: s.Traffic.OutgoingBytes,
			IngoingBytes:  s.Traffic.IngoingBytes,
			IncludedBytes: s.Traffic.IncludedBytes,
		},
		Protection: &neoboxv1.HetznerServerProtection{
			Delete:  s.Protection.Delete,
			Rebuild: s.Protection.Rebuild,
		},
		VolumeIds:   int64SliceToString(s.VolumeIDs),
		FirewallIds: int64SliceToString(s.FirewallIDs),
		NetworkIds:  int64SliceToString(s.NetworkIDs),
	}
	if s.Image != nil {
		p.Image = &neoboxv1.HetznerServerImage{
			Id:          strconv.FormatInt(s.Image.ID, 10),
			Name:        s.Image.Name,
			Description: s.Image.Description,
			OsFlavor:    s.Image.OSFlavor,
			OsVersion:   s.Image.OSVersion,
		}
	}
	return p
}

func int64SliceToString(in []int64) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strconv.FormatInt(v, 10))
	}
	return out
}
