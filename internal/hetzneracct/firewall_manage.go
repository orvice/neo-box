package hetzneracct

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

func notFoundErr(what string) error {
	return hcloud.Error{Code: hcloud.ErrorCodeNotFound, Message: what + " not found"}
}

func (a *Account) loadFirewall(ctx context.Context, id int64) (Firewall, *hcloud.Firewall, error) {
	fw, _, err := a.api.HC.Firewall.GetByID(ctx, id)
	if err != nil {
		return Firewall{}, nil, a.classify(ctx, err)
	}
	if fw == nil {
		return Firewall{}, nil, notFoundErr("firewall")
	}
	return firewallFromHcloud(fw), fw, nil
}

func firewallState(fw Firewall) map[string]string {
	rules := make([]string, 0, len(fw.Rules))
	for _, r := range fw.Rules {
		rules = append(rules, FormatRule(r))
	}
	return map[string]string{
		"name":                 fw.Name,
		"rule_count":           fmt.Sprint(len(fw.Rules)),
		"rules":                strings.Join(rules, "; "),
		"applied_to_servers":   strings.Join(fw.AppliedTo.ServerIDs, ","),
		"applied_to_selectors": strings.Join(fw.AppliedTo.LabelSelectors, ","),
	}
}

func (a *Account) firewallAfter(id int64) func(context.Context) map[string]string {
	return func(ctx context.Context) map[string]string {
		fw, _, err := a.loadFirewall(ctx, id)
		if err != nil {
			return nil
		}
		return firewallState(fw)
	}
}

func firewallLockKey(connectionID string, id int64) string {
	return resourceLockKey(hzrepo.KindFirewall, connectionID, formatID(id))
}

func hcloudRuleFromRule(r FirewallRule) (hcloud.FirewallRule, error) {
	out := hcloud.FirewallRule{Protocol: hcloud.FirewallRuleProtocol(r.Protocol)}
	switch r.Direction {
	case firewallDirectionIn:
		out.Direction = hcloud.FirewallRuleDirectionIn
	case firewallDirectionOut:
		out.Direction = hcloud.FirewallRuleDirectionOut
	default:
		return out, fmt.Errorf("invalid direction %q", r.Direction)
	}
	var err error
	if out.SourceIPs, err = parseNets(r.SourceIPs); err != nil {
		return out, err
	}
	if out.DestinationIPs, err = parseNets(r.DestinationIPs); err != nil {
		return out, err
	}
	if r.Port != "" {
		p := r.Port
		out.Port = &p
	}
	if r.Description != "" {
		d := r.Description
		out.Description = &d
	}
	return out, nil
}

func parseNets(in []string) ([]net.IPNet, error) {
	var out []net.IPNet
	for _, s := range in {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, nil
}

// EditFirewallRules applies the changes to the firewall's current rules and
// writes the whole rule list back with SetRules, under the firewall's lock:
// it reads the firewall, edits the list it has and sends it, so rules the
// changes do not name are sent back exactly as they were. It returns the
// resulting rules.
func (a *Account) EditFirewallRules(ctx context.Context, actor Actor, firewallID int64, changes []RuleChange) (*OperationResult, []FirewallRule, error) {
	var final []FirewallRule
	res, err := a.operate(ctx, actor, firewallLockKey(a.conn.ID, firewallID), func(ctx context.Context) (*plan, error) {
		fw, hfw, err := a.loadFirewall(ctx, firewallID)
		if err != nil {
			return nil, err
		}
		final = fw.Rules
		next, err := ApplyRuleChanges(fw.Rules, changes)
		if err != nil {
			return nil, err
		}
		if rulesEqual(next, fw.Rules) {
			return nil, nil
		}
		final = next
		rules := make([]hcloud.FirewallRule, 0, len(next))
		for _, r := range next {
			hr, err := hcloudRuleFromRule(r)
			if err != nil {
				return nil, &FieldError{Field: "changes", Message: err.Error()}
			}
			rules = append(rules, hr)
		}
		var lines []string
		for _, ch := range changes {
			switch ch.Kind {
			case RuleAdd:
				lines = append(lines, "add: "+FormatRule(mustNormalize(*ch.Rule)))
			case RuleUpdate:
				lines = append(lines, fmt.Sprintf("update #%d: %s", ch.Index+1, FormatRule(mustNormalize(*ch.Rule))))
			case RuleDelete:
				lines = append(lines, fmt.Sprintf("delete #%d: %s", ch.Index+1, FormatRule(fw.Rules[ch.Index])))
			}
		}
		return &plan{
			kind: hzrepo.KindFirewall, resourceID: formatID(firewallID), resourceName: fw.Name,
			action:  "set_rules",
			summary: fmt.Sprintf("Edit rules of firewall %s (%d -> %d rules): %s", fw.Name, len(fw.Rules), len(next), strings.Join(lines, "; ")),
			before:  firewallState(fw), after: a.firewallAfter(firewallID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				acts, _, err := c.Firewall.SetRules(ctx, hfw, hcloud.FirewallSetRulesOpts{Rules: rules})
				return sent{actions: acts}, err
			},
		}, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return res, final, nil
}

func mustNormalize(r FirewallRule) FirewallRule {
	if n, err := ValidateFirewallRule(r); err == nil {
		return n
	}
	return r
}

func hcloudResource(t FirewallTarget) hcloud.FirewallResource {
	if t.ServerID != 0 {
		return hcloud.FirewallResource{Type: hcloud.FirewallResourceTypeServer, Server: &hcloud.FirewallResourceServer{ID: t.ServerID}}
	}
	return hcloud.FirewallResource{Type: hcloud.FirewallResourceTypeLabelSelector, LabelSelector: &hcloud.FirewallResourceLabelSelector{Selector: t.LabelSelector}}
}

func describeTargets(ts []FirewallTarget) string {
	parts := make([]string, 0, len(ts))
	for _, t := range ts {
		if t.ServerID != 0 {
			parts = append(parts, "server "+formatID(t.ServerID))
		} else {
			parts = append(parts, "selector "+t.LabelSelector)
		}
	}
	return strings.Join(parts, ", ")
}

func appliedDirectly(fw Firewall, t FirewallTarget) bool {
	if t.ServerID != 0 {
		for _, id := range fw.AppliedTo.ServerIDs {
			if id == formatID(t.ServerID) {
				return true
			}
		}
		return false
	}
	for _, sel := range fw.AppliedTo.LabelSelectors {
		if sel == t.LabelSelector {
			return true
		}
	}
	return false
}

// ApplyFirewall applies the firewall to servers or label selectors it is not
// applied to yet; with nothing left to apply it is a no-change.
func (a *Account) ApplyFirewall(ctx context.Context, actor Actor, firewallID int64, targets []FirewallTarget) (*OperationResult, error) {
	return a.changeFirewallTargets(ctx, actor, firewallID, targets, true)
}

// RemoveFirewall removes the firewall from servers or label selectors it is
// applied to directly; with nothing left to remove it is a no-change.
func (a *Account) RemoveFirewall(ctx context.Context, actor Actor, firewallID int64, targets []FirewallTarget) (*OperationResult, error) {
	return a.changeFirewallTargets(ctx, actor, firewallID, targets, false)
}

func (a *Account) changeFirewallTargets(ctx context.Context, actor Actor, firewallID int64, targets []FirewallTarget, apply bool) (*OperationResult, error) {
	return a.operate(ctx, actor, firewallLockKey(a.conn.ID, firewallID), func(ctx context.Context) (*plan, error) {
		fw, hfw, err := a.loadFirewall(ctx, firewallID)
		if err != nil {
			return nil, err
		}
		var todo []FirewallTarget
		for _, t := range targets {
			if appliedDirectly(fw, t) == apply {
				continue // already applied / already not applied
			}
			todo = append(todo, t)
		}
		if len(todo) == 0 {
			return nil, nil
		}
		resources := make([]hcloud.FirewallResource, 0, len(todo))
		for _, t := range todo {
			resources = append(resources, hcloudResource(t))
		}
		verb, action := "Apply", "apply_to"
		if !apply {
			verb, action = "Remove", "remove_from"
		}
		prep := "to"
		if !apply {
			prep = "from"
		}
		return &plan{
			kind: hzrepo.KindFirewall, resourceID: formatID(firewallID), resourceName: fw.Name,
			action:  action,
			summary: fmt.Sprintf("%s firewall %s %s %s", verb, fw.Name, prep, describeTargets(todo)),
			before:  firewallState(fw), after: a.firewallAfter(firewallID),
			send: func(ctx context.Context, c *hcloud.Client) (sent, error) {
				var (
					acts []*hcloud.Action
					err  error
				)
				if apply {
					acts, _, err = c.Firewall.ApplyResources(ctx, hfw, resources)
				} else {
					acts, _, err = c.Firewall.RemoveResources(ctx, hfw, resources)
				}
				return sent{actions: acts}, err
			},
		}, nil
	})
}
