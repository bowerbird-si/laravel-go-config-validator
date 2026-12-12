package laravelconfigvalidator

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

// ErrSectionExtraction reports that a custom [SectionExtractor] returned an
// error while extracting a configuration section.
var ErrSectionExtraction = errors.New("laravelconfigvalidator: failed to extract configuration section")

// SectionExtractionError is returned when a [SectionExtractor] fails.
//
// Security: the underlying error text is intentionally omitted so custom
// extractors cannot accidentally leak raw environment or configuration values
// into boot errors or `config:validate` output.
type SectionExtractionError struct {
	// Section is the configuration section name whose extractor failed.
	Section string
}

// Error returns a safe diagnostic naming only the configuration section.
func (e *SectionExtractionError) Error() string {
	if e == nil {
		return ErrSectionExtraction.Error()
	}
	return fmt.Sprintf("failed to extract configuration section %q", e.Section)
}

// Unwrap returns [ErrSectionExtraction] so callers can match with [errors.Is].
func (e *SectionExtractionError) Unwrap() error {
	return ErrSectionExtraction
}

// SectionExtractor builds a configuration map for a custom section (such as
// "billing" or "services") from the application's [*config.Config] and
// [*config.Env].
//
// Security: if a SectionExtractor returns an error (other than
// [*configvalidator.SerializationError]), [Service] returns a
// [*SectionExtractionError] naming only the section so raw secret values cannot
// leak into boot or CLI output.
type SectionExtractor func(cfg *config.Config, env *config.Env) (map[string]any, error)

type serviceState struct {
	cfg            *config.Config
	env            *config.Env
	environment    string
	rulesets       map[string][]configvalidator.Rule
	extractors     map[string]SectionExtractor
	extraValues    map[string]map[string]any
	validateOnBoot bool
}

// Service validates a Laravel for Go application's configuration against
// registered [configvalidator.Rule] sets.
//
// Retrieve the service installed on an application or request context with
// [From]. Service is immutable after registration and safe for concurrent use
// across goroutines, requests, and parallel tests (assuming any user-supplied
// [SectionExtractor] and custom check callbacks are themselves safe for
// concurrent calls).
//
// Security: Service stores internal state behind an unexported pointer and
// implements value-receiver [Service.String], [Service.GoString], and
// [Service.Format], so formatting *Service, Service, or (*Service)(nil) with
// %v, %+v, or %#v never exposes configuration values.
//
// PHP equivalent: resolving AshAllenDesign\ConfigValidator\Services\ConfigValidator
// from the container.
type Service struct {
	state *serviceState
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
	if s == nil || s.state == nil {
		return ""
	}
	return s.state.environment
}

// Rulesets returns a defensive copy of all registered rulesets keyed by section
// name.
func (s *Service) Rulesets() map[string][]configvalidator.Rule {
	if s == nil || s.state == nil || len(s.state.rulesets) == 0 {
		return map[string][]configvalidator.Rule{}
	}
	out := make(map[string][]configvalidator.Rule, len(s.state.rulesets))
	for section, rules := range s.state.rulesets {
		out[section] = slices.Clone(rules)
	}
	return out
}

// Validate validates the application's configuration against registered
// rulesets (or only sections when specified) in the application's active
// environment.
//
// Only extractors for the selected sections are executed.
//
// Returns nil on success, or an error such as
// [*configvalidator.InvalidConfigError], [configvalidator.ErrNoRulesetsFound],
// [*configvalidator.UnknownSectionError], [*configvalidator.SerializationError],
// or [*SectionExtractionError]. Never embeds raw config values.
//
// PHP equivalent: ConfigValidator::run($configFiles).
func (s *Service) Validate(ctx context.Context, sections ...string) error {
	return s.ValidateInEnvironment(ctx, "", sections...)
}

// ValidateInEnvironment is like [Service.Validate] but overrides the active
// environment when environment is non-empty.
func (s *Service) ValidateInEnvironment(ctx context.Context, environment string, sections ...string) error {
	if s == nil || s.state == nil {
		return errors.New("laravelconfigvalidator: service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	selected, err := s.resolveSections(sections)
	if err != nil {
		return err
	}
	snapshot, err := s.buildSnapshot(selected)
	if err != nil {
		return err
	}
	v := s.newValidator(environment, true)
	_, err = v.RunContext(ctx, snapshot, selected...)
	return err
}

// ValidateReport validates the application's configuration in no-throw mode and
// returns whether validation passed along with a secret-safe formatted report.
//
// Only extractors for the selected sections are executed. Structural errors
// (such as no rulesets registered, an unknown section name, or a failing
// extractor) are returned as non-nil err. Validation failures return
// (false, report, nil).
func (s *Service) ValidateReport(ctx context.Context, environment string, sections ...string) (bool, string, error) {
	if s == nil || s.state == nil {
		return false, "", errors.New("laravelconfigvalidator: service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	selected, err := s.resolveSections(sections)
	if err != nil {
		return false, "", err
	}
	snapshot, err := s.buildSnapshot(selected)
	if err != nil {
		return false, "", err
	}
	v := s.newValidator(environment, false)
	passed, err := v.RunContext(ctx, snapshot, selected...)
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
	if s == nil || s.state == nil {
		return errors.New("laravelconfigvalidator: service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	selected := make([]string, 0, len(ruleGroups))
	for section := range ruleGroups {
		selected = append(selected, section)
	}
	slices.Sort(selected)
	snapshot, err := s.buildSnapshot(selected)
	if err != nil {
		return err
	}
	v := configvalidator.New(s.effectiveEnvironment(environment)).ThrowOnFailure(true)
	_, err = v.RunInlineContext(ctx, snapshot, ruleGroups)
	return err
}

// String returns a safe diagnostic summary naming only the environment,
// registered section names, and boot-validation flag—never config values.
func (s Service) String() string {
	if s.state == nil {
		return "laravelconfigvalidator.Service(<nil>)"
	}
	sections := make([]string, 0, len(s.state.rulesets))
	for name := range s.state.rulesets {
		sections = append(sections, name)
	}
	slices.Sort(sections)
	return fmt.Sprintf("laravelconfigvalidator.Service{env:%q, sections:%v, validateOnBoot:%t}",
		s.state.environment, sections, s.state.validateOnBoot)
}

// GoString returns a safe Go-syntax summary of s without exposing config
// values.
func (s Service) GoString() string {
	return s.String()
}

// Format implements [fmt.Formatter] so %v, %+v, and %#v on both Service and
// *Service never inspect internal configuration state.
func (s Service) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(s.String()))
}

func (s *Service) effectiveEnvironment(override string) string {
	if override != "" {
		return override
	}
	return s.state.environment
}

func (s *Service) newValidator(envOverride string, throwOnFailure bool) *configvalidator.Validator {
	v := configvalidator.New(s.effectiveEnvironment(envOverride)).ThrowOnFailure(throwOnFailure)
	v.RegisterRulesets(s.state.rulesets)
	return v
}

func (s *Service) resolveSections(sections []string) ([]string, error) {
	if len(s.state.rulesets) == 0 {
		return nil, configvalidator.ErrNoRulesetsFound
	}
	if len(sections) == 0 {
		names := make([]string, 0, len(s.state.rulesets))
		for name := range s.state.rulesets {
			names = append(names, name)
		}
		slices.Sort(names)
		return names, nil
	}
	selected := make([]string, 0, len(sections))
	for _, name := range sections {
		if _, ok := s.state.rulesets[name]; !ok {
			return nil, &configvalidator.UnknownSectionError{Section: name}
		}
		selected = append(selected, name)
	}
	return selected, nil
}

func (s *Service) buildSnapshot(sections []string) (map[string]any, error) {
	snapshot := SnapshotConfig(s.state.cfg)

	seen := make(map[string]struct{}, len(sections))
	unique := make([]string, 0, len(sections))
	for _, section := range sections {
		if _, ok := seen[section]; ok {
			continue
		}
		seen[section] = struct{}{}
		unique = append(unique, section)
	}
	slices.Sort(unique)

	for _, section := range unique {
		if ext, ok := s.state.extractors[section]; ok && ext != nil {
			vals, err := ext(s.state.cfg, s.state.env)
			if err != nil {
				var serErr *configvalidator.SerializationError
				if errors.As(err, &serErr) {
					return nil, &configvalidator.SerializationError{Section: section}
				}
				return nil, &SectionExtractionError{Section: section}
			}
			snapshot[section] = mergeSection(snapshot[section], deepCloneMap(vals))
		}
		if extra, ok := s.state.extraValues[section]; ok {
			snapshot[section] = mergeSection(snapshot[section], deepCloneMap(extra))
		}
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

func deepCloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	visiting := make(map[uintptr]bool)
	return deepCloneMapVisiting(src, visiting)
}

func deepCloneMapVisiting(src map[string]any, visiting map[uintptr]bool) map[string]any {
	ptr := reflect.ValueOf(src).Pointer()
	if ptr != 0 {
		if visiting[ptr] {
			return map[string]any{}
		}
		visiting[ptr] = true
		defer delete(visiting, ptr)
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = deepCloneValue(v, visiting)
	}
	return out
}

func deepCloneValue(v any, visiting map[uintptr]bool) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		return deepCloneMapVisiting(x, visiting)
	case []any:
		ptr := reflect.ValueOf(x).Pointer()
		if ptr != 0 && len(x) > 0 {
			if visiting[ptr] {
				return []any{}
			}
			visiting[ptr] = true
			defer delete(visiting, ptr)
		}
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = deepCloneValue(elem, visiting)
		}
		return out
	case []string:
		return slices.Clone(x)
	case []byte:
		return slices.Clone(x)
	case map[string]string:
		return maps.Clone(x)
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return v
		}
		ptr := rv.Pointer()
		if ptr != 0 {
			if visiting[ptr] {
				return reflect.MakeMap(rv.Type()).Interface()
			}
			visiting[ptr] = true
			defer delete(visiting, ptr)
		}
		cloned := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			val := deepCloneValue(iter.Value().Interface(), visiting)
			if val == nil {
				cloned.SetMapIndex(iter.Key(), reflect.Zero(rv.Type().Elem()))
			} else {
				cloned.SetMapIndex(iter.Key(), reflect.ValueOf(val))
			}
		}
		return cloned.Interface()
	case reflect.Slice:
		if rv.IsNil() {
			return v
		}
		ptr := rv.Pointer()
		if ptr != 0 && rv.Len() > 0 {
			if visiting[ptr] {
				return reflect.MakeSlice(rv.Type(), 0, 0).Interface()
			}
			visiting[ptr] = true
			defer delete(visiting, ptr)
		}
		cloned := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := range rv.Len() {
			val := deepCloneValue(rv.Index(i).Interface(), visiting)
			if val != nil {
				cloned.Index(i).Set(reflect.ValueOf(val))
			}
		}
		return cloned.Interface()
	}
	return v
}
