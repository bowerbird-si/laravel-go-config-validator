# Migrating from PHP

Move configuration rulesets from ashallendesign/laravel-config-validator in PHP to Go, with API mappings and every intentional difference.

## Side-by-side example

PHP (`config-validation/app.php`):

```php
use AshAllenDesign\ConfigValidator\Services\Rule;

return [
    Rule::make('name')->rules(['required', 'string']),
    Rule::make('url')->rules(['required', 'url'])->messages([
        'url' => 'APP_URL must be a valid URL.',
    ]),
    Rule::make('key')->rules(['required', 'string'])->environments([Rule::ENV_PRODUCTION]),
];
```

Go (`bootstrap/app.go`):

```go
laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
	laravelconfigvalidator.Rule("name", rule.Required, rule.String),
	laravelconfigvalidator.Rule("url", rule.Required, rule.URL).Messages(map[string]string{
		"url": "APP_URL must be a valid URL.",
	}),
	laravelconfigvalidator.Rule("key", rule.Required, rule.String).
		Environments(configvalidator.EnvProduction),
})
```

## API mapping

| PHP (`ashallendesign/laravel-config-validator` v3.0.0) | Go (`laravel-go-config-validator`) |
| --- | --- |
| `Rule::make($field)` | `configvalidator.Make(field)` or `laravelconfigvalidator.Rule(field, ...)` |
| `Rule::rules([...])` | `Rule.Rules(...)` or `Rule.RuleStrings(...)` |
| `Rule::messages([...])` | `Rule.Messages(map[string]string{...})` |
| `Rule::environments([...])` | `Rule.Environments(...)` |
| `Rule::ENV_PRODUCTION`, `ENV_LOCAL`, `ENV_TESTING` | `configvalidator.EnvProduction`, `EnvLocal`, `EnvTesting` |
| `Rule::getFieldName()` / `getRules()` / `getMessages()` / `getEnvironments()` | `Rule.FieldName()` / `GetRules()` / `GetMessages()` / `GetEnvironments()` |
| `ConfigValidator::runInline($ruleGroups)` | `Validator.RunInline(cfg, ruleGroups)` / `Service.ValidateInline(ctx, ruleGroups)` |
| `ConfigValidator::run($files)` | `Validator.Run(cfg, sections...)` / `Service.Validate(ctx, sections...)` |
| `ConfigValidator::throwExceptionOnFailure(false)` | `Validator.ThrowOnFailure(false)` |
| `ConfigValidator::errors()` | `Validator.Errors()` |
| `InvalidConfigValueException` | `*configvalidator.InvalidConfigError` (`errors.Is(err, configvalidator.ErrInvalidConfigValue)`) |
| `NoValidationFilesFoundException` / `DirectoryNotFoundException` | `configvalidator.ErrNoRulesetsFound` / `*configvalidator.UnknownSectionError` (`configvalidator.ErrUnknownSection`) |
| `php artisan config:validate --files=...` | `go run . config:validate --files=... --environment=...` |
| `vendor:publish --tag=config-validator-defaults-laravel-*` | `configvalidator.DefaultRulesets()` / `laravelconfigvalidator.WithDefaults()` |

## Intentional differences from PHP

Every deliberate divergence is recorded in [`parity.toml`](../parity.toml):

1. **Go code rulesets instead of PHP files (`validator.run`, `command.make-config-validation`):** Go applications compile statically and do not dynamically `require` files from `config-validation/*.php`. Register rulesets in Go code with `Validator.RegisterRuleset` or `laravelconfigvalidator.WithRuleset`. Section filtering (`--files=app,mail`) validates only the requested sections and rejects unknown section names (PHP's `--path` flag is omitted, and PHP succeeds when at least one listed file exists even if another name is missing). `make:config-validation` is omitted because there are no PHP stub files to generate.
2. **No raw config values in command output (`command.config-validate-no-value-leak`):** PHP's `validate-config.blade.php` prints each failing field's raw value (`config($configField)`), which exposes secrets like `APP_KEY` or database passwords in terminal and CI logs. Both `configvalidator.FormatReport` and `config:validate` intentionally print only the dotted key name and failed rule messages.

## Migration traps

- **Default rulesets (`WithDefaults`):** `configvalidator.DefaultRulesets()` and `WithDefaults()` provide eight Go default rulesets (`app`, `cache`, `database`, `mail`, `session`, `logging`, `queue`, `filesystems`) adapted to Laravel for Go's `config.Config`, rather than PHP's 15 Laravel 12 stub files. In Laravel for Go v0.3.0, an application with a single database sets `DATABASE_URL` and leaves `DB_CONNECTION` empty; `SnapshotConfig` sets `database.default` to `"default"` when `DATABASE_URL` is non-empty and `DefaultDatabaseRules()` allows an empty `database.default` unless you explicitly require it.
- **Immutable `Rule` builder:** Calling `r.Rules(...)`, `r.Messages(...)`, or `r.Environments(...)` returns a new `Rule` value and leaves `r` unchanged. Assign the return value when building a rule across multiple statements.
- **Deterministic error ordering:** `Validator.RunInline` sorts section names before evaluating rules so `InvalidConfigError.FirstMessage` is deterministic across runs despite Go map iteration order.
