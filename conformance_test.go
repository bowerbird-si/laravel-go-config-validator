package configvalidator_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

type conformanceFixtureFile struct {
	Cases []struct {
		ID  string          `json:"id"`
		Out json.RawMessage `json:"out"`
	} `json:"cases"`
}

type ruleInspectExpected struct {
	FieldName    string            `json:"field_name"`
	Rules        []string          `json:"rules"`
	Messages     map[string]string `json:"messages"`
	Environments []string          `json:"environments"`
	EnvConstants struct {
		Production string `json:"production"`
		Local      string `json:"local"`
		Testing    string `json:"testing"`
	} `json:"env_constants"`
}

type runInlineExpected struct {
	Passed           bool            `json:"passed"`
	Threw            bool            `json:"threw"`
	ExceptionMessage *string         `json:"exception_message"`
	Errors           json.RawMessage `json:"errors"`
}

func loadFixtureOut(t *testing.T, id string) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "conformance", "config_validator.json"))
	if err != nil {
		t.Fatalf("read fixture file: %v", err)
	}
	var file conformanceFixtureFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("unmarshal fixture file: %v", err)
	}
	for _, c := range file.Cases {
		if c.ID == id {
			return c.Out
		}
	}
	t.Fatalf("fixture case %q not found", id)
	return nil
}

func decodeExpectedErrors(t *testing.T, raw json.RawMessage) map[string][]string {
	t.Helper()
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "[]" || trimmed == "{}" || trimmed == "null" {
		return map[string][]string{}
	}
	var out map[string][]string
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode expected errors %s: %v", trimmed, err)
	}
	return out
}

func buildRules(t *testing.T, defs []ruleDef) []configvalidator.Rule {
	t.Helper()
	out := make([]configvalidator.Rule, 0, len(defs))
	for _, def := range defs {
		r := configvalidator.Make(def.field)
		for _, spec := range def.rules {
			if spec == "__closure_non_empty_upper__" {
				r = r.Custom("custom", func(attr string, val any) error {
					s, ok := val.(string)
					if ok && s != "" && s == strings.ToUpper(s) {
						return nil
					}
					return fmt.Errorf("The %s must be a non-empty uppercase string.", attr)
				})
				continue
			}
			var err error
			r, err = r.RuleStrings(spec)
			if err != nil {
				t.Fatalf("RuleStrings(%q): %v", spec, err)
			}
		}
		if len(def.messages) > 0 {
			r = r.Messages(def.messages)
		}
		if len(def.environments) > 0 {
			r = r.Environments(def.environments...)
		}
		out = append(out, r)
	}
	return out
}

type ruleDef struct {
	field        string
	rules        []string
	messages     map[string]string
	environments []string
}

// expandDottedConfig converts flat dotted keys ({"app.maintenance.driver": 12345})
// into a nested map tree ({"app": {"maintenance": {"driver": 12345}}}) so every
// conformance case verifies both flat and nested config shapes.
func expandDottedConfig(flat map[string]any) map[string]any {
	root := make(map[string]any)
	for k, v := range flat {
		parts := strings.Split(k, ".")
		cur := root
		for _, seg := range parts[:len(parts)-1] {
			next, ok := cur[seg].(map[string]any)
			if !ok {
				next = make(map[string]any)
				cur[seg] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = v
	}
	return root
}

func assertRunInlineCase(t *testing.T, id, env string, throwOnFailure bool, cfg map[string]any, groups map[string][]ruleDef) {
	t.Helper()

	var expected runInlineExpected
	if err := json.Unmarshal(loadFixtureOut(t, id), &expected); err != nil {
		t.Fatalf("unmarshal %s: %v", id, err)
	}
	expErrors := decodeExpectedErrors(t, expected.Errors)

	for _, variant := range []struct {
		name string
		data map[string]any
	}{
		{name: "flat", data: cfg},
		{name: "nested", data: expandDottedConfig(cfg)},
	} {
		t.Run(variant.name, func(t *testing.T) {
			ruleGroups := make(map[string][]configvalidator.Rule, len(groups))
			for section, defs := range groups {
				ruleGroups[section] = buildRules(t, defs)
			}

			v := configvalidator.New(env).ThrowOnFailure(throwOnFailure)
			passed, err := v.RunInline(variant.data, ruleGroups)

			if expected.Threw {
				if err == nil {
					t.Fatalf("%s (%s): expected error, got nil (passed=%v)", id, variant.name, passed)
				}
				if !errors.Is(err, configvalidator.ErrInvalidConfigValue) {
					t.Fatalf("%s (%s): expected ErrInvalidConfigValue, got %v", id, variant.name, err)
				}
				var invErr *configvalidator.InvalidConfigError
				if !errors.As(err, &invErr) {
					t.Fatalf("%s (%s): expected *InvalidConfigError, got %T", id, variant.name, err)
				}
				if expected.ExceptionMessage == nil || invErr.Error() != *expected.ExceptionMessage {
					t.Errorf("%s (%s): exception message = %q, want %v", id, variant.name, invErr.Error(), expected.ExceptionMessage)
				}
				if !reflect.DeepEqual(invErr.Errors, expErrors) {
					t.Errorf("%s (%s): err.Errors = %#v, want %#v", id, variant.name, invErr.Errors, expErrors)
				}
				if !reflect.DeepEqual(v.Errors(), expErrors) {
					t.Errorf("%s (%s): validator.Errors() = %#v, want %#v", id, variant.name, v.Errors(), expErrors)
				}
				return
			}

			if err != nil {
				t.Fatalf("%s (%s): unexpected error: %v", id, variant.name, err)
			}
			if passed != expected.Passed {
				t.Errorf("%s (%s): passed = %v, want %v", id, variant.name, passed, expected.Passed)
			}
			if !reflect.DeepEqual(v.Errors(), expErrors) {
				t.Errorf("%s (%s): errors = %#v, want %#v", id, variant.name, v.Errors(), expErrors)
			}
		})
	}
}

func TestConformanceRuleBuilderChainingAndGetters(t *testing.T) {
	var expected ruleInspectExpected
	if err := json.Unmarshal(loadFixtureOut(t, "rule-builder-chaining-and-getters"), &expected); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	r, err := configvalidator.Make("url").RuleStrings("required", "string")
	if err != nil {
		t.Fatalf("RuleStrings first call: %v", err)
	}
	r, err = r.RuleStrings("url")
	if err != nil {
		t.Fatalf("RuleStrings second call: %v", err)
	}
	r = r.
		Messages(map[string]string{"required": "URL is required."}).
		Messages(map[string]string{"url": "URL must be valid."}).
		Environments("production").
		Environments("staging")

	if got := r.FieldName(); got != expected.FieldName {
		t.Errorf("FieldName() = %q, want %q", got, expected.FieldName)
	}
	gotRuleNames := make([]string, len(r.GetRules()))
	for i, c := range r.GetRules() {
		gotRuleNames[i] = c.Name()
	}
	if !slices.Equal(gotRuleNames, expected.Rules) {
		t.Errorf("GetRules() names = %v, want %v", gotRuleNames, expected.Rules)
	}
	if !reflect.DeepEqual(r.GetMessages(), expected.Messages) {
		t.Errorf("GetMessages() = %#v, want %#v", r.GetMessages(), expected.Messages)
	}
	if !slices.Equal(r.GetEnvironments(), expected.Environments) {
		t.Errorf("GetEnvironments() = %v, want %v", r.GetEnvironments(), expected.Environments)
	}
	if configvalidator.EnvProduction != expected.EnvConstants.Production {
		t.Errorf("EnvProduction = %q, want %q", configvalidator.EnvProduction, expected.EnvConstants.Production)
	}
	if configvalidator.EnvLocal != expected.EnvConstants.Local {
		t.Errorf("EnvLocal = %q, want %q", configvalidator.EnvLocal, expected.EnvConstants.Local)
	}
	if configvalidator.EnvTesting != expected.EnvConstants.Testing {
		t.Errorf("EnvTesting = %q, want %q", configvalidator.EnvTesting, expected.EnvConstants.Testing)
	}
}

func TestConformanceRunInlineValidBasic(t *testing.T) {
	assertRunInlineCase(t, "run-inline-valid-basic", "production", true,
		map[string]any{
			"app.name":  "Example App",
			"app.debug": false,
			"app.url":   "https://example.com",
		},
		map[string][]ruleDef{
			"app": {
				{field: "name", rules: []string{"required", "string"}},
				{field: "debug", rules: []string{"required", "boolean"}},
				{field: "url", rules: []string{"required", "url"}},
			},
		},
	)
}

func TestConformanceRunInlineInvalidThrowsFirstError(t *testing.T) {
	assertRunInlineCase(t, "run-inline-invalid-throws-first-error", "production", true,
		map[string]any{
			"app.name": "",
			"app.url":  "not-a-url",
		},
		map[string][]ruleDef{
			"app": {
				{field: "name", rules: []string{"required", "string"}},
				{field: "url", rules: []string{"required", "url"}},
			},
		},
	)
}

func TestConformanceRunInlineInvalidNoThrowCollectsErrors(t *testing.T) {
	assertRunInlineCase(t, "run-inline-invalid-no-throw-collects-errors", "production", false,
		map[string]any{
			"app.name": "",
			"app.url":  "not-a-url",
		},
		map[string][]ruleDef{
			"app": {
				{field: "name", rules: []string{"required", "string"}},
				{field: "url", rules: []string{"required", "url"}},
			},
		},
	)
}

func TestConformanceRunInlinePreservesDottedKeyNames(t *testing.T) {
	assertRunInlineCase(t, "run-inline-preserves-dotted-key-names", "production", false,
		map[string]any{
			"app.maintenance.driver": 12345,
		},
		map[string][]ruleDef{
			"app": {
				{field: "maintenance.driver", rules: []string{"required", "string"}},
			},
		},
	)
}

func TestConformanceRunInlineEnvFilterSkipsNonMatching(t *testing.T) {
	assertRunInlineCase(t, "run-inline-env-filter-skips-non-matching", "local", true,
		map[string]any{
			"app.key": nil,
		},
		map[string][]ruleDef{
			"app": {
				{field: "key", rules: []string{"required", "string"}, environments: []string{"production"}},
			},
		},
	)
}

func TestConformanceRunInlineEnvFilterAppliesMatching(t *testing.T) {
	assertRunInlineCase(t, "run-inline-env-filter-applies-matching", "production", false,
		map[string]any{
			"app.key": nil,
		},
		map[string][]ruleDef{
			"app": {
				{field: "key", rules: []string{"required", "string"}, environments: []string{"production"}},
			},
		},
	)
}

func TestConformanceRunInlineCustomMessages(t *testing.T) {
	assertRunInlineCase(t, "run-inline-custom-messages", "production", false,
		map[string]any{
			"app.name": "",
		},
		map[string][]ruleDef{
			"app": {
				{
					field:    "name",
					rules:    []string{"required", "string"},
					messages: map[string]string{"required": "APP_NAME must be configured."},
				},
			},
		},
	)
}

func TestConformanceRunInlineNullableAllowsNull(t *testing.T) {
	assertRunInlineCase(t, "run-inline-nullable-allows-null", "production", true,
		map[string]any{
			"app.asset_url": nil,
		},
		map[string][]ruleDef{
			"app": {
				{field: "asset_url", rules: []string{"nullable", "url"}},
			},
		},
	)
}

func TestConformanceRunInlineNullableValidatesWhenPresent(t *testing.T) {
	assertRunInlineCase(t, "run-inline-nullable-validates-when-present", "production", false,
		map[string]any{
			"app.asset_url": "not-a-url",
		},
		map[string][]ruleDef{
			"app": {
				{field: "asset_url", rules: []string{"nullable", "url"}},
			},
		},
	)
}

func TestConformanceRunInlineInAndNotInRules(t *testing.T) {
	assertRunInlineCase(t, "run-inline-in-and-not-in-rules", "production", false,
		map[string]any{
			"app.env":       "staging",
			"cache.default": "array",
		},
		map[string][]ruleDef{
			"app": {
				{field: "env", rules: []string{"required", "in:local,staging,production"}},
			},
			"cache": {
				{field: "default", rules: []string{"required", "not_in:array,null"}},
			},
		},
	)
}

func TestConformanceRunInlineIntegerNumericMinMaxBetween(t *testing.T) {
	assertRunInlineCase(t, "run-inline-integer-numeric-min-max-between", "production", false,
		map[string]any{
			"mail.port":         587,
			"session.lifetime":  0,
			"queue.retry_after": 90,
		},
		map[string][]ruleDef{
			"mail": {
				{field: "port", rules: []string{"required", "integer", "between:1,65535"}},
			},
			"session": {
				{field: "lifetime", rules: []string{"required", "integer", "min:1"}},
			},
			"queue": {
				{field: "retry_after", rules: []string{"required", "numeric", "max:60"}},
			},
		},
	)
}

func TestConformanceRunInlineCustomClosureRule(t *testing.T) {
	assertRunInlineCase(t, "run-inline-custom-closure-rule", "production", false,
		map[string]any{
			"app.code": "lowercase",
		},
		map[string][]ruleDef{
			"app": {
				{field: "code", rules: []string{"required", "__closure_non_empty_upper__"}},
			},
		},
	)
}

func TestConformanceRunInlineArrayAndTimezoneAndEmail(t *testing.T) {
	assertRunInlineCase(t, "run-inline-array-and-timezone-and-email", "production", false,
		map[string]any{
			"app.timezone":      "UTC",
			"app.providers":     []string{"a", "b"},
			"mail.from.address": "invalid-email",
		},
		map[string][]ruleDef{
			"app": {
				{field: "timezone", rules: []string{"required", "timezone"}},
				{field: "providers", rules: []string{"required", "array"}},
			},
			"mail": {
				{field: "from.address", rules: []string{"required", "email"}},
			},
		},
	)
}

func TestConformanceRunRegisteredRulesetsAndMissingErrors(t *testing.T) {
	v := configvalidator.New(configvalidator.EnvProduction)
	cfg := map[string]any{"app": map[string]any{"name": "Example"}}

	if _, err := v.Run(cfg); !errors.Is(err, configvalidator.ErrNoRulesetsFound) {
		t.Fatalf("Run with no rulesets: err = %v, want ErrNoRulesetsFound", err)
	}

	v.RegisterRuleset("app", []configvalidator.Rule{
		configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
	})
	passed, err := v.Run(cfg, "app")
	if err != nil || !passed {
		t.Fatalf("Run registered section: passed=%v err=%v", passed, err)
	}

	_, err = v.Run(cfg, "missing")
	if !errors.Is(err, configvalidator.ErrUnknownSection) {
		t.Fatalf("Run unknown section: err = %v, want ErrUnknownSection", err)
	}
	var unknownErr *configvalidator.UnknownSectionError
	if !errors.As(err, &unknownErr) || unknownErr.Section != "missing" {
		t.Fatalf("expected *UnknownSectionError{Section: missing}, got %#v", err)
	}
}
