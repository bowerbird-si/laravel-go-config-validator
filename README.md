# laravel-go-config-validator

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-config-validator/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-config-validator/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-config-validator) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-config-validator/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2016%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`ashallendesign/laravel-config-validator`](https://github.com/ash-jc-allen/laravel-config-validator) 3.0.0: validate application configuration at boot or via `config:validate`, without printing config values.

The module has two packages. The root `configvalidator` package imports only the Go standard library and builds on 32-bit `GOARCH=386`: it provides the immutable `Rule` builder, built-in and custom validation checks, the `Validator` runner, typed errors, default rulesets, and secret-safe report formatting. `laravelconfigvalidator` integrates with Laravel for Go v0.3.0, reusing `go.laravel.com/validation` rules, checking configuration at boot, and registering the `config:validate` console command.

## Quick start

```shellscript
go get github.com/bowerbird-si/laravel-go-config-validator
```

```go
package configvalidator_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

func Example() {
	cfg := map[string]any{
		"app": map[string]any{
			"name":  "Example App",
			"url":   "https://example.com",
			"debug": false,
		},
	}

	validator := configvalidator.New(configvalidator.EnvProduction).
		RegisterRuleset("app", []configvalidator.Rule{
			configvalidator.Make("name").Rules(configvalidator.Required(), configvalidator.String()),
			configvalidator.Make("url").Rules(configvalidator.Required(), configvalidator.URL()),
			configvalidator.Make("debug").
				Rules(configvalidator.Required(), configvalidator.Boolean()).
				Environments(configvalidator.EnvProduction),
		})

	passed, err := validator.Run(cfg)
	if err != nil {
		fmt.Println(err)
		return
	}
	if passed {
		fmt.Println(configvalidator.FormatReport(validator.Errors()))
	}
	// Output: Config validation passed!
}
```

This matches [`example_test.go`](example_test.go); CI compiles and runs it.

In a Laravel for Go application, register `laravelconfigvalidator.New(...)` in `bootstrap/app.go` and reuse `go.laravel.com/validation/rule`:

```go
opts := laravel.Options{
	Packages: []laravel.Package{
		laravelconfigvalidator.New(
			laravelconfigvalidator.WithRuleset("app", []configvalidator.Rule{
				laravelconfigvalidator.Rule("name", rule.Required, rule.String),
				laravelconfigvalidator.Rule("url", rule.Required, rule.URL),
				laravelconfigvalidator.Rule("key", rule.Required, rule.String).
					Environments(configvalidator.EnvProduction),
			}),
			laravelconfigvalidator.WithValidateOnBoot(true),
		),
	},
}
```

This matches [`laravelconfigvalidator/example_test.go`](laravelconfigvalidator/example_test.go). Run `go run . config:validate --files=app --environment=production` to check configuration from the CLI.

## PHP parity

<!-- kit:parity -->
Follows [ashallendesign/laravel-config-validator](https://github.com/ash-jc-allen/laravel-config-validator) 3.0.0 (commit `e5dc18466fcc`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 21 | 18 | 3 | 0 | 16 | 2026-12-12 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-config-validator/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

Every deliberate difference is recorded in [`parity.toml`](parity.toml) and detailed in [Migrating from PHP](docs/migrating-from-php.md):

- **Rulesets are Go code (`validator.run`, `command.make-config-validation`):** instead of dynamically requiring PHP files from `config-validation/*.php`, register rulesets in Go with `Validator.RegisterRuleset` or `laravelconfigvalidator.WithRuleset`. Section filtering (`--files=app,mail`) is preserved, and `make:config-validation` is omitted because there are no PHP stub files to generate.
- **No raw config values in command output (`command.config-validate-no-value-leak`):** PHP's `validate-config.blade.php` prints raw config values. `FormatReport` and `config:validate` intentionally print only dotted config key names and failed rule messages so secrets (application keys, database passwords, API tokens) never leak.

## Installation and configuration

See the [guide](docs/index.md), [Getting started](docs/getting-started.md), [Cookbook](docs/cookbook.md), and [Security](docs/security.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-config-validator` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
43 tests · 16 PHP fixtures (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-config-validator`](https://github.com/bowerbird-si/laravel-rust-config-validator): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [ashallendesign/laravel-config-validator](https://github.com/ash-jc-allen/laravel-config-validator). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
