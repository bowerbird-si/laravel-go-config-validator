package configvalidator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Validator validates application configuration maps or structs against
// registered or inline [Rule] sets.
//
// Its zero value is ready to use with throw-on-failure enabled and an empty
// environment (so environment-unrestricted rules run). Use [New] to specify an
// environment such as [EnvProduction].
//
// Validator stores validation errors from the most recent run and is not safe
// for concurrent use from multiple goroutines. Create one Validator per run
// (as laravelconfigvalidator.Service does automatically).
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Services\ConfigValidator and
// ValidationRepository.
type Validator struct {
	environment string
	noThrow     bool
	rulesets    map[string][]Rule
	errors      map[string][]string
}

// New creates a new [Validator] for environment (such as [EnvProduction],
// [EnvLocal], or [EnvTesting]) with throw-on-failure enabled.
//
// PHP equivalent: new ConfigValidator().
func New(environment string) *Validator {
	return &Validator{
		environment: environment,
		rulesets:    make(map[string][]Rule),
		errors:      make(map[string][]string),
	}
}

// SetEnvironment updates the active environment name used to filter
// environment-scoped rules and returns v for chaining.
func (v *Validator) SetEnvironment(environment string) *Validator {
	if v == nil {
		return nil
	}
	v.environment = environment
	return v
}

// Environment returns the active environment name.
func (v *Validator) Environment() string {
	if v == nil {
		return ""
	}
	return v.environment
}

// ThrowOnFailure controls whether validation failures return an
// [*InvalidConfigError] (true, the default) or return (false, nil) while
// populating [Validator.Errors].
//
// PHP equivalent: ConfigValidator::throwExceptionOnFailure(bool $throwException = true).
func (v *Validator) ThrowOnFailure(throw bool) *Validator {
	if v == nil {
		return nil
	}
	v.noThrow = !throw
	return v
}

// RegisterRuleset registers rules for a configuration section (such as "app" or
// "mail") and returns v for chaining.
//
// PHP equivalent: placing a rule array in config-validation/<section>.php.
func (v *Validator) RegisterRuleset(section string, rules []Rule) *Validator {
	if v == nil {
		return nil
	}
	if v.rulesets == nil {
		v.rulesets = make(map[string][]Rule)
	}
	v.rulesets[section] = cloneRuleSlice(rules)
	return v
}

// RegisterRulesets registers multiple section rulesets keyed by section name
// and returns v for chaining.
func (v *Validator) RegisterRulesets(rulesets map[string][]Rule) *Validator {
	if v == nil {
		return nil
	}
	for section, rules := range rulesets {
		v.RegisterRuleset(section, rules)
	}
	return v
}

// Rulesets returns a defensive copy of all registered rulesets keyed by section
// name.
func (v *Validator) Rulesets() map[string][]Rule {
	if v == nil || len(v.rulesets) == 0 {
		return map[string][]Rule{}
	}
	out := make(map[string][]Rule, len(v.rulesets))
	for section, rules := range v.rulesets {
		out[section] = cloneRuleSlice(rules)
	}
	return out
}

// Errors returns a defensive copy of the validation errors from the most recent
// run, keyed by dotted config key (such as "app.url").
//
// PHP equivalent: ConfigValidator::errors().
func (v *Validator) Errors() map[string][]string {
	if v == nil || len(v.errors) == 0 {
		return map[string][]string{}
	}
	return cloneErrors(v.errors)
}

// Run validates config against registered rulesets, optionally filtered to
// sections. When sections is empty, all registered rulesets are validated in
// sorted section order.
//
// Returns [ErrNoRulesetsFound] when no rulesets are registered,
// [*UnknownSectionError] when a requested section is not registered, or
// [*InvalidConfigError] when validation fails and throw-on-failure is true.
//
// PHP equivalent: ConfigValidator::run(array $configFiles = [], ?string $validationFolderPath = null).
func (v *Validator) Run(config map[string]any, sections ...string) (bool, error) {
	return v.RunContext(context.Background(), config, sections...)
}

// RunContext is like [Validator.Run] but propagates ctx to context-aware custom
// checks and aborts early if ctx is canceled.
func (v *Validator) RunContext(ctx context.Context, config map[string]any, sections ...string) (bool, error) {
	if v == nil {
		return false, ErrNoRulesetsFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.errors = make(map[string][]string)

	if len(v.rulesets) == 0 {
		return false, ErrNoRulesetsFound
	}

	var ordered []sectionGroup
	if len(sections) == 0 {
		names := make([]string, 0, len(v.rulesets))
		for name := range v.rulesets {
			names = append(names, name)
		}
		slices.Sort(names)
		ordered = make([]sectionGroup, 0, len(names))
		for _, name := range names {
			ordered = append(ordered, sectionGroup{section: name, rules: v.rulesets[name]})
		}
	} else {
		ordered = make([]sectionGroup, 0, len(sections))
		for _, name := range sections {
			rules, ok := v.rulesets[name]
			if !ok {
				return false, &UnknownSectionError{Section: name}
			}
			ordered = append(ordered, sectionGroup{section: name, rules: rules})
		}
	}

	return v.evaluateGroups(ctx, config, ordered)
}

// RunInline validates config against inline ruleGroups keyed by section name.
// Sections are evaluated in sorted key order so the first error message is
// deterministic.
//
// PHP equivalent: ConfigValidator::runInline(array $ruleGroups).
func (v *Validator) RunInline(config map[string]any, ruleGroups map[string][]Rule) (bool, error) {
	return v.RunInlineContext(context.Background(), config, ruleGroups)
}

// RunInlineContext is like [Validator.RunInline] but propagates ctx to
// context-aware custom checks and aborts early if ctx is canceled.
func (v *Validator) RunInlineContext(ctx context.Context, config map[string]any, ruleGroups map[string][]Rule) (bool, error) {
	if v == nil {
		return false, ErrNoRulesetsFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	names := make([]string, 0, len(ruleGroups))
	for name := range ruleGroups {
		names = append(names, name)
	}
	slices.Sort(names)
	ordered := make([]sectionGroup, 0, len(names))
	for _, name := range names {
		ordered = append(ordered, sectionGroup{section: name, rules: ruleGroups[name]})
	}
	return v.evaluateGroups(ctx, config, ordered)
}

// ValidateStruct converts cfg to a JSON-backed configuration map under section
// and validates it against rules.
//
// Security: if cfg fails to serialize, returns [*SerializationError] naming
// only section, never forwarding the underlying serializer error string.
func (v *Validator) ValidateStruct(section string, cfg any, rules []Rule) (bool, error) {
	return v.ValidateStructContext(context.Background(), section, cfg, rules)
}

// ValidateStructContext is like [Validator.ValidateStruct] with context
// propagation.
func (v *Validator) ValidateStructContext(ctx context.Context, section string, cfg any, rules []Rule) (bool, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return false, &SerializationError{Section: section}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return false, &SerializationError{Section: section}
	}
	root := map[string]any{
		section: decoded,
	}
	return v.RunInlineContext(ctx, root, map[string][]Rule{section: rules})
}

// String returns a safe summary of v without exposing configuration values.
func (v *Validator) String() string {
	if v == nil {
		return "configvalidator.Validator(<nil>)"
	}
	sections := make([]string, 0, len(v.rulesets))
	for name := range v.rulesets {
		sections = append(sections, name)
	}
	slices.Sort(sections)
	return fmt.Sprintf("configvalidator.Validator{env:%q, throwOnFailure:%t, sections:%v, errorKeys:%d}",
		v.environment, !v.noThrow, sections, len(v.errors))
}

// GoString returns a safe Go-syntax summary of v without exposing configuration
// values.
func (v *Validator) GoString() string {
	return v.String()
}

type sectionGroup struct {
	section string
	rules   []Rule
}

func (v *Validator) evaluateGroups(ctx context.Context, config map[string]any, groups []sectionGroup) (bool, error) {
	v.errors = make(map[string][]string)
	var firstMessage string
	hasFailure := false

	for _, group := range groups {
		for _, rule := range group.rules {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !v.shouldValidate(rule) {
				continue
			}

			fullKey := group.section + "." + rule.fieldName
			present, value := lookupDotted(config, fullKey)

			isNullable := false
			isNumericField := false
			for _, check := range rule.rules {
				if check.IsNullable() {
					isNullable = true
				}
				if check.IsNumeric() {
					isNumericField = true
				}
			}

			var fieldErrors []string
			for _, check := range rule.rules {
				if err := ctx.Err(); err != nil {
					return false, err
				}
				if check.IsNullable() {
					continue
				}
				if isNullable && value == nil && check.kind != kindRequired && check.kind != kindPresent && check.kind != kindProhibited {
					continue
				}
				if !check.IsImplicit() && isEmptyValue(value) {
					continue
				}

				if defaultMsg, failedRuleName, ok := check.evaluate(ctx, fullKey, present, value, isNumericField); !ok {
					msg := defaultMsg
					if custom, exists := rule.messages[failedRuleName]; exists {
						msg = strings.ReplaceAll(custom, ":attribute", fullKey)
					} else if custom, exists := rule.messages[check.Name()]; exists {
						msg = strings.ReplaceAll(custom, ":attribute", fullKey)
					}
					if !hasFailure {
						firstMessage = msg
						hasFailure = true
					}
					fieldErrors = append(fieldErrors, msg)
				}
			}

			if len(fieldErrors) > 0 {
				v.errors[fullKey] = append(v.errors[fullKey], fieldErrors...)
			}
		}
	}

	if hasFailure {
		if !v.noThrow {
			return false, &InvalidConfigError{
				FirstMessage: firstMessage,
				Errors:       cloneErrors(v.errors),
			}
		}
		return false, nil
	}

	return true, nil
}

func (v *Validator) shouldValidate(rule Rule) bool {
	if len(rule.environments) == 0 {
		return true
	}
	return slices.Contains(rule.environments, v.environment)
}

// FormatReport formats validation errors for console or log output without ever
// printing raw configuration values.
//
// Security: unlike PHP's validate-config.blade.php view, FormatReport
// intentionally omits raw config values so secrets (application keys, database
// passwords, API tokens) are never written to terminal logs or CI output.
func FormatReport(errs map[string][]string) string {
	if len(errs) == 0 {
		return "Config validation passed!"
	}

	keys := make([]string, 0, len(errs))
	for k := range errs {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var b strings.Builder
	b.WriteString("Config validation failed!\n\n")
	fmt.Fprintf(&b, "%d errors found in your application:\n", len(keys))
	for _, key := range keys {
		fmt.Fprintf(&b, "\n%s\n", key)
		for _, msg := range errs[key] {
			fmt.Fprintf(&b, "  - %s\n", msg)
		}
	}
	return b.String()
}

// lookupDotted resolves a dotted path (such as "app.maintenance.driver") inside
// root, supporting flat dotted keys, nested maps, partial dotted keys, and
// integer slice/array indices.
func lookupDotted(root map[string]any, path string) (bool, any) {
	if root == nil {
		return false, nil
	}
	if val, ok := root[path]; ok {
		return true, val
	}

	var current any = root
	rest := path
	for rest != "" {
		// Check if the remaining suffix exists directly as a key in the current map.
		if m, ok := current.(map[string]any); ok {
			if val, exists := m[rest]; exists {
				return true, val
			}
		}

		seg, after, hasDot := strings.Cut(rest, ".")
		next, ok := lookupSegment(current, seg)
		if !ok {
			return false, nil
		}
		current = next
		if !hasDot {
			return true, current
		}
		rest = after
	}

	return true, current
}

func lookupSegment(node any, seg string) (any, bool) {
	if node == nil {
		return nil, false
	}
	switch m := node.(type) {
	case map[string]any:
		val, ok := m[seg]
		return val, ok
	case []any:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= len(m) {
			return nil, false
		}
		return m[idx], true
	}

	rv := reflect.ValueOf(node)
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		key := reflect.ValueOf(seg).Convert(rv.Type().Key())
		val := rv.MapIndex(key)
		if !val.IsValid() {
			return nil, false
		}
		return val.Interface(), true
	case reflect.Slice, reflect.Array:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= rv.Len() {
			return nil, false
		}
		return rv.Index(idx).Interface(), true
	}
	return nil, false
}

func cloneErrors(src map[string][]string) map[string][]string {
	out := make(map[string][]string, len(src))
	for k, msgs := range src {
		out[k] = slices.Clone(msgs)
	}
	return out
}

// cloneRuleSlice returns a deep clone of a rule slice.
func cloneRuleSlice(src []Rule) []Rule {
	out := make([]Rule, len(src))
	for i, r := range src {
		out[i] = r.clone()
	}
	return out
}
