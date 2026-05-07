package cli

import (
	"context"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/i18n"
)

func buildModelCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("model", "cli.cmd.model.short", "")
	c.Flags().Bool("non-interactive", false, i18n.T("cli.flag.non_interactive"))
	c.Flags().String("provider", "", i18n.T("cli.flag.provider"))
	c.Flags().Bool("validate", false, i18n.T("cli.flag.validate"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		nonInteractive, _ := cmd.Flags().GetBool("non-interactive")
		provider, _ := cmd.Flags().GetString("provider")
		validate, _ := cmd.Flags().GetBool("validate")
		return commands.RunModel(ctx, commands.ModelOptions{
			NonInteractive: nonInteractive,
			Provider:       provider,
			Stdin:          os.Stdin,
			Validate:       validate,
		}, stdout, stderr)
	}
	return c
}
