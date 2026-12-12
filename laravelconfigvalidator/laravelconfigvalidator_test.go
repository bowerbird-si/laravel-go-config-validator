package laravelconfigvalidator_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
	"github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator"
)

type commandFixtureFile struct {
	Cases []struct {
		ID  string `json:"id"`
		Out struct {
			ExitCode int  `json:"exit_code"`
			Passed   bool `json:"passed"`
		} `json:"out"`
	} `json:"cases"`
}

func loadCommandFixture(t *testing.T, id string) (exitCode int, passed bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "conformance", "config_validator.json"))
	if err != nil {
		t.Fatalf("read fixture file: %v", err)
	}
	var file commandFixtureFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("unmarshal fixture file: %v", err)
	}
	for _, c := range file.Cases {
		if c.ID == id {
			return c.Out.ExitCode, c.Out.Passed
		}
	}
	t.Fatalf("missing command fixture %q", id)
	return 0, false
}

func newTestClient(t *testing.T, envMap map[string]string, opts ...laravelconfigvalidator.Option) *laraveltest.Client {
	t.Helper()
	merged := map[string]string{
		"APP_ENV": "testing",
		"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	}
	for k, v := range envMap {
		merged[k] = v
	}
	return laraveltest.New(t, laravel.Options{
		Env:      config.NewEnv(merged),
		Packages: []laravel.Package{laravelconfigvalidator.New(opts...)},
	})
}

func TestConformanceCommandValidatePassesAndFailsWithFilter(t *testing.T) {
	passExit, _ := loadCommandFixture(t, "command-validate-passes")
	clientPass := newTestClient(t, map[string]string{
		"APP_ENV":  "production",
		"APP_NAME": "Example App",
	},
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
		}),
	)

	resPass := clientPass.Command("config:validate")
	resPass.AssertExitCode(passExit)
	resPass.AssertErrorOutputContains("Config validation passed!")

	failExit, _ := loadCommandFixture(t, "command-validate-fails-and-filters-files")
	clientFail := newTestClient(t, map[string]string{
		"APP_ENV":  "production",
		"APP_NAME": "Example App",
	},
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
		}),
		laravelconfigvalidator.WithRuleset("mail", []configvalidator.Rule{
			configvalidator.Make("host").Rules(configvalidator.Required(), configvalidator.String()),
		}),
		laravelconfigvalidator.WithExtraValues("mail", map[string]any{"host": ""}),
	)

	// Filtering to "mail" fails matching PHP's exit code 1.
	resFail := clientFail.Command("config:validate --files=mail")
	resFail.AssertExitCode(failExit)
	resFail.AssertErrorOutputContains("mail.host")
	resFail.AssertErrorOutputContains("The mail.host field is required.")

	// Filtering to "app" passes even though "mail" is invalid.
	resAppOnly := clientFail.Command("config:validate --files=app")
	resAppOnly.AssertSuccessful()
	resAppOnly.AssertErrorOutputContains("Config validation passed!")

	// Comma-separated and repeated --files both work.
	resMulti := clientFail.Command("config:validate --files=app,mail")
	resMulti.AssertExitCode(1)
	resMulti.AssertErrorOutputContains("mail.host")

	resRepeated := clientFail.Command("config:validate --files=app --files=mail")
	resRepeated.AssertExitCode(1)
	resRepeated.AssertErrorOutputContains("mail.host")

	// Unknown section exits 1 with diagnostic message.
	resUnknown := clientFail.Command("config:validate --files=unknown")
	resUnknown.AssertExitCode(1)
	resUnknown.AssertErrorOutputContains("unknown")
}

func TestCommandEnvironmentOverrideAndSecretRedaction(t *testing.T) {
	const (
		secretKey   = "base64:SYNTHETIC_COMMAND_APP_KEY_DO_NOT_LEAK_111"
		secretToken = "tok_synthetic_billing_secret_222"
	)

	client := newTestClient(t, map[string]string{
		"APP_ENV": "local",
		"APP_KEY": secretKey,
	},
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			configvalidator.Make("key").
				Rules(configvalidator.Required(), configvalidator.UUID()).
				Environments(configvalidator.EnvProduction),
		}),
		laravelconfigvalidator.WithExtraValues("billing", map[string]any{
			"api_token": secretToken,
		}),
		laravelconfigvalidator.WithRuleset("billing", []configvalidator.Rule{
			configvalidator.Make("api_token").
				Rules(configvalidator.Required(), configvalidator.URL()).
				Environments(configvalidator.EnvProduction),
		}),
	)

	// In local environment, production-only rules are skipped -> passes.
	client.Command("config:validate").AssertSuccessful()

	// Overriding --environment=production triggers both rules without leaking secrets.
	res := client.Command("config:validate --environment=production")
	res.AssertExitCode(1)
	res.AssertErrorOutputContains("app.key")
	res.AssertErrorOutputContains("billing.api_token")
	res.AssertErrorOutputMissing(secretKey)
	res.AssertOutputMissing(secretKey)
	res.AssertErrorOutputMissing(secretToken)
	res.AssertOutputMissing(secretToken)
}

func TestProviderBootValidationValidAndInvalidWithoutSecretLeak(t *testing.T) {
	const secretKey = "SYNTHETIC_BOOT_APP_KEY_DO_NOT_LEAK_333"

	// Valid boot passes and binds Service.
	validApp, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":  "production",
			"APP_NAME": "Example App",
			"APP_URL":  "https://example.com",
			"APP_KEY":  "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		}),
		Packages: []laravel.Package{
			laravelconfigvalidator.New(
				laravelconfigvalidator.WithRuleset("app", configvalidator.DefaultAppRules()),
				laravelconfigvalidator.WithValidateOnBoot(true),
			),
		},
	})
	if err != nil {
		t.Fatalf("valid boot failed: %v", err)
	}
	defer func() { _ = validApp.Close() }()

	svc := laravelconfigvalidator.From(validApp.Context(context.Background()))
	if svc.Environment() != configvalidator.EnvProduction {
		t.Errorf("Environment() = %q, want production", svc.Environment())
	}
	if strings.Contains(fmt.Sprintf("%v %#v", svc, svc), "AAAA") {
		t.Errorf("Service formatting leaked APP_KEY: %v", svc)
	}

	// Invalid boot fails and never leaks raw config value.
	_, bootErr := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":  "production",
			"APP_NAME": "Example App",
			"APP_URL":  "https://example.com",
			"APP_KEY":  secretKey,
		}),
		Packages: []laravel.Package{
			laravelconfigvalidator.New(
				laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
					configvalidator.Make("key").Rules(configvalidator.Required(), configvalidator.UUID()),
				}),
				laravelconfigvalidator.WithValidateOnBoot(true),
			),
		},
	})
	if bootErr == nil {
		t.Fatal("expected boot failure for invalid config")
	}
	if !errors.Is(bootErr, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("boot error = %v, want ErrInvalidConfigValue", bootErr)
	}
	for _, rendered := range []string{bootErr.Error(), fmt.Sprintf("%v", bootErr), fmt.Sprintf("%+v", bootErr), fmt.Sprintf("%#v", bootErr)} {
		if strings.Contains(rendered, secretKey) {
			t.Errorf("boot error leaked secret %q: %s", secretKey, rendered)
		}
	}
	if !strings.Contains(bootErr.Error(), "app.key") {
		t.Errorf("boot error missing key name: %s", bootErr.Error())
	}
}

func TestFrameworkValidationRuleIntegrationAndRedaction(t *testing.T) {
	const secret = "SYNTHETIC_FRAMEWORK_RULE_SECRET_444"

	client := newTestClient(t, map[string]string{
		"APP_ENV":  "production",
		"APP_NAME": "Example App",
		"APP_URL":  "not-a-valid-url",
	},
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			laravelconfigvalidator.Rule("name", rule.Required, rule.String),
			laravelconfigvalidator.Rule("url", rule.Required, rule.URL).
				Messages(map[string]string{"url": "APP_URL (:attribute) must be a valid HTTP URL."}),
			laravelconfigvalidator.Rule("secret", rule.Func(func(_ context.Context, f validation.Field) error {
				return f.Fail("leaked: " + f.String())
			})),
		}),
		laravelconfigvalidator.WithExtraValues("app", map[string]any{
			"secret": secret,
		}),
	)

	svc := laravelconfigvalidator.From(client.Context())
	passed, report, err := svc.ValidateReport(client.Context(), "")
	if err != nil {
		t.Fatalf("ValidateReport error: %v", err)
	}
	if passed {
		t.Fatal("expected validation failure")
	}
	if !strings.Contains(report, "APP_URL (app.url) must be a valid HTTP URL.") {
		t.Errorf("expected custom message with dotted key name, got:\n%s", report)
	}
	if !strings.Contains(report, "app.secret") {
		t.Errorf("expected app.secret failure in report, got:\n%s", report)
	}
	if strings.Contains(report, secret) {
		t.Errorf("framework validation rule leaked secret:\n%s", report)
	}
}

func TestValidateStructAndTypedSectionAndDefaults(t *testing.T) {
	type billingConfig struct {
		Endpoint string `json:"endpoint"`
		APIKey   string `json:"api_key"`
		Retries  int    `json:"retries"`
	}

	const secretKey = "sk_synthetic_typed_secret_555"

	// Direct ValidateStruct using go.laravel.com/validation rules.
	bad := billingConfig{
		Endpoint: "not-a-url",
		APIKey:   secretKey,
		Retries:  0,
	}
	structErr := laravelconfigvalidator.ValidateStruct(context.Background(), "billing", &bad,
		rule.Field(&bad.Endpoint, rule.Required, rule.URL),
		rule.Field(&bad.APIKey, rule.Required, rule.Func(func(_ context.Context, f validation.Field) error {
			return f.Fail("bad key " + f.String())
		})),
		rule.Field(&bad.Retries, rule.Min(1)),
	)
	if !errors.Is(structErr, configvalidator.ErrInvalidConfigValue) {
		t.Fatalf("ValidateStruct err = %v, want ErrInvalidConfigValue", structErr)
	}
	var inv *configvalidator.InvalidConfigError
	if !errors.As(structErr, &inv) {
		t.Fatalf("expected *InvalidConfigError, got %T", structErr)
	}
	if len(inv.Errors["billing.endpoint"]) == 0 || len(inv.Errors["billing.api_key"]) == 0 || len(inv.Errors["billing.retries"]) == 0 {
		t.Errorf("expected all three billing fields to fail, got %#v", inv.Errors)
	}
	if strings.Contains(configvalidator.FormatReport(inv.Errors), secretKey) {
		t.Errorf("ValidateStruct leaked secret key: %s", configvalidator.FormatReport(inv.Errors))
	}

	// Nil target returns ErrSerialization without panicking.
	if err := laravelconfigvalidator.ValidateStruct[billingConfig](context.Background(), "billing", nil); !errors.Is(err, configvalidator.ErrSerialization) {
		t.Fatalf("ValidateStruct(nil) = %v, want ErrSerialization", err)
	}

	// FromValidationRule(nil) fails closed.
	vNil := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
	passedNil, errNil := vNil.RunInline(
		map[string]any{"app": map[string]any{"x": "ok"}},
		map[string][]configvalidator.Rule{
			"app": {configvalidator.Make("x").Rules(laravelconfigvalidator.FromValidationRule(nil))},
		},
	)
	if errNil != nil || passedNil {
		t.Fatalf("FromValidationRule(nil) should fail closed: passed=%v err=%v", passedNil, errNil)
	}

	// WithDefaults + WithTypedSection inside a Laravel application.
	client := newTestClient(t, map[string]string{
		"APP_ENV":  "production",
		"APP_NAME": "Example App",
		"APP_URL":  "https://example.com",
		"APP_KEY":  "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
	},
		laravelconfigvalidator.WithDefaults(),
		laravelconfigvalidator.WithTypedSection("billing", func(_ *config.Config, _ *config.Env) (billingConfig, error) {
			return billingConfig{
				Endpoint: "https://billing.example.com",
				APIKey:   secretKey,
				Retries:  3,
			}, nil
		}),
		laravelconfigvalidator.WithRuleset("billing", []configvalidator.Rule{
			laravelconfigvalidator.Rule("endpoint", rule.Required, rule.URL),
			laravelconfigvalidator.Rule("api_key", rule.Required, rule.String),
			laravelconfigvalidator.Rule("retries", rule.Integer, rule.Between(1, 10)),
		}),
	)

	client.Command("config:validate").AssertSuccessful()

	// SnapshotConfig covers all built-in framework sections and disk types.
	cfg := config.Default()
	cfg.Database.URL = "postgres://example/app"
	cfg.Database.Connections = map[string]config.Connection{
		"reporting": {URL: "postgres://example/reporting", MaxConnections: 5},
	}
	cfg.Filesystems.Disks["s3"] = config.S3Disk{Bucket: "assets", Region: "eu-west-1"}
	cfg.Filesystems.Disks["cloud"] = config.CloudDisk{Bucket: "cloud-assets"}
	cfg.Filesystems.Disks["migrating"] = config.ReadThroughDisk{Primary: "s3", Fallback: "local"}
	snap := laravelconfigvalidator.SnapshotConfig(cfg)
	for _, section := range []string{"app", "cache", "database", "mail", "session", "logging", "queue", "filesystems", "server"} {
		if _, ok := snap[section]; !ok {
			t.Errorf("SnapshotConfig missing section %q", section)
		}
	}
	dbSnap := snap["database"].(map[string]any)
	if dbSnap["default"] != "default" {
		t.Errorf("database.default = %v, want %q when URL is set", dbSnap["default"], "default")
	}
	if len(laravelconfigvalidator.SnapshotConfig(nil)) != 0 {
		t.Error("SnapshotConfig(nil) should return empty map")
	}
}

func TestServiceConcurrencySafetyAndPackageImmutability(t *testing.T) {
	pkg := laravelconfigvalidator.New(
		laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
			configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
		}),
	)

	// One Package value shared across two applications.
	clientA := laraveltest.New(t, laravel.Options{
		Env:      config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_NAME": "App A", "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}),
		Packages: []laravel.Package{pkg},
	})
	clientB := laraveltest.New(t, laravel.Options{
		Env:      config.NewEnv(map[string]string{"APP_ENV": "testing", "APP_NAME": "App B", "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}),
		Packages: []laravel.Package{pkg},
	})

	svcA := laravelconfigvalidator.From(clientA.Context())
	svcB := laravelconfigvalidator.From(clientB.Context())

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := svcA.Validate(clientA.Context()); err != nil {
				t.Errorf("svcA.Validate: %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			passed, _, err := svcB.ValidateReport(clientB.Context(), "production")
			if err != nil || !passed {
				t.Errorf("svcB.ValidateReport: passed=%v err=%v", passed, err)
			}
		}()
	}
	wg.Wait()
}
