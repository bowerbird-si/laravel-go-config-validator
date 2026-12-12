# Security

How laravel-go-config-validator keeps raw configuration values out of errors and command output, and what rule authors must still protect.

## Secret-value guarantees

Unlike PHP's `validate-config.blade.php` view—which prints `config($configField)` next to every failing rule—this package never prints raw configuration values:

- Built-in rule failure messages name only the dotted configuration key and rule constraint (for example `The app.key field is required.`).
- `InvalidConfigError.Error()`, `%v`/`%+v`/`%#v` formatting on `Validator`, `*Validator`, `Service`, and `*Service`, `FormatReport()` over package-produced errors, and `config:validate` output contain no configuration values.
- `Validator.ValidateStruct` and `WithTypedSection` return `*configvalidator.SerializationError` naming only the section name, discarding underlying serializer errors that could carry field contents.
- `SectionExtractor` failures return `*laravelconfigvalidator.SectionExtractionError` naming only the section name, discarding raw extractor errors.
- `ValidateStruct` replaces map-key segments in failing field paths with `*` so credential-bearing map keys never appear in `InvalidConfigError.Errors` or reports.
- As defense in depth, custom closures (`Rule.Custom`, `CustomContext`, `rule.Func`, and `ValidateStruct`) are checked against leaf values, map keys, encoded byte slices, and unexported struct fields with a bounded fail-closed traversal: if a failure message echoes a value or exceeds the traversal budget, it is replaced with `The <attribute> field failed validation.`.

## Trust boundaries for rule authors

- **Static rule metadata is treated as public:** constraints embedded in rule definitions—such as `StartsWith` / `EndsWith` prefixes and suffixes, numeric bounds, and static strings in `Rule.Messages(...)`—may appear in error messages. Never place secrets in rule parameters or custom message templates.
- **`FormatReport` inputs:** `FormatReport` prints the supplied error map keys and messages verbatim. When passing errors produced by `Validator` or `Service`, they are already value-free; callers constructing manual error maps remain responsible for keeping those keys and messages free of secrets.
- **Snapshots are in-memory only:** `SnapshotConfig` returns a map containing real configuration values so rules can inspect them. Do not log, dump, or serialize the returned snapshot.
- **Caller-owned state in callbacks:** `WithExtraValues` deep-clones nested maps and slices at registration and per run, while user-supplied `SectionExtractor` and custom check functions must themselves synchronize any external state they share across concurrent calls.

## Reporting vulnerabilities

Report security issues privately via GitHub private vulnerability reporting; see [SECURITY.md](../SECURITY.md).
