package laravelconfigvalidator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

// SectionExtractor builds a configuration map for a custom section (such as
// "billing" or "services") from the application's [*config.Config] and
// [*config.Env].
//
// Security: returned errors must not include raw configuration values.
type SectionExtractor func(cfg *config.Config, env *config.Env) (map[string]any, error)

// Service validates a Laravel for Go application's configuration against
// registered [configvalidator.Rule] sets.
//
// Retrieve the service installed on an application or request context with
// [From]. Service is immutable after registration and safe for concurrent use
// across goroutines, requests, and parallel tests.
//
// PHP equivalent: resolving AshAllenDesign\ConfigValidator\Services\ConfigValidator
// from the container.
type Service struct {
	cfg            *config.Config
	env            *config.Env
	environment    string
	rulesets       map[string][]configvalidator.Rule
	extractors     map[string]SectionExtractor
	extraValues    map[string]map[string]any
	validateOnBoot bool
}

// From returns the [*Service] installed on ctx's Laravel application. Like
// [laravel.ServicesOf], it panics if ctx carries no application that installed
// [Package].
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// Environment returns the effective application environment name used when
// evaluating environment-scoped rules.
func (s *Service) Environment() string {
	if s == nil {
		return ""
	}
	return s.environment
}

// Rulesets returns a defensive copy of all registered rulesets keyed by section
// name.
func (s *Service) Rulesets() map[string][]configvalidator.Rule {
	if s == nil || len(s.rulesets) == 0 {
		return map[string][]configvalidator.Rule{}
	}
	out := make(map[string][]configvalidator.Rule, len(s.rulesets))
	for section, rules := range s.rulesets {
		out[section] = slices.Clone(rules)
	}
	return out
}

// Validate validates the application's configuration against registered
// rulesets (or only sections when specified) in the application's active
// environment.
//
// Returns nil on success, or an error such as
// [*configvalidator.InvalidConfigError], [configvalidator.ErrNoRulesetsFound],
// or [*configvalidator.UnknownSectionError]. Never embeds raw config values.
//
// PHP equivalent: ConfigValidator::run($configFiles).
func (s *Service) Validate(ctx context.Context, sections ...string) error {
	return s.ValidateInEnvironment(ctx, "", sections...)
}

// ValidateInEnvironment is like [Service.Validate] but overrides the active
// environment when environment is non-empty.
func (s *Service) ValidateInEnvironment(ctx context.Context, environment string, sections ...string) error {
	if s == nil {
		return errors.New("laravelconfigvalidator: service is nil")
	}
	snapshot, err := s.buildSnapshot()
	if err != nil {
		return err
	}
	v := s.newValidator(environment, true)
	_, err = v.RunContext(ctx, snapshot, sections...)
	return err
}

// ValidateReport validates the application's configuration in no-throw mode and
// returns whether validation passed along with a secret-safe formatted report.
//
// Structural errors (such as no rulesets registered or an unknown section name)
// are returned as non-nil err. Validation failures return (false, report, nil).
func (s *Service) ValidateReport(ctx context.Context, environment string, sections ...string) (bool, string, error) {
	if s == nil {
		return false, "", errors.New("laravelconfigvalidator: service is nil")
	}
	snapshot, err := s.buildSnapshot()
	if err != nil {
		return false, "", err
	}
	v := s.newValidator(environment, false)
	passed, err := v.RunContext(ctx, snapshot, sections...)
	if err != nil {
		return false, "", err
	}
	return passed, configvalidator.FormatReport(v.Errors()), nil
}

// ValidateInline validates the application's configuration against inline
// ruleGroups keyed by section name in the application's active environment.
//
// PHP equivalent: ConfigValidator::runInline($ruleGroups).
func (s *Service) ValidateInline(ctx context.Context, ruleGroups map[string][]configvalidator.Rule) error {
	return s.ValidateInlineInEnvironment(ctx, "", ruleGroups)
}

// ValidateInlineInEnvironment is like [Service.ValidateInline] with an optional
// environment override.
func (s *Service) ValidateInlineInEnvironment(ctx context.Context, environment string, ruleGroups map[string][]configvalidator.Rule) error {
	if s == nil {
		return errors.New("laravelconfigvalidator: service is nil")
	}
	snapshot, err := s.buildSnapshot()
	if err != nil {
		return err
	}
	v := configvalidator.New(s.effectiveEnvironment(environment)).ThrowOnFailure(true)
	_, err = v.RunInlineContext(ctx, snapshot, ruleGroups)
	return err
}

// String returns a safe diagnostic summary naming only the environment,
// registered section names, and boot-validation flag—never config values.
func (s *Service) String() string {
	if s == nil {
		return "laravelconfigvalidator.Service(<nil>)"
	}
	sections := make([]string, 0, len(s.rulesets))
	for name := range s.rulesets {
		sections = append(sections, name)
	}
	slices.Sort(sections)
	return fmt.Sprintf("laravelconfigvalidator.Service{env:%q, sections:%v, validateOnBoot:%t}",
		s.environment, sections, s.validateOnBoot)
}

// GoString returns a safe Go-syntax summary of s without exposing config
// values.
func (s *Service) GoString() string {
	return s.String()
}

func (s *Service) effectiveEnvironment(override string) string {
	if override != "" {
		return override
	}
	return s.environment
}

func (s *Service) newValidator(envOverride string, throwOnFailure bool) *configvalidator.Validator {
	v := configvalidator.New(s.effectiveEnvironment(envOverride)).ThrowOnFailure(throwOnFailure)
	v.RegisterRulesets(s.rulesets)
	return v
}

func (s *Service) buildSnapshot() (map[string]any, error) {
	snapshot := SnapshotConfig(s.cfg)

	extractorNames := make([]string, 0, len(s.extractors))
	for name := range s.extractors {
		extractorNames = append(extractorNames, name)
	}
	slices.Sort(extractorNames)
	for _, section := range extractorNames {
		ext := s.extractors[section]
		if ext == nil {
			continue
		}
		vals, err := ext(s.cfg, s.env)
		if err != nil {
			return nil, err
		}
		snapshot[section] = mergeSection(snapshot[section], vals)
	}

	extraNames := make([]string, 0, len(s.extraValues))
	for name := range s.extraValues {
		extraNames = append(extraNames, name)
	}
	slices.Sort(extraNames)
	for _, section := range extraNames {
		snapshot[section] = mergeSection(snapshot[section], s.extraValues[section])
	}

	return snapshot, nil
}

func mergeSection(existing any, overlay map[string]any) map[string]any {
	out := make(map[string]any)
	if m, ok := existing.(map[string]any); ok {
		maps.Copy(out, m)
	}
	maps.Copy(out, overlay)
	return out
}
