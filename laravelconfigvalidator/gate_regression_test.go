package laravelconfigvalidator_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
	"github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator"
)

func TestGateRegressionServiceValueFormattingNeverLeaks(t *testing.T) {
	// S1: Formatting *svc (dereferenced Service value), svc, and (*Service)(nil)
	// with %v, %+v, and %#v must never expose WithExtraValues or config secrets.
	const secretToken = "SYNTH_SERVICE_VALUE_SECRET_999"
	client := newTestClient(t, map[string]string{
		"APP_KEY": "base64:SYNTH_APP_KEY_SERVICE_VALUE_888",
	},
		laravelconfigvalidator.WithExtraValues("billing", map[string]any{
			"token": secretToken,
		}),
		laravelconfigvalidator.WithRuleset("billing", []configvalidator.Rule{
			configvalidator.Make("token").Rules(configvalidator.Required(), configvalidator.String()),
		}),
	)

	svc := laravelconfigvalidator.From(client.Context())
	var nilSvc *laravelconfigvalidator.Service
	var zeroSvc laravelconfigvalidator.Service

	outputs := []string{
		fmt.Sprintf("%v", svc),
		fmt.Sprintf("%+v", svc),
		fmt.Sprintf("%#v", svc),
		fmt.Sprintf("%v", *svc),
		fmt.Sprintf("%+v", *svc),
		fmt.Sprintf("%#v", *svc),
		fmt.Sprintf("%v", nilSvc),
		fmt.Sprintf("%#v", nilSvc),
		fmt.Sprintf("%v", zeroSvc),
		fmt.Sprintf("%#v", zeroSvc),
	}
	for _, out := range outputs {
		if strings.Contains(out, secretToken) || strings.Contains(out, "SYNTH_APP_KEY_SERVICE_VALUE_888") {
			t.Errorf("Service formatting leaked secret: %s", out)
		}
	}
}

func TestGateRegressionValidateStructMapKeysAndShortPINRedacted(t *testing.T) {
	// S2 + P1: ValidateStruct must redact map keys from Errors keys/messages/JSON
	// AND redact short integers (<4 digits) and floats.
	const secretMapKey = "SYNTH_CREDENTIAL_MAP_KEY"
	type secretsCfg struct {
		Tokens map[string]string `json:"tokens"`
		PIN    int               `json:"pin"`
	}

	cfg := secretsCfg{
		Tokens: map[string]string{secretMapKey: ""},
		PIN:    429,
	}

	err := laravelconfigvalidator.ValidateStruct(context.Background(), "auth", &cfg,
		rule.Field(&cfg.Tokens, rule.Each(rule.Required)),
		rule.Field(&cfg.PIN, rule.Func(func(_ context.Context, f validation.Field) error {
			return f.Fail(fmt.Sprintf("invalid pin %d", cfg.PIN))
		})),
	)
	if !errors.Is(err, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("expected ErrInvalidConfigValue, got %v", err)
	}

	var inv *configvalidator.InvalidConfigError
	if !errors.As(err, &inv) {
		t.Fatalf("expected *InvalidConfigError, got %T", err)
	}
	if _, ok := inv.Errors["auth.tokens.*"]; !ok {
		t.Errorf("expected sanitized key auth.tokens.*, got keys %v", inv.Keys())
	}

	rawJSON, _ := json.Marshal(inv)
	for _, out := range []string{
		inv.Error(),
		fmt.Sprintf("%v", inv),
		fmt.Sprintf("%#v", inv),
		strings.Join(inv.Keys(), ","),
		string(rawJSON),
		configvalidator.FormatReport(inv.Errors),
	} {
		if strings.Contains(out, secretMapKey) {
			t.Errorf("map key leaked in output: %s", out)
		}
		if strings.Contains(out, "429") {
			t.Errorf("3-digit PIN leaked in output: %s", out)
		}
	}
}

func TestGateRegressionFrameworkRuleGroupsBailEachWhenNilAndRegisterNil(t *testing.T) {
	// P2: Register(nil) must return an error, not panic.
	if err := laravelconfigvalidator.New().Register(nil); err == nil {
		t.Fatal("Register(nil) should return an error")
	}

	// S9 + P2: rule.Func(nil) and (*rule.Check)(nil) must fail closed without panicking.
	var nilCheckPtr *rule.Check
	for _, tc := range []struct {
		name string
		r    validation.Rule
	}{
		{"typed_nil_func", rule.Func(nil)},
		{"typed_nil_check_ptr", nilCheckPtr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
			passed, err := v.RunInline(
				map[string]any{"app": map[string]any{"v": "hello"}},
				map[string][]configvalidator.Rule{
					"app": {laravelconfigvalidator.Rule("v", tc.r)},
				},
			)
			if err != nil || passed {
				t.Fatalf("%s should fail closed without panic: passed=%v err=%v", tc.name, passed, err)
			}
		})
	}

	// S10 + P2: rule.Each works without panicking (both pass and fail, plus map key redaction).
	vEachPass := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vEachPass.RunInline(
		map[string]any{"app": map[string]any{"v": []string{"good"}}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("v", rule.Each(rule.String))},
		},
	)
	if err != nil || !passed {
		t.Fatalf("rule.Each(rule.String) on []string{\"good\"} should pass: passed=%v err=%v errors=%v", passed, err, vEachPass.Errors())
	}

	vEachFail := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vEachFail.RunInline(
		map[string]any{"app": map[string]any{"v": map[string]string{"SYNTH_EACH_KEY": ""}}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("v", rule.Each(rule.Required))},
		},
	)
	if err != nil || passed {
		t.Fatalf("rule.Each(rule.Required) on map with empty value should fail: passed=%v err=%v", passed, err)
	}
	if strings.Contains(configvalidator.FormatReport(vEachFail.Errors()), "SYNTH_EACH_KEY") {
		t.Errorf("rule.Each leaked map key: %s", configvalidator.FormatReport(vEachFail.Errors()))
	}

	// S10 + P2: FromValidationRule(rule.When(false/true, ...)) works without panicking.
	vWhenFalse := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vWhenFalse.RunInline(
		map[string]any{"app": map[string]any{"v": 123}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("v").Rules(laravelconfigvalidator.FromValidationRule(rule.When(false, rule.String)))},
		},
	)
	if err != nil || !passed {
		t.Fatalf("FromValidationRule(When(false, ...)) should pass: passed=%v err=%v", passed, err)
	}

	vWhenTrue := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vWhenTrue.RunInline(
		map[string]any{"app": map[string]any{"v": ""}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("v").Rules(laravelconfigvalidator.FromValidationRule(rule.When(true, rule.Required)))},
		},
	)
	if err != nil || passed {
		t.Fatalf("FromValidationRule(When(true, Required)) on empty should fail: passed=%v err=%v", passed, err)
	}

	// S10 + P3: rule.Bail stops after first failing check in the same Rule.
	vBail := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vBail.RunInline(
		map[string]any{"app": map[string]any{"v": "9"}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("v", rule.Bail, rule.Min(2), rule.Max(0))},
		},
	)
	if err != nil || passed {
		t.Fatalf("expected failure: passed=%v err=%v", passed, err)
	}
	if got := len(vBail.Errors()["app.v"]); got != 1 {
		t.Errorf("rule.Bail reported %d errors, want 1: %#v", got, vBail.Errors()["app.v"])
	}

	// S6 + P4: Adapted rule.Min(1) fails on empty slice, and Nullable() + adapted rule.Required fails on nil.
	vEmptySlice := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vEmptySlice.RunInline(
		map[string]any{"app": map[string]any{"items": []string{}}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("items", rule.Min(1))},
		},
	)
	if err != nil || passed {
		t.Fatalf("adapted rule.Min(1) on empty slice should fail: passed=%v err=%v", passed, err)
	}

	vNullReq := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vNullReq.RunInline(
		map[string]any{"app": map[string]any{"k": nil}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("k").Rules(configvalidator.Nullable(), laravelconfigvalidator.FromValidationRule(rule.Required))},
		},
	)
	if err != nil || passed {
		t.Fatalf("Nullable + adapted rule.Required on nil should fail: passed=%v err=%v", passed, err)
	}
}

func TestGateRegressionExtraValuesDeepCloneFilteredExtractorsAndExtractorRedaction(t *testing.T) {
	// S5: Mutating nested map after WithExtraValues registration must not affect runs.
	nested := map[string]any{"enabled": true}
	extra := map[string]any{"feature": nested}

	client := newTestClient(t, map[string]string{
		"APP_ENV":  "production",
		"APP_NAME": "Example App",
	},
		laravelconfigvalidator.WithExtraValues("flags", extra),
		laravelconfigvalidator.WithRuleset("flags", []configvalidator.Rule{
			configvalidator.Make("feature.enabled").Rules(configvalidator.Accepted()),
		}),
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
		}),
		// P7 + P1: Unrelated failing extractor with a synthetic secret in its error.
		laravelconfigvalidator.WithSection("broken", func(_ *config.Config, _ *config.Env) (map[string]any, error) {
			return nil, errors.New("raw error containing SYNTH_EXTRACTOR_SECRET_777")
		}),
		laravelconfigvalidator.WithRuleset("broken", []configvalidator.Rule{
			configvalidator.Make("x").Rules(configvalidator.Required()),
		}),
	)

	// Mutate caller's nested map after registration.
	nested["enabled"] = false

	svc := laravelconfigvalidator.From(client.Context())
	if err := svc.Validate(client.Context(), "flags"); err != nil {
		t.Fatalf("caller mutation after WithExtraValues affected validation: %v", err)
	}

	// P7: Filtering to "app" must NOT execute unrelated "broken" extractor.
	passed, report, err := svc.ValidateReport(client.Context(), "", "app")
	if err != nil || !passed {
		t.Fatalf("filtered ValidateReport(app) failed due to unrelated extractor: passed=%v report=%q err=%v", passed, report, err)
	}
	client.Command("config:validate --files=app").AssertSuccessful()

	// P1: When "broken" IS validated, its error must NOT leak SYNTH_EXTRACTOR_SECRET_777.
	resBroken := client.Command("config:validate --files=broken")
	resBroken.AssertExitCode(1)
	resBroken.AssertErrorOutputContains("broken")
	resBroken.AssertErrorOutputMissing("SYNTH_EXTRACTOR_SECRET_777")
	resBroken.AssertOutputMissing("SYNTH_EXTRACTOR_SECRET_777")

	brokenErr := svc.Validate(client.Context(), "broken")
	if !errors.Is(brokenErr, laravelconfigvalidator.ErrSectionExtraction) {
		t.Fatalf("expected ErrSectionExtraction, got %v", brokenErr)
	}
	if strings.Contains(brokenErr.Error(), "SYNTH_EXTRACTOR_SECRET_777") {
		t.Errorf("extractor error leaked secret: %v", brokenErr)
	}

	// Verify WithDefaults actually registers all 8 sections and catches invalid app URL.
	badClient := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":  "production",
			"APP_NAME": "Example App",
			"APP_URL":  "not-a-valid-url",
			"APP_KEY":  "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		}),
		Packages: []laravel.Package{
			laravelconfigvalidator.New(laravelconfigvalidator.WithDefaults()),
		},
	})
	badSvc := laravelconfigvalidator.From(badClient.Context())
	if len(badSvc.Rulesets()) != 8 {
		t.Errorf("WithDefaults registered %d rulesets, want 8", len(badSvc.Rulesets()))
	}
	badClient.Command("config:validate").AssertExitCode(1).AssertErrorOutputContains("app.url")

	// Verify WithTypedSection rejects nil pointer with ErrSerialization.
	type cfgStruct struct {
		Host string `json:"host"`
	}
	nilTypedClient := newTestClient(t, nil,
		laravelconfigvalidator.WithTypedSection("svc", func(_ *config.Config, _ *config.Env) (*cfgStruct, error) {
			return nil, nil
		}),
		laravelconfigvalidator.WithRuleset("svc", []configvalidator.Rule{
			configvalidator.Make("host").Rules(configvalidator.String()),
		}),
	)
	if err := laravelconfigvalidator.From(nilTypedClient.Context()).Validate(nilTypedClient.Context(), "svc"); !errors.Is(err, configvalidator.ErrSerialization) {
		t.Fatalf("WithTypedSection returning nil pointer: err = %v, want ErrSerialization", err)
	}
}

func TestRecheckRegressionDottedMapKeyDeepExtraBytesEachCrossBailAndExtractorSerErr(t *testing.T) {
	// Astra #2: Dotted map key followed by slice in ValidateStruct must never leak key fragment.
	type dottedMapCfg struct {
		Groups map[string][]string `json:"groups"`
	}
	cfg := dottedMapCfg{Groups: map[string][]string{"SYNTH_PART1.SYNTH_PART2": {""}}}
	err := laravelconfigvalidator.ValidateStruct(context.Background(), "auth", &cfg,
		rule.Field(&cfg.Groups, rule.Each(rule.Each(rule.Required))),
	)
	if !errors.Is(err, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("expected ErrInvalidConfigValue, got %v", err)
	}
	var inv *configvalidator.InvalidConfigError
	if !errors.As(err, &inv) {
		t.Fatalf("expected *InvalidConfigError, got %T", err)
	}
	rawJSON, _ := json.Marshal(inv)
	for _, out := range []string{inv.Error(), fmt.Sprintf("%#v", inv), string(rawJSON), configvalidator.FormatReport(inv.Errors)} {
		if strings.Contains(out, "SYNTH_PART1") || strings.Contains(out, "SYNTH_PART2") {
			t.Errorf("dotted map key leaked in output: %s", out)
		}
	}

	// Astra #3 / Sol #1: Extractor returning SerializationError with secret Section must be rewritten to registered section.
	serClient := newTestClient(t, nil,
		laravelconfigvalidator.WithSection("billing", func(_ *config.Config, _ *config.Env) (map[string]any, error) {
			return nil, &configvalidator.SerializationError{Section: "SYNTH_LEAKED_SECTION_SECRET"}
		}),
		laravelconfigvalidator.WithRuleset("billing", []configvalidator.Rule{
			configvalidator.Make("x").Rules(configvalidator.Required()),
		}),
	)
	serErr := laravelconfigvalidator.From(serClient.Context()).Validate(serClient.Context(), "billing")
	if !errors.Is(serErr, configvalidator.ErrSerialization) {
		t.Fatalf("expected ErrSerialization, got %v", serErr)
	}
	if strings.Contains(serErr.Error(), "SYNTH_LEAKED_SECTION_SECRET") {
		t.Errorf("extractor SerializationError leaked secret section: %v", serErr)
	}
	serClient.Command("config:validate --files=billing").AssertExitCode(1).AssertErrorOutputMissing("SYNTH_LEAKED_SECTION_SECRET")

	// Astra #5: Deep (>32 levels) WithExtraValues must remain isolated from post-registration mutation.
	leaf := map[string]any{"enabled": true}
	deep := leaf
	for range 40 {
		deep = map[string]any{"n": deep}
	}
	deepPath := strings.Repeat("n.", 40) + "enabled"
	deepClient := newTestClient(t, nil,
		laravelconfigvalidator.WithExtraValues("deep", deep),
		laravelconfigvalidator.WithRuleset("deep", []configvalidator.Rule{
			configvalidator.Make(deepPath).Rules(configvalidator.Accepted()),
		}),
	)
	leaf["enabled"] = false
	if err := laravelconfigvalidator.From(deepClient.Context()).Validate(deepClient.Context(), "deep"); err != nil {
		t.Fatalf("deep (>32) WithExtraValues mutation leaked into service: %v", err)
	}

	// Astra #10: Adapted rule.Each(rule.String) fails on non-empty []byte.
	vBytes := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vBytes.RunInline(
		map[string]any{"app": map[string]any{"raw": []byte("abc")}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("raw", rule.Each(rule.String))},
		},
	)
	if err != nil || passed {
		t.Fatalf("rule.Each(rule.String) on []byte should fail: passed=%v err=%v", passed, err)
	}

	// Sol #3: Adapted rule.Bail stops subsequent core checks on the same Rule.
	vBailMixed1 := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	_, _ = vBailMixed1.RunInline(
		map[string]any{"app": map[string]any{"v": "9"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("v").Rules(
				laravelconfigvalidator.FromValidationRule(rule.Bail),
				configvalidator.Min(2),
				configvalidator.Max(0),
			)},
		},
	)
	if got := len(vBailMixed1.Errors()["app.v"]); got != 1 {
		t.Errorf("FromValidationRule(rule.Bail) + core checks reported %d errors, want 1: %#v", got, vBailMixed1.Errors()["app.v"])
	}

	vBailMixed2 := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	_, _ = vBailMixed2.RunInline(
		map[string]any{"app": map[string]any{"v": "9"}},
		map[string][]configvalidator.Rule{
			"app": {laravelconfigvalidator.Rule("v", rule.Bail, rule.Min(2)).Rules(configvalidator.Max(0))},
		},
	)
	if got := len(vBailMixed2.Errors()["app.v"]); got != 1 {
		t.Errorf("Rule(Bail, Min) + core Max reported %d errors, want 1: %#v", got, vBailMixed2.Errors()["app.v"])
	}
}
