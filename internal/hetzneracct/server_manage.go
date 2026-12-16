package hetzneracct

import (
	"context"
	"fmt"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// PowerAction is a power change of a server.
type PowerAction string

const (
	PowerOn  PowerAction = "power_on"
	Shutdown PowerAction = "shutdown"
	Reboot   PowerAction = "reboot"
	PowerOff PowerAction = "power_off"
	Reset    PowerAction = "reset"
)

func serverState(s ServerSummary) map[string]string {
	return map[string]string{
		"name":            s.Name,
		"status":          s.Status,
		"backup_enabled":  boolStr(s.BackupEnabled),
		"protect_delete":  boolStr(s.Protection.Delete),
		"protect_rebuild": boolStr(s.Protection.Rebuild),
		"labels":          joinLabels(s.Labels),
	}
}

func serverLockKey(connectionID string, id int64) string {
	return resourceLockKey(hzrepo.KindServer, connectionID, formatID(id))
}

// loadServer reads a server for a change; errors are classified like reads.
func (a *Account) loadServer(ctx context.Context, id int64) (ServerSummary, error) {
	srv, err := a.GetServer(ctx, id)
	if err != nil {
		return ServerSummary{}, err
	}
	return srv, nil
}

func (a *Account) serverAfter(id int64) func(context.Context) map[string]string {
	return func(ctx context.Context) map[string]string {
		srv, err := a.GetServer(ctx, id)
		if err != nil {
			return nil
		}
		return serverState(srv)
	}
}

// PowerServer powers a server on, shuts it down, reboots it, powers it off
// or resets it. Powering on a running server, or off a stopped one, is a
// no-change.
func (a *Account) PowerServer(ctx context.Context, actor Actor, serverID int64, action PowerAction) (*OperationResult, error) {
	switch action {
	case PowerOn, Shutdown, Reboot, PowerOff, Reset:
	default:
		return nil, &FieldError{Field: "action", Message: "is invalid"}
	}
	return a.operate(ctx, actor, serverLockKey(a.conn.ID, serverID), func(ctx context.Context) (*plan, error) {
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		switch {
		case action == PowerOn && srv.Status == "running":
			return nil, nil
		case (action == Shutdown || action == PowerOff) && srv.Status == "off":
			return nil, nil
		}
		hs := &hcloud.Server{ID: serverID}
		return &plan{
			kind: hzrepo.KindServer, resourceID: formatID(serverID), resourceName: srv.Name,
			action:  string(action),
			summary: fmt.Sprintf("%s server %s", powerVerb(action), srv.Name),
			before:  serverState(srv),
			after:   a.serverAfter(serverID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				var (
					act *hcloud.Action
					err error
				)
				switch action {
				case PowerOn:
					act, _, err = c.Server.Poweron(ctx, hs)
				case Shutdown:
					act, _, err = c.Server.Shutdown(ctx, hs)
				case Reboot:
					act, _, err = c.Server.Reboot(ctx, hs)
				case PowerOff:
					act, _, err = c.Server.Poweroff(ctx, hs)
				case Reset:
					act, _, err = c.Server.Reset(ctx, hs)
				}
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

func powerVerb(a PowerAction) string {
	switch a {
	case PowerOn:
		return "Power on"
	case Shutdown:
		return "Shut down"
	case Reboot:
		return "Reboot"
	case PowerOff:
		return "Force power off"
	case Reset:
		return "Hard reset"
	}
	return string(a)
}

// SetServerBackups enables or disables automatic backups.
func (a *Account) SetServerBackups(ctx context.Context, actor Actor, serverID int64, enabled bool) (*OperationResult, error) {
	return a.operate(ctx, actor, serverLockKey(a.conn.ID, serverID), func(ctx context.Context) (*plan, error) {
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		if srv.BackupEnabled == enabled {
			return nil, nil
		}
		verb, name := "Disable", "disable_backups"
		if enabled {
			verb, name = "Enable", "enable_backups"
		}
		hs := &hcloud.Server{ID: serverID}
		return &plan{
			kind: hzrepo.KindServer, resourceID: formatID(serverID), resourceName: srv.Name,
			action: name, summary: fmt.Sprintf("%s automatic backups of server %s", verb, srv.Name),
			before: serverState(srv), after: a.serverAfter(serverID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				var (
					act *hcloud.Action
					err error
				)
				if enabled {
					act, _, err = c.Server.EnableBackup(ctx, hs, "")
				} else {
					act, _, err = c.Server.DisableBackup(ctx, hs)
				}
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

// SetServerProtection sets a server's delete and rebuild protection. Hetzner
// requires both to be equal.
func (a *Account) SetServerProtection(ctx context.Context, actor Actor, serverID int64, del, rebuild bool) (*OperationResult, error) {
	if del != rebuild {
		return nil, &FieldError{Field: "rebuild", Message: "Hetzner requires delete and rebuild protection to have the same value"}
	}
	return a.operate(ctx, actor, serverLockKey(a.conn.ID, serverID), func(ctx context.Context) (*plan, error) {
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		if srv.Protection.Delete == del && srv.Protection.Rebuild == rebuild {
			return nil, nil
		}
		hs := &hcloud.Server{ID: serverID}
		return &plan{
			kind: hzrepo.KindServer, resourceID: formatID(serverID), resourceName: srv.Name,
			action: "set_protection",
			summary: fmt.Sprintf("Set delete protection %s and rebuild protection %s on server %s",
				onOff(del), onOff(rebuild), srv.Name),
			before: serverState(srv), after: a.serverAfter(serverID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				act, _, err := c.Server.ChangeProtection(ctx, hs, hcloud.ServerChangeProtectionOpts{Delete: &del, Rebuild: &rebuild})
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// UpdateServer renames a server and replaces its labels.
func (a *Account) UpdateServer(ctx context.Context, actor Actor, serverID int64, name string, labels map[string]string) (*OperationResult, error) {
	name, err := ValidateServerName(name)
	if err != nil {
		return nil, err
	}
	labels, err = ValidateLabels(labels, false)
	if err != nil {
		return nil, err
	}
	return a.operate(ctx, actor, serverLockKey(a.conn.ID, serverID), func(ctx context.Context) (*plan, error) {
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		if srv.Name == name && joinLabels(srv.Labels) == joinLabels(labels) {
			return nil, nil
		}
		var parts []string
		if srv.Name != name {
			parts = append(parts, fmt.Sprintf("rename to %s", name))
		}
		if joinLabels(srv.Labels) != joinLabels(labels) {
			parts = append(parts, "labels "+quoteOrNone(joinLabels(labels)))
		}
		hs := &hcloud.Server{ID: serverID}
		return &plan{
			kind: hzrepo.KindServer, resourceID: formatID(serverID), resourceName: srv.Name,
			action: "update", summary: fmt.Sprintf("Update server %s: %s", srv.Name, strings.Join(parts, ", ")),
			before: serverState(srv), after: a.serverAfter(serverID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				if labels == nil {
					labels = map[string]string{}
				}
				_, _, err := c.Server.Update(ctx, hs, hcloud.ServerUpdateOpts{Name: name, Labels: labels})
				return sent{}, err
			},
		}, nil
	})
}

func quoteOrNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
