package cloudflare

import (
	"strings"
	"testing"
)

func TestValidateRoutePattern(t *testing.T) {
	for _, ok := range []string{"example.com/*", "*.example.com/*", "*example.com/api/*", "a.b.example.com/x"} {
		if err := ValidateRoutePattern(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "example.com", "https://example.com/*", "example.com:80/*", "*/*", "localhost/*", "exa mple.com/*", "a.*.com/*"} {
		if err := ValidateRoutePattern(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, zone := RouteHost("*.example.com/api/*"); zone != "example.com" {
		t.Errorf("zone host = %q", zone)
	}
}

func TestValidateInputs(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		ok   bool
	}{
		{"cron", ValidateCron("*/15 * * * *"), true},
		{"cron ranges", ValidateCron("0 3 1-5 * MON,WED"), true},
		{"cron short", ValidateCron("* * * *"), false},
		{"cron junk", ValidateCron("a b c d $"), false},
		{"binding", ValidateBindingName("API_KEY2"), true},
		{"binding digit", ValidateBindingName("2KEY"), false},
		{"binding dash", ValidateBindingName("a-b"), false},
		{"secret", ValidateSecretValue("x"), true},
		{"secret empty", ValidateSecretValue(""), false},
		{"secret huge", ValidateSecretValue(strings.Repeat("x", maxSecretLen+1)), false},
		{"project", ValidatePagesProjectName("my-site-2"), true},
		{"project upper", ValidatePagesProjectName("My-Site"), false},
		{"project dash", ValidatePagesProjectName("-site"), false},
		{"project long", ValidatePagesProjectName(strings.Repeat("a", 59)), false},
		{"branch", ValidateBranch("release/1.2"), true},
		{"branch space", ValidateBranch("a b"), false},
		{"domain", ValidateDomainName("app.example.com"), true},
		{"domain wildcard", ValidateDomainName("*.example.com"), false},
		{"domain scheme", ValidateDomainName("https://app.example.com"), false},
		{"compat date", ValidateCompatibilityDate("2026-02-29"), false},
		{"compat date ok", ValidateCompatibilityDate("2026-02-28"), true},
		{"compat date empty", ValidateCompatibilityDate(""), true},
		{"compat date text", ValidateCompatibilityDate("tomorrow"), false},
	} {
		if (c.err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", c.name, c.err, c.ok)
		}
	}
}

func TestNormalizeCompatibilityFlags(t *testing.T) {
	got, err := NormalizeCompatibilityFlags([]string{" nodejs_compat", "", "nodejs_als", "nodejs_compat"})
	if err != nil || strings.Join(got, ",") != "nodejs_compat,nodejs_als" {
		t.Fatalf("flags = %v, %v", got, err)
	}
	if got, err := NormalizeCompatibilityFlags(nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no flags = %#v, %v", got, err)
	}
	for _, bad := range []string{"Bad", "has space", "1abc", "a-b"} {
		if _, err := NormalizeCompatibilityFlags([]string{bad}); err == nil {
			t.Errorf("flag %q was accepted", bad)
		}
	}
	many := make([]string, 0, 70)
	for i := 0; i < 70; i++ {
		many = append(many, "flag_"+strings.Repeat("a", i%3)+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	if _, err := NormalizeCompatibilityFlags(many); err == nil {
		t.Error("too many flags were accepted")
	}
}
