package hetzneracct

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// --- snapshots ---

// CreateSnapshot takes a manual snapshot of a server. It is logged on the
// server (action create_snapshot); the new image's id is the result's
// ResourceID and Payload (an Image) once Hetzner has created it.
func (a *Account) CreateSnapshot(ctx context.Context, actor Actor, serverID int64, description string, labels map[string]string) (*OperationResult, error) {
	description = strings.TrimSpace(description)
	if len(description) > maxDescriptionChars {
		return nil, &FieldError{Field: "description", Message: "is too long"}
	}
	labels, err := ValidateLabels(labels, true)
	if err != nil {
		return nil, err
	}
	return a.createSnapshot(ctx, actor, serverID, description, labels, "create_snapshot", 0)
}

func (a *Account) createSnapshot(ctx context.Context, actor Actor, serverID int64, description string, labels map[string]string, action string, timeout time.Duration) (*OperationResult, error) {
	return a.operate(ctx, actor, serverLockKey(a.conn.ID, serverID), func(ctx context.Context) (*plan, error) {
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		summary := fmt.Sprintf("Create snapshot of server %s", srv.Name)
		if description != "" {
			summary += fmt.Sprintf(" (%q)", description)
		}
		if l := joinLabels(labels); l != "" {
			summary += " with labels " + l
		}
		hs := &hcloud.Server{ID: serverID}
		return &plan{
			kind: hzrepo.KindServer, resourceID: formatID(serverID), resourceName: srv.Name,
			action: action, summary: summary, before: serverState(srv), timeout: timeout,
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				opts := &hcloud.ServerCreateImageOpts{Type: hcloud.ImageTypeSnapshot, Labels: labels}
				if description != "" {
					opts.Description = &description
				}
				res, _, err := c.Server.CreateImage(ctx, hs, opts)
				if err != nil {
					return sent{}, err
				}
				out := sent{after: map[string]string{}}
				if res.Action != nil {
					out.actions = []*hcloud.Action{res.Action}
				}
				if res.Image != nil {
					img := imageFromHcloud(res.Image)
					out.resourceID = formatID(img.ID)
					out.payload = img
					out.after["snapshot_id"] = formatID(img.ID)
					out.after["description"] = img.Description
				}
				return out, nil
			},
		}, nil
	})
}

func imageState(img Image) map[string]string {
	return map[string]string{
		"name":        img.Name,
		"description": img.Description,
		"type":        string(img.Kind),
		"status":      img.Status,
		"source":      img.SourceServerName,
		"labels":      joinLabels(img.Labels),
	}
}

// DeleteSnapshot deletes a snapshot image. Anything else (system images,
// backups) is refused.
func (a *Account) DeleteSnapshot(ctx context.Context, actor Actor, imageID int64) (*OperationResult, error) {
	return a.deleteSnapshot(ctx, actor, imageID, "delete_snapshot")
}

func (a *Account) deleteSnapshot(ctx context.Context, actor Actor, imageID int64, action string) (*OperationResult, error) {
	return a.operate(ctx, actor, resourceLockKey(hzrepo.KindSnapshot, a.conn.ID, formatID(imageID)), func(ctx context.Context) (*plan, error) {
		img, err := a.loadImage(ctx, imageID)
		if err != nil {
			return nil, err
		}
		if img.Kind != ImageKindSnapshot {
			return nil, ErrNotSnapshot
		}
		label := img.Description
		if label == "" {
			label = img.Name
		}
		if label == "" {
			label = formatID(img.ID)
		}
		return &plan{
			kind: hzrepo.KindSnapshot, resourceID: formatID(imageID), resourceName: label,
			action: action, summary: fmt.Sprintf("Delete snapshot %s", label), before: imageState(img),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				_, err := c.Image.Delete(ctx, &hcloud.Image{ID: imageID})
				return sent{}, err
			},
		}, nil
	})
}

func (a *Account) loadImage(ctx context.Context, id int64) (Image, error) {
	img, _, err := a.api.HC.Image.GetByID(ctx, id)
	if err != nil {
		return Image{}, a.classify(ctx, err)
	}
	if img == nil {
		return Image{}, notFoundErr("image")
	}
	return imageFromHcloud(img), nil
}

// --- volumes ---

func (a *Account) loadVolume(ctx context.Context, id int64) (*hcloud.Volume, error) {
	v, _, err := a.api.HC.Volume.GetByID(ctx, id)
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	if v == nil {
		return nil, notFoundErr("volume")
	}
	return v, nil
}

func volumeState(v *hcloud.Volume) map[string]string {
	server := ""
	if v.Server != nil {
		server = formatID(v.Server.ID)
	}
	return map[string]string{
		"name": v.Name, "size_gb": fmt.Sprint(v.Size), "server_id": server, "status": string(v.Status),
	}
}

func (a *Account) volumeAfter(id int64) func(context.Context) map[string]string {
	return func(ctx context.Context) map[string]string {
		v, err := a.loadVolume(ctx, id)
		if err != nil {
			return nil
		}
		return volumeState(v)
	}
}

func volumeLockKey(connectionID string, id int64) string {
	return resourceLockKey(hzrepo.KindVolume, connectionID, formatID(id))
}

// AttachVolume attaches a volume to a server. A volume attached to another
// server must be detached first; one already on the server is a no-change.
func (a *Account) AttachVolume(ctx context.Context, actor Actor, volumeID, serverID int64, automount bool) (*OperationResult, error) {
	return a.operate(ctx, actor, volumeLockKey(a.conn.ID, volumeID), func(ctx context.Context) (*plan, error) {
		vol, err := a.loadVolume(ctx, volumeID)
		if err != nil {
			return nil, err
		}
		srv, err := a.loadServer(ctx, serverID)
		if err != nil {
			return nil, err
		}
		if vol.Server != nil {
			if vol.Server.ID == serverID {
				return nil, nil
			}
			return nil, &FieldError{Field: "volume_id", Message: fmt.Sprintf("volume %s is attached to server %d; detach it first", vol.Name, vol.Server.ID)}
		}
		return &plan{
			kind: hzrepo.KindVolume, resourceID: formatID(volumeID), resourceName: vol.Name,
			action:  "attach",
			summary: fmt.Sprintf("Attach volume %s to server %s (automount %s)", vol.Name, srv.Name, onOff(automount)),
			before:  volumeState(vol), after: a.volumeAfter(volumeID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				act, _, err := c.Volume.AttachWithOpts(ctx, vol, hcloud.VolumeAttachOpts{
					Server: &hcloud.Server{ID: serverID}, Automount: &automount,
				})
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

// DetachVolume detaches a volume from its server; a detached volume is a
// no-change.
func (a *Account) DetachVolume(ctx context.Context, actor Actor, volumeID int64) (*OperationResult, error) {
	return a.operate(ctx, actor, volumeLockKey(a.conn.ID, volumeID), func(ctx context.Context) (*plan, error) {
		vol, err := a.loadVolume(ctx, volumeID)
		if err != nil {
			return nil, err
		}
		if vol.Server == nil {
			return nil, nil
		}
		return &plan{
			kind: hzrepo.KindVolume, resourceID: formatID(volumeID), resourceName: vol.Name,
			action:  "detach",
			summary: fmt.Sprintf("Detach volume %s from server %d", vol.Name, vol.Server.ID),
			before:  volumeState(vol), after: a.volumeAfter(volumeID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				act, _, err := c.Volume.Detach(ctx, vol)
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

// ResizeVolume grows a volume to sizeGB. Volumes only grow, and Hetzner
// allows at most 10240 GB.
func (a *Account) ResizeVolume(ctx context.Context, actor Actor, volumeID, sizeGB int64) (*OperationResult, error) {
	if sizeGB > maxVolumeSizeGB {
		return nil, &FieldError{Field: "size_gb", Message: fmt.Sprintf("must be at most %d", maxVolumeSizeGB)}
	}
	return a.operate(ctx, actor, volumeLockKey(a.conn.ID, volumeID), func(ctx context.Context) (*plan, error) {
		vol, err := a.loadVolume(ctx, volumeID)
		if err != nil {
			return nil, err
		}
		if sizeGB <= int64(vol.Size) {
			return nil, ErrVolumeSize
		}
		return &plan{
			kind: hzrepo.KindVolume, resourceID: formatID(volumeID), resourceName: vol.Name,
			action:  "resize",
			summary: fmt.Sprintf("Resize volume %s from %d GB to %d GB", vol.Name, vol.Size, sizeGB),
			before:  volumeState(vol), after: a.volumeAfter(volumeID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				act, _, err := c.Volume.Resize(ctx, vol, int(sizeGB))
				return sent{actions: []*hcloud.Action{act}}, err
			},
		}, nil
	})
}

// --- SSH keys ---

// CreateSSHKey adds an SSH key to the project. The Payload of the result is
// the SSHKey.
func (a *Account) CreateSSHKey(ctx context.Context, actor Actor, name, publicKey string, labels map[string]string) (*OperationResult, error) {
	name, err := ValidateKeyName(name)
	if err != nil {
		return nil, err
	}
	info, err := ValidateSSHPublicKey(publicKey)
	if err != nil {
		return nil, err
	}
	labels, err = ValidateLabels(labels, false)
	if err != nil {
		return nil, err
	}
	return a.operate(ctx, actor, resourceLockKey(hzrepo.KindSSHKey, a.conn.ID, "name:"+name), func(context.Context) (*plan, error) {
		return &plan{
			kind: hzrepo.KindSSHKey, resourceName: name, action: "create",
			summary: fmt.Sprintf("Add SSH key %s (%s %s)", name, info.Type, info.Fingerprint),
			before:  nil,
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				key, _, err := c.SSHKey.Create(ctx, hcloud.SSHKeyCreateOpts{Name: name, PublicKey: info.PublicKey, Labels: labels})
				if err != nil {
					return sent{}, err
				}
				return sent{
					resourceID: formatID(key.ID),
					payload:    SSHKey{ID: key.ID, Name: key.Name, Fingerprint: key.Fingerprint, PublicKey: key.PublicKey, Labels: key.Labels, Created: key.Created},
					after:      map[string]string{"name": key.Name, "fingerprint": key.Fingerprint},
				}, nil
			},
		}, nil
	})
}

// DeleteSSHKey removes an SSH key from the project.
func (a *Account) DeleteSSHKey(ctx context.Context, actor Actor, keyID int64) (*OperationResult, error) {
	return a.operate(ctx, actor, resourceLockKey(hzrepo.KindSSHKey, a.conn.ID, formatID(keyID)), func(ctx context.Context) (*plan, error) {
		key, _, err := a.api.HC.SSHKey.GetByID(ctx, keyID)
		if err != nil {
			return nil, a.classify(ctx, err)
		}
		if key == nil {
			return nil, notFoundErr("SSH key")
		}
		return &plan{
			kind: hzrepo.KindSSHKey, resourceID: formatID(keyID), resourceName: key.Name,
			action: "delete", summary: fmt.Sprintf("Delete SSH key %s (%s)", key.Name, key.Fingerprint),
			before: map[string]string{"name": key.Name, "fingerprint": key.Fingerprint, "labels": joinLabels(key.Labels)},
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				_, err := c.SSHKey.Delete(ctx, key)
				return sent{}, err
			},
		}, nil
	})
}
