package laravelconfigvalidator_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
	"github.com/bowerbird-si/laravel-go-config-validator/laravelconfigvalidator"
)

func TestCookbookRecipes(t *testing.T) {
	t.Run("boot-time production guard with framework rules", func(t *testing.T) {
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

		client := laraveltest.New(t, laravel.Options{
			Env: config.NewEnv(map[string]string{
				"APP_ENV":           "production",
				"APP_NAME":          "Example App",
				"APP_URL":           "https://example.com",
				"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				"MAIL_MAILER":       "log",
				"MAIL_FROM_ADDRESS": "hello@example.com",
			}),
			Packages: []laravel.Package{pkg},
		})
		client.Command("config:validate").AssertSuccessful()
	})

	t.Run("typed custom config struct section and direct ValidateStruct", func(t *testing.T) {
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

		client := laraveltest.New(t, laravel.Options{
			Env: config.NewEnv(map[string]string{
				"APP_ENV":          "production",
				"APP_KEY":          "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				"BILLING_ENDPOINT": "https://billing.example.com",
				"BILLING_API_KEY":  "sk_synthetic_billing_key_123",
			}),
			Packages: []laravel.Package{pkg},
		})
		client.Command("config:validate --files=billing").AssertSuccessful()

		cfg := BillingConfig{Endpoint: "https://billing.example.com", Retries: 3}
		if err := laravelconfigvalidator.ValidateStruct(context.Background(), "billing", &cfg,
			rule.Field(&cfg.Endpoint, rule.Required, rule.URL),
			rule.Field(&cfg.Retries, rule.Between(1, 10)),
		); err != nil {
			t.Fatalf("ValidateStruct failed: %v", err)
		}
	})

	t.Run("custom closure rule and custom message", func(t *testing.T) {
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

		v := configvalidator.New(configvalidator.EnvProduction).ThrowOnFailure(false)
		passed, err := v.RunInline(
			map[string]any{"app": map[string]any{"code": ""}},
			map[string][]configvalidator.Rule{"app": {r}},
		)
		if err != nil || passed {
			t.Fatalf("expected failure: passed=%v err=%v", passed, err)
		}
		if got := v.Errors()["app.code"][0]; got != "APP_CODE (app.code) must be set." {
			t.Errorf("message = %q", got)
		}
	})
}
