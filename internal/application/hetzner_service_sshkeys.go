package application

import (
	"context"
	"strconv"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// ListHetznerSSHKeys lists SSH keys registered in the Hetzner Cloud project.
func (s *HetznerServiceServer) ListHetznerSSHKeys(ctx context.Context, req *neoboxv1.ListHetznerSSHKeysRequest) (*neoboxv1.ListHetznerSSHKeysResponse, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, err
	}
	a, err := d.open(ctx, req.GetConnectionId())
	if err != nil {
		return nil, err
	}
	keys, err := a.ListSSHKeys(ctx, req.GetQuery())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerSshKey, 0, len(keys))
	for i := range keys {
		out = append(out, hetznerSSHKeyToProto(&keys[i]))
	}
	return &neoboxv1.ListHetznerSSHKeysResponse{SshKeys: out}, nil
}

func hetznerSSHKeyToProto(k *hetzneracct.SSHKey) *neoboxv1.HetznerSshKey {
	if k == nil {
		return nil
	}
	p := &neoboxv1.HetznerSshKey{
		Id:          strconv.FormatInt(k.ID, 10),
		Name:        k.Name,
		Fingerprint: k.Fingerprint,
		PublicKey:   k.PublicKey,
		Labels:      k.Labels,
	}
	if !k.Created.IsZero() {
		p.CreatedAt = timestamppb.New(k.Created)
	}
	return p
}
