# Getting started

Install laravel-go-config-validator, run a standalone validation check, and wire boot-time validation and config:validate into Laravel for Go.

## Prerequisites

- Go 1.27 or newer.
- Optional: Laravel for Go (`go.laravel.com` v0.4.0) when using the `laravelconfigvalidator` package. The root `configvalidator` package uses only the Go standard library.

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-config-validator
```

## Standalone core check

The root `configvalidator` package validates plain Go maps or JSON-serializable structs with zero framework dependencies:

```go
package main

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

func main() {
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
}
```

If validation fails while `ThrowOnFailure` is `true` (the default), `Run` returns a `*configvalidator.InvalidConfigError` wrapping `configvalidator.ErrInvalidConfigValue`. Its `Error()` returns the first failure message, and `Errors` maps every failing dotted key to its failure messages.

## Laravel for Go integration

Register `laravelconfigvalidator.New(...)` in `bootstrap/app.go` to bind `*laravelconfigvalidator.Service`, register the `config:validate` console command, and optionally abort startup when configuration is invalid:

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

Run the console command from your application binary:

```shellscript
go run . config:validate
go run . config:validate --files=app,mail --environment=production
```

## Next

- Follow complete recipes in the [Cookbook](cookbook.md).
- Compare PHP and Go APIs in [Migrating from PHP](migrating-from-php.md).
- Review secret-handling rules in [Security](security.md).
