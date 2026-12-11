package application

import (
	"context"
	"strconv"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

func (s *HetznerServiceServer) ListHetznerVolumes(ctx context.Context, req *neoboxv1.ListHetznerVolumesRequest) (*neoboxv1.ListHetznerVolumesResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	vols, err := a.ListVolumes(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerVolume, 0, len(vols))
	for i := range vols {
		out = append(out, hetznerVolumeToProto(&vols[i]))
	}
	return &neoboxv1.ListHetznerVolumesResponse{Volumes: out}, nil
}

func hetznerVolumeToProto(v *hetzneracct.Volume) *neoboxv1.HetznerVolume {
	if v == nil {
		return nil
	}
	p := &neoboxv1.HetznerVolume{
		Id: strconv.FormatInt(v.ID, 10), Name: v.Name,
		SizeGb: v.SizeGB, Location: v.Location, Status: v.Status,
		Format: v.Format, LinuxDevice: v.LinuxDevice, Labels: v.Labels,
		EstimatedMonthlyEurNet: v.EstimatedMonthlyEURNet,
	}
	if v.ServerID != 0 {
		p.ServerId = strconv.FormatInt(v.ServerID, 10)
		p.ServerName = v.ServerName
	}
	return p
}

func (s *HetznerServiceServer) ListHetznerImages(ctx context.Context, req *neoboxv1.ListHetznerImagesRequest) (*neoboxv1.ListHetznerImagesResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	kind := hetznerImageKindFromProto(req.GetType())
	imgs, err := a.ListImages(ctx, req.GetQuery(), kind)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerImage, 0, len(imgs))
	for i := range imgs {
		out = append(out, hetznerImageToProto(&imgs[i]))
	}
	return &neoboxv1.ListHetznerImagesResponse{Images: out}, nil
}

func hetznerImageKindFromProto(t neoboxv1.HetznerImageType) hetzneracct.ImageKind {
	switch t {
	case neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_SNAPSHOT:
		return hetzneracct.ImageKindSnapshot
	case neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_BACKUP:
		return hetzneracct.ImageKindBackup
	default:
		return ""
	}
}

func hetznerImageToProto(img *hetzneracct.Image) *neoboxv1.HetznerImage {
	if img == nil {
		return nil
	}
	p := &neoboxv1.HetznerImage{
		Id: strconv.FormatInt(img.ID, 10), Name: img.Name, Description: img.Description,
		ImageSizeGb: img.ImageSizeGB, DiskSizeGb: img.DiskSizeGB, Status: img.Status, Labels: img.Labels,
	}
	switch img.Kind {
	case hetzneracct.ImageKindSnapshot:
		p.Type = neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_SNAPSHOT
	case hetzneracct.ImageKindBackup:
		p.Type = neoboxv1.HetznerImageType_HETZNER_IMAGE_TYPE_BACKUP
	}
	if img.SourceServerID != 0 {
		p.SourceServerId = strconv.FormatInt(img.SourceServerID, 10)
		p.SourceServerName = img.SourceServerName
	}
	if !img.Created.IsZero() {
		p.CreatedAt = timestamppb.New(img.Created)
	}
	return p
}
