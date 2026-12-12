// Package laravelconfigvalidator integrates github.com/bowerbird-si/laravel-go-config-validator
// with Laravel for Go v0.3.0.
//
// It provides:
//   - [Package] and [New] (service provider registering [*Service], optional
//     boot-time validation, and the `config:validate` console command);
//   - [FromValidationRule], [FromValidationRules], [Rule], and [ValidateStruct]
//     to reuse go.laravel.com/validation and go.laravel.com/validation/rule
//     directly inside configuration rulesets;
//   - [SnapshotConfig] to map [go.laravel.com/config.Config] sections into a
//     validated configuration tree;
//   - [ValidateCommand] (`config:validate --files=... --environment=...`) that
//     prints only config key names and failed rule messages—never raw config
//     values.
//
// PHP equivalents: AshAllenDesign\ConfigValidator\Providers\ConfigValidatorProvider,
// AshAllenDesign\ConfigValidator\Console\Commands\ValidateConfigCommand, and
// AshAllenDesign\ConfigValidator\Services\ConfigValidator.
//
// Community package, not affiliated with Laravel.
package laravelconfigvalidator
