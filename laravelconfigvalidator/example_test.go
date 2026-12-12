package laravelconfigvalidator_test

import (
	laravel "go.laravel.com"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
	"github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator"
)

// ExampleNew shows how to register boot-time configuration validation and the
// `config:validate` console command in a Laravel for Go application.
func ExampleNew() {
	_ = laravel.Options{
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
}
