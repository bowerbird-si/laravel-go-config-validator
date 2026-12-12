package configvalidator

import (
	"errors"
	"fmt"
	"slices"
)

var (
	// ErrInvalidConfigValue reports that one or more configuration values failed
	// validation.
	//
	// PHP equivalent: AshAllenDesign\ConfigValidator\Exceptions\InvalidConfigValueException.
	ErrInvalidConfigValue = errors.New("configvalidator: invalid config value")

	// ErrNoRulesetsFound reports that no validation rulesets were registered or
	// matched the requested sections.
	//
	// PHP equivalent: AshAllenDesign\ConfigValidator\Exceptions\NoValidationFilesFoundException.
	ErrNoRulesetsFound = errors.New("configvalidator: no config validation rulesets were found")

	// ErrUnknownSection reports that a requested config section has no registered
	// validation ruleset.
	//
	// PHP equivalent: AshAllenDesign\ConfigValidator\Exceptions\NoValidationFilesFoundException
	// and DirectoryNotFoundException.
	ErrUnknownSection = errors.New("configvalidator: unknown config validation section")

	// ErrInvalidRuleSpec reports that a string-encoded validation rule could not
	// be parsed.
	ErrInvalidRuleSpec = errors.New("configvalidator: invalid validation rule specification")

	// ErrSerialization reports that a typed configuration struct could not be
	// converted to a config map for rule evaluation.
	ErrSerialization = errors.New("configvalidator: failed to serialize configuration section")
)

// InvalidConfigError is returned when configuration validation fails and
// [Validator.ThrowOnFailure] is enabled (the default).
//
// Error returns [InvalidConfigError.FirstMessage], matching PHP's
// InvalidConfigValueException::getMessage(). Errors never embeds raw
// configuration values.
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Exceptions\InvalidConfigValueException.
type InvalidConfigError struct {
	// FirstMessage is the first validation failure message encountered in
	// deterministic section and rule order.
	FirstMessage string
	// Errors maps each failing dotted config key (such as "app.url") to its
	// validation failure messages.
	Errors map[string][]string
}

// Error returns the first validation failure message.
func (e *InvalidConfigError) Error() string {
	if e == nil || e.FirstMessage == "" {
		return ErrInvalidConfigValue.Error()
	}
	return e.FirstMessage
}

// Unwrap returns [ErrInvalidConfigValue] so callers can match with [errors.Is].
func (e *InvalidConfigError) Unwrap() error {
	return ErrInvalidConfigValue
}

// Keys returns the failing dotted configuration keys in sorted order.
func (e *InvalidConfigError) Keys() []string {
	if e == nil || len(e.Errors) == 0 {
		return nil
	}
	keys := make([]string, 0, len(e.Errors))
	for k := range e.Errors {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// UnknownSectionError is returned when [Validator.Run] is asked to validate a
// section name that has no registered ruleset.
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Exceptions\NoValidationFilesFoundException.
type UnknownSectionError struct {
	// Section is the requested configuration section name.
	Section string
}

// Error returns a diagnostic message naming the missing section.
func (e *UnknownSectionError) Error() string {
	if e == nil {
		return ErrUnknownSection.Error()
	}
	return fmt.Sprintf("No config validation ruleset found for section %q.", e.Section)
}

// Unwrap returns [ErrUnknownSection] so callers can match with [errors.Is].
func (e *UnknownSectionError) Unwrap() error {
	return ErrUnknownSection
}

// RuleSpecError is returned when [ParseRule] or [Rule.RuleStrings] receives an
// unknown rule name or invalid rule parameters.
type RuleSpecError struct {
	// Rule is the rule specification string that failed to parse.
	Rule string
	// Reason describes why the rule specification is invalid.
	Reason string
}

// Error returns a diagnostic message describing the invalid rule specification.
func (e *RuleSpecError) Error() string {
	if e == nil {
		return ErrInvalidRuleSpec.Error()
	}
	return fmt.Sprintf("invalid validation rule specification %q: %s", e.Rule, e.Reason)
}

// Unwrap returns [ErrInvalidRuleSpec] so callers can match with [errors.Is].
func (e *RuleSpecError) Unwrap() error {
	return ErrInvalidRuleSpec
}

// SerializationError is returned when [Validator.ValidateStruct] fails to
// convert a typed Go configuration struct for rule evaluation.
//
// The underlying serializer diagnostic is intentionally omitted so custom
// marshalers cannot leak raw configuration values into error output.
type SerializationError struct {
	// Section is the configuration section name being serialized.
	Section string
}

// Error returns a safe diagnostic naming only the configuration section.
func (e *SerializationError) Error() string {
	if e == nil {
		return ErrSerialization.Error()
	}
	return fmt.Sprintf("failed to serialize configuration section %q", e.Section)
}

// Unwrap returns [ErrSerialization] so callers can match with [errors.Is].
func (e *SerializationError) Unwrap() error {
	return ErrSerialization
}
