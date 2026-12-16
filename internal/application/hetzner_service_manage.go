package application

import (
	"context"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/neo-box/internal/hetzneracct"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
	"go.orx.me/apps/neo-box/internal/transport/connectx"
	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// The change RPCs open the caller's connection, run one logged operation
// (hetzneracct operate) and map its outcome. A Read-only token is
// PermissionDenied; it never marks the connection as failing.

// hetznerOp opens the connection and parses one resource id.
func (s *HetznerServiceServer) hetznerOp(ctx context.Context, connectionID, idField, rawID string) (*hetznerDeps, *hetzneracct.Account, int64, error) {
	d, err := s.deps(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	var id int64
	if idField != "" {
		id, err = hetzneracct.ParseID(rawID, idField)
		if err != nil {
			return nil, nil, 0, mapHetznerErr(ctx, err)
		}
	}
	a, err := d.open(ctx, connectionID)
	if err != nil {
		return nil, nil, 0, err
	}
	return d, a, id, nil
}

func hetznerResultToProto(res *hetzneracct.OperationResult) *neoboxv1.HetznerOperationResult {
	if res == nil {
		return &neoboxv1.HetznerOperationResult{}
	}
	return &neoboxv1.HetznerOperationResult{
		Operation:  hetznerOperationToProto(res.Operation),
		NoChange:   res.NoChange,
		Completed:  res.Completed,
		ResourceId: res.ResourceID,
	}
}

func hetznerOperationToProto(op *hzrepo.Operation) *neoboxv1.HetznerResourceOperation {
	if op == nil {
		return nil
	}
	p := &neoboxv1.HetznerResourceOperation{
		Id: op.ID, ResourceKind: hetznerKindToProto(op.Kind), ResourceId: op.ResourceID,
		ResourceName: op.ResourceName, Action: op.Action, RequestedSummary: op.RequestedSummary,
		Before: op.Before, After: op.After, HetznerActionId: op.HetznerActionID,
		Status: hetznerStatusToProto(op.Status), Error: op.Error,
		ActorId: op.ActorID, ActorName: op.ActorName,
		CreatedAt: timestamppb.New(op.CreatedAt),
	}
	if !op.FinishedAt.IsZero() {
		p.FinishedAt = timestamppb.New(op.FinishedAt)
	}
	return p
}

func hetznerKindToProto(k hzrepo.Kind) neoboxv1.HetznerResourceKind {
	switch k {
	case hzrepo.KindServer:
		return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SERVER
	case hzrepo.KindFirewall:
		return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_FIREWALL
	case hzrepo.KindSnapshot:
		return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SNAPSHOT
	case hzrepo.KindVolume:
		return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_VOLUME
	case hzrepo.KindSSHKey:
		return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SSH_KEY
	}
	return neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_UNSPECIFIED
}

func hetznerKindFromProto(k neoboxv1.HetznerResourceKind) hzrepo.Kind {
	switch k {
	case neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SERVER:
		return hzrepo.KindServer
	case neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_FIREWALL:
		return hzrepo.KindFirewall
	case neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SNAPSHOT:
		return hzrepo.KindSnapshot
	case neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_VOLUME:
		return hzrepo.KindVolume
	case neoboxv1.HetznerResourceKind_HETZNER_RESOURCE_KIND_SSH_KEY:
		return hzrepo.KindSSHKey
	}
	return ""
}

func hetznerStatusToProto(st hzrepo.Status) neoboxv1.HetznerOperationStatus {
	switch st {
	case hzrepo.StatusPending:
		return neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_PENDING
	case hzrepo.StatusSucceeded:
		return neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_SUCCEEDED
	case hzrepo.StatusFailed:
		return neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_FAILED
	case hzrepo.StatusUnknown:
		return neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_UNKNOWN
	}
	return neoboxv1.HetznerOperationStatus_HETZNER_OPERATION_STATUS_UNSPECIFIED
}

// --- servers ---

func (s *HetznerServiceServer) PowerHetznerServer(ctx context.Context, req *neoboxv1.PowerHetznerServerRequest) (*neoboxv1.PowerHetznerServerResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	var action hetzneracct.PowerAction
	switch req.GetAction() {
	case neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_ON:
		action = hetzneracct.PowerOn
	case neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_SHUTDOWN:
		action = hetzneracct.Shutdown
	case neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_REBOOT:
		action = hetzneracct.Reboot
	case neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_POWER_OFF:
		action = hetzneracct.PowerOff
	case neoboxv1.HetznerServerPowerAction_HETZNER_SERVER_POWER_ACTION_RESET:
		action = hetzneracct.Reset
	default:
		return nil, connectx.InvalidArgument(ctx, "action", "is required")
	}
	res, err := a.PowerServer(ctx, d.actor, id, action)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.PowerHetznerServerResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) SetHetznerServerBackups(ctx context.Context, req *neoboxv1.SetHetznerServerBackupsRequest) (*neoboxv1.SetHetznerServerBackupsResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	res, err := a.SetServerBackups(ctx, d.actor, id, req.GetEnabled())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.SetHetznerServerBackupsResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) SetHetznerServerProtection(ctx context.Context, req *neoboxv1.SetHetznerServerProtectionRequest) (*neoboxv1.SetHetznerServerProtectionResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	res, err := a.SetServerProtection(ctx, d.actor, id, req.GetDelete(), req.GetRebuild())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.SetHetznerServerProtectionResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) UpdateHetznerServer(ctx context.Context, req *neoboxv1.UpdateHetznerServerRequest) (*neoboxv1.UpdateHetznerServerResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	res, err := a.UpdateServer(ctx, d.actor, id, req.GetName(), req.GetLabels())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.UpdateHetznerServerResponse{Result: hetznerResultToProto(res)}, nil
}

// --- firewalls ---

func hetznerRuleFromProto(r *neoboxv1.HetznerFirewallRule) *hetzneracct.FirewallRule {
	if r == nil {
		return nil
	}
	out := &hetzneracct.FirewallRule{
		Protocol: r.GetProtocol(), Port: r.GetPort(), Description: r.GetDescription(),
		SourceIPs: r.GetSourceIps(), DestinationIPs: r.GetDestinationIps(),
	}
	switch r.GetDirection() {
	case neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_INBOUND:
		out.Direction = "inbound"
	case neoboxv1.HetznerFirewallDirection_HETZNER_FIREWALL_DIRECTION_OUTBOUND:
		out.Direction = "outbound"
	}
	return out
}

func (s *HetznerServiceServer) EditHetznerFirewallRules(ctx context.Context, req *neoboxv1.EditHetznerFirewallRulesRequest) (*neoboxv1.EditHetznerFirewallRulesResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "firewall_id", req.GetFirewallId())
	if err != nil {
		return nil, err
	}
	changes := make([]hetzneracct.RuleChange, 0, len(req.GetChanges()))
	for _, c := range req.GetChanges() {
		ch := hetzneracct.RuleChange{
			Index: int(c.GetIndex()), Expected: hetznerRuleFromProto(c.GetExpected()), Rule: hetznerRuleFromProto(c.GetRule()),
		}
		switch c.GetKind() {
		case neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_ADD:
			ch.Kind = hetzneracct.RuleAdd
		case neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_UPDATE:
			ch.Kind = hetzneracct.RuleUpdate
		case neoboxv1.HetznerFirewallRuleChangeKind_HETZNER_FIREWALL_RULE_CHANGE_KIND_DELETE:
			ch.Kind = hetzneracct.RuleDelete
		default:
			return nil, connectx.InvalidArgument(ctx, "changes", "kind is required")
		}
		changes = append(changes, ch)
	}
	res, rules, err := a.EditFirewallRules(ctx, d.actor, id, changes)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	fw := hetznerFirewallToProto(&hetzneracct.Firewall{Rules: rules})
	return &neoboxv1.EditHetznerFirewallRulesResponse{Result: hetznerResultToProto(res), Rules: fw.GetRules()}, nil
}

func hetznerTargetsFromProto(in []*neoboxv1.HetznerFirewallTarget) []hetzneracct.TargetInput {
	out := make([]hetzneracct.TargetInput, 0, len(in))
	for _, t := range in {
		out = append(out, hetzneracct.TargetInput{ServerID: t.GetServerId(), LabelSelector: t.GetLabelSelector()})
	}
	return out
}

func (s *HetznerServiceServer) ApplyHetznerFirewall(ctx context.Context, req *neoboxv1.ApplyHetznerFirewallRequest) (*neoboxv1.ApplyHetznerFirewallResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "firewall_id", req.GetFirewallId())
	if err != nil {
		return nil, err
	}
	targets, err := hetzneracct.ParseFirewallTargets(hetznerTargetsFromProto(req.GetTargets()))
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	res, err := a.ApplyFirewall(ctx, d.actor, id, targets)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.ApplyHetznerFirewallResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) RemoveHetznerFirewall(ctx context.Context, req *neoboxv1.RemoveHetznerFirewallRequest) (*neoboxv1.RemoveHetznerFirewallResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "firewall_id", req.GetFirewallId())
	if err != nil {
		return nil, err
	}
	targets, err := hetzneracct.ParseFirewallTargets(hetznerTargetsFromProto(req.GetTargets()))
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	res, err := a.RemoveFirewall(ctx, d.actor, id, targets)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.RemoveHetznerFirewallResponse{Result: hetznerResultToProto(res)}, nil
}

// --- snapshots, volumes, SSH keys ---

func (s *HetznerServiceServer) CreateHetznerSnapshot(ctx context.Context, req *neoboxv1.CreateHetznerSnapshotRequest) (*neoboxv1.CreateHetznerSnapshotResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	res, err := a.CreateSnapshot(ctx, d.actor, id, req.GetDescription(), req.GetLabels())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.CreateHetznerSnapshotResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) DeleteHetznerSnapshot(ctx context.Context, req *neoboxv1.DeleteHetznerSnapshotRequest) (*neoboxv1.DeleteHetznerSnapshotResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "image_id", req.GetImageId())
	if err != nil {
		return nil, err
	}
	res, err := a.DeleteSnapshot(ctx, d.actor, id)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.DeleteHetznerSnapshotResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) AttachHetznerVolume(ctx context.Context, req *neoboxv1.AttachHetznerVolumeRequest) (*neoboxv1.AttachHetznerVolumeResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "volume_id", req.GetVolumeId())
	if err != nil {
		return nil, err
	}
	serverID, err := hetzneracct.ParseID(req.GetServerId(), "server_id")
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	res, err := a.AttachVolume(ctx, d.actor, id, serverID, req.GetAutomount())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.AttachHetznerVolumeResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) DetachHetznerVolume(ctx context.Context, req *neoboxv1.DetachHetznerVolumeRequest) (*neoboxv1.DetachHetznerVolumeResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "volume_id", req.GetVolumeId())
	if err != nil {
		return nil, err
	}
	res, err := a.DetachVolume(ctx, d.actor, id)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.DetachHetznerVolumeResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) ResizeHetznerVolume(ctx context.Context, req *neoboxv1.ResizeHetznerVolumeRequest) (*neoboxv1.ResizeHetznerVolumeResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "volume_id", req.GetVolumeId())
	if err != nil {
		return nil, err
	}
	res, err := a.ResizeVolume(ctx, d.actor, id, req.GetSizeGb())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.ResizeHetznerVolumeResponse{Result: hetznerResultToProto(res)}, nil
}

func (s *HetznerServiceServer) CreateHetznerSSHKey(ctx context.Context, req *neoboxv1.CreateHetznerSSHKeyRequest) (*neoboxv1.CreateHetznerSSHKeyResponse, error) {
	d, a, _, err := s.hetznerOp(ctx, req.GetConnectionId(), "", "")
	if err != nil {
		return nil, err
	}
	res, err := a.CreateSSHKey(ctx, d.actor, req.GetName(), req.GetPublicKey(), req.GetLabels())
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := &neoboxv1.CreateHetznerSSHKeyResponse{Result: hetznerResultToProto(res)}
	if key, ok := res.Payload.(hetzneracct.SSHKey); ok {
		out.SshKey = hetznerSSHKeyToProto(&key)
	}
	return out, nil
}

func (s *HetznerServiceServer) DeleteHetznerSSHKey(ctx context.Context, req *neoboxv1.DeleteHetznerSSHKeyRequest) (*neoboxv1.DeleteHetznerSSHKeyResponse, error) {
	d, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "ssh_key_id", req.GetSshKeyId())
	if err != nil {
		return nil, err
	}
	res, err := a.DeleteSSHKey(ctx, d.actor, id)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.DeleteHetznerSSHKeyResponse{Result: hetznerResultToProto(res)}, nil
}

// --- snapshot policies ---

func hetznerPolicyToProto(p *hetzneracct.SnapshotPolicy) *neoboxv1.HetznerSnapshotPolicy {
	if p == nil {
		return nil
	}
	out := &neoboxv1.HetznerSnapshotPolicy{
		ServerId: p.ServerID, Enabled: p.Enabled, CronExpr: p.CronExpr,
		RetentionCount: int32(p.RetentionCount), DescriptionPrefix: p.DescriptionPrefix,
		LastStatus: p.LastStatus, LastError: p.LastError,
		UpdatedAt: timestamppb.New(p.UpdatedAt),
	}
	if !p.LastRunAt.IsZero() {
		out.LastRunAt = timestamppb.New(p.LastRunAt)
	}
	if !p.NextRun.IsZero() {
		out.NextRunAt = timestamppb.New(p.NextRun)
	}
	return out
}

func (s *HetznerServiceServer) GetHetznerSnapshotPolicy(ctx context.Context, req *neoboxv1.GetHetznerSnapshotPolicyRequest) (*neoboxv1.GetHetznerSnapshotPolicyResponse, error) {
	_, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	p, err := a.SnapshotPolicy(ctx, id)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.GetHetznerSnapshotPolicyResponse{Policy: hetznerPolicyToProto(p)}, nil
}

func (s *HetznerServiceServer) ListHetznerSnapshotPolicies(ctx context.Context, req *neoboxv1.ListHetznerSnapshotPoliciesRequest) (*neoboxv1.ListHetznerSnapshotPoliciesResponse, error) {
	_, a, _, err := s.hetznerOp(ctx, req.GetConnectionId(), "", "")
	if err != nil {
		return nil, err
	}
	ps, err := a.SnapshotPolicies(ctx)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerSnapshotPolicy, 0, len(ps))
	for i := range ps {
		out = append(out, hetznerPolicyToProto(&ps[i]))
	}
	return &neoboxv1.ListHetznerSnapshotPoliciesResponse{Policies: out}, nil
}

func (s *HetznerServiceServer) UpsertHetznerSnapshotPolicy(ctx context.Context, req *neoboxv1.UpsertHetznerSnapshotPolicyRequest) (*neoboxv1.UpsertHetznerSnapshotPolicyResponse, error) {
	_, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	p, err := a.UpsertSnapshotPolicy(ctx, id, hetzneracct.SnapshotPolicyInput{
		Enabled: req.GetEnabled(), CronExpr: req.GetCronExpr(),
		RetentionCount: int(req.GetRetentionCount()), DescriptionPrefix: req.GetDescriptionPrefix(),
	})
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.UpsertHetznerSnapshotPolicyResponse{Policy: hetznerPolicyToProto(p)}, nil
}

func (s *HetznerServiceServer) DeleteHetznerSnapshotPolicy(ctx context.Context, req *neoboxv1.DeleteHetznerSnapshotPolicyRequest) (*neoboxv1.DeleteHetznerSnapshotPolicyResponse, error) {
	_, a, id, err := s.hetznerOp(ctx, req.GetConnectionId(), "server_id", req.GetServerId())
	if err != nil {
		return nil, err
	}
	if err := a.DeleteSnapshotPolicy(ctx, id); err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	return &neoboxv1.DeleteHetznerSnapshotPolicyResponse{}, nil
}

// --- operation log ---

const (
	defaultOperationsLimit = 50
	maxOperationsLimit     = 200
)

func (s *HetznerServiceServer) ListHetznerResourceOperations(ctx context.Context, req *neoboxv1.ListHetznerResourceOperationsRequest) (*neoboxv1.ListHetznerResourceOperationsResponse, error) {
	_, a, _, err := s.hetznerOp(ctx, req.GetConnectionId(), "", "")
	if err != nil {
		return nil, err
	}
	offset, limit := int(req.GetOffset()), int(req.GetLimit())
	if offset < 0 {
		return nil, connectx.InvalidArgument(ctx, "offset", "must not be negative")
	}
	if limit <= 0 {
		limit = defaultOperationsLimit
	}
	if limit > maxOperationsLimit {
		limit = maxOperationsLimit
	}
	ops, total, err := a.ListOperations(ctx, hetznerKindFromProto(req.GetResourceKind()), strings.TrimSpace(req.GetResourceId()), offset, limit)
	if err != nil {
		return nil, mapHetznerErr(ctx, err)
	}
	out := make([]*neoboxv1.HetznerResourceOperation, 0, len(ops))
	for _, op := range ops {
		out = append(out, hetznerOperationToProto(op))
	}
	return &neoboxv1.ListHetznerResourceOperationsResponse{Operations: out, Total: int32(total)}, nil
}
