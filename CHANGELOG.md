# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-config-validator v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-config-validator@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-config-validator v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-config-validator v0.1.2
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-config-validator@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-config-validator v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.2] - 2026-12-13

### Changed

- Tighten `README.md` and `docs/security.md` to describe only this package's command output and redaction guarantees.

## [0.1.1] - 2026-12-13

### Changed

- Tighten migration guide and parity notes to describe only this package's command output behavior.
- Upgrade the package kit to v0.3.21.

## [0.1.0] - 2026-12-12

First release, following `ashallendesign/laravel-config-validator` v3.0.0 (`e5dc18466fcc`). Requires Go 1.27 and `go.laravel.com` v0.3.0 (root package uses the Go standard library only).

### Added

- Framework-free, stdlib-only core package `configvalidator` (builds on 32-bit `GOARCH=386`) with immutable `Rule` builder (`Make`, `Rules`, `RuleStrings`, `Custom`, `Messages`, `Environments`, `EnvProduction`, `EnvLocal`, `EnvTesting`, getters), built-in `Check` constructors and `ParseRule` with exact rational numeric bounds, `Validator` runner (`Run`, `RunInline`, `ValidateStruct`, `ThrowOnFailure`, `Errors`), typed errors with `errors.Is` sentinels, built-in default rulesets, and secret-safe `FormatReport`.
- Laravel for Go v0.3.0 adapter package `laravelconfigvalidator` with `Package` / `New` service provider (`WithDefaults`, `WithRuleset`, `WithRulesets`, `WithSection`, `WithTypedSection`, `WithExtraValues`, `WithValidateOnBoot`, `WithEnvironment`), concurrency-safe `Service`, `SnapshotConfig`, `FromValidationRule` / `FromValidationRules` / `Rule` / `ValidateStruct` reusing `go.laravel.com/validation` rules, and the `config:validate` console command (`--files`, `--environment`).
- Full PHP parity matrix (21 abilities: 18 covered, 3 diverged) verified against 16 shared PHP 8.4 fixtures synced from `laravel-rust-config-validator` v0.1.0.
- User documentation in `docs/` (`docs/home.toml`, getting started, cookbook, PHP migration guide, troubleshooting, security) and runnable examples.

### Security

- Raw configuration values are never printed in error messages, `%v`/`%+v`/`%#v` formatters, `FormatReport`, boot failures, or `config:validate` output. Custom rule failures, map keys in `ValidateStruct`, serializer errors, and section extractor errors are redacted fail-closed.
