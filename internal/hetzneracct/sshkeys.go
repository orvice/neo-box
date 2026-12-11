package hetzneracct

import (
	"context"
	"strings"
	"time"
)

// SSHKey is one SSH key in a Hetzner project.
type SSHKey struct {
	ID          int64
	Name        string
	Fingerprint string
	PublicKey   string
	Labels      map[string]string
	Created     time.Time
}

// ListSSHKeys returns every SSH key in the project, optionally filtered by query substring.
func (a *Account) ListSSHKeys(ctx context.Context, query string) ([]SSHKey, error) {
	keys, err := a.listSSHKeysAll(ctx)
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]SSHKey, 0, len(keys))
	for _, k := range keys {
		if k == nil {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(k.Name), q) &&
			!strings.Contains(strings.ToLower(k.Fingerprint), q) &&
			!labelValuesContain(k.Labels, q) {
			continue
		}
		out = append(out, SSHKey{
			ID: k.ID, Name: k.Name, Fingerprint: k.Fingerprint,
			PublicKey: k.PublicKey, Labels: k.Labels, Created: k.Created,
		})
	}
	return out, nil
}

func labelValuesContain(labels map[string]string, q string) bool {
	for _, v := range labels {
		if strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}
