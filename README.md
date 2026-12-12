# laravel-go-config-validator

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-config-validator/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-config-validator/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-config-validator/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2016%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Go port of [`ashallendesign/laravel-config-validator`](https://github.com/ash-jc-allen/laravel-config-validator) 3.0.0: validate application configuration at boot or via `config:validate`, without printing config values.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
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

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [ashallendesign/laravel-config-validator](https://github.com/ash-jc-allen/laravel-config-validator) 3.0.0 (commit `e5dc18466fcc`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 21 | 18 | 3 | 0 | 16 | 2026-12-12 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-config-validator/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

None yet. Every deliberate difference is listed here, with its reason.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-config-validator/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-config-validator` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
32 tests · 16 PHP fixtures (counted by `kit readme`)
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
