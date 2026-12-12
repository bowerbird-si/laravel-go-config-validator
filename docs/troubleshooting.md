# Troubleshooting

Diagnose and fix common configuration validation errors, missing ruleset failures, environment filter mismatches, and 32-bit build limits.

## `configvalidator: no config validation rulesets were found`

- **Cause:** `Validator.Run` or `config:validate` ran with no rulesets registered (`errors.Is(err, configvalidator.ErrNoRulesetsFound)`).
- **Fix:** Register at least one ruleset with `Validator.RegisterRuleset`, `laravelconfigvalidator.WithRuleset`, or `laravelconfigvalidator.WithDefaults()`.

## `No config validation ruleset found for section "..."`

- **Cause:** `Validator.Run` or `config:validate --files=<name>` requested a section name that was not registered (`errors.Is(err, configvalidator.ErrUnknownSection)`).
- **Fix:** Match the `--files` name to the exact section key registered with `WithRuleset(section, ...)` (for example `app`, `mail`, or `billing`).

## Production-only rule did not run during `config:validate`

- **Cause:** The rule uses `.Environments(configvalidator.EnvProduction)`, and `APP_ENV` is currently `local` or `testing`.
- **Fix:** Pass `--environment=production` to `config:validate` (or call `Service.ValidateInEnvironment(ctx, configvalidator.EnvProduction)`) to test production rules in another environment.

## `invalid validation rule specification`

- **Cause:** `ParseRule` or `Rule.RuleStrings` received an unknown rule name, unexpected parameters on a zero-argument rule, an empty list, or a non-finite numeric bound such as `NaN` or `Inf` (`errors.Is(err, configvalidator.ErrInvalidRuleSpec)`).
- **Fix:** Check the rule syntax or prefer typed constructors (`configvalidator.Between(1, 65535)`) or `laravelconfigvalidator.Rule("port", rule.Integer, rule.Between(1, 65535))`.

## `failed to serialize configuration section`

- **Cause:** `Validator.ValidateStruct`, `laravelconfigvalidator.ValidateStruct`, or `WithTypedSection` received a `nil` value / typed `nil` pointer or a value that failed JSON marshaling (`errors.Is(err, configvalidator.ErrSerialization)`).
- **Fix:** Pass a non-nil struct whose exported fields marshal cleanly to JSON. The underlying JSON error is intentionally omitted to prevent custom marshalers from leaking secret values.

## `failed to extract configuration section`

- **Cause:** A custom `SectionExtractor` returned an error (`errors.Is(err, laravelconfigvalidator.ErrSectionExtraction)`).
- **Fix:** Check the extractor registered with `WithSection` for that section. Raw extractor errors are intentionally not forwarded so secret environment values cannot leak into boot or CLI output.

## `GOARCH=386` build failure in `laravelconfigvalidator`

- **Cause:** `go.laravel.com` v0.3.0's `pagination` package overflows 32-bit `int` constants on `GOARCH=386`.
- **Fix:** The root `configvalidator` package has zero framework dependencies and builds and tests cleanly on `GOARCH=386`. Exclude `laravelconfigvalidator` from 32-bit builds or upgrade when the framework resolves the 32-bit issue.
