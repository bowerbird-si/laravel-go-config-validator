package configvalidator_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

func TestVersionNotEmpty(t *testing.T) {
	if configvalidator.Version == "" {
		t.Fatal("Version must not be empty")
	}
}

func TestBuiltinRulesAndEdgeCases(t *testing.T) {
	tests := []struct {
		name      string
		val       any
		present   bool
		rules     []configvalidator.Check
		wantPass  bool
		wantInMsg string
	}{
		{
			name:     "starts_with passes",
			val:      "base64:synthetic-key",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.StartsWith("base64:", "hex:")},
			wantPass: true,
		},
		{
			name:      "starts_with fails",
			val:       "plain-key",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.StartsWith("base64:")},
			wantPass:  false,
			wantInMsg: "must start with one of the following: base64:",
		},
		{
			name:     "ends_with passes",
			val:      "https://example.com/api",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.EndsWith("/api")},
			wantPass: true,
		},
		{
			name:      "ends_with fails",
			val:       "https://example.com/v1",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.EndsWith("/api")},
			wantPass:  false,
			wantInMsg: "must end with one of the following: /api",
		},
		{
			name:     "timezone valid IANA",
			val:      "Europe/Brussels",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Timezone()},
			wantPass: true,
		},
		{
			name:      "timezone rejects Local",
			val:       "Local",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Timezone()},
			wantPass:  false,
			wantInMsg: "must be a valid timezone",
		},
		{
			name:      "timezone rejects unknown IANA",
			val:       "Mars/Olympus_Mons",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Timezone()},
			wantPass:  false,
			wantInMsg: "must be a valid timezone",
		},
		{
			name:     "ip ipv4 ipv6 pass",
			val:      "192.0.2.1",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.IP(), configvalidator.IPv4()},
			wantPass: true,
		},
		{
			name:     "ipv6 passes",
			val:      "2001:db8::1",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.IP(), configvalidator.IPv6()},
			wantPass: true,
		},
		{
			name:      "ipv6 rejects zone",
			val:       "fe80::1%eth0",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.IPv6()},
			wantPass:  false,
			wantInMsg: "valid IPv6 address",
		},
		{
			name:     "json valid",
			val:      `{"ok":true}`,
			present:  true,
			rules:    []configvalidator.Check{configvalidator.JSON()},
			wantPass: true,
		},
		{
			name:      "json invalid",
			val:       `{bad`,
			present:   true,
			rules:     []configvalidator.Check{configvalidator.JSON()},
			wantPass:  false,
			wantInMsg: "valid JSON string",
		},
		{
			name:     "uuid valid",
			val:      "550e8400-e29b-41d4-a716-446655440000",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.UUID()},
			wantPass: true,
		},
		{
			name:      "uuid invalid",
			val:       "not-a-uuid",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.UUID()},
			wantPass:  false,
			wantInMsg: "valid UUID",
		},
		{
			name:     "alpha alpha_num alpha_dash pass",
			val:      "Config",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Alpha(), configvalidator.AlphaNum(), configvalidator.AlphaDash()},
			wantPass: true,
		},
		{
			name:      "alpha rejects digits",
			val:       "abc123",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Alpha()},
			wantPass:  false,
			wantInMsg: "only contain letters",
		},
		{
			name:     "alpha_dash allows dash and underscore",
			val:      "app_env-1",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.AlphaDash()},
			wantPass: true,
		},
		{
			name:     "present allows nil when key exists",
			val:      nil,
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Present()},
			wantPass: true,
		},
		{
			name:      "present fails when key absent",
			present:   false,
			rules:     []configvalidator.Check{configvalidator.Present()},
			wantPass:  false,
			wantInMsg: "must be present",
		},
		{
			name:     "filled skips when absent",
			present:  false,
			rules:    []configvalidator.Check{configvalidator.Filled()},
			wantPass: true,
		},
		{
			name:      "filled fails when empty string present",
			val:       "  ",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Filled()},
			wantPass:  false,
			wantInMsg: "must have a value",
		},
		{
			name:     "accepted yes",
			val:      "yes",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Accepted()},
			wantPass: true,
		},
		{
			name:      "accepted rejects no",
			val:       "no",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Accepted()},
			wantPass:  false,
			wantInMsg: "must be accepted",
		},
		{
			name:      "prohibited rejects non-empty",
			val:       "set",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Prohibited()},
			wantPass:  false,
			wantInMsg: "is prohibited",
		},
		{
			name:     "prohibited passes empty",
			val:      "",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Prohibited()},
			wantPass: true,
		},
		{
			name:     "size string runes",
			val:      "héllo",
			present:  true,
			rules:    []configvalidator.Check{configvalidator.Size(5)},
			wantPass: true,
		},
		{
			name:      "size array mismatch",
			val:       []string{"a", "b"},
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Size(3)},
			wantPass:  false,
			wantInMsg: "must contain 3 items",
		},
		{
			name:      "string min characters",
			val:       "ab",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.String(), configvalidator.Min(3)},
			wantPass:  false,
			wantInMsg: "at least 3 characters",
		},
		{
			name:      "string max characters",
			val:       "abcd",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.String(), configvalidator.Max(3)},
			wantPass:  false,
			wantInMsg: "greater than 3 characters",
		},
		{
			name:      "array between items",
			val:       []string{"a"},
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Array(), configvalidator.Between(2, 4)},
			wantPass:  false,
			wantInMsg: "between 2 and 4 items",
		},
		{
			name:      "integer rejects leading zero string",
			val:       "042",
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Integer()},
			wantPass:  false,
			wantInMsg: "must be an integer",
		},
		{
			name:      "nan bound fails closed",
			val:       10,
			present:   true,
			rules:     []configvalidator.Check{configvalidator.Min(math.NaN())},
			wantPass:  false,
			wantInMsg: "must be at least",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]any{"test": map[string]any{}}
			if tc.present {
				cfg["test"].(map[string]any)["field"] = tc.val
			}
			v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
			passed, err := v.RunInline(cfg, map[string][]configvalidator.Rule{
				"test": {configvalidator.Make("field").Rules(tc.rules...)},
			})
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if passed != tc.wantPass {
				t.Fatalf("passed = %v, want %v (errors: %v)", passed, tc.wantPass, v.Errors())
			}
			if !tc.wantPass && tc.wantInMsg != "" {
				msgs := v.Errors()["test.field"]
				if len(msgs) == 0 || !strings.Contains(msgs[0], tc.wantInMsg) {
					t.Errorf("messages = %v, want substring %q", msgs, tc.wantInMsg)
				}
			}
		})
	}
}

func TestParseRuleErrors(t *testing.T) {
	badSpecs := []string{
		"",
		"unknown_rule",
		"required:extra",
		"in",
		"in:",
		"in: , ",
		"not_in",
		"starts_with",
		"ends_with",
		"min",
		"min:abc",
		"max:Inf",
		"size:NaN",
		"between:1",
		"between:1,2,3",
		"between:1,abc",
	}
	for _, spec := range badSpecs {
		if _, err := configvalidator.ParseRule(spec); !errors.Is(err, configvalidator.ErrInvalidRuleSpec) {
			t.Errorf("ParseRule(%q) = %v, want ErrInvalidRuleSpec", spec, err)
		}
	}
}

func TestRuleImmutabilityAndDefensiveCopies(t *testing.T) {
	base := configvalidator.Make("url").
		Rules(configvalidator.Required()).
		Messages(map[string]string{"required": "first"}).
		Environments(configvalidator.EnvProduction)

	derived := base.
		Rules(configvalidator.URL()).
		Messages(map[string]string{"url": "second"}).
		Environments(configvalidator.EnvLocal)

	if len(base.GetRules()) != 1 {
		t.Fatalf("base mutated: rules = %v", base.GetRules())
	}
	if len(derived.GetRules()) != 2 {
		t.Fatalf("derived rules = %v", derived.GetRules())
	}

	msgs := base.GetMessages()
	msgs["required"] = "tampered"
	if base.GetMessages()["required"] != "first" {
		t.Fatal("mutating GetMessages() map mutated Rule")
	}

	envs := base.GetEnvironments()
	envs[0] = "tampered"
	if base.GetEnvironments()[0] != configvalidator.EnvProduction {
		t.Fatal("mutating GetEnvironments() slice mutated Rule")
	}
}

func TestValidatorZeroValueNilReceiverAndContextCancel(t *testing.T) {
	// Zero-value Validator throws by default.
	var zero configvalidator.Validator
	_, err := zero.RunInline(
		map[string]any{"app": map[string]any{"name": ""}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("name").Rules(configvalidator.Required())},
		},
	)
	if !errors.Is(err, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("zero-value validator should fail with ErrInvalidConfigValue, got %v", err)
	}

	// Nil receiver must not panic.
	var nilV *configvalidator.Validator
	if nilV.Environment() != "" || len(nilV.Errors()) != 0 || len(nilV.Rulesets()) != 0 {
		t.Fatal("nil validator accessors should return empty values")
	}
	if _, err := nilV.Run(nil); !errors.Is(err, configvalidator.ErrNoRulesetsFound) {
		t.Fatalf("nil validator Run: err = %v, want ErrNoRulesetsFound", err)
	}

	// Context cancellation stops evaluation cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := configvalidator.New(configvalidator.EnvProduction)
	_, err = v.RunInlineContext(ctx,
		map[string]any{"app": map[string]any{"name": "ok"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("name").Rules(configvalidator.Required())},
		},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context: err = %v, want context.Canceled", err)
	}
}

func TestValidateStructAndDefaultRulesets(t *testing.T) {
	type appCfg struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		Port int    `json:"port"`
	}

	v := configvalidator.New(configvalidator.EnvProduction)
	passed, err := v.ValidateStruct("app", appCfg{
		Name: "Example App",
		URL:  "https://example.com",
		Port: 8080,
	}, []configvalidator.Rule{
		configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
		configvalidator.Make("url").Rules(configvalidator.Required(), configvalidator.URL()),
		configvalidator.Make("port").Rules(configvalidator.Required(), configvalidator.Integer(), configvalidator.Between(1, 65535)),
	})
	if err != nil || !passed {
		t.Fatalf("ValidateStruct valid: passed=%v err=%v", passed, err)
	}

	defaults := configvalidator.DefaultRulesets()
	for _, section := range []string{"app", "cache", "database", "mail", "session", "logging", "queue", "filesystems"} {
		if len(defaults[section]) == 0 {
			t.Errorf("DefaultRulesets missing %q", section)
		}
	}

	vDefaults := configvalidator.New(configvalidator.EnvLocal).RegisterRulesets(defaults)
	validAll := map[string]any{
		"app":         map[string]any{"name": "Example", "env": "local", "debug": true, "url": "https://example.com", "timezone": "UTC"},
		"cache":       map[string]any{"default": "memory", "prefix": "example_"},
		"database":    map[string]any{"default": "sqlite", "connections": map[string]any{}},
		"mail":        map[string]any{"default": "log", "from": map[string]any{"address": "hello@example.com", "name": "Example"}},
		"session":     map[string]any{"driver": "cookie", "lifetime": 120, "expire_on_close": false, "encrypt": false, "cookie": "app_session", "http_only": true},
		"logging":     map[string]any{"default": "stderr"},
		"queue":       map[string]any{"default": "sync"},
		"filesystems": map[string]any{"default": "local"},
	}
	if ok, err := vDefaults.Run(validAll); err != nil || !ok {
		t.Fatalf("DefaultRulesets valid config failed: ok=%v err=%v", ok, err)
	}
}
