package hetzneracct

import (
	"errors"
	"strings"
	"testing"
)

const goodKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl user@example"

func TestNormalizeCIDR(t *testing.T) {
	cases := map[string]string{
		"10.0.0.1":       "10.0.0.1/32",
		"10.1.2.3/8":     "10.0.0.0/8",
		"0.0.0.0/0":      "0.0.0.0/0",
		"::/0":           "::/0",
		"2001:db8::1":    "2001:db8::1/128",
		" 192.0.2.0/24 ": "192.0.2.0/24",
		"2001:db8::5/32": "2001:db8::/32",
		"::ffff:1.2.3.4": "1.2.3.4/32",
	}
	for in, want := range cases {
		got, err := NormalizeCIDR(in)
		if err != nil || got != want {
			t.Errorf("NormalizeCIDR(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "10.0.0.0/33", "10.0.0"} {
		if _, err := NormalizeCIDR(bad); err == nil {
			t.Errorf("NormalizeCIDR(%q) succeeded", bad)
		}
	}
}

func TestValidateLabels(t *testing.T) {
	if got, err := ValidateLabels(map[string]string{"env": "prod", "a.b/c": "x_y"}, true); err != nil || len(got) != 2 {
		t.Fatalf("valid labels: %v %v", got, err)
	}
	for name, l := range map[string]map[string]string{
		"empty key":  {"": "x"},
		"space":      {"a b": "x"},
		"bad value":  {"a": "x y"},
		"long value": {"a": strings.Repeat("x", 64)},
		"reserved":   {"neobox/scheduled": "x"},
	} {
		if _, err := ValidateLabels(l, true); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := ValidateLabels(map[string]string{"neobox/x": "1"}, false); err != nil {
		t.Errorf("reserved prefix refused when not reserved: %v", err)
	}
}

func TestValidateServerName(t *testing.T) {
	for _, ok := range []string{"web-01", "a.b.c", "A1"} {
		if _, err := ValidateServerName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-a", "a_b", "a b", strings.Repeat("a", 64)} {
		if _, err := ValidateServerName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidateSSHPublicKey(t *testing.T) {
	info, err := ValidateSSHPublicKey(goodKey)
	if err != nil || !strings.HasPrefix(info.Fingerprint, "SHA256:") {
		t.Fatalf("good key: %+v %v", info, err)
	}
	for name, k := range map[string]string{
		"empty":      "",
		"garbage":    "hello world",
		"private":    "-----BEGIN OPENSSH PRIVATE KEY-----\nxx\n-----END OPENSSH PRIVATE KEY-----",
		"two keys":   goodKey + "\n" + goodKey,
		"wrong blob": "ssh-ed25519 AAAA",
	} {
		if _, err := ValidateSSHPublicKey(k); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestValidateCron(t *testing.T) {
	for _, ok := range []string{"0 3 * * *", "@daily", "@weekly", "CRON_TZ=Europe/Berlin 30 2 * * 1", "0 */2 * * *"} {
		if err := ValidateCron(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "nope", "* * * * *", "*/30 * * * *", "0 25 * * *", "@every 5m"} {
		if err := ValidateCron(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseFirewallTargets(t *testing.T) {
	got, err := ParseFirewallTargets([]TargetInput{{ServerID: "5"}, {LabelSelector: " env=prod "}})
	if err != nil || len(got) != 2 || got[0].ServerID != 5 || got[1].LabelSelector != "env=prod" {
		t.Fatalf("targets = %+v %v", got, err)
	}
	for _, bad := range [][]TargetInput{
		{{}}, {{ServerID: "1", LabelSelector: "a=b"}}, {{ServerID: "x"}}, {{ServerID: "0"}},
	} {
		if _, err := ParseFirewallTargets(bad); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func sshRule() FirewallRule {
	return FirewallRule{Direction: "inbound", Protocol: "tcp", Port: "22", SourceIPs: []string{"10.0.0.0/8"}, Description: "ssh"}
}

func TestValidateFirewallRule(t *testing.T) {
	r, err := ValidateFirewallRule(FirewallRule{Direction: "inbound", Protocol: "TCP", Port: " 80 ", SourceIPs: []string{"192.0.2.1"}})
	if err != nil || r.Protocol != "tcp" || r.Port != "80" || r.SourceIPs[0] != "192.0.2.1/32" {
		t.Fatalf("normalised = %+v %v", r, err)
	}
	if _, err := ValidateFirewallRule(FirewallRule{Direction: "outbound", Protocol: "gre", DestinationIPs: []string{"0.0.0.0/0"}}); err != nil {
		t.Fatalf("gre: %v", err)
	}
	for name, bad := range map[string]FirewallRule{
		"no direction":    {Protocol: "tcp", Port: "80", SourceIPs: []string{"10.0.0.0/8"}},
		"unknown proto":   {Direction: "inbound", Protocol: "foo", SourceIPs: []string{"10.0.0.0/8"}},
		"tcp no port":     {Direction: "inbound", Protocol: "tcp", SourceIPs: []string{"10.0.0.0/8"}},
		"port range back": {Direction: "inbound", Protocol: "tcp", Port: "90-80", SourceIPs: []string{"10.0.0.0/8"}},
		"port zero":       {Direction: "inbound", Protocol: "udp", Port: "0", SourceIPs: []string{"10.0.0.0/8"}},
		"esp with port":   {Direction: "inbound", Protocol: "esp", Port: "1", SourceIPs: []string{"10.0.0.0/8"}},
		"inbound no src":  {Direction: "inbound", Protocol: "icmp"},
		"in with dst":     {Direction: "inbound", Protocol: "icmp", SourceIPs: []string{"10.0.0.0/8"}, DestinationIPs: []string{"10.0.0.0/8"}},
		"outbound no dst": {Direction: "outbound", Protocol: "icmp"},
		"long desc":       {Direction: "inbound", Protocol: "icmp", SourceIPs: []string{"10.0.0.0/8"}, Description: strings.Repeat("x", 256)},
	} {
		if _, err := ValidateFirewallRule(bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestApplyRuleChanges(t *testing.T) {
	a := sshRule()
	b := FirewallRule{Direction: "inbound", Protocol: "tcp", Port: "443", SourceIPs: []string{"0.0.0.0/0"}}
	c := FirewallRule{Direction: "outbound", Protocol: "icmp", DestinationIPs: []string{"0.0.0.0/0"}}
	cur := []FirewallRule{a, b, c}

	// Rules the changes do not name come back untouched, in order.
	nb := b
	nb.Port = "8443"
	got, err := ApplyRuleChanges(cur, []RuleChange{{Kind: RuleUpdate, Index: 1, Expected: &b, Rule: &nb}})
	if err != nil || len(got) != 3 || got[0].Port != "22" || got[1].Port != "8443" || got[2].Protocol != "icmp" {
		t.Fatalf("update: %+v %v", got, err)
	}
	// Delete by original index, even with several deletions.
	got, err = ApplyRuleChanges(cur, []RuleChange{{Kind: RuleDelete, Index: 0, Expected: &a}, {Kind: RuleDelete, Index: 2, Expected: &c}})
	if err != nil || len(got) != 1 || got[0].Port != "443" {
		t.Fatalf("delete: %+v %v", got, err)
	}
	// Add goes to the end and is normalised.
	add := FirewallRule{Direction: "inbound", Protocol: "udp", Port: "53", SourceIPs: []string{"1.1.1.1"}}
	got, err = ApplyRuleChanges(cur, []RuleChange{{Kind: RuleAdd, Rule: &add}})
	if err != nil || len(got) != 4 || got[3].SourceIPs[0] != "1.1.1.1/32" {
		t.Fatalf("add: %+v %v", got, err)
	}
	// Expected that matches only after normalisation is accepted.
	loose := a
	loose.SourceIPs = []string{"10.0.0.0/8"}
	if _, err := ApplyRuleChanges(cur, []RuleChange{{Kind: RuleDelete, Index: 0, Expected: &loose}}); err != nil {
		t.Fatalf("loose expected: %v", err)
	}
	// Stale or out-of-range edits conflict.
	other := a
	other.Port = "2222"
	for name, ch := range map[string]RuleChange{
		"stale":        {Kind: RuleDelete, Index: 0, Expected: &other},
		"out of range": {Kind: RuleDelete, Index: 9, Expected: &a},
		"negative":     {Kind: RuleDelete, Index: -1, Expected: &a},
	} {
		if _, err := ApplyRuleChanges(cur, []RuleChange{ch}); !errors.Is(err, ErrRulesChanged) {
			t.Errorf("%s: err = %v, want ErrRulesChanged", name, err)
		}
	}
	// Invalid input.
	if _, err := ApplyRuleChanges(cur, nil); err == nil {
		t.Error("no changes accepted")
	}
	if _, err := ApplyRuleChanges(cur, []RuleChange{{Kind: RuleDelete, Index: 0}}); err == nil {
		t.Error("delete without expected accepted")
	}
	if _, err := ApplyRuleChanges(cur, []RuleChange{{Kind: RuleDelete, Index: 0, Expected: &a}, {Kind: RuleUpdate, Index: 0, Expected: &a, Rule: &a}}); err == nil {
		t.Error("two changes to one rule accepted")
	}
	var many []RuleChange
	for i := 0; i < 51; i++ {
		r := add
		many = append(many, RuleChange{Kind: RuleAdd, Rule: &r})
	}
	if _, err := ApplyRuleChanges(nil, many); err == nil {
		t.Error("more than 50 rules accepted")
	}
}

func TestFormatRule(t *testing.T) {
	s := FormatRule(sshRule())
	for _, want := range []string{"inbound", "tcp", "22", "10.0.0.0/8"} {
		if !strings.Contains(s, want) {
			t.Errorf("FormatRule = %q, missing %q", s, want)
		}
	}
}
