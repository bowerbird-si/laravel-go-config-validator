package laravelconfigvalidator

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
	"github.com/bowerbird-si/laravel-go-config-validator/internal/redact"
)

type namedValidationError struct {
	msg      string
	ruleName string
}

func (e namedValidationError) Error() string    { return e.msg }
func (e namedValidationError) RuleName() string { return e.ruleName }

type multiValidationError struct {
	errs []error
}

func (e multiValidationError) Error() string {
	if len(e.errs) == 0 {
		return "validation failed"
	}
	return e.errs[0].Error()
}

func (e multiValidationError) Unwrap() []error {
	return e.errs
}

type captureRule struct {
	inner validation.Rule
	log   *[]string
}

func (c *captureRule) Validate(ctx context.Context, f validation.Field) error {
	err := c.inner.Validate(ctx, f)
	if err != nil {
		ruleName := "custom"
		var failure *validation.Failure
		if errors.As(err, &failure) && failure.Rule != "" {
			ruleName = failure.Rule
		}
		if c.log != nil {
			*c.log = append(*c.log, ruleName)
		}
	}
	return err
}

func (c *captureRule) Implicit() bool {
	if imp, ok := c.inner.(interface{ Implicit() bool }); ok {
		return imp.Implicit()
	}
	return false
}

func (c *captureRule) Bail() bool {
	if b, ok := c.inner.(interface{ Bail() bool }); ok {
		return b.Bail()
	}
	return false
}

type singleFieldWrapper struct {
	Value any `json:"value"`
}

func isNilRule(r validation.Rule) bool {
	if r == nil {
		return true
	}
	return isNilRuleValue(reflect.ValueOf(r), 0)
}

func isNilRuleValue(rv reflect.Value, depth int) bool {
	if !rv.IsValid() || depth > 16 {
		return true
	}
	switch rv.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Slice, reflect.Map, reflect.Chan:
		return rv.IsNil()
	case reflect.Interface:
		if rv.IsNil() {
			return true
		}
		return isNilRuleValue(rv.Elem(), depth+1)
	case reflect.Struct:
		// Catch wrappers such as rule.Message(rule.Func(nil), "msg") that hold
		// a typed nil validation.Rule in an unexported "inner" field.
		if inner := rv.FieldByName("inner"); inner.IsValid() && inner.Kind() == reflect.Interface {
			return isNilRuleValue(inner, depth+1)
		}
	}
	return false
}

type preparedRules struct {
	rules    []validation.Rule
	implicit bool
	hasBail  bool
	hasEach  bool
	hasNil   bool
}

func prepareFrameworkRules(input []validation.Rule, log *[]string) preparedRules {
	var res preparedRules
	for _, r := range input {
		if isNilRule(r) {
			res.hasNil = true
			continue
		}
		if group, ok := r.(interface{ UnwrapRules() []validation.Rule }); ok {
			sub := prepareFrameworkRules(group.UnwrapRules(), log)
			res.rules = append(res.rules, sub.rules...)
			res.implicit = res.implicit || sub.implicit
			res.hasBail = res.hasBail || sub.hasBail
			res.hasEach = res.hasEach || sub.hasEach
			res.hasNil = res.hasNil || sub.hasNil
			continue
		}
		if each, ok := r.(interface {
			EachSpec() ([]validation.Rule, string, string)
		}); ok {
			innerRules, label, invalid := each.EachSpec()
			sub := prepareFrameworkRules(innerRules, log)
			if sub.hasNil {
				res.hasNil = true
				continue
			}
			wrappedEach := rule.Each(sub.rules...)
			if label != "" {
				wrappedEach = wrappedEach.Label(label)
			}
			if invalid != "" {
				wrappedEach = wrappedEach.Invalid(invalid)
			}
			res.rules = append(res.rules, wrappedEach)
			res.hasEach = true
			// rule.Each does not run on empty/absent parent fields unless
			// sibling implicit rules are present.
			continue
		}
		if b, ok := r.(interface{ Bail() bool }); ok && b.Bail() {
			res.hasBail = true
			res.rules = append(res.rules, r)
			continue
		}
		if imp, ok := r.(interface{ Implicit() bool }); ok && imp.Implicit() {
			res.implicit = true
		}
		res.rules = append(res.rules, &captureRule{inner: r, log: log})
	}
	return res
}

func fromValidationRuleGroup(rules []validation.Rule) (configvalidator.Check, bool) {
	cloned := slices.Clone(rules)
	probe := prepareFrameworkRules(cloned, nil)
	if probe.hasNil {
		return configvalidator.CustomContext("custom", true, func(_ context.Context, attribute string, _ bool, _ any) error {
			return namedValidationError{
				msg:      fmt.Sprintf("The %s field failed validation.", attribute),
				ruleName: "custom",
			}
		}), probe.hasBail
	}
	if len(probe.rules) == 0 {
		// e.g. rule.When(false, ...) expands to no active rules.
		return configvalidator.CustomContext("custom", false, func(_ context.Context, _ string, _ bool, _ any) error {
			return nil
		}), false
	}
	if probe.hasBail && len(probe.rules) == 1 {
		// Standalone rule.Bail acts as a field-level bail marker across sibling checks.
		return configvalidator.Bail(), false
	}

	return configvalidator.CustomContext("custom", probe.implicit, func(ctx context.Context, attribute string, present bool, value any) error {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		var captured []string
		prepared := prepareFrameworkRules(cloned, &captured)
		if prepared.hasNil {
			return namedValidationError{
				msg:      fmt.Sprintf("The %s field failed validation.", attribute),
				ruleName: "custom",
			}
		}

		normalized := normalizeFrameworkValue(value, prepared.hasEach, 0)
		target := &singleFieldWrapper{Value: normalized}
		data := map[string]any{}
		if present {
			data["value"] = normalized
		}
		v := validation.Validator{
			Rules: validation.For(target, rule.Field(&target.Value, prepared.rules...).Label(attribute)),
		}
		errs, err := v.Validate(ctx, validation.Input{
			Target: target,
			Data:   data,
		})
		if err != nil {
			ruleName := "custom"
			if len(captured) > 0 {
				ruleName = captured[len(captured)-1]
			}
			return namedValidationError{msg: err.Error(), ruleName: ruleName}
		}
		if len(errs) == 0 {
			return nil
		}

		var out []error
		capIdx := 0
		for _, fieldErr := range errs {
			for _, msg := range fieldErr.Messages {
				ruleName := "custom"
				if capIdx < len(captured) {
					ruleName = captured[capIdx]
					capIdx++
				}
				safeMsg := msg
				if fieldErr.Field != "value" && strings.HasPrefix(fieldErr.Field, "value.") {
					// Element path (from rule.Each); replace raw "value." prefix
					// and redact if it embeds any map key or leaf of value.
					safeMsg = strings.ReplaceAll(safeMsg, "value.", attribute+".")
				}
				if redact.ContainsLeaf(value, safeMsg) {
					safeMsg = fmt.Sprintf("The %s field failed validation.", attribute)
				}
				out = append(out, namedValidationError{msg: safeMsg, ruleName: ruleName})
			}
		}
		if len(out) == 1 {
			return out[0]
		}
		return multiValidationError{errs: out}
	}), probe.hasBail
}

// normalizeFrameworkValue converts typed Go slices and string-keyed maps (such
// as []string or map[string]string) into []any / map[string]any so
// go.laravel.com/validation's Input.Data traversal (for rule.Each) inspects
// every element. When expandBytes is true (for rule.Each), []byte is also
// expanded to []any of byte values so Each validates its elements.
func normalizeFrameworkValue(v any, expandBytes bool, depth int) any {
	if v == nil || depth > 32 {
		return v
	}
	switch x := v.(type) {
	case []byte:
		if !expandBytes {
			return x
		}
		out := make([]any, len(x))
		for i, b := range x {
			out[i] = int(b)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeFrameworkValue(val, expandBytes, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = normalizeFrameworkValue(elem, expandBytes, depth+1)
		}
		return out
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice:
		if rv.IsNil() || (!expandBytes && rv.Type().Elem().Kind() == reflect.Uint8) {
			return v
		}
		out := make([]any, rv.Len())
		for i := range rv.Len() {
			if rv.Type().Elem().Kind() == reflect.Uint8 {
				out[i] = int(rv.Index(i).Uint())
			} else {
				out[i] = normalizeFrameworkValue(rv.Index(i).Interface(), expandBytes, depth+1)
			}
		}
		return out
	case reflect.Array:
		if !expandBytes && rv.Type().Elem().Kind() == reflect.Uint8 {
			return v
		}
		out := make([]any, rv.Len())
		for i := range rv.Len() {
			if rv.Type().Elem().Kind() == reflect.Uint8 {
				out[i] = int(rv.Index(i).Uint())
			} else {
				out[i] = normalizeFrameworkValue(rv.Index(i).Interface(), expandBytes, depth+1)
			}
		}
		return out
	case reflect.Map:
		if rv.IsNil() || rv.Type().Key().Kind() != reflect.String {
			return v
		}
		out := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out[iter.Key().String()] = normalizeFrameworkValue(iter.Value().Interface(), expandBytes, depth+1)
		}
		return out
	}
	return v
}

// FromValidationRule adapts a single Laravel for Go [validation.Rule] (such as
// [rule.Required], [rule.URL], [rule.Email], [rule.In], [rule.Min],
// [rule.Timezone], [rule.Each], [rule.When], [rule.Bail], or [rule.Func]) into
// a [configvalidator.Check].
//
// The adapted check evaluates r through [go.laravel.com/validation], preserves
// dotted configuration key names as :attribute, preserves r's Implicit() and
// Bail() behavior, exposes the failing rule name for
// [configvalidator.Rule.Messages] overrides, and redacts any message that would
// leak a raw configuration value or map key.
//
// Passing nil or a typed nil rule (such as rule.Func(nil) or (*rule.Check)(nil))
// returns a check that fails closed without panicking.
func FromValidationRule(r validation.Rule) configvalidator.Check {
	check, _ := fromValidationRuleGroup([]validation.Rule{r})
	return check
}

// FromValidationRules converts one or more Laravel for Go [validation.Rule]
// values into a [configvalidator.Check] slice evaluated together as a single
// framework validation group so [rule.Bail], [rule.When], and [rule.Each]
// preserve their Laravel for Go semantics across both adapted and subsequent
// core checks on the same [configvalidator.Rule].
//
// Passing any nil or typed nil rule returns a fail-closed check.
func FromValidationRules(rules ...validation.Rule) []configvalidator.Check {
	if len(rules) == 0 {
		return nil
	}
	check, hasBail := fromValidationRuleGroup(rules)
	if hasBail && !check.IsBail() {
		return []configvalidator.Check{configvalidator.Bail(), check}
	}
	return []configvalidator.Check{check}
}

// Rule creates a [configvalidator.Rule] for fieldName using Laravel for Go
// [validation.Rule] values directly:
//
//	laravelconfigvalidator.Rule("url", rule.Required, rule.URL).
//		Environments(configvalidator.EnvProduction)
//
// All passed validation rules run together in one Laravel for Go validator so
// [rule.Bail], [rule.When], and [rule.Each] behave identically to
// [go.laravel.com/validation].
//
// PHP equivalent: Rule::make($fieldName)->rules([...]).
func Rule(fieldName string, rules ...validation.Rule) configvalidator.Rule {
	return configvalidator.Make(fieldName).Rules(FromValidationRules(rules...)...)
}

// ValidateStruct validates a strongly-typed Go configuration struct directly
// with [go.laravel.com/validation.Validate]. When validation fails, it returns
// a [*configvalidator.InvalidConfigError] whose error map keys are prefixed
// with section (for example "billing.api_key"), with map-key segments replaced
// by "*" and raw values redacted so neither keys nor values leak secrets.
//
// If target is nil, ValidateStruct returns a [*configvalidator.SerializationError].
func ValidateStruct[S any](ctx context.Context, section string, target *S, fields ...validation.FieldRules) error {
	if target == nil {
		return &configvalidator.SerializationError{Section: section}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	errs, err := validation.Validate(ctx, target, fields...)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return &configvalidator.InvalidConfigError{
			FirstMessage: fmt.Sprintf("The %s configuration failed validation.", section),
			Errors: map[string][]string{
				section: {fmt.Sprintf("The %s configuration failed validation.", section)},
			},
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(errs) == 0 {
		return nil
	}

	rootType := reflect.TypeOf(*target)
	out := make(map[string][]string, len(errs))
	var firstMsg string
	for _, fieldErr := range errs {
		sanitizedPath, redactedKey := sanitizeStructPath(rootType, fieldErr.Field)
		key := sanitizedPath
		if section != "" {
			key = section + "." + sanitizedPath
		}
		for _, msg := range fieldErr.Messages {
			safe := msg
			if redactedKey || redact.ContainsLeaf(target, safe) {
				safe = fmt.Sprintf("The %s field failed validation.", key)
			}
			if firstMsg == "" {
				firstMsg = safe
			}
			out[key] = append(out[key], safe)
		}
	}

	return &configvalidator.InvalidConfigError{
		FirstMessage: firstMsg,
		Errors:       out,
	}
}

// sanitizeStructPath walks rootType along dot-separated segments of path and
// replaces any segment indexing into a Go map with "*" so credential-bearing
// map keys never appear in error keys or reports.
func sanitizeStructPath(rootType reflect.Type, path string) (string, bool) {
	segments := strings.Split(path, ".")
	out := make([]string, len(segments))
	cur := unwrapType(rootType)
	redacted := false

	for i, seg := range segments {
		if cur == nil {
			// Unknown dynamic segment (e.g. below an interface/any field):
			// fail closed and redact the segment so map keys cannot leak.
			out[i] = "*"
			redacted = true
			continue
		}
		switch cur.Kind() {
		case reflect.Struct:
			next := unwrapType(structFieldTypeByName(cur, seg))
			if next == nil {
				out[i] = "*"
				redacted = true
				cur = nil
			} else {
				out[i] = seg
				cur = next
			}
		case reflect.Slice, reflect.Array:
			out[i] = seg
			cur = unwrapType(cur.Elem())
		case reflect.Map:
			// A map key itself may contain dots, so the remaining flattened
			// path cannot be split unambiguously; fail closed by truncating at "*".
			out[i] = "*"
			return strings.Join(out[:i+1], "."), true
		default:
			out[i] = "*"
			redacted = true
			cur = nil
		}
	}
	return strings.Join(out, "."), redacted
}

func unwrapType(t reflect.Type) reflect.Type {
	for t != nil {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
			continue
		}
		// Unwrap go.laravel.com/validation.Sometimes[T] wrapper structs.
		if t.Kind() == reflect.Struct && t.PkgPath() == "go.laravel.com/validation" && strings.HasPrefix(t.Name(), "Sometimes[") {
			if vf, ok := t.FieldByName("Value"); ok {
				t = vf.Type
				continue
			}
		}
		break
	}
	return t
}

func structFieldTypeByName(t reflect.Type, seg string) reflect.Type {
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		if f.Anonymous {
			ft := unwrapType(f.Type)
			if ft != nil && ft.Kind() == reflect.Struct {
				if sub := structFieldTypeByName(ft, seg); sub != nil {
					return sub
				}
			}
		}
		name := jsonFieldName(f)
		if name == seg || f.Name == seg {
			return f.Type
		}
	}
	return nil
}

func jsonFieldName(f reflect.StructField) string {
	tag := f.Tag.Get("json")
	if tag == "" {
		return f.Name
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" || name == "-" {
		return f.Name
	}
	return name
}
