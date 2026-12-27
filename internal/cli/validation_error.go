package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rshade/ax-go"
	"github.com/spf13/cobra"

	"github.com/rshade/finfocus/internal/stackload"
)

// toValidationError wraps user-input errors (invalid flag combinations,
// unreadable or malformed --terraform-state/--pulumi-json/--pulumi-state
// input files, unparseable date ranges) in an *ax.Error carrying
// ax.ExitValidation so ax.Execute exits with code 2 instead of the default
// internal-error bucket (exit 1). Errors that are already *ax.Error are
// returned unchanged; nil is returned unchanged.
func toValidationError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*ax.Error](err); ok {
		return err
	}
	return ax.NewError(ctx, "validation_error", err.Error(),
		ax.WithErrorExitCode(ax.ExitValidation),
		ax.WithErrorCause(err))
}

// Cobra checks positional arguments before the pre-run hooks. Wrap the
// validators there so execution failures keep their own exit codes.
func wrapArgumentErrors(root *cobra.Command) {
	root.Args = validateRootArgs
	walkCommands(root, func(cmd *cobra.Command) {
		if check := cmd.Args; check != nil {
			cmd.Args = func(c *cobra.Command, args []string) error {
				return toValidationError(commandContext(c), check(c, args))
			}
		}
	})
}

// Setting Args replaces Cobra's default unknown-command check. Keep its
// suggestions for misspelled command names.
func validateRootArgs(cmd *cobra.Command, args []string) error {
	err := cobra.NoArgs(cmd, args)
	if err == nil || cmd.DisableSuggestions {
		return err
	}
	if cmd.SuggestionsMinimumDistance <= 0 {
		const defaultSuggestionDistance = 2
		cmd.SuggestionsMinimumDistance = defaultSuggestionDistance
	}
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) != 0 {
		hint := "\n\nDid you mean this?\n\t" + strings.Join(suggestions, "\n\t") + "\n"
		return fmt.Errorf("%w%s", err, hint)
	}
	return err
}

// A saved plan can still trigger a live state export. Only classify a
// failure of the input the user named as a validation error.
func pulumiInputError(ctx context.Context, err error, statePath, planPath string) error {
	input, ok := errors.AsType[*stackload.Error](err)
	if ok && ((input.Operation == stackload.OperationState && statePath != "") ||
		(input.Operation == stackload.OperationPlan && planPath != "")) {
		return toValidationError(ctx, err)
	}
	return err
}

// unsupportedOutputError reports an --output value the command cannot render.
// It is a user-input error, so ax.Execute exits 2 rather than 1.
func unsupportedOutputError(ctx context.Context, format, supported string) error {
	return toValidationError(ctx, fmt.Errorf("unsupported output format: %s (supported: %s)", format, supported))
}
