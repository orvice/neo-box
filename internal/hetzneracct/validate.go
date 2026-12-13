package hetzneracct

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// ReservedLabelPrefix marks labels Neo Box sets itself on scheduled
// snapshots; users can not set labels with it, so retention never mistakes a
// manual snapshot for a scheduled one.
const ReservedLabelPrefix = "neobox/"

var (
	serverNameRe  = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-.]{0,61}[a-zA-Z0-9])?$`)
	labelKeyRe    = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9\-.]{0,251}[a-zA-Z0-9])?/)?[a-zA-Z0-9]([a-zA-Z0-9\-_.]{0,61}[a-zA-Z0-9])?$`)
	labelValueRe  = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9\-_.]{0,61}[a-zA-Z0-9])?)?$`)
	portRe        = regexp.MustCompile(`^(\d{1,5})(?:-(\d{1,5}))?$`)
	maxLabelCount = 50
)

// ParseID validates a decimal resource id.
func ParseID(raw, field string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, &FieldError{Field: field, Message: "is invalid"}
	}
	return id, nil
}

// ValidateServerName checks a server name (a hostname).
func ValidateServerName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", &FieldError{Field: "name", Message: "is required"}
	}
	if len(name) > 63 || !serverNameRe.MatchString(name) {
		return "", &FieldError{Field: "name", Message: "must be a hostname of up to 63 letters, digits, '-' and '.'"}
	}
	return name, nil
}

// ValidateLabels checks a label set. With reserveNeoBox, keys under
// ReservedLabelPrefix are refused.
func ValidateLabels(labels map[string]string, reserveNeoBox bool) (map[string]string, error) {
	if len(labels) > maxLabelCount {
		return nil, &FieldError{Field: "labels", Message: fmt.Sprintf("at most %d labels", maxLabelCount)}
	}
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !labelKeyRe.MatchString(k) {
			return nil, &FieldError{Field: "labels", Message: fmt.Sprintf("invalid label key %q", k)}
		}
		if !labelValueRe.MatchString(v) {
			return nil, &FieldError{Field: "labels", Message: fmt.Sprintf("invalid value for label %q (up to 63 letters, digits, '-', '_' and '.')", k)}
		}
		if reserveNeoBox && strings.HasPrefix(k, ReservedLabelPrefix) {
			return nil, &FieldError{Field: "labels", Message: fmt.Sprintf("label keys starting with %q are reserved for Neo Box", ReservedLabelPrefix)}
		}
		out[k] = v
	}
	return out, nil
}

// SSHKeyInfo is a parsed public key.
type SSHKeyInfo struct {
	PublicKey string
	Type      string
	// Fingerprint is the SHA256 fingerprint, for the log.
	Fingerprint string
}

// ValidateSSHPublicKey parses an OpenSSH authorized_keys line. A private key
// or anything else is refused (and never echoed back).
func ValidateSSHPublicKey(raw string) (SSHKeyInfo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return SSHKeyInfo{}, &FieldError{Field: "public_key", Message: "is required"}
	}
	if strings.Contains(raw, "PRIVATE KEY") {
		return SSHKeyInfo{}, &FieldError{Field: "public_key", Message: "looks like a private key; paste the public key (.pub) instead"}
	}
	if strings.ContainsAny(raw, "\r\n") {
		return SSHKeyInfo{}, &FieldError{Field: "public_key", Message: "must be a single line"}
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(raw))
	if err != nil {
		return SSHKeyInfo{}, &FieldError{Field: "public_key", Message: "is not a valid OpenSSH public key"}
	}
	return SSHKeyInfo{PublicKey: raw, Type: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}, nil
}

// ValidateKeyName checks an SSH key name.
func ValidateKeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", &FieldError{Field: "name", Message: "is required"}
	}
	if len(name) > 255 {
		return "", &FieldError{Field: "name", Message: "is too long"}
	}
	return name, nil
}

// NormalizeCIDR returns ip as a CIDR network: a bare address becomes a /32
// or /128, host bits are cleared.
func NormalizeCIDR(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("empty address")
	}
	if p, err := netip.ParsePrefix(raw); err == nil {
		return p.Masked().String(), nil
	}
	if a, err := netip.ParseAddr(raw); err == nil {
		return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()).String(), nil
	}
	return "", fmt.Errorf("%q is not an IP address or CIDR", raw)
}

const (
	maxFirewallRules      = 50
	maxFirewallRuleIPs    = 100
	maxDescriptionChars   = 255
	firewallDirectionIn   = "inbound"
	firewallDirectionOut  = "outbound"
	maxVolumeSizeGB       = 10240
	maxPolicyRetention    = 50
	maxPolicyPrefixLength = 100
)

// ValidateFirewallRule checks one rule and returns it normalised.
func ValidateFirewallRule(r FirewallRule) (FirewallRule, error) {
	out := FirewallRule{
		Direction:   strings.ToLower(strings.TrimSpace(r.Direction)),
		Protocol:    strings.ToLower(strings.TrimSpace(r.Protocol)),
		Port:        strings.ToLower(strings.TrimSpace(r.Port)),
		Description: strings.TrimSpace(r.Description),
	}
	switch out.Direction {
	case firewallDirectionIn, firewallDirectionOut:
	default:
		return FirewallRule{}, &FieldError{Field: "rule.direction", Message: "must be inbound or outbound"}
	}
	switch out.Protocol {
	case "tcp", "udp":
		if out.Port == "" {
			return FirewallRule{}, &FieldError{Field: "rule.port", Message: "is required for tcp and udp (a port, a range like 3000-4000, or any)"}
		}
		if out.Port != "any" {
			m := portRe.FindStringSubmatch(out.Port)
			if m == nil {
				return FirewallRule{}, &FieldError{Field: "rule.port", Message: "must be a port, a range like 3000-4000, or any"}
			}
			lo, _ := strconv.Atoi(m[1])
			hi := lo
			if m[2] != "" {
				hi, _ = strconv.Atoi(m[2])
			}
			if lo < 1 || hi > 65535 || lo > hi {
				return FirewallRule{}, &FieldError{Field: "rule.port", Message: "ports must be between 1 and 65535 and the range ascending"}
			}
		}
	case "icmp", "esp", "gre":
		if out.Port != "" {
			return FirewallRule{}, &FieldError{Field: "rule.port", Message: "is only allowed for tcp and udp"}
		}
	default:
		return FirewallRule{}, &FieldError{Field: "rule.protocol", Message: "must be tcp, udp, icmp, esp or gre"}
	}
	if len(out.Description) > maxDescriptionChars {
		return FirewallRule{}, &FieldError{Field: "rule.description", Message: "is too long"}
	}
	var err error
	if out.Direction == firewallDirectionIn {
		if len(r.DestinationIPs) > 0 {
			return FirewallRule{}, &FieldError{Field: "rule.destination_ips", Message: "must be empty for an inbound rule"}
		}
		if out.SourceIPs, err = normalizeIPList("rule.source_ips", r.SourceIPs); err != nil {
			return FirewallRule{}, err
		}
	} else {
		if len(r.SourceIPs) > 0 {
			return FirewallRule{}, &FieldError{Field: "rule.source_ips", Message: "must be empty for an outbound rule"}
		}
		if out.DestinationIPs, err = normalizeIPList("rule.destination_ips", r.DestinationIPs); err != nil {
			return FirewallRule{}, err
		}
	}
	return out, nil
}

func normalizeIPList(field string, in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, &FieldError{Field: field, Message: "needs at least one address or CIDR"}
	}
	if len(in) > maxFirewallRuleIPs {
		return nil, &FieldError{Field: field, Message: fmt.Sprintf("at most %d addresses", maxFirewallRuleIPs)}
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		n, err := NormalizeCIDR(raw)
		if err != nil {
			return nil, &FieldError{Field: field, Message: err.Error()}
		}
		out = append(out, n)
	}
	return out, nil
}

func ruleEqual(a, b FirewallRule) bool {
	return a.Direction == b.Direction && a.Protocol == b.Protocol &&
		strings.EqualFold(a.Port, b.Port) && a.Description == b.Description &&
		stringsEqual(a.SourceIPs, b.SourceIPs) && stringsEqual(a.DestinationIPs, b.DestinationIPs)
}

func rulesEqual(a, b []FirewallRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !ruleEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// RuleChangeKind is what a RuleChange does to a firewall's rules.
type RuleChangeKind string

const (
	RuleAdd    RuleChangeKind = "add"
	RuleUpdate RuleChangeKind = "update"
	RuleDelete RuleChangeKind = "delete"
)

// RuleChange is one edit to a firewall's rule list. Index is a position in
// the rule list the caller loaded; Expected is the rule it saw there.
type RuleChange struct {
	Kind     RuleChangeKind
	Index    int
	Expected *FirewallRule
	Rule     *FirewallRule
}

// ApplyRuleChanges applies the changes to the firewall's current rules and
// returns the new rule list. Indexes refer to current; an update or delete
// whose Expected differs from the rule there is ErrRulesChanged, so a stale
// edit never overwrites another one. Added rules go to the end. Rules the
// changes do not name are returned unchanged.
func ApplyRuleChanges(current []FirewallRule, changes []RuleChange) ([]FirewallRule, error) {
	if len(changes) == 0 {
		return nil, &FieldError{Field: "changes", Message: "needs at least one change"}
	}
	type slot struct {
		rule    FirewallRule
		deleted bool
		touched bool
	}
	slots := make([]slot, len(current))
	for i, r := range current {
		slots[i] = slot{rule: r}
	}
	var added []FirewallRule
	for i, ch := range changes {
		field := fmt.Sprintf("changes[%d]", i)
		switch ch.Kind {
		case RuleAdd:
			if ch.Rule == nil {
				return nil, &FieldError{Field: field + ".rule", Message: "is required"}
			}
			r, err := ValidateFirewallRule(*ch.Rule)
			if err != nil {
				return nil, err
			}
			added = append(added, r)
		case RuleUpdate, RuleDelete:
			if ch.Index < 0 || ch.Index >= len(current) {
				return nil, fmt.Errorf("%w: there is no rule at position %d", ErrRulesChanged, ch.Index)
			}
			if ch.Expected == nil {
				return nil, &FieldError{Field: field + ".expected", Message: "is required to update or delete a rule"}
			}
			exp, err := normalizeForCompare(*ch.Expected)
			if err != nil {
				return nil, &FieldError{Field: field + ".expected", Message: err.Error()}
			}
			if slots[ch.Index].touched {
				return nil, &FieldError{Field: field + ".index", Message: "the rule is changed twice"}
			}
			if !ruleEqual(exp, current[ch.Index]) {
				return nil, ErrRulesChanged
			}
			slots[ch.Index].touched = true
			if ch.Kind == RuleDelete {
				slots[ch.Index].deleted = true
				continue
			}
			if ch.Rule == nil {
				return nil, &FieldError{Field: field + ".rule", Message: "is required"}
			}
			r, err := ValidateFirewallRule(*ch.Rule)
			if err != nil {
				return nil, err
			}
			slots[ch.Index].rule = r
		default:
			return nil, &FieldError{Field: field + ".kind", Message: "must be add, update or delete"}
		}
	}
	out := make([]FirewallRule, 0, len(current)+len(added))
	for _, s := range slots {
		if !s.deleted {
			out = append(out, s.rule)
		}
	}
	out = append(out, added...)
	if len(out) > maxFirewallRules {
		return nil, &FieldError{Field: "changes", Message: fmt.Sprintf("a firewall has at most %d rules", maxFirewallRules)}
	}
	return out, nil
}

// normalizeForCompare normalises a rule the way Hetzner returns it, without
// the strictness of ValidateFirewallRule (an existing rule may not satisfy
// today's validation, e.g. it has both IP lists empty).
func normalizeForCompare(r FirewallRule) (FirewallRule, error) {
	out := FirewallRule{
		Direction:   strings.ToLower(strings.TrimSpace(r.Direction)),
		Protocol:    strings.ToLower(strings.TrimSpace(r.Protocol)),
		Port:        strings.ToLower(strings.TrimSpace(r.Port)),
		Description: strings.TrimSpace(r.Description),
	}
	var err error
	if out.SourceIPs, err = normalizeLoose(r.SourceIPs); err != nil {
		return FirewallRule{}, err
	}
	if out.DestinationIPs, err = normalizeLoose(r.DestinationIPs); err != nil {
		return FirewallRule{}, err
	}
	return out, nil
}

func normalizeLoose(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		n, err := NormalizeCIDR(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// FormatRule describes a rule in one line for the operation log.
func FormatRule(r FirewallRule) string {
	var b strings.Builder
	b.WriteString(r.Direction + " " + r.Protocol)
	if r.Port != "" {
		b.WriteString(" " + r.Port)
	}
	if len(r.SourceIPs) > 0 {
		b.WriteString(" from " + strings.Join(r.SourceIPs, ","))
	}
	if len(r.DestinationIPs) > 0 {
		b.WriteString(" to " + strings.Join(r.DestinationIPs, ","))
	}
	if r.Description != "" {
		b.WriteString(" (" + r.Description + ")")
	}
	return b.String()
}

// FirewallTarget is a server or a label selector a firewall is applied to.
type FirewallTarget struct {
	ServerID      int64
	LabelSelector string
}

// TargetInput is a firewall target as requested: exactly one field is set.
type TargetInput struct {
	ServerID      string
	LabelSelector string
}

// ParseFirewallTargets validates the targets of an apply or remove request.
func ParseFirewallTargets(in []TargetInput) ([]FirewallTarget, error) {
	var out []FirewallTarget
	for i, p := range in {
		server := strings.TrimSpace(p.ServerID)
		selector := strings.TrimSpace(p.LabelSelector)
		field := fmt.Sprintf("targets[%d]", i)
		switch {
		case server != "" && selector != "", server == "" && selector == "":
			return nil, &FieldError{Field: field, Message: "needs exactly one of server_id and label_selector"}
		case server != "":
			id, err := ParseID(server, field+".server_id")
			if err != nil {
				return nil, err
			}
			out = append(out, FirewallTarget{ServerID: id})
		default:
			if len(selector) > 1000 {
				return nil, &FieldError{Field: field + ".label_selector", Message: "is too long"}
			}
			out = append(out, FirewallTarget{LabelSelector: selector})
		}
	}
	if len(out) == 0 {
		return nil, &FieldError{Field: "targets", Message: "needs at least one target"}
	}
	return out, nil
}
