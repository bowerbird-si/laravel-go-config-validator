package configvalidator_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

// The quick start: the README shows this example, and CI runs it.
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
