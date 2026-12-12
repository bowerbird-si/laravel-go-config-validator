// Package configvalidator is a Go port of ashallendesign/laravel-config-validator
// v3.0.0: validate application configuration at boot or from a console command,
// without printing secret configuration values.
//
// This root package imports only the Go standard library and builds on 32-bit
// GOARCH=386. It provides the immutable [Rule] builder, built-in and custom
// [Check] validation rules, the [Validator] runner, typed errors, default
// rulesets, and secret-safe [FormatReport] formatting.
//
// For Laravel for Go v0.3.0 integration—including reusing go.laravel.com/validation
// rules, boot-time validation, and the `config:validate` console command—import
// the sibling package github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator.
//
// Security: error messages, struct formatters, and reports name only dotted
// config keys and failed rule messages. Raw configuration values are never
// included so secrets such as application keys, database passwords, and API
// tokens cannot leak into logs or terminal output.
//
// Upstream: https://github.com/ash-jc-allen/laravel-config-validator
//
// Community package, not affiliated with Laravel.
package configvalidator
