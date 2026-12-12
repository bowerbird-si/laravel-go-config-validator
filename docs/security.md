# Security

How laravel-go-config-validator keeps raw configuration values out of errors and command output, and what rule authors must still protect.

## Secret-value guarantees

Unlike PHP's `validate-config.blade.php` view—which prints `config($configField)` next to every failing rule—this package never prints raw configuration values:

- Built-in rule failure messages name only the dotted configuration key and rule constraint (for example `The app.key field is required.`).
- `InvalidConfigError.Error()`, `%v`, `%+v`, `%#v`, `Validator.String()`, `Service.String()`, `FormatReport()`, and `config:validate` output contain no configuration values.
- `Validator.ValidateStruct` and `WithTypedSection` return `*configvalidator.SerializationError` naming only the section name, discarding underlying serializer errors that could carry field contents.
- As defense in depth, custom closures (`Rule.Custom`, `CustomContext`, `rule.Func`, and `ValidateStruct`) are checked against leaf values of the validated field: if a custom failure message echoes a raw value, it is replaced with `The <attribute> field failed validation.`.

## Trust boundaries for rule authors

- **Static rule metadata is treated as public:** constraints embedded in rule definitions—such as `StartsWith` / `EndsWith` prefixes and suffixes, numeric bounds, and static strings in `Rule.Messages(...)`—may appear in error messages. Never place secrets in rule parameters or custom message templates.
- **Snapshots are in-memory only:** `SnapshotConfig` returns a map containing real configuration values so rules can inspect them. Do not log, dump, or serialize the returned snapshot.
- **Custom section extractors:** Errors returned by a user-supplied `SectionExtractor` are propagated to the caller; do not include secret environment values in errors returned by custom extractors.

## Reporting vulnerabilities

Report security issues privately via GitHub private vulnerability reporting; see [SECURITY.md](../SECURITY.md).
