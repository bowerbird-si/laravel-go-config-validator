package configvalidator_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

type failingSecretMarshaler struct{}

func (failingSecretMarshaler) MarshalJSON() ([]byte, error) {
	return nil, errors.New("SYNTHETIC_SERIALIZER_SECRET_DO_NOT_LEAK_444")
}

type secretPayload struct {
	Token string
}

func TestSecurityNeverLeaksConfigValues(t *testing.T) {
	const (
		secretAppKey   = "base64:SYNTHETIC_APP_KEY_SECRET_DO_NOT_LEAK_999"
		secretDBPass   = "SYNTHETIC_DB_PASSWORD_SECRET_VALUE_888"
		secretAPIToken = "tok_synthetic_secret_value_777"
		secretBytesVal = "SYNTHETIC_RAW_BYTES_SECRET_666"
		secretNested   = "SYNTHETIC_NESTED_STRUCT_SECRET_555"
	)

	cfg := map[string]any{
		"app": map[string]any{
			"key":   secretAppKey,
			"url":   secretAPIToken,
			"bytes": []byte(secretBytesVal),
			"creds": secretPayload{Token: secretNested},
		},
		"database": map[string]any{
			"password": secretDBPass,
		},
	}

	rules := map[string][]configvalidator.Rule{
		"app": {
			configvalidator.Make("key").Rules(configvalidator.Required(), configvalidator.UUID()),
			configvalidator.Make("url").Rules(configvalidator.Required(), configvalidator.URL()),
			configvalidator.Make("bytes").Custom("leaky_bytes", func(_ string, val any) error {
				return fmt.Errorf("bad bytes: %s", string(val.([]byte)))
			}),
			configvalidator.Make("creds").Custom("leaky_struct", func(_ string, val any) error {
				return fmt.Errorf("bad token: %s", val.(secretPayload).Token)
			}),
		},
		"database": {
			configvalidator.Make("password").Rules(configvalidator.Required(), configvalidator.Integer()),
		},
	}

	// Throw mode: check error string and %v / %+v / %#v formatting.
	vThrow := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(true)
	_, err := vThrow.RunInline(cfg, rules)
	if !errors.Is(err, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("expected ErrInvalidConfigValue, got %v", err)
	}

	// Collect mode: check report, Errors(), and validator formatting.
	vCollect := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, collectErr := vCollect.RunInline(cfg, rules)
	if collectErr != nil {
		t.Fatalf("no-throw mode returned error: %v", collectErr)
	}
	if passed {
		t.Fatal("expected validation failure")
	}

	report := configvalidator.FormatReport(vCollect.Errors())
	outputs := []string{
		err.Error(),
		fmt.Sprintf("%v", err),
		fmt.Sprintf("%+v", err),
		fmt.Sprintf("%#v", err),
		fmt.Sprintf("%v", vCollect),
		fmt.Sprintf("%#v", vCollect),
		fmt.Sprintf("%v", vCollect.Errors()),
		fmt.Sprintf("%#v", vCollect.Errors()),
		report,
	}

	secrets := []string{
		secretAppKey,
		secretDBPass,
		secretAPIToken,
		secretBytesVal,
		secretNested,
	}
	for _, out := range outputs {
		for _, secret := range secrets {
			if strings.Contains(out, secret) {
				t.Errorf("output leaked secret %q:\n%s", secret, out)
			}
		}
	}

	for _, expectedKey := range []string{"app.key", "app.url", "app.bytes", "app.creds", "database.password"} {
		if !strings.Contains(report, expectedKey) {
			t.Errorf("report missing expected key %q:\n%s", expectedKey, report)
		}
	}
}

func TestSecurityCustomClosureAndSerializerAndNonFinite(t *testing.T) {
	const secret = "SYNTHETIC_CLOSURE_SECRET_333"

	v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passed, err := v.RunInline(
		map[string]any{
			"app": map[string]any{
				"secret": secret,
				"ratio":  "NaN",
			},
		},
		map[string][]configvalidator.Rule{
			"app": {
				configvalidator.Make("secret").Custom("leaky", func(_ string, val any) error {
					return fmt.Errorf("invalid value: %v", val)
				}),
				configvalidator.Make("ratio").Rules(
					configvalidator.Numeric(),
					configvalidator.Min(0),
					configvalidator.Max(100),
					configvalidator.Between(0, 100),
				),
			},
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if passed {
		t.Fatal("expected failure")
	}

	report := configvalidator.FormatReport(v.Errors())
	if strings.Contains(report, secret) {
		t.Errorf("leaky closure secret appeared in report: %s", report)
	}
	if len(v.Errors()["app.ratio"]) == 0 {
		t.Error("expected app.ratio to fail numeric/bounds checks")
	}

	for _, badSpec := range []string{"min:NaN", "max:inf", "max:+Inf", "between:-Inf,10", "size:NaN"} {
		if _, parseErr := configvalidator.ParseRule(badSpec); !errors.Is(parseErr, configvalidator.ErrInvalidRuleSpec) {
			t.Errorf("ParseRule(%q) = %v, want ErrInvalidRuleSpec", badSpec, parseErr)
		}
	}

	_, serErr := v.ValidateStruct("billing", failingSecretMarshaler{}, nil)
	if !errors.Is(serErr, configvalidator.ErrSerialization) {
		t.Fatalf("ValidateStruct failing marshaler: err = %v, want ErrSerialization", serErr)
	}
	for _, formatted := range []string{serErr.Error(), fmt.Sprintf("%v", serErr), fmt.Sprintf("%#v", serErr)} {
		if strings.Contains(formatted, "SYNTHETIC_SERIALIZER_SECRET") {
			t.Errorf("serialization error leaked secret: %s", formatted)
		}
	}
}
