# Cookbook

End-to-end recipes for boot-time production guards, typed configuration structs, CI checks with config:validate, and custom closure rules.

Every Go snippet below is compiled and verified in [`laravelconfigvalidator/cookbook_test.go`](../laravelconfigvalidator/cookbook_test.go).

## 1. Fail fast at boot with Laravel validation rules

**Goal:** Abort production startup before serving traffic when required application or mail settings are missing or malformed, reusing `go.laravel.com/validation/rule`.

**Setup:** Import `go.laravel.com/validation/rule`, `github.com/bowerbird-si/laravel-go-config-validator`, and `github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator`.

```go
pkg := laravelconfigvalidator.New(
	laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
		laravelconfigvalidator.Rule("name", rule.Required, rule.String),
		laravelconfigvalidator.Rule("url", rule.Required, rule.URL).
			Messages(map[string]string{
				"url": "APP_URL (:attribute) must be a valid HTTP or HTTPS URL.",
			}),
		laravelconfigvalidator.Rule("key", rule.Required, rule.String).
			Environments(configvalidator.EnvProduction),
	}),
	laravelconfigvalidator.WithRuleset("mail", []configvalidator.Rule{
		laravelconfigvalidator.Rule("default", rule.Required, rule.In("log", "resend", "ses", "failover")),
		laravelconfigvalidator.Rule("from.address", rule.Required, rule.Email),
	}),
	laravelconfigvalidator.WithValidateOnBoot(true),
)
```

**How it works and pitfalls:** `Package.Register` runs all registered rulesets against `SnapshotConfig(app.Config())`. When a production check fails, `laravel.New` returns an error wrapping `configvalidator.ErrInvalidConfigValue` that names only dotted keys and failed rules—never `APP_KEY` or other secret values. Rules with `.Environments(configvalidator.EnvProduction)` are skipped when `APP_ENV` is `local` or `testing`.

## 2. Validate custom typed configuration structs

**Goal:** Validate settings outside `config.Config` (such as a billing or third-party API client config struct) during boot and in `config:validate`.

**Setup:** Define a struct with JSON tags and register it with `WithTypedSection`, or validate it directly with `ValidateStruct`.

```go
type BillingConfig struct {
	Endpoint string `json:"endpoint"`
	APIKey   string `json:"api_key"`
	Retries  int    `json:"retries"`
}

pkg := laravelconfigvalidator.New(
	laravelconfigvalidator.WithTypedSection("billing", func(_ *config.Config, env *config.Env) (BillingConfig, error) {
		return BillingConfig{
			Endpoint: env.String("BILLING_ENDPOINT", ""),
			APIKey:   env.String("BILLING_API_KEY", ""),
			Retries:  3,
		}, nil
	}),
	laravelconfigvalidator.WithRuleset("billing", []configvalidator.Rule{
		laravelconfigvalidator.Rule("endpoint", rule.Required, rule.URL),
		laravelconfigvalidator.Rule("api_key", rule.Required, rule.String).
			Environments(configvalidator.EnvProduction),
		laravelconfigvalidator.Rule("retries", rule.Integer, rule.Between(1, 10)),
	}),
)
```

To validate a struct outside the container with `go.laravel.com/validation` directly:

```go
err := laravelconfigvalidator.ValidateStruct(ctx, "billing", &cfg,
	rule.Field(&cfg.Endpoint, rule.Required, rule.URL),
	rule.Field(&cfg.Retries, rule.Between(1, 10)),
)
```

**How it works and pitfalls:** `WithTypedSection` serializes the struct to a JSON-backed map and returns `*configvalidator.SerializationError` naming only the section if marshaling fails, so custom `MarshalJSON` errors cannot leak raw values. `ValidateStruct` prefixes every failing key with `"billing."` and strips any message that echoes a struct field value.

## 3. Run `config:validate` in CI and deploy pipelines

**Goal:** Check production rules against a staging or local checkout during CI without booting the HTTP server.

**Setup:** Register `laravelconfigvalidator.New(...)` in `bootstrap/app.go` with your rulesets (leaving `WithValidateOnBoot(false)` if you only want on-demand CLI checks).

```shellscript
# Validate all registered sections using APP_ENV
go run . config:validate

# Validate specific sections (comma-separated or repeated)
go run . config:validate --files=app,mail
go run . config:validate --files=app --files=mail

# Evaluate production-only rules regardless of local APP_ENV
go run . config:validate --environment=production
```

**How it works and pitfalls:** `config:validate` exits `0` and prints `Config validation passed!` on success, or exits `1` and lists each failing dotted key and rule message on stderr. Requesting an unregistered section name via `--files` exits `1` with an unknown-section error.

## 4. Write custom closure rules and custom messages

**Goal:** Enforce domain-specific configuration invariants with custom error messages while keeping values redacted.

**Setup:** Use `Rule.Custom` in the core package or `rule.Func` with `laravelconfigvalidator.Rule`.

```go
r := configvalidator.Make("code").
	Rules(configvalidator.Required()).
	Custom("uppercase", func(attribute string, value any) error {
		s, ok := value.(string)
		if ok && s != "" && s == strings.ToUpper(s) {
			return nil
		}
		return fmt.Errorf("The %s field must be uppercase.", attribute)
	}).
	Messages(map[string]string{
		"required": "APP_CODE (:attribute) must be set.",
	})
```

**How it works and pitfalls:** Custom messages keyed by rule name expand `:attribute` to the full dotted key (such as `app.code`). Never format `value` into the error returned by a custom closure; as defense in depth, `Validator` replaces any custom message containing a leaf of `value` with `"The <attribute> field failed validation."`.
