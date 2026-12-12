package laravelconfigvalidator

import (
	"context"
	"flag"
	"strings"

	"go.laravel.com/console"
)

// stringListFlag parses both comma-separated (`--files=app,mail`) and repeated
// (`--files=app --files=mail`) section filters.
type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(value string) error {
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*f = append(*f, part)
		}
	}
	return nil
}

// ValidateCommand implements the `config:validate` console command.
//
// Flags:
//   - `--files`: comma-separated or repeated config section names to validate
//     (validates all registered rulesets when omitted).
//   - `--environment`: override the application environment used for
//     environment-scoped rules.
//
// Security: unlike PHP's validate-config.blade.php view, ValidateCommand never
// prints raw configuration values—only dotted config key names and failed rule
// messages.
//
// PHP equivalent: AshAllenDesign\ConfigValidator\Console\Commands\ValidateConfigCommand
// (`php artisan config:validate`).
type ValidateCommand struct {
	files       stringListFlag
	environment string
}

// Name returns the CLI command name ("config:validate").
func (*ValidateCommand) Name() string {
	return "config:validate"
}

// Description returns the one-line summary shown in command listings and help.
func (*ValidateCommand) Description() string {
	return "Validate the application config."
}

// Flags declares the `--files` and `--environment` flags for `config:validate`.
func (cmd *ValidateCommand) Flags(flags *flag.FlagSet) {
	flags.Var(&cmd.files, "files", "Comma-separated or repeated config section names to validate")
	flags.StringVar(&cmd.environment, "environment", "", "Override the application environment for environment-scoped rules")
}

// Run executes configuration validation and prints a secret-safe pass or fail
// report, exiting with status 0 on pass and status 1 on failure.
func (cmd *ValidateCommand) Run(ctx context.Context, c *console.Console) error {
	svc := From(ctx)
	passed, report, err := svc.ValidateReport(ctx, cmd.environment, cmd.files...)
	if err != nil {
		c.Error(err.Error())
		return console.Exit(1)
	}
	if !passed {
		c.Error(report)
		return console.Exit(1)
	}
	c.Success(report)
	return nil
}
