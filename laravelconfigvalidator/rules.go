package laravelconfigvalidator

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/bowerbird-si/laravel-go-config-validator"
)

type namedValidationError struct {
	msg      string
	ruleName string
}

func (e namedValidationError) Error() string    { return e.msg }
func (e namedValidationError) RuleName() string { return e.ruleName }

type captureRule struct {
	inner    validation.Rule
	lastRule string
}

func (c *captureRule) Validate(ctx context.Context, f validation.Field) error {
	err := c.inner.Validate(ctx, f)
	if err != nil {
		var failure *validation.Failure
		if errors.As(err, &failure) && failure.Rule != "" {
			c.lastRule = failure.Rule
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

// FromValidationRule adapts a Laravel for Go [validation.Rule] (such as
// [rule.Required], [rule.URL], [rule.Email], [rule.In], [rule.Min],
// [rule.Timezone], or [rule.Func]) into a [configvalidator.Check].
//
// The adapted check evaluates r through [go.laravel.com/validation], preserves
// dotted configuration key names as :attribute, preserves r's Implicit()
// behavior, exposes the failing rule name for [configvalidator.Rule.Messages]
// overrides, and redacts any message that would leak a raw configuration value.
//
// Passing nil returns a check that fails closed.
func FromValidationRule(r validation.Rule) configvalidator.Check {
	if r == nil {
		return configvalidator.CustomContext("custom", true, func(_ context.Context, attribute string, _ bool, _ any) error {
			return namedValidationError{
				msg:      fmt.Sprintf("The %s field failed validation.", attribute),
				ruleName: "custom",
			}
		})
	}

	implicit := false
	if imp, ok := r.(interface{ Implicit() bool }); ok && imp.Implicit() {
		implicit = true
	}

	return configvalidator.CustomContext("custom", implicit, func(ctx context.Context, attribute string, present bool, value any) error {
		if ctx == nil {
			ctx = context.Background()
		}
		capRule := &captureRule{inner: r}
		target := &singleFieldWrapper{Value: value}
		data := map[string]any{}
		if present {
			data["value"] = value
		}
		v := validation.Validator{
			Rules: validation.For(target, rule.Field(&target.Value, capRule).Label(attribute)),
		}
		errs, err := v.Validate(ctx, validation.Input{
			Target: target,
			Data:   data,
		})
		if err != nil {
			return namedValidationError{msg: err.Error(), ruleName: capRule.lastRule}
		}
		if len(errs) == 0 {
			return nil
		}
		msg := fmt.Sprintf("The %s field failed validation.", attribute)
		if len(errs[0].Messages) > 0 {
			msg = errs[0].Messages[0]
		}
		return namedValidationError{msg: msg, ruleName: capRule.lastRule}
	})
}

// FromValidationRules converts one or more Laravel for Go [validation.Rule]
// values into [configvalidator.Check] slices, expanding [rule.When] groups and
// skipping nil entries.
func FromValidationRules(rules ...validation.Rule) []configvalidator.Check {
	out := make([]configvalidator.Check, 0, len(rules))
	for _, r := range rules {
		if r == nil {
			continue
		}
		if group, ok := r.(interface{ UnwrapRules() []validation.Rule }); ok {
			out = append(out, FromValidationRules(group.UnwrapRules()...)...)
			continue
		}
		out = append(out, FromValidationRule(r))
	}
	return out
}

// Rule creates a [configvalidator.Rule] for fieldName using Laravel for Go
// [validation.Rule] values directly:
//
//	laravelconfigvalidator.Rule("url", rule.Required, rule.URL).
//		Environments(configvalidator.EnvProduction)
//
// PHP equivalent: Rule::make($fieldName)->rules([...]).
func Rule(fieldName string, rules ...validation.Rule) configvalidator.Rule {
	return configvalidator.Make(fieldName).Rules(FromValidationRules(rules...)...)
}

// ValidateStruct validates a strongly-typed Go configuration struct directly
// with [go.laravel.com/validation.Validate]. When validation fails, it returns
// a [*configvalidator.InvalidConfigError] whose error map keys are prefixed
// with section (for example "billing.api_key") and whose messages never include
// raw struct field values.
//
// If target is nil, ValidateStruct returns a [*configvalidator.SerializationError].
func ValidateStruct[S any](ctx context.Context, section string, target *S, fields ...validation.FieldRules) error {
	if target == nil {
		return &configvalidator.SerializationError{Section: section}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	errs, err := validation.Validate(ctx, target, fields...)
	if err != nil {
		return &configvalidator.InvalidConfigError{
			FirstMessage: fmt.Sprintf("The %s configuration failed validation.", section),
			Errors: map[string][]string{
				section: {fmt.Sprintf("The %s configuration failed validation.", section)},
			},
		}
	}
	if len(errs) == 0 {
		return nil
	}

	out := make(map[string][]string, len(errs))
	var firstMsg string
	for _, fieldErr := range errs {
		key := fieldErr.Field
		if section != "" {
			key = section + "." + key
		}
		msgs := make([]string, 0, len(fieldErr.Messages))
		for _, msg := range fieldErr.Messages {
			safe := msg
			if structContainsLeaf(reflect.ValueOf(target), safe, 0) {
				safe = fmt.Sprintf("The %s field failed validation.", key)
			}
			if firstMsg == "" {
				firstMsg = safe
			}
			msgs = append(msgs, safe)
		}
		out[key] = msgs
	}

	return &configvalidator.InvalidConfigError{
		FirstMessage: firstMsg,
		Errors:       out,
	}
}

func structContainsLeaf(rv reflect.Value, haystack string, depth int) bool {
	if !rv.IsValid() || haystack == "" || depth > 32 {
		return false
	}
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return false
		}
		return structContainsLeaf(rv.Elem(), haystack, depth+1)
	case reflect.String:
		s := rv.String()
		if s != "" && strings.Contains(haystack, s) {
			return true
		}
		trimmed := strings.TrimSpace(s)
		return trimmed != "" && strings.Contains(haystack, trimmed)
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			s := string(rv.Bytes())
			return s != "" && strings.Contains(haystack, s)
		}
		for i := range rv.Len() {
			if structContainsLeaf(rv.Index(i), haystack, depth+1) {
				return true
			}
		}
	case reflect.Array:
		for i := range rv.Len() {
			if structContainsLeaf(rv.Index(i), haystack, depth+1) {
				return true
			}
		}
	case reflect.Map:
		iter := rv.MapRange()
		for iter.Next() {
			if structContainsLeaf(iter.Value(), haystack, depth+1) {
				return true
			}
		}
	case reflect.Struct:
		for i := range rv.NumField() {
			f := rv.Field(i)
			if !f.CanInterface() {
				continue
			}
			if structContainsLeaf(f, haystack, depth+1) {
				return true
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		s := strconv.FormatInt(rv.Int(), 10)
		return len(s) >= 4 && strings.Contains(haystack, s)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		s := strconv.FormatUint(rv.Uint(), 10)
		return len(s) >= 4 && strings.Contains(haystack, s)
	}
	return false
}
