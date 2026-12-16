package application

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// ListHetznerDailySnapshots returns the stored daily snapshots of the last
// days days, oldest first. Days without a snapshot are left out.
func (s *HetznerServiceServer) ListHetznerDailySnapshots(ctx context.Context, req *neoboxv1.ListHetznerDailySnapshotsRequest) (*neoboxv1.ListHetznerDailySnapshotsResponse, error) {
	_, a, _, err := s.hetznerOp(ctx, req.GetConnectionId(), "", "")
	if err != nil {
		return nil, err
	}
	snaps, err := a.DailySnapshots(ctx, int(req.GetDays()))
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerDailySnapshot, 0, len(snaps))
	for _, snap := range snaps {
		out = append(out, hetznerDailySnapshotToProto(snap))
	}
	return &neoboxv1.ListHetznerDailySnapshotsResponse{Snapshots: out}, nil
}

// SyncHetznerDailySnapshot reads the project now and stores today's snapshot.
func (s *HetznerServiceServer) SyncHetznerDailySnapshot(ctx context.Context, req *neoboxv1.SyncHetznerDailySnapshotRequest) (*neoboxv1.SyncHetznerDailySnapshotResponse, error) {
	_, a, _, err := s.hetznerOp(ctx, req.GetConnectionId(), "", "")
	if err != nil {
		return nil, err
	}
	snap, err := a.SyncDailySnapshot(ctx)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.SyncHetznerDailySnapshotResponse{Snapshot: hetznerDailySnapshotToProto(snap)}, nil
}

func hetznerDailySnapshotToProto(d *hetzneracct.DailySnapshot) *neoboxv1.HetznerDailySnapshot {
	return &neoboxv1.HetznerDailySnapshot{
		Day: d.Day, CapturedAt: timestamppb.New(d.CapturedAt),
		Servers: int32(d.Servers), Volumes: int32(d.Volumes), Snapshots: int32(d.Snapshots),
		LoadBalancers: int32(d.LoadBalancers), PrimaryIps: int32(d.PrimaryIPs), FloatingIps: int32(d.FloatingIPs),
		TotalEurNet: d.TotalEURNet, ServersEurNet: d.ServersEURNet, BackupsEurNet: d.BackupsEURNet,
		PrimaryIpv4EurNet: d.PrimaryIPv4EURNet, VolumesEurNet: d.VolumesEURNet,
		SnapshotsEurNet: d.SnapshotsEURNet, LoadBalancersEurNet: d.LoadBalancersEURNet,
		FloatingIpsEurNet: d.FloatingIPsEURNet, OutgoingTrafficBytes: d.OutgoingTrafficBytes,
	}
}
