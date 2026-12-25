package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	apperrors "github.com/hwasub/neoask/internal/errors"
)

// flagError replaces cobra's English messages with localized ones.
func flagError(cmd *cobra.Command, err error) error {
	var (
		unknown *pflag.NotExistError
		missing *pflag.ValueRequiredError
		invalid *pflag.InvalidValueError
	)
	switch {
	case errors.As(err, &unknown):
		name := "--" + unknown.GetSpecifiedName()
		if unknown.GetSpecifiedShortnames() != "" {
			name = "-" + unknown.GetSpecifiedName()
		}
		return apperrors.Usage("error.cli.unknown_flag", name, cmd.CommandPath()).WithCause(err)
	case errors.As(err, &missing):
		return apperrors.Usage("error.cli.flag_value_required", "--"+missing.GetFlag().Name).WithCause(err)
	case errors.As(err, &invalid):
		return apperrors.Usage("error.cli.flag_value_invalid", invalid.GetValue(), "--"+invalid.GetFlag().Name).WithCause(err)
	default:
		return apperrors.Usage("error.cli.flag_invalid", err.Error()).WithCause(err)
	}
}

func exactArgs(count int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != count {
			return apperrors.Usage("error.cli.arg_count", cmd.CommandPath(), count, len(args), cmd.UseLine())
		}
		return nil
	}
}

func someArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return apperrors.Usage("error.cli.arg_required", cmd.CommandPath(), cmd.UseLine())
	}
	return nil
}
