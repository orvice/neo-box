package hetzneracct

import (
	"context"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// FirewallRule is one inbound or outbound firewall rule.
type FirewallRule struct {
	Direction      string
	Protocol       string
	Port           string
	SourceIPs      []string
	DestinationIPs []string
	Description    string
}

// FirewallApplied is where a firewall is applied.
type FirewallApplied struct {
	ServerIDs      []string
	LabelSelectors []string
}

// Firewall is a Hetzner Cloud firewall.
type Firewall struct {
	ID        int64
	Name      string
	Rules     []FirewallRule
	AppliedTo FirewallApplied
	Labels    map[string]string
}

// ListFirewalls returns project firewalls with optional query filtering.
func (a *Account) ListFirewalls(ctx context.Context, query string) ([]Firewall, error) {
	fws, err := hetzner.AllPages(ctx, 0, func(ctx context.Context, page, perPage int) ([]*hcloud.Firewall, *hcloud.Response, error) {
		return a.api.HC.Firewall.List(ctx, hcloud.FirewallListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Firewall, 0, len(fws))
	for _, fw := range fws {
		if fw == nil {
			continue
		}
		row := firewallFromHcloud(fw)
		if q != "" && !strings.Contains(strings.ToLower(row.Name), q) && !labelValuesContain(row.Labels, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func firewallFromHcloud(fw *hcloud.Firewall) Firewall {
	row := Firewall{ID: fw.ID, Name: fw.Name, Labels: fw.Labels}
	for _, r := range fw.Rules {
		rule := FirewallRule{
			Direction:      firewallDirection(r.Direction),
			Protocol:       string(r.Protocol),
			SourceIPs:      ipNetsToStrings(r.SourceIPs),
			DestinationIPs: ipNetsToStrings(r.DestinationIPs),
		}
		if r.Port != nil {
			rule.Port = *r.Port
		}
		if r.Description != nil {
			rule.Description = *r.Description
		}
		row.Rules = append(row.Rules, rule)
	}
	row.AppliedTo = summarizeFirewallApplied(fw.AppliedTo)
	return row
}

func firewallDirection(d hcloud.FirewallRuleDirection) string {
	switch d {
	case hcloud.FirewallRuleDirectionIn:
		return "inbound"
	case hcloud.FirewallRuleDirectionOut:
		return "outbound"
	default:
		return string(d)
	}
}

func summarizeFirewallApplied(resources []hcloud.FirewallResource) FirewallApplied {
	var applied FirewallApplied
	for _, res := range resources {
		collectFirewallApplied(&applied, res)
	}
	return applied
}

func collectFirewallApplied(applied *FirewallApplied, res hcloud.FirewallResource) {
	switch res.Type {
	case hcloud.FirewallResourceTypeServer:
		if res.Server != nil {
			applied.ServerIDs = append(applied.ServerIDs, formatID(res.Server.ID))
		}
	case hcloud.FirewallResourceTypeLabelSelector:
		if res.LabelSelector != nil {
			applied.LabelSelectors = append(applied.LabelSelectors, res.LabelSelector.Selector)
		}
		for _, child := range res.AppliedToResources {
			collectFirewallApplied(applied, child)
		}
	}
}
