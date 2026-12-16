package hetzneracct

import (
	"context"
	"errors"
	"sync"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"golang.org/x/sync/errgroup"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// OverviewResult is live overview data for one Hetzner Cloud connection.
type OverviewResult struct {
	Counts   ResourceCounts
	Cost     MonthlyCostEstimate
	Issues   []ReadIssue
	Findings []Finding
}

// ResourceCounts holds resource totals for the overview.
type ResourceCounts struct {
	Servers       int
	Volumes       int
	Images        int
	Firewalls     int
	Networks      int
	LoadBalancers int
	PrimaryIPs    int
	FloatingIPs   int
	SSHKeys       int
}

type overviewState struct {
	mu             sync.Mutex
	issues         readIssueSet
	costIncomplete bool
	// failed names the sources that could not be read.
	failed map[string]bool

	servers       []*hcloud.Server
	volumes       []*hcloud.Volume
	images        []*hcloud.Image
	snapshots     []*hcloud.Image
	firewalls     []*hcloud.Firewall
	networks      []*hcloud.Network
	loadBalancers []*hcloud.LoadBalancer
	primaryIPs    []*hcloud.PrimaryIP
	floatingIPs   []*hcloud.FloatingIP
	sshKeys       []*hcloud.SSHKey
	pricing       *hcloud.Pricing
}

// Overview loads resource counts, cost estimate, findings, and partial-read issues concurrently.
func (a *Account) Overview(ctx context.Context) (OverviewResult, error) {
	st, err := a.collect(ctx, nil)
	if err != nil {
		return OverviewResult{}, err
	}
	counts := ResourceCounts{
		Servers:       len(st.servers),
		Volumes:       len(st.volumes),
		Images:        len(st.images),
		Firewalls:     len(st.firewalls),
		Networks:      len(st.networks),
		LoadBalancers: len(st.loadBalancers),
		PrimaryIPs:    len(st.primaryIPs),
		FloatingIPs:   len(st.floatingIPs),
		SSHKeys:       len(st.sshKeys),
	}
	return OverviewResult{
		Counts:   counts,
		Cost:     st.cost(),
		Issues:   st.issues.snapshot(),
		Findings: ComputeFindings(st.servers, st.volumes, st.primaryIPs, st.floatingIPs),
	}, nil
}

// cost estimates the monthly cost from what was collected; Complete is false
// when pricing or a billable list is missing.
func (st *overviewState) cost() MonthlyCostEstimate {
	if st.pricing == nil {
		return MonthlyCostEstimate{}
	}
	cost := EstimateMonthlyCost(*st.pricing, OverviewBillableInputs{
		Servers:        st.servers,
		Volumes:        st.volumes,
		SnapshotImages: st.snapshots,
		PrimaryIPs:     st.primaryIPs,
		FloatingIPs:    st.floatingIPs,
		LoadBalancers:  st.loadBalancers,
	})
	if st.costIncomplete {
		cost.Complete = false
	}
	return cost
}

// collect reads the sources want accepts (nil: all) concurrently. A source
// that fails is recorded as an issue and leaves its list empty; only a
// rejected token fails the whole read.
func (a *Account) collect(ctx context.Context, want func(source string) bool) (*overviewState, error) {
	st := &overviewState{}
	g, ctx := errgroup.WithContext(ctx)

	run := func(source string, billable bool, fn func(context.Context) error) {
		if want != nil && !want(source) {
			return
		}
		g.Go(func() error {
			if err := fn(ctx); err != nil {
				if isCredentialErr(err) {
					return err
				}
				st.mu.Lock()
				st.issues.add(source, err)
				if st.failed == nil {
					st.failed = make(map[string]bool)
				}
				st.failed[source] = true
				if billable || source == "pricing" {
					st.costIncomplete = true
				}
				st.mu.Unlock()
			}
			return nil
		})
	}

	run("servers", true, func(ctx context.Context) error {
		list, err := a.listServersAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.servers = list
		st.mu.Unlock()
		return nil
	})
	run("volumes", true, func(ctx context.Context) error {
		list, err := a.listVolumesAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.volumes = list
		st.mu.Unlock()
		return nil
	})
	run("images", true, func(ctx context.Context) error {
		list, err := a.listUserImagesAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.images = list
		for _, img := range list {
			if img != nil && img.Type == hcloud.ImageTypeSnapshot {
				st.snapshots = append(st.snapshots, img)
			}
		}
		st.mu.Unlock()
		return nil
	})
	run("firewalls", false, func(ctx context.Context) error {
		list, err := a.listFirewallsAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.firewalls = list
		st.mu.Unlock()
		return nil
	})
	run("networks", false, func(ctx context.Context) error {
		list, err := a.listNetworksAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.networks = list
		st.mu.Unlock()
		return nil
	})
	run("load_balancers", true, func(ctx context.Context) error {
		list, err := a.listLoadBalancersAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.loadBalancers = list
		st.mu.Unlock()
		return nil
	})
	run("primary_ips", true, func(ctx context.Context) error {
		list, err := a.listPrimaryIPsAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.primaryIPs = list
		st.mu.Unlock()
		return nil
	})
	run("floating_ips", true, func(ctx context.Context) error {
		list, err := a.listFloatingIPsAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.floatingIPs = list
		st.mu.Unlock()
		return nil
	})
	run("ssh_keys", false, func(ctx context.Context) error {
		list, err := a.listSSHKeysAll(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.sshKeys = list
		st.mu.Unlock()
		return nil
	})
	run("pricing", true, func(ctx context.Context) error {
		p, err := a.fetchPricing(ctx)
		if err != nil {
			return err
		}
		st.mu.Lock()
		st.pricing = &p
		st.mu.Unlock()
		return nil
	})

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return st, nil
}

func isCredentialErr(err error) bool {
	var rej *CredentialsRejectedError
	return errors.As(err, &rej)
}

func (a *Account) listServersAll(ctx context.Context) ([]*hcloud.Server, error) {
	items, err := hetzner.ListServersAll(ctx, a.api)
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	out := make([]*hcloud.Server, 0, len(items))
	for _, item := range items {
		if item.Server != nil {
			out = append(out, item.Server)
		}
	}
	return out, nil
}

func (a *Account) listVolumesAll(ctx context.Context) ([]*hcloud.Volume, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.Volume, *hcloud.Response, error) {
		return a.api.HC.Volume.List(ctx, hcloud.VolumeListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listUserImagesAll(ctx context.Context) ([]*hcloud.Image, error) {
	return a.listImagesAll(ctx, []hcloud.ImageType{hcloud.ImageTypeSnapshot, hcloud.ImageTypeBackup})
}

func (a *Account) listFirewallsAll(ctx context.Context) ([]*hcloud.Firewall, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.Firewall, *hcloud.Response, error) {
		return a.api.HC.Firewall.List(ctx, hcloud.FirewallListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listNetworksAll(ctx context.Context) ([]*hcloud.Network, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.Network, *hcloud.Response, error) {
		return a.api.HC.Network.List(ctx, hcloud.NetworkListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listLoadBalancersAll(ctx context.Context) ([]*hcloud.LoadBalancer, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.LoadBalancer, *hcloud.Response, error) {
		return a.api.HC.LoadBalancer.List(ctx, hcloud.LoadBalancerListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listPrimaryIPsAll(ctx context.Context) ([]*hcloud.PrimaryIP, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.PrimaryIP, *hcloud.Response, error) {
		return a.api.HC.PrimaryIP.List(ctx, hcloud.PrimaryIPListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listFloatingIPsAll(ctx context.Context) ([]*hcloud.FloatingIP, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.FloatingIP, *hcloud.Response, error) {
		return a.api.HC.FloatingIP.List(ctx, hcloud.FloatingIPListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

func (a *Account) listSSHKeysAll(ctx context.Context) ([]*hcloud.SSHKey, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.SSHKey, *hcloud.Response, error) {
		return a.api.HC.SSHKey.List(ctx, hcloud.SSHKeyListOpts{ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage}})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}
