package configvalidator

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	// EnvProduction is the production environment name ("production").
	//
	// PHP equivalent: Rule::ENV_PRODUCTION.
	EnvProduction = "production"

	// EnvLocal is the local development environment name ("local").
	//
	// PHP equivalent: Rule::ENV_LOCAL.
	EnvLocal = "local"

	// EnvTesting is the automated testing environment name ("testing").
	//
	// PHP equivalent: Rule::ENV_TESTING.
	EnvTesting = "testing"
)

// Rule defines the validation checks, custom error messages, and environment
// scope for a single configuration field within a section.
//
// Rule is an immutable value builder: every chaining method returns a fresh
// copy with cloned slices and maps, so a Rule value can be shared safely across
// applications and concurrent goroutines.
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Services\Rule.
type Rule struct {
	fieldName    string
	rules        []Check
	messages     map[string]string
	environments []string
}

// Make creates a new [Rule] for fieldName (relative to its section, such as
// "url" or "maintenance.driver").
//
// PHP equivalent: Rule::make($fieldName).
func Make(fieldName string) Rule {
	return Rule{fieldName: fieldName}
}

// Rules returns a copy of r with checks appended to any previously added
// checks.
//
// PHP equivalent: Rule::rules(array $rules).
func (r Rule) Rules(checks ...Check) Rule {
	next := r.clone()
	next.rules = append(next.rules, checks...)
	return next
}

// RuleStrings parses each Laravel-style rule specification string (such as
// "required", "url", or "between:1,65535") and returns a copy of r with the
// parsed checks appended.
//
// PHP equivalent: passing string rules to Rule::rules(array $rules).
func (r Rule) RuleStrings(specs ...string) (Rule, error) {
	parsed := make([]Check, 0, len(specs))
	for _, spec := range specs {
		c, err := ParseRule(spec)
		if err != nil {
			return Rule{}, err
		}
		parsed = append(parsed, c)
	}
	return r.Rules(parsed...), nil
}

// Custom returns a copy of r with a custom closure validation check appended.
//
// PHP equivalent: passing a Closure in Rule::rules([...]).
func (r Rule) Custom(name string, fn CustomFunc) Rule {
	return r.Rules(Custom(name, fn))
}

// Messages returns a copy of r with custom error messages merged in, keyed by
// rule name (such as "required" or "url"). Later calls overwrite duplicate keys
// while preserving earlier distinct keys, matching PHP's array_merge behavior.
//
// PHP equivalent: Rule::messages(array $messages).
func (r Rule) Messages(messages map[string]string) Rule {
	next := r.clone()
	if len(messages) == 0 {
		return next
	}
	if next.messages == nil {
		next.messages = make(map[string]string, len(messages))
	}
	maps.Copy(next.messages, messages)
	return next
}

// Environments returns a copy of r restricted to the given environment names,
// appended to any previously configured environments. An empty environment list
// means the rule runs in every environment.
//
// PHP equivalent: Rule::environments(array $environments).
func (r Rule) Environments(environments ...string) Rule {
	next := r.clone()
	next.environments = append(next.environments, environments...)
	return next
}

// FieldName returns the configuration field name relative to its section.
//
// PHP equivalent: Rule::getFieldName().
func (r Rule) FieldName() string {
	return r.fieldName
}

// GetRules returns a defensive copy of the checks attached to this rule.
//
// PHP equivalent: Rule::getRules().
func (r Rule) GetRules() []Check {
	return slices.Clone(r.rules)
}

// GetMessages returns a defensive copy of the custom error messages attached to
// this rule.
//
// PHP equivalent: Rule::getMessages().
func (r Rule) GetMessages() map[string]string {
	if len(r.messages) == 0 {
		return map[string]string{}
	}
	return maps.Clone(r.messages)
}

// GetEnvironments returns a defensive copy of the environment filter attached
// to this rule.
//
// PHP equivalent: Rule::getEnvironments().
func (r Rule) GetEnvironments() []string {
	return slices.Clone(r.environments)
}

// String returns a concise summary naming the field, rule names, and
// environments. It never prints configuration values.
func (r Rule) String() string {
	names := make([]string, len(r.rules))
	for i, c := range r.rules {
		names[i] = c.Name()
	}
	if len(r.environments) > 0 {
		return fmt.Sprintf("Rule(%s: [%s] envs=[%s])", r.fieldName, strings.Join(names, ", "), strings.Join(r.environments, ", "))
	}
	return fmt.Sprintf("Rule(%s: [%s])", r.fieldName, strings.Join(names, ", "))
}

// GoString returns a safe Go-syntax summary of r.
func (r Rule) GoString() string {
	return r.String()
}

func (r Rule) clone() Rule {
	var msgs map[string]string
	if len(r.messages) > 0 {
		msgs = maps.Clone(r.messages)
	}
	return Rule{
		fieldName:    r.fieldName,
		rules:        slices.Clone(r.rules),
		messages:     msgs,
		environments: slices.Clone(r.environments),
	}
}
