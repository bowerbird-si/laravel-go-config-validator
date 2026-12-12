package laravelconfigvalidator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

type packageConfig struct {
	rulesets       map[string][]configvalidator.Rule
	extractors     map[string]SectionExtractor
	extraValues    map[string]map[string]any
	validateOnBoot bool
	environment    string
}

// Option configures a [*Package] created with [New].
type Option func(*packageConfig)

// WithRuleset registers validation rules for section (such as "app" or "mail").
func WithRuleset(section string, rules []configvalidator.Rule) Option {
	copied := slices.Clone(rules)
	return func(c *packageConfig) {
		c.rulesets[section] = slices.Clone(copied)
	}
}

// WithRulesets registers multiple section rulesets keyed by section name.
func WithRulesets(rulesets map[string][]configvalidator.Rule) Option {
	copied := make(map[string][]configvalidator.Rule, len(rulesets))
	for section, rules := range rulesets {
		copied[section] = slices.Clone(rules)
	}
	return func(c *packageConfig) {
		for section, rules := range copied {
			c.rulesets[section] = slices.Clone(rules)
		}
	}
}

// WithDefaults registers the built-in default rulesets returned by
// [configvalidator.DefaultRulesets].
//
// PHP equivalent: vendor:publish --tag=config-validator-defaults-laravel-*.
func WithDefaults() Option {
	return WithRulesets(configvalidator.DefaultRulesets())
}

// WithSection registers a custom [SectionExtractor] so application-specific
// configuration (outside [config.Config]) can be validated alongside standard
// Laravel sections.
func WithSection(section string, extractor SectionExtractor) Option {
	return func(c *packageConfig) {
		c.extractors[section] = extractor
	}
}

// WithTypedSection registers a typed configuration section extractor whose
// struct value is converted to a JSON-backed map for rule evaluation.
//
// Security: if extract returns a nil pointer or fails JSON serialization,
// validation fails with [*configvalidator.SerializationError] naming only
// section, never forwarding underlying marshaler errors.
func WithTypedSection[T any](section string, extract func(cfg *config.Config, env *config.Env) (T, error)) Option {
	return WithSection(section, func(cfg *config.Config, env *config.Env) (map[string]any, error) {
		if extract == nil {
			return map[string]any{}, nil
		}
		val, err := extract(cfg, env)
		if err != nil {
			return nil, err
		}
		if isNilTypedValue(val) {
			return nil, &configvalidator.SerializationError{Section: section}
		}
		raw, err := json.Marshal(val)
		if err != nil {
			return nil, &configvalidator.SerializationError{Section: section}
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var decoded map[string]any
		if err := dec.Decode(&decoded); err != nil || decoded == nil {
			return nil, &configvalidator.SerializationError{Section: section}
		}
		return decoded, nil
	})
}

func isNilTypedValue(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// WithExtraValues overlays static key/value entries onto section in the config
// snapshot. Nested maps and slices are deep-cloned at registration and on each
// validation run so later caller mutations or callbacks cannot alter registered
// values or race across runs.
func WithExtraValues(section string, values map[string]any) Option {
	copied := deepCloneMap(values)
	return func(c *packageConfig) {
		if c.extraValues[section] == nil {
			c.extraValues[section] = make(map[string]any, len(copied))
		}
		maps.Copy(c.extraValues[section], deepCloneMap(copied))
	}
}

// WithValidateOnBoot controls whether [Package.Register] validates all
// registered rulesets during application boot. When enabled and validation
// fails, [laravel.New] returns the secret-safe validation error and refuses to
// boot the application.
func WithValidateOnBoot(enabled bool) Option {
	return func(c *packageConfig) {
		c.validateOnBoot = enabled
	}
}

// WithEnvironment overrides the application environment used when filtering
// environment-scoped rules. When empty (the default), the service uses
// string(app.Config().App.Env).
func WithEnvironment(environment string) Option {
	return func(c *packageConfig) {
		c.environment = environment
	}
}

// Package installs configuration validation in a Laravel for Go application:
// the [*Service], optional boot-time validation, and the `config:validate`
// [ValidateCommand].
//
// Its zero value installs an empty service and registers `config:validate`.
// Package is immutable: [Package.Register] builds fresh state for each
// application, so one Package value can be shared across applications and
// parallel tests.
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Providers\ConfigValidatorProvider.
type Package struct {
	options []Option
}

// New returns a Laravel for Go [*Package] configured with opts:
//
//	laravel.Options{
//		Packages: []laravel.Package{
//			laravelconfigvalidator.New(
//				laravelconfigvalidator.WithRuleset("app", configvalidator.DefaultAppRules()),
//				laravelconfigvalidator.WithValidateOnBoot(true),
//			),
//		},
//	}
func New(opts ...Option) *Package {
	return &Package{options: slices.Clone(opts)}
}

// Register installs [*Service] and [ValidateCommand] on app. When
// [WithValidateOnBoot] is enabled, Register validates all registered rulesets
// immediately and returns an error if validation fails, preventing the
// application from booting.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return errors.New("laravelconfigvalidator: package is nil: create it with New")
	}
	if app == nil {
		return errors.New("laravelconfigvalidator: registrar is nil")
	}

	pc := packageConfig{
		rulesets:    make(map[string][]configvalidator.Rule),
		extractors:  make(map[string]SectionExtractor),
		extraValues: make(map[string]map[string]any),
	}
	for _, opt := range p.options {
		if opt != nil {
			opt(&pc)
		}
	}

	cfg := app.Config()
	envName := pc.environment
	if envName == "" && cfg != nil {
		envName = string(cfg.App.Env)
	}
	if envName == "" {
		envName = configvalidator.EnvProduction
	}

	svc := &Service{
		state: &serviceState{
			cfg:            cfg,
			env:            app.Env(),
			environment:    envName,
			rulesets:       pc.rulesets,
			extractors:     pc.extractors,
			extraValues:    pc.extraValues,
			validateOnBoot: pc.validateOnBoot,
		},
	}

	app.Services(svc)
	app.Commands(&ValidateCommand{})

	if svc.state.validateOnBoot {
		if err := svc.Validate(context.Background()); err != nil {
			return fmt.Errorf("laravelconfigvalidator: %w", err)
		}
	}

	return nil
}
