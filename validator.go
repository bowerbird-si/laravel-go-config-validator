package configvalidator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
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
// checks and aborts cleanly if ctx is canceled.
func (v *Validator) RunContext(ctx context.Context, config map[string]any, sections ...string) (bool, error) {
	if v == nil {
		return false, ErrNoRulesetsFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.errors = make(map[string][]string)

	if err := ctx.Err(); err != nil {
		return false, err
	}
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
// context-aware custom checks and aborts cleanly if ctx is canceled.
func (v *Validator) RunInlineContext(ctx context.Context, config map[string]any, ruleGroups map[string][]Rule) (bool, error) {
	if v == nil {
		return false, ErrNoRulesetsFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.errors = make(map[string][]string)

	if err := ctx.Err(); err != nil {
		return false, err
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
// Rejects nil values and typed nil pointers with [*SerializationError].
//
// Security: if cfg fails to serialize, returns [*SerializationError] naming
// only section, never forwarding the underlying serializer error string.
func (v *Validator) ValidateStruct(section string, cfg any, rules []Rule) (bool, error) {
	return v.ValidateStructContext(context.Background(), section, cfg, rules)
}

// ValidateStructContext is like [Validator.ValidateStruct] with context
// propagation.
func (v *Validator) ValidateStructContext(ctx context.Context, section string, cfg any, rules []Rule) (bool, error) {
	if v == nil {
		return false, ErrNoRulesetsFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	v.errors = make(map[string][]string)

	if err := ctx.Err(); err != nil {
		return false, err
	}
	if isNilStructTarget(cfg) {
		return false, &SerializationError{Section: section}
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		return false, &SerializationError{Section: section}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil || decoded == nil {
		return false, &SerializationError{Section: section}
	}
	root := map[string]any{
		section: decoded,
	}
	return v.RunInlineContext(ctx, root, map[string][]Rule{section: rules})
}

func isNilStructTarget(cfg any) bool {
	if cfg == nil {
		return true
	}
	rv := reflect.ValueOf(cfg)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// String returns a safe summary of v without exposing configuration values.
func (v Validator) String() string {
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
func (v Validator) GoString() string {
	return v.String()
}

// Format implements [fmt.Formatter] so %v, %+v, and %#v on both Validator and
// *Validator never expose internal state beyond [Validator.String].
func (v Validator) Format(f fmt.State, _ rune) {
	_, _ = f.Write([]byte(v.String()))
}

type sectionGroup struct {
	section string
	rules   []Rule
}

type effectiveFieldRule struct {
	fullKey  string
	checks   []Check
	messages map[string]string
}

func (v *Validator) evaluateGroups(ctx context.Context, config map[string]any, groups []sectionGroup) (bool, error) {
	v.errors = make(map[string][]string)

	if err := ctx.Err(); err != nil {
		return false, err
	}

	// Build effective field rules matching PHP's ValidationRepository::push:
	// skip non-matching environments first, then when duplicate applicable rules
	// target the same dotted key, the later rule replaces earlier checks and
	// merges custom messages while preserving first-seen key order.
	effective := make([]effectiveFieldRule, 0)
	indexByKey := make(map[string]int)

	for _, group := range groups {
		for _, rule := range group.rules {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if !v.shouldValidate(rule) {
				continue
			}

			fullKey := group.section + "." + rule.fieldName
			if idx, exists := indexByKey[fullKey]; exists {
				effective[idx].checks = slices.Clone(rule.rules)
				if len(rule.messages) > 0 {
					if effective[idx].messages == nil {
						effective[idx].messages = make(map[string]string, len(rule.messages))
					}
					maps.Copy(effective[idx].messages, rule.messages)
				}
			} else {
				var msgs map[string]string
				if len(rule.messages) > 0 {
					msgs = maps.Clone(rule.messages)
				}
				indexByKey[fullKey] = len(effective)
				effective = append(effective, effectiveFieldRule{
					fullKey:  fullKey,
					checks:   slices.Clone(rule.rules),
					messages: msgs,
				})
			}
		}
	}

	var firstMessage string
	hasFailure := false

	for _, entry := range effective {
		if err := ctx.Err(); err != nil {
			return false, err
		}

		present, value := lookupDotted(config, entry.fullKey)

		isNullable := false
		isNumericField := false
		hasBail := false
		for _, check := range entry.checks {
			if check.IsNullable() {
				isNullable = true
			}
			if check.IsNumeric() {
				isNumericField = true
			}
			if check.IsBail() {
				hasBail = true
			}
		}

		var fieldErrors []string
		for _, check := range entry.checks {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if check.IsNullable() || check.IsBail() {
				continue
			}
			// Match PHP Validator::isNotNullIfMarkedAsNullable: Nullable skips
			// non-implicit checks when value is nil; implicit checks always run.
			if isNullable && isNilValue(value) && !check.IsImplicit() {
				continue
			}
			// Match PHP Validator::presentOrRuleIsImplicit: non-implicit checks
			// skip absent keys and whitespace-only strings, while present nil
			// (without Nullable) and present empty collections are validated.
			if !check.IsImplicit() && (!present || isWhitespaceString(value)) {
				continue
			}

			failures := check.evaluate(ctx, entry.fullKey, present, value, isNumericField)
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if len(failures) > 0 {
				for _, f := range failures {
					msg := f.msg
					if custom, exists := entry.messages[f.ruleName]; exists {
						msg = strings.ReplaceAll(custom, ":attribute", entry.fullKey)
					} else if custom, exists := entry.messages[check.Name()]; exists {
						msg = strings.ReplaceAll(custom, ":attribute", entry.fullKey)
					}
					if !hasFailure {
						firstMessage = msg
						hasFailure = true
					}
					fieldErrors = append(fieldErrors, msg)
				}
				// Stop evaluating remaining rules on this field after a bail
				// marker or an implicit rule failure, matching PHP Laravel and
				// Laravel for Go.
				if hasBail || check.IsImplicit() {
					break
				}
			}
		}

		if len(fieldErrors) > 0 {
			v.errors[entry.fullKey] = fieldErrors
		}
	}

	if err := ctx.Err(); err != nil {
		return false, err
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
// FormatReport prints the supplied error map keys and messages verbatim; callers
// passing manually constructed maps must ensure those keys and messages do not
// contain secrets.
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
// integer slice/array indices. Trailing or empty segments (such as "app.v.")
// are looked up literally as empty keys rather than returning the parent node.
func lookupDotted(root map[string]any, path string) (bool, any) {
	if root == nil {
		return false, nil
	}
	if val, ok := root[path]; ok {
		return true, val
	}

	parts := strings.Split(path, ".")
	var current any = root
	for i := range parts {
		if i > 0 {
			if m, ok := current.(map[string]any); ok {
				remaining := strings.Join(parts[i:], ".")
				if val, exists := m[remaining]; exists {
					return true, val
				}
			}
		}

		next, ok := lookupSegment(current, parts[i])
		if !ok {
			return false, nil
		}
		current = next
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

func cloneRuleSlice(src []Rule) []Rule {
	out := make([]Rule, len(src))
	for i, r := range src {
		out[i] = r.clone()
	}
	return out
}
