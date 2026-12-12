package configvalidator_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

type privateSecretStruct struct {
	secret string
	pin    int
	rate   float64
}

type cyclicNode struct {
	next *cyclicNode
}

func TestGateRegressionRedactionBytesPrivateFieldsMapKeysTypedNilAndBudget(t *testing.T) {
	// S3: []byte formatted via %v ([65 66]), hex, and base64 are all redacted.
	rawBytes := []byte("AB")
	for _, tc := range []struct {
		name string
		msg  string
	}{
		{"fmt_bytes", fmt.Sprintf("bad bytes: %v", rawBytes)},
		{"hex_bytes", "bad hex: " + hex.EncodeToString(rawBytes)},
		{"b64_bytes", "bad b64: " + base64.StdEncoding.EncodeToString(rawBytes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
			passed, err := v.RunInline(
				map[string]any{"app": map[string]any{"key": rawBytes}},
				map[string][]configvalidator.Rule{
					"app": {configvalidator.Make("key").Custom("leaky", func(_ string, _ any) error {
						return errors.New(tc.msg)
					})},
				},
			)
			if err != nil || passed {
				t.Fatalf("expected failure: passed=%v err=%v", passed, err)
			}
			got := v.Errors()["app.key"][0]
			if got != "The app.key field failed validation." {
				t.Errorf("message was not redacted: %q", got)
			}
		})
	}

	// S3: unexported struct fields (string, short int, float) are redacted.
	priv := privateSecretStruct{secret: "SYNTH_PRIVATE_FIELD", pin: 742, rate: 3.14159}
	for _, leaked := range []string{"SYNTH_PRIVATE_FIELD", "742", "3.14159"} {
		v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
		passed, err := v.RunInline(
			map[string]any{"app": map[string]any{"cfg": priv}},
			map[string][]configvalidator.Rule{
				"app": {configvalidator.Make("cfg").Custom("leaky", func(_ string, _ any) error {
					return errors.New("bad: " + leaked)
				})},
			},
		)
		if err != nil || passed {
			t.Fatalf("expected failure: passed=%v err=%v", passed, err)
		}
		if strings.Contains(v.Errors()["app.cfg"][0], leaked) {
			t.Errorf("unexported struct field %q leaked in %q", leaked, v.Errors()["app.cfg"][0])
		}
	}

	// P1: map keys are redacted when a custom check embeds an unknown map key.
	const secretMapKey = "SYNTH_SECRET_MAP_KEY_123"
	vMap := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vMap.RunInline(
		map[string]any{"app": map[string]any{"tokens": map[string]string{secretMapKey: "v"}}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("tokens").Custom("unknown_key", func(_ string, _ any) error {
				return errors.New("unknown key: " + secretMapKey)
			})},
		},
	)
	if err != nil || passed {
		t.Fatalf("expected failure: passed=%v err=%v", passed, err)
	}
	if strings.Contains(configvalidator.FormatReport(vMap.Errors()), secretMapKey) {
		t.Errorf("map key leaked in report: %s", configvalidator.FormatReport(vMap.Errors()))
	}

	// S4: typed nil *time.Time (value-receiver String()) must not panic.
	var nilTime *time.Time
	vNilTime := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vNilTime.RunInline(
		map[string]any{"app": map[string]any{"expires": nilTime}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("expires").Custom("always", func(_ string, _ any) error {
				return errors.New("expiry is required")
			})},
		},
	)
	if err != nil || passed {
		t.Fatalf("typed nil *time.Time failed unexpectedly: passed=%v err=%v", passed, err)
	}
	if got := vNilTime.Errors()["app.expires"][0]; got != "expiry is required" {
		t.Errorf("got %q, want %q", got, "expiry is required")
	}

	// S3 + budget: deeply nested values fail closed to generic message, cyclic pointers don't hang.
	deep := any("SYNTH_DEEP_SECRET")
	for range 40 {
		deep = []any{deep}
	}
	vDeep := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	_, _ = vDeep.RunInline(
		map[string]any{"app": map[string]any{"deep": deep}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("deep").Custom("leaky", func(_ string, _ any) error {
				return errors.New("custom message over deep graph")
			})},
		},
	)
	if got := vDeep.Errors()["app.deep"][0]; got != "The app.deep field failed validation." {
		t.Errorf("deep graph should fail closed, got %q", got)
	}

	cyc := &cyclicNode{}
	cyc.next = cyc
	vCyc := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	_, _ = vCyc.RunInline(
		map[string]any{"app": map[string]any{"cyc": cyc}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("cyc").Custom("check", func(_ string, _ any) error {
				return errors.New("bad graph")
			})},
		},
	)
	if len(vCyc.Errors()["app.cyc"]) == 0 {
		t.Error("expected cyclic check failure")
	}
}

func TestGateRegressionNullableEmptyCollectionsAndNilValidation(t *testing.T) {
	// S6 + P4: Nullable must not suppress implicit Filled or Accepted on explicit nil.
	for _, tc := range []struct {
		name  string
		check configvalidator.Check
	}{
		{"nullable_filled", configvalidator.Filled()},
		{"nullable_accepted", configvalidator.Accepted()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
			passed, err := v.RunInline(
				map[string]any{"app": map[string]any{"x": nil}},
				map[string][]configvalidator.Rule{
					"app": {configvalidator.Make("x").Rules(configvalidator.Nullable(), tc.check)},
				},
			)
			if err != nil || passed {
				t.Fatalf("%s should fail on explicit nil: passed=%v err=%v", tc.name, passed, err)
			}
		})
	}

	// P4: String() without Nullable must reject explicit nil.
	vNilStr := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vNilStr.RunInline(
		map[string]any{"app": map[string]any{"x": nil}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("x").Rules(configvalidator.String())},
		},
	)
	if err != nil || passed {
		t.Fatalf("String() on explicit nil should fail: passed=%v err=%v", passed, err)
	}

	// S7 + P4: Present empty collections must not bypass String() or Array()+Min(1).
	vEmptyStr := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vEmptyStr.RunInline(
		map[string]any{"app": map[string]any{"items": []string{}}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("items").Rules(configvalidator.String())},
		},
	)
	if err != nil || passed {
		t.Fatalf("String() on empty slice should fail: passed=%v err=%v", passed, err)
	}

	vEmptyMin := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vEmptyMin.RunInline(
		map[string]any{"app": map[string]any{"items": []string{}}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("items").Rules(configvalidator.Array(), configvalidator.Min(1))},
		},
	)
	if err != nil || passed {
		t.Fatalf("Array()+Min(1) on empty slice should fail: passed=%v err=%v", passed, err)
	}
}

func TestGateRegressionNumericPrecisionTypesEmailURLParseRule(t *testing.T) {
	// S11 + P6: int64 precision boundary (9007199254740993 > 9007199254740992).
	vPrec := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vPrec.RunInline(
		map[string]any{"app": map[string]any{"n": int64(9007199254740993)}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("n").Rules(configvalidator.Integer(), configvalidator.Max(9007199254740992))},
		},
	)
	if err != nil || passed {
		t.Fatalf("9007199254740993 should fail Max(9007199254740992): passed=%v err=%v", passed, err)
	}

	// S11: Size(0) must reject 5e-13 (exact equality, no epsilon tolerance).
	vSize := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vSize.RunInline(
		map[string]any{"app": map[string]any{"n": 5e-13}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("n").Rules(configvalidator.Numeric(), configvalidator.Size(0))},
		},
	)
	if err != nil || passed {
		t.Fatalf("5e-13 should fail Size(0): passed=%v err=%v", passed, err)
	}

	// P6: Integer() accepts "+42", Boolean() rejects float64(1).
	vIntPlus := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vIntPlus.RunInline(
		map[string]any{"app": map[string]any{"n": "+42"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("n").Rules(configvalidator.Integer())},
		},
	)
	if err != nil || !passed {
		t.Fatalf("Integer() should accept +42: passed=%v err=%v", passed, err)
	}

	vBoolFloat := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vBoolFloat.RunInline(
		map[string]any{"app": map[string]any{"b": float64(1)}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("b").Rules(configvalidator.Boolean())},
		},
	)
	if err != nil || passed {
		t.Fatalf("Boolean() should reject float64(1): passed=%v err=%v", passed, err)
	}

	// S12 + P5: Email and URL strict checks.
	for _, badEmail := range []string{"a<@example.org", "a,b@exa_mple.com", "user@bad_domain.com"} {
		v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
		ok, _ := v.RunInline(
			map[string]any{"mail": map[string]any{"from": badEmail}},
			map[string][]configvalidator.Rule{"mail": {configvalidator.Make("from").Rules(configvalidator.Email())}},
		)
		if ok {
			t.Errorf("Email() should reject %q", badEmail)
		}
	}

	vURLAnchor := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	if ok, _ := vURLAnchor.RunInline(
		map[string]any{"app": map[string]any{"url": "https://example.com#anchor"}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("url").Rules(configvalidator.URL())}},
	); !ok {
		t.Error("URL() should accept https://example.com#anchor")
	}

	vURLBadPct := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	if ok, _ := vURLBadPct.RunInline(
		map[string]any{"app": map[string]any{"url": "https://example.org/?q=%ZZ"}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("url").Rules(configvalidator.URL())}},
	); ok {
		t.Error("URL() should reject malformed percent-escape https://example.org/?q=%ZZ")
	}

	// S13: ParseRule rejects empty list elements.
	for _, spec := range []string{"between:1,,3", "in:a,,b", "in:a,", "not_in:,a"} {
		if _, err := configvalidator.ParseRule(spec); !errors.Is(err, configvalidator.ErrInvalidRuleSpec) {
			t.Errorf("ParseRule(%q) = %v, want ErrInvalidRuleSpec", spec, err)
		}
	}
}

func TestGateRegressionNilTargetStaleErrorsCancelTrailingDotAndDuplicateRules(t *testing.T) {
	// S8 + P9: ValidateStruct rejects typed nil pointer and clears prior errors on failure.
	type sampleCfg struct {
		Name string `json:"name"`
	}
	v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	_, _ = v.RunInline(
		map[string]any{"app": map[string]any{"name": ""}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("name").Rules(configvalidator.Required())}},
	)
	if len(v.Errors()) == 0 {
		t.Fatal("expected initial error")
	}

	var nilPtr *sampleCfg
	if _, err := v.ValidateStruct("other", nilPtr, []configvalidator.Rule{
		configvalidator.Make("name").Rules(configvalidator.String()),
	}); !errors.Is(err, configvalidator.ErrSerialization) {
		t.Fatalf("ValidateStruct(typed nil) = %v, want ErrSerialization", err)
	}
	if len(v.Errors()) != 0 {
		t.Errorf("ValidateStruct failure retained stale Errors(): %#v", v.Errors())
	}

	// S14 + P8: Canceled context with 0 rules or canceled inside final check returns context.Canceled.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	vEmpty := configvalidator.New(configvalidator.EnvProduction).RegisterRuleset("empty", nil)
	if _, err := vEmpty.RunContext(canceledCtx, map[string]any{}, "empty"); !errors.Is(err, context.Canceled) {
		t.Fatalf("RunContext canceled empty ruleset: err = %v, want context.Canceled", err)
	}
	if _, err := vEmpty.RunInlineContext(canceledCtx, map[string]any{}, map[string][]configvalidator.Rule{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("RunInlineContext canceled empty groups: err = %v, want context.Canceled", err)
	}

	midCtx, midCancel := context.WithCancel(context.Background())
	vMid := configvalidator.New(configvalidator.EnvProduction)
	_, err := vMid.RunInlineContext(midCtx,
		map[string]any{"app": map[string]any{"x": "ok"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("x").Rules(configvalidator.CustomContext("canceler", true, func(_ context.Context, _ string, _ bool, _ any) error {
				midCancel()
				return nil
			}))},
		},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RunInlineContext canceled in final check: err = %v, want context.Canceled", err)
	}

	// P10: Trailing dotted segment "v." must not resolve to parent "v".
	vDot := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vDot.RunInline(
		map[string]any{"app": map[string]any{"v": "valid"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("v.").Rules(configvalidator.Required())},
		},
	)
	if err != nil || passed {
		t.Fatalf("Make(\"v.\").Rules(Required()) should fail when v. is absent: passed=%v err=%v", passed, err)
	}

	// P11: Duplicate applicable rules for same key overwrite earlier checks (matching PHP ValidationRepository).
	vDup := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err = vDup.RunInline(
		map[string]any{"app": map[string]any{"v": "abc"}},
		map[string][]configvalidator.Rule{
			"app": {
				configvalidator.Make("v").Rules(configvalidator.Integer()),
				configvalidator.Make("v").Rules(configvalidator.String()),
			},
		},
	)
	if err != nil || !passed {
		t.Fatalf("later applicable rule for same key should take precedence like PHP: passed=%v err=%v errors=%v", passed, err, vDup.Errors())
	}

	// Value-receiver formatting on Validator and *Validator.
	valSummary := fmt.Sprintf("%v %+v %#v", *vDup, *vDup, vDup)
	if !strings.Contains(valSummary, "configvalidator.Validator") {
		t.Errorf("unexpected Validator formatting: %q", valSummary)
	}
}

func TestRecheckRegressionAliasedSlicesExactParseBoundsStructFloatAndInvalidUTF8Email(t *testing.T) {
	// Astra #3 / Sol #1: Shorter slice sharing backing array with longer slice must not hide tail secret.
	backing := []string{"public", "SYNTH_ALIASED_SLICE_TAIL_SECRET"}
	type aliased struct {
		Short []string
		Full  []string
	}
	vAlias := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := vAlias.RunInline(
		map[string]any{"app": map[string]any{"s": aliased{Short: backing[:1], Full: backing}}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("s").Custom("leaky", func(_ string, _ any) error {
				return errors.New("tail: " + backing[1])
			})},
		},
	)
	if err != nil || passed {
		t.Fatalf("expected failure: passed=%v err=%v", passed, err)
	}
	if strings.Contains(vAlias.Errors()["app.s"][0], "SYNTH_ALIASED_SLICE_TAIL_SECRET") {
		t.Errorf("aliased slice tail leaked: %q", vAlias.Errors()["app.s"][0])
	}

	// Astra #11 / Sol #6: ParseRule keeps exact rational bounds for large ints and decimals.
	minLarge, err := configvalidator.ParseRule("min:9007199254740993")
	if err != nil {
		t.Fatalf("ParseRule min large: %v", err)
	}
	vLarge := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	if ok, _ := vLarge.RunInline(
		map[string]any{"app": map[string]any{"n": int64(9007199254740992)}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("n").Rules(configvalidator.Integer(), minLarge)}},
	); ok {
		t.Error("ParseRule(min:9007199254740993) should reject 9007199254740992")
	}
	if ok, _ := vLarge.RunInline(
		map[string]any{"app": map[string]any{"n": int64(9007199254740993)}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("n").Rules(configvalidator.Integer(), minLarge)}},
	); !ok {
		t.Error("ParseRule(min:9007199254740993) should accept 9007199254740993")
	}

	sizeDecimal, err := configvalidator.ParseRule("size:0.1")
	if err != nil {
		t.Fatalf("ParseRule size:0.1: %v", err)
	}
	if ok, _ := vLarge.RunInline(
		map[string]any{"app": map[string]any{"n": "0.1"}},
		map[string][]configvalidator.Rule{"app": {configvalidator.Make("n").Rules(configvalidator.Numeric(), sizeDecimal)}},
	); !ok {
		t.Errorf("ParseRule(size:0.1) should accept numeric string \"0.1\": %v", vLarge.Errors())
	}

	// Sol #6: ValidateStruct float64 equal to Size(5e-13) passes after JSON conversion.
	type smallFloat struct {
		Val float64 `json:"val"`
	}
	if ok, err := vLarge.ValidateStruct("num", smallFloat{Val: 5e-13}, []configvalidator.Rule{
		configvalidator.Make("val").Rules(configvalidator.Numeric(), configvalidator.Size(5e-13)),
	}); err != nil || !ok {
		t.Fatalf("ValidateStruct float64(5e-13) with Size(5e-13) should pass: ok=%v err=%v errors=%v", ok, err, vLarge.Errors())
	}

	// Astra #12: Invalid UTF-8 bytes in unquoted local part of email are rejected.
	badUTF8Email := "a" + string([]byte{0xff}) + "@example.org"
	if ok, _ := vLarge.RunInline(
		map[string]any{"mail": map[string]any{"from": badUTF8Email}},
		map[string][]configvalidator.Rule{"mail": {configvalidator.Make("from").Rules(configvalidator.Email())}},
	); ok {
		t.Error("Email() should reject invalid UTF-8 byte sequence")
	}
}
