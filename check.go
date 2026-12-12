package configvalidator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Ensure IANA timezones validate on minimal hosts without system zoneinfo.
	"unicode"
	"unicode/utf8"
)

// CustomFunc validates a single configuration field. It receives the full
// dotted config key (such as "app.code") and the field's value (nil when absent
// or null), and returns nil when valid or an error whose message explains the
// failure.
//
// Security: custom functions must never embed raw configuration values in their
// returned error. As defense in depth, [Validator] replaces any custom failure
// message that contains a leaf of the field's value with a generic message.
//
// PHP equivalent: passing a Closure into Rule::rules([...]).
type CustomFunc func(attribute string, value any) error

// CustomContextFunc is like [CustomFunc] but also receives a [context.Context]
// and an explicit present flag indicating whether the key existed in the config
// tree (even if its value is nil).
//
// Adapter packages use [CustomContext] to bridge framework validation rules
// while keeping the core package free of framework dependencies.
type CustomContextFunc func(ctx context.Context, attribute string, present bool, value any) error

// NamedRuleError may be implemented by an error returned from a [CustomFunc]
// or [CustomContextFunc] to identify the canonical Laravel rule name (such as
// "required", "url", or "min") for custom message lookup in [Rule.Messages].
type NamedRuleError interface {
	error
	RuleName() string
}

type checkKind uint8

const (
	kindInvalid checkKind = iota
	kindRequired
	kindNullable
	kindString
	kindBoolean
	kindInteger
	kindNumeric
	kindArray
	kindURL
	kindEmail
	kindIn
	kindNotIn
	kindMin
	kindMax
	kindBetween
	kindSize
	kindStartsWith
	kindEndsWith
	kindTimezone
	kindIP
	kindIPv4
	kindIPv6
	kindJSON
	kindUUID
	kindAlpha
	kindAlphaNum
	kindAlphaDash
	kindPresent
	kindFilled
	kindAccepted
	kindProhibited
	kindCustom
)

// Check is a single validation check attached to a [Rule]. Build checks with
// the package constructors (such as [Required], [URL], [Between], [Custom]) or
// parse Laravel rule strings with [ParseRule].
//
// Check values are immutable and safe to share across rules and goroutines.
type Check struct {
	name     string
	kind     checkKind
	implicit bool
	nullable bool
	numeric  bool
	list     []string
	numA     float64
	numB     float64
	customFn CustomContextFunc
}

// Name returns the canonical Laravel rule name used for custom message lookup
// (such as "required", "url", "between", or a custom rule name).
func (c Check) Name() string {
	return c.name
}

// String returns the canonical rule name. It never prints configuration values.
func (c Check) String() string {
	return c.name
}

// GoString returns a Go-syntax summary naming only the rule.
func (c Check) GoString() string {
	return fmt.Sprintf("configvalidator.Check{%q}", c.name)
}

// IsImplicit reports whether c runs even when a field is missing, null, or
// empty.
func (c Check) IsImplicit() bool {
	return c.implicit
}

// IsNullable reports whether c marks the field as nullable, skipping subsequent
// non-implicit rules when the value is absent or nil.
func (c Check) IsNullable() bool {
	return c.nullable
}

// IsNumeric reports whether c marks the field as numeric so size checks
// ([Min], [Max], [Between], [Size]) measure numeric strings by value rather
// than character length.
func (c Check) IsNumeric() bool {
	return c.numeric
}

// Required requires the field to be present and non-empty. Missing keys, nil,
// whitespace-only strings, and empty slices or maps fail. Zero numbers and
// false booleans pass.
//
// PHP equivalent: "required".
func Required() Check {
	return Check{name: "required", kind: kindRequired, implicit: true}
}

// Nullable allows the field to be missing or nil. When the value is missing or
// nil, subsequent non-implicit checks on the same [Rule] are skipped.
//
// PHP equivalent: "nullable".
func Nullable() Check {
	return Check{name: "nullable", kind: kindNullable, nullable: true}
}

// String requires the field value to be a string.
//
// PHP equivalent: "string".
func String() Check {
	return Check{name: "string", kind: kindString}
}

// Boolean requires the field value to be a boolean (true or false), 0, 1, "0",
// or "1".
//
// PHP equivalent: "boolean".
func Boolean() Check {
	return Check{name: "boolean", kind: kindBoolean}
}

// Integer requires the field value to be an integer or a base-10 integer string
// fitting in int64.
//
// PHP equivalent: "integer".
func Integer() Check {
	return Check{name: "integer", kind: kindInteger, numeric: true}
}

// Numeric requires the field value to be a finite number or a numeric string.
// Non-finite values (NaN, +Inf, -Inf) fail.
//
// PHP equivalent: "numeric".
func Numeric() Check {
	return Check{name: "numeric", kind: kindNumeric, numeric: true}
}

// Array requires the field value to be a slice, array, or map.
//
// PHP equivalent: "array".
func Array() Check {
	return Check{name: "array", kind: kindArray}
}

// URL requires the field value to be a valid http, https, ftp, or ftps URL with
// a non-empty host.
//
// PHP equivalent: "url".
func URL() Check {
	return Check{name: "url", kind: kindURL}
}

// Email requires the field value to be a valid email address.
//
// PHP equivalent: "email".
func Email() Check {
	return Check{name: "email", kind: kindEmail}
}

// In requires the field's scalar string representation to equal one of values.
//
// PHP equivalent: "in:a,b,...".
func In(values ...string) Check {
	return Check{name: "in", kind: kindIn, list: slices.Clone(values)}
}

// NotIn requires the field's scalar string representation not to equal any of
// values.
//
// PHP equivalent: "not_in:a,b,...".
func NotIn(values ...string) Check {
	return Check{name: "not_in", kind: kindNotIn, list: slices.Clone(values)}
}

// Min requires the field's numeric value, Unicode character length, or
// collection length to be at least n. Non-finite bounds fail closed.
//
// PHP equivalent: "min:n".
func Min(n float64) Check {
	return Check{name: "min", kind: kindMin, numA: n}
}

// Max requires the field's numeric value, Unicode character length, or
// collection length to be at most n. Non-finite bounds fail closed.
//
// PHP equivalent: "max:n".
func Max(n float64) Check {
	return Check{name: "max", kind: kindMax, numA: n}
}

// Between requires the field's numeric value, Unicode character length, or
// collection length to lie between lo and hi, inclusive. Non-finite bounds fail
// closed.
//
// PHP equivalent: "between:lo,hi".
func Between(lo, hi float64) Check {
	return Check{name: "between", kind: kindBetween, numA: lo, numB: hi}
}

// Size requires the field's numeric value, Unicode character length, or
// collection length to equal expected. Non-finite bounds fail closed.
//
// PHP equivalent: "size:n".
func Size(expected float64) Check {
	return Check{name: "size", kind: kindSize, numA: expected}
}

// StartsWith requires the field to be a string starting with one of prefixes.
//
// PHP equivalent: "starts_with:a,b,...".
func StartsWith(prefixes ...string) Check {
	return Check{name: "starts_with", kind: kindStartsWith, list: slices.Clone(prefixes)}
}

// EndsWith requires the field to be a string ending with one of suffixes.
//
// PHP equivalent: "ends_with:a,b,...".
func EndsWith(suffixes ...string) Check {
	return Check{name: "ends_with", kind: kindEndsWith, list: slices.Clone(suffixes)}
}

// Timezone requires the field to be a valid IANA timezone name (such as "UTC"
// or "Europe/Brussels"). Empty strings and "Local" fail.
//
// PHP equivalent: "timezone".
func Timezone() Check {
	return Check{name: "timezone", kind: kindTimezone}
}

// IP requires the field to be a valid IPv4 or IPv6 address without a zone
// identifier.
//
// PHP equivalent: "ip".
func IP() Check {
	return Check{name: "ip", kind: kindIP}
}

// IPv4 requires the field to be a valid IPv4 address.
//
// PHP equivalent: "ipv4".
func IPv4() Check {
	return Check{name: "ipv4", kind: kindIPv4}
}

// IPv6 requires the field to be a valid IPv6 address without a zone identifier.
//
// PHP equivalent: "ipv6".
func IPv6() Check {
	return Check{name: "ipv6", kind: kindIPv6}
}

// JSON requires the field to be a valid JSON string.
//
// PHP equivalent: "json".
func JSON() Check {
	return Check{name: "json", kind: kindJSON}
}

// UUID requires the field to be a 36-character hyphenated hexadecimal UUID.
//
// PHP equivalent: "uuid".
func UUID() Check {
	return Check{name: "uuid", kind: kindUUID}
}

// Alpha requires the field to be a non-empty string containing only letters.
//
// PHP equivalent: "alpha".
func Alpha() Check {
	return Check{name: "alpha", kind: kindAlpha}
}

// AlphaNum requires the field to be a non-empty string containing only letters
// and digits.
//
// PHP equivalent: "alpha_num".
func AlphaNum() Check {
	return Check{name: "alpha_num", kind: kindAlphaNum}
}

// AlphaDash requires the field to be a non-empty string containing only
// letters, digits, hyphens, and underscores.
//
// PHP equivalent: "alpha_dash".
func AlphaDash() Check {
	return Check{name: "alpha_dash", kind: kindAlphaDash}
}

// Present requires the config key to exist in the configuration tree, even if
// its value is nil or empty.
//
// PHP equivalent: "present".
func Present() Check {
	return Check{name: "present", kind: kindPresent, implicit: true}
}

// Filled requires that when the config key is present, its value is non-empty.
//
// PHP equivalent: "filled".
func Filled() Check {
	return Check{name: "filled", kind: kindFilled, implicit: true}
}

// Accepted requires the field value to be "yes", "on", "1", 1, true, or "true".
//
// PHP equivalent: "accepted".
func Accepted() Check {
	return Check{name: "accepted", kind: kindAccepted, implicit: true}
}

// Prohibited requires the field to be absent or empty.
//
// PHP equivalent: "prohibited".
func Prohibited() Check {
	return Check{name: "prohibited", kind: kindProhibited, implicit: true}
}

// Custom builds a custom validation check from fn. name identifies the rule for
// custom message lookup (defaulting to "custom" when empty).
//
// PHP equivalent: passing a Closure in Rule::rules([...]).
func Custom(name string, fn CustomFunc) Check {
	if name == "" {
		name = "custom"
	}
	var wrapped CustomContextFunc
	if fn != nil {
		wrapped = func(_ context.Context, attribute string, _ bool, value any) error {
			return fn(attribute, value)
		}
	}
	return Check{
		name:     name,
		kind:     kindCustom,
		implicit: true,
		customFn: wrapped,
	}
}

// CustomContext builds a context-aware custom validation check with explicit
// implicit semantics. Adapter packages use this to wrap framework validation
// rules (such as go.laravel.com/validation.Rule) cleanly.
func CustomContext(name string, implicit bool, fn CustomContextFunc) Check {
	if name == "" {
		name = "custom"
	}
	return Check{
		name:     name,
		kind:     kindCustom,
		implicit: implicit,
		customFn: fn,
	}
}

// CustomContextNumeric is like [CustomContext] with numeric field semantics so
// sibling [Min], [Max], [Between], and [Size] checks treat numeric strings as
// numbers.
func CustomContextNumeric(name string, implicit bool, numeric bool, fn CustomContextFunc) Check {
	c := CustomContext(name, implicit, fn)
	c.numeric = numeric
	return c
}

// ParseRule parses a Laravel-style validation rule string such as "required",
// "in:local,production", or "between:1,65535".
//
// Returns a [*RuleSpecError] wrapping [ErrInvalidRuleSpec] when the rule name
// is unsupported or its parameters are missing or invalid.
func ParseRule(spec string) (Check, error) {
	trimmed := strings.TrimSpace(spec)
	name, rawArgs, hasArgs := strings.Cut(trimmed, ":")
	name = strings.TrimSpace(name)

	noArgs := func(c Check) (Check, error) {
		if hasArgs {
			return Check{}, &RuleSpecError{
				Rule:   trimmed,
				Reason: fmt.Sprintf("rule %q does not accept parameters", name),
			}
		}
		return c, nil
	}

	switch name {
	case "required":
		return noArgs(Required())
	case "nullable":
		return noArgs(Nullable())
	case "string":
		return noArgs(String())
	case "boolean", "bool":
		return noArgs(Boolean())
	case "integer", "int":
		return noArgs(Integer())
	case "numeric":
		return noArgs(Numeric())
	case "array":
		return noArgs(Array())
	case "url":
		return noArgs(URL())
	case "email":
		return noArgs(Email())
	case "timezone":
		return noArgs(Timezone())
	case "ip":
		return noArgs(IP())
	case "ipv4":
		return noArgs(IPv4())
	case "ipv6":
		return noArgs(IPv6())
	case "json":
		return noArgs(JSON())
	case "uuid":
		return noArgs(UUID())
	case "alpha":
		return noArgs(Alpha())
	case "alpha_num":
		return noArgs(AlphaNum())
	case "alpha_dash":
		return noArgs(AlphaDash())
	case "present":
		return noArgs(Present())
	case "filled":
		return noArgs(Filled())
	case "accepted":
		return noArgs(Accepted())
	case "prohibited":
		return noArgs(Prohibited())
	case "in":
		items, err := parseListArg(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return In(items...), nil
	case "not_in":
		items, err := parseListArg(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return NotIn(items...), nil
	case "starts_with":
		items, err := parseListArg(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return StartsWith(items...), nil
	case "ends_with":
		items, err := parseListArg(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return EndsWith(items...), nil
	case "min":
		v, err := parseFiniteFloat(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return Min(v), nil
	case "max":
		v, err := parseFiniteFloat(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return Max(v), nil
	case "size":
		v, err := parseFiniteFloat(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		return Size(v), nil
	case "between":
		parts, err := parseListArg(trimmed, rawArgs, hasArgs)
		if err != nil {
			return Check{}, err
		}
		if len(parts) != 2 {
			return Check{}, &RuleSpecError{
				Rule:   trimmed,
				Reason: "between requires exactly two numeric bounds",
			}
		}
		lo, err := parseFiniteFloat(trimmed, parts[0], true)
		if err != nil {
			return Check{}, err
		}
		hi, err := parseFiniteFloat(trimmed, parts[1], true)
		if err != nil {
			return Check{}, err
		}
		return Between(lo, hi), nil
	default:
		return Check{}, &RuleSpecError{
			Rule:   trimmed,
			Reason: fmt.Sprintf("unsupported rule %q", name),
		}
	}
}

func parseListArg(rule, raw string, hasArgs bool) ([]string, error) {
	if !hasArgs {
		return nil, &RuleSpecError{Rule: rule, Reason: "missing argument list"}
	}
	var items []string
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			items = append(items, part)
		}
	}
	if len(items) == 0 {
		return nil, &RuleSpecError{Rule: rule, Reason: "argument list must not be empty"}
	}
	return items, nil
}

func parseFiniteFloat(rule, raw string, hasArgs bool) (float64, error) {
	if !hasArgs {
		return 0, &RuleSpecError{Rule: rule, Reason: "missing numeric argument"}
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0, &RuleSpecError{Rule: rule, Reason: "invalid numeric argument"}
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, &RuleSpecError{Rule: rule, Reason: "numeric argument must be finite"}
	}
	return val, nil
}

// evaluate runs c against a single field. It returns ("", "", true) on pass or
// (defaultMessage, failedRuleName, false) on failure. Built-in messages never
// include raw configuration values, and custom rule messages are redacted if
// they leak any leaf of value.
func (c Check) evaluate(ctx context.Context, attribute string, present bool, value any, isNumericField bool) (string, string, bool) {
	fail := func(msg string) (string, string, bool) {
		return msg, c.name, false
	}

	switch c.kind {
	case kindNullable:
		return "", "", true
	case kindRequired:
		if isEmptyValue(value) {
			return fail(fmt.Sprintf("The %s field is required.", attribute))
		}
		return "", "", true
	case kindPresent:
		if !present {
			return fail(fmt.Sprintf("The %s field must be present.", attribute))
		}
		return "", "", true
	case kindFilled:
		if present && isEmptyValue(value) {
			return fail(fmt.Sprintf("The %s field must have a value.", attribute))
		}
		return "", "", true
	case kindProhibited:
		if !isEmptyValue(value) {
			return fail(fmt.Sprintf("The %s field is prohibited.", attribute))
		}
		return "", "", true
	case kindString:
		if _, ok := asStringStrict(value); ok {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a string.", attribute))
	case kindBoolean:
		if isBooleanValue(value) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be true or false.", attribute))
	case kindInteger:
		if isIntegerValue(value) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be an integer.", attribute))
	case kindNumeric:
		if _, ok := parseNumericValue(value); ok {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a number.", attribute))
	case kindArray:
		if isArrayOrMapValue(value) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be an array.", attribute))
	case kindURL:
		if s, ok := asStringStrict(value); ok && isValidURL(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid URL.", attribute))
	case kindEmail:
		if s, ok := asStringStrict(value); ok && isValidEmail(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid email address.", attribute))
	case kindIn:
		if s, ok := scalarAsString(value); ok && slices.Contains(c.list, s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The selected %s is invalid.", attribute))
	case kindNotIn:
		if s, ok := scalarAsString(value); ok && slices.Contains(c.list, s) {
			return fail(fmt.Sprintf("The selected %s is invalid.", attribute))
		}
		return "", "", true
	case kindMin:
		size, ok := measureValue(value, isNumericField)
		if !ok || !isFinite(size) || !isFinite(c.numA) || size < c.numA {
			return fail(formatMinMessage(attribute, value, isNumericField, c.numA))
		}
		return "", "", true
	case kindMax:
		size, ok := measureValue(value, isNumericField)
		if !ok || !isFinite(size) || !isFinite(c.numA) || size > c.numA {
			return fail(formatMaxMessage(attribute, value, isNumericField, c.numA))
		}
		return "", "", true
	case kindBetween:
		size, ok := measureValue(value, isNumericField)
		if !ok || !isFinite(size) || !isFinite(c.numA) || !isFinite(c.numB) || size < c.numA || size > c.numB {
			return fail(formatBetweenMessage(attribute, value, isNumericField, c.numA, c.numB))
		}
		return "", "", true
	case kindSize:
		size, ok := measureValue(value, isNumericField)
		if !ok || !isFinite(size) || !isFinite(c.numA) || math.Abs(size-c.numA) > 1e-12 {
			return fail(formatSizeMessage(attribute, value, isNumericField, c.numA))
		}
		return "", "", true
	case kindStartsWith:
		if s, ok := asStringStrict(value); ok {
			for _, p := range c.list {
				if strings.HasPrefix(s, p) {
					return "", "", true
				}
			}
		}
		return fail(fmt.Sprintf("The %s field must start with one of the following: %s.", attribute, strings.Join(c.list, ", ")))
	case kindEndsWith:
		if s, ok := asStringStrict(value); ok {
			for _, sfx := range c.list {
				if strings.HasSuffix(s, sfx) {
					return "", "", true
				}
			}
		}
		return fail(fmt.Sprintf("The %s field must end with one of the following: %s.", attribute, strings.Join(c.list, ", ")))
	case kindTimezone:
		if s, ok := asStringStrict(value); ok && isValidTimezone(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid timezone.", attribute))
	case kindIP:
		if s, ok := asStringStrict(value); ok && isValidIP(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid IP address.", attribute))
	case kindIPv4:
		if s, ok := asStringStrict(value); ok && isValidIPv4(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid IPv4 address.", attribute))
	case kindIPv6:
		if s, ok := asStringStrict(value); ok && isValidIPv6(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid IPv6 address.", attribute))
	case kindJSON:
		if s, ok := asStringStrict(value); ok && json.Valid([]byte(s)) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid JSON string.", attribute))
	case kindUUID:
		if s, ok := asStringStrict(value); ok && isValidUUID(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be a valid UUID.", attribute))
	case kindAlpha:
		if s, ok := asStringStrict(value); ok && isAlphaString(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must only contain letters.", attribute))
	case kindAlphaNum:
		if s, ok := asStringStrict(value); ok && isAlphaNumString(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must only contain letters and numbers.", attribute))
	case kindAlphaDash:
		if s, ok := asStringStrict(value); ok && isAlphaDashString(s) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must only contain letters, numbers, dashes, and underscores.", attribute))
	case kindAccepted:
		if isAcceptedValue(value) {
			return "", "", true
		}
		return fail(fmt.Sprintf("The %s field must be accepted.", attribute))
	case kindCustom:
		if c.customFn == nil {
			return fail(fmt.Sprintf("The %s field failed validation.", attribute))
		}
		err := c.customFn(ctx, attribute, present, value)
		if err == nil {
			return "", "", true
		}
		ruleName := c.name
		var named NamedRuleError
		if errors.As(err, &named) && named.RuleName() != "" {
			ruleName = named.RuleName()
		}
		msg := err.Error()
		if containsAnyLeafValue(value, msg) {
			return fmt.Sprintf("The %s field failed validation.", attribute), ruleName, false
		}
		return msg, ruleName, false
	default:
		return fail(fmt.Sprintf("The %s field failed validation.", attribute))
	}
}

func formatMinMessage(attribute string, value any, isNumericField bool, min float64) string {
	n := fmtNum(min)
	if _, ok := asStringStrict(value); ok && !isNumericField {
		return fmt.Sprintf("The %s field must be at least %s characters.", attribute, n)
	}
	if isArrayOrMapValue(value) {
		return fmt.Sprintf("The %s field must have at least %s items.", attribute, n)
	}
	return fmt.Sprintf("The %s field must be at least %s.", attribute, n)
}

func formatMaxMessage(attribute string, value any, isNumericField bool, max float64) string {
	n := fmtNum(max)
	if _, ok := asStringStrict(value); ok && !isNumericField {
		return fmt.Sprintf("The %s field must not be greater than %s characters.", attribute, n)
	}
	if isArrayOrMapValue(value) {
		return fmt.Sprintf("The %s field must not have more than %s items.", attribute, n)
	}
	return fmt.Sprintf("The %s field must not be greater than %s.", attribute, n)
}

func formatBetweenMessage(attribute string, value any, isNumericField bool, lo, hi float64) string {
	a, b := fmtNum(lo), fmtNum(hi)
	if _, ok := asStringStrict(value); ok && !isNumericField {
		return fmt.Sprintf("The %s field must be between %s and %s characters.", attribute, a, b)
	}
	if isArrayOrMapValue(value) {
		return fmt.Sprintf("The %s field must have between %s and %s items.", attribute, a, b)
	}
	return fmt.Sprintf("The %s field must be between %s and %s.", attribute, a, b)
}

func formatSizeMessage(attribute string, value any, isNumericField bool, expected float64) string {
	n := fmtNum(expected)
	if _, ok := asStringStrict(value); ok && !isNumericField {
		return fmt.Sprintf("The %s field must be %s characters.", attribute, n)
	}
	if isArrayOrMapValue(value) {
		return fmt.Sprintf("The %s field must contain %s items.", attribute, n)
	}
	return fmt.Sprintf("The %s field must be %s.", attribute, n)
}

func fmtNum(n float64) string {
	if isFinite(n) && math.Trunc(n) == n {
		return strconv.FormatFloat(n, 'f', 0, 64)
	}
	return strconv.FormatFloat(n, 'g', -1, 64)
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isEmptyValue(value any) bool {
	if value == nil {
		return true
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) == ""
	case json.Number:
		return strings.TrimSpace(v.String()) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return false
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.String:
		return strings.TrimSpace(rv.String()) == ""
	case reflect.Slice, reflect.Map, reflect.Array:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

func asStringStrict(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	if _, isNum := value.(json.Number); isNum {
		return "", false
	}
	if s, ok := value.(string); ok {
		return s, true
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.String {
		return rv.String(), true
	}
	return "", false
}

func isBooleanValue(value any) bool {
	if value == nil {
		return false
	}
	switch v := value.(type) {
	case bool:
		return true
	case int:
		return v == 0 || v == 1
	case int8:
		return v == 0 || v == 1
	case int16:
		return v == 0 || v == 1
	case int32:
		return v == 0 || v == 1
	case int64:
		return v == 0 || v == 1
	case uint:
		return v == 0 || v == 1
	case uint8:
		return v == 0 || v == 1
	case uint16:
		return v == 0 || v == 1
	case uint32:
		return v == 0 || v == 1
	case uint64:
		return v == 0 || v == 1
	case float32:
		return v == 0 || v == 1
	case float64:
		return v == 0 || v == 1
	case json.Number:
		return v == "0" || v == "1"
	case string:
		return v == "0" || v == "1"
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Bool:
		return true
	case reflect.String:
		s := rv.String()
		return s == "0" || s == "1"
	}
	return false
}

func isIntegerValue(value any) bool {
	if value == nil {
		return false
	}
	switch v := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float32:
		f := float64(v)
		return isFinite(f) && math.Trunc(f) == f && f >= math.MinInt64 && f < 9223372036854775808.0
	case float64:
		return isFinite(v) && math.Trunc(v) == v && v >= math.MinInt64 && v < 9223372036854775808.0
	case json.Number:
		return isBase10IntString(v.String())
	case string:
		return isBase10IntString(v)
	}
	rv := reflect.ValueOf(value)
	switch {
	case rv.CanInt(), rv.CanUint():
		return true
	case rv.CanFloat():
		f := rv.Float()
		return isFinite(f) && math.Trunc(f) == f && f >= math.MinInt64 && f < 9223372036854775808.0
	case rv.Kind() == reflect.String:
		return isBase10IntString(rv.String())
	}
	return false
}

func isBase10IntString(s string) bool {
	if s == "" {
		return false
	}
	// Reject leading zeros on multi-digit integers (e.g. "042", "-042") matching
	// PHP's FILTER_VALIDATE_INT and Laravel's integer rule.
	digits := s
	if digits[0] == '-' || digits[0] == '+' {
		if digits[0] == '+' {
			return false
		}
		digits = digits[1:]
	}
	if len(digits) == 0 || (len(digits) > 1 && digits[0] == '0') {
		return false
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

func parseNumericValue(value any) (float64, bool) {
	if value == nil {
		return 0, false
	}
	switch v := value.(type) {
	case int:
		return float64(v), true
	case int8:
		return float64(v), true
	case int16:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint8:
		return float64(v), true
	case uint16:
		return float64(v), true
	case uint32:
		return float64(v), true
	case uint64:
		return float64(v), true
	case float32:
		f := float64(v)
		return f, isFinite(f)
	case float64:
		return v, isFinite(v)
	case json.Number:
		return parseStrictFiniteFloatString(v.String())
	case string:
		return parseStrictFiniteFloatString(v)
	}
	rv := reflect.ValueOf(value)
	switch {
	case rv.CanInt():
		return float64(rv.Int()), true
	case rv.CanUint():
		return float64(rv.Uint()), true
	case rv.CanFloat():
		f := rv.Float()
		return f, isFinite(f)
	case rv.Kind() == reflect.String:
		return parseStrictFiniteFloatString(rv.String())
	}
	return 0, false
}

func parseStrictFiniteFloatString(s string) (float64, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || strings.ContainsAny(trimmed, "_xXpP") {
		return 0, false
	}
	f, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || !isFinite(f) {
		return 0, false
	}
	return f, true
}

func isArrayOrMapValue(value any) bool {
	if value == nil {
		return false
	}
	switch value.(type) {
	case []any, map[string]any:
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map:
		return !rv.IsNil()
	case reflect.Array:
		return true
	}
	return false
}

func scalarAsString(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case bool:
		return strconv.FormatBool(v), true
	case int:
		return strconv.FormatInt(int64(v), 10), true
	case int8:
		return strconv.FormatInt(int64(v), 10), true
	case int16:
		return strconv.FormatInt(int64(v), 10), true
	case int32:
		return strconv.FormatInt(int64(v), 10), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case uint:
		return strconv.FormatUint(uint64(v), 10), true
	case uint8:
		return strconv.FormatUint(uint64(v), 10), true
	case uint16:
		return strconv.FormatUint(uint64(v), 10), true
	case uint32:
		return strconv.FormatUint(uint64(v), 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case float32:
		f := float64(v)
		if !isFinite(f) {
			return "", false
		}
		return strconv.FormatFloat(f, 'f', -1, 32), true
	case float64:
		if !isFinite(v) {
			return "", false
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	}
	rv := reflect.ValueOf(value)
	switch {
	case rv.Kind() == reflect.String:
		return rv.String(), true
	case rv.Kind() == reflect.Bool:
		return strconv.FormatBool(rv.Bool()), true
	case rv.CanInt():
		return strconv.FormatInt(rv.Int(), 10), true
	case rv.CanUint():
		return strconv.FormatUint(rv.Uint(), 10), true
	case rv.CanFloat():
		f := rv.Float()
		if !isFinite(f) {
			return "", false
		}
		return strconv.FormatFloat(f, 'f', -1, rv.Type().Bits()), true
	}
	return "", false
}

func measureValue(value any, isNumericField bool) (float64, bool) {
	if value == nil {
		return 0, false
	}
	if s, ok := asStringStrict(value); ok {
		if isNumericField {
			return parseStrictFiniteFloatString(s)
		}
		return float64(utf8.RuneCountInString(s)), true
	}
	if f, ok := parseNumericValue(value); ok {
		return f, true
	}
	if isArrayOrMapValue(value) {
		return float64(reflect.ValueOf(value).Len()), true
	}
	return 0, false
}

func isValidURL(s string) bool {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	u, err := url.ParseRequestURI(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ftp", "ftps":
	default:
		return false
	}
	if u.Host == "" || u.Hostname() == "" {
		return false
	}
	if port := u.Port(); port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	return true
}

func isValidEmail(s string) bool {
	if len(s) == 0 || len(s) > 254 {
		return false
	}
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || strings.Contains(domain, "@") {
		return false
	}
	if len(local) == 0 || len(local) > 64 || len(domain) == 0 {
		return false
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	return true
}

func isValidTimezone(s string) bool {
	if s == "" || s == "Local" {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

func isValidIP(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Zone() == ""
}

func isValidIPv4(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is4() && addr.Zone() == ""
}

func isValidIPv6(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is6() && addr.Zone() == ""
}

func isValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := range len(s) {
		b := s[i]
		switch i {
		case 8, 13, 18, 23:
			if b != '-' {
				return false
			}
		default:
			if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
				return false
			}
		}
	}
	return true
}

func isAlphaString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

func isAlphaNumString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func isAlphaDashString(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func isAcceptedValue(value any) bool {
	if value == nil {
		return false
	}
	switch v := value.(type) {
	case bool:
		return v
	case int:
		return v == 1
	case int8:
		return v == 1
	case int16:
		return v == 1
	case int32:
		return v == 1
	case int64:
		return v == 1
	case uint:
		return v == 1
	case uint8:
		return v == 1
	case uint16:
		return v == 1
	case uint32:
		return v == 1
	case uint64:
		return v == 1
	case float32:
		return v == 1
	case float64:
		return v == 1
	case json.Number:
		return v == "1"
	case string:
		return v == "yes" || v == "on" || v == "1" || v == "true"
	}
	return false
}

const maxLeafWalkDepth = 32

// containsAnyLeafValue reports whether haystack embeds any raw leaf of value,
// preventing leaky custom rules from exposing configuration secrets.
func containsAnyLeafValue(value any, haystack string) bool {
	return containsAnyLeafValueDepth(value, haystack, 0)
}

func containsAnyLeafValueDepth(value any, haystack string, depth int) bool {
	if haystack == "" || depth > maxLeafWalkDepth {
		return false
	}
	if value == nil {
		return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
	}
	switch v := value.(type) {
	case string:
		if v != "" && strings.Contains(haystack, v) {
			return true
		}
		trimmed := strings.TrimSpace(v)
		return trimmed != "" && strings.Contains(haystack, trimmed)
	case []byte:
		s := string(v)
		if s != "" && strings.Contains(haystack, s) {
			return true
		}
		trimmed := strings.TrimSpace(s)
		return trimmed != "" && strings.Contains(haystack, trimmed)
	case json.Number:
		s := v.String()
		return s != "" && strings.Contains(haystack, s)
	case bool:
		return strings.Contains(haystack, strconv.FormatBool(v))
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		if s, ok := scalarAsString(v); ok && s != "" {
			return strings.Contains(haystack, s)
		}
		return false
	case []any:
		for _, item := range v {
			if containsAnyLeafValueDepth(item, haystack, depth+1) {
				return true
			}
		}
		return false
	case map[string]any:
		for _, elem := range v {
			if containsAnyLeafValueDepth(elem, haystack, depth+1) {
				return true
			}
		}
		return false
	}
	if stringer, ok := value.(fmt.Stringer); ok {
		s := stringer.String()
		if s != "" && strings.Contains(haystack, s) {
			return true
		}
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.String:
		s := rv.String()
		if s != "" && strings.Contains(haystack, s) {
			return true
		}
		trimmed := strings.TrimSpace(s)
		return trimmed != "" && strings.Contains(haystack, trimmed)
	case reflect.Bool:
		return strings.Contains(haystack, strconv.FormatBool(rv.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		if s, ok := scalarAsString(value); ok && s != "" {
			return strings.Contains(haystack, s)
		}
		return false
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 && rv.Kind() == reflect.Slice {
			s := string(rv.Bytes())
			return s != "" && strings.Contains(haystack, s)
		}
		for i := range rv.Len() {
			if containsAnyLeafValueDepth(rv.Index(i).Interface(), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Map:
		iter := rv.MapRange()
		for iter.Next() {
			if containsAnyLeafValueDepth(iter.Value().Interface(), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Struct:
		for i := range rv.NumField() {
			field := rv.Field(i)
			if !field.CanInterface() {
				continue
			}
			if containsAnyLeafValueDepth(field.Interface(), haystack, depth+1) {
				return true
			}
		}
		return false
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return strings.Contains(haystack, "null") || strings.Contains(haystack, "<nil>")
		}
		return containsAnyLeafValueDepth(rv.Elem().Interface(), haystack, depth+1)
	}
	return false
}
