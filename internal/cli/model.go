package cli

import (
	"context"
	"io"
	"os"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/i18n"
)

func buildModelCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("model", "cli.cmd.model.short", "")
	addModelFlags(c)
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		return commands.RunModel(commandContext(cmd), modelOptions(cmd), stdout, stderr)
	}
	return c
}

func buildOnboardCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("onboard", "cli.cmd.onboard.short", "")
	addModelFlags(c)
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		return commands.RunOnboard(commandContext(cmd), modelOptions(cmd), stdout, stderr)
	}
	return c
}

func addModelFlags(c *cobra.Command) {
	c.Flags().Bool("non-interactive", false, i18n.T("cli.flag.non_interactive"))
	c.Flags().String("provider", "", i18n.T("cli.flag.provider"))
	c.Flags().Bool("validate", false, i18n.T("cli.flag.validate"))
}

func commandContext(cmd *cobra.Command) context.Context {
	ctx := cmd.Context()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func modelOptions(cmd *cobra.Command) commands.ModelOptions {
	nonInteractive, _ := cmd.Flags().GetBool("non-interactive")
	provider, _ := cmd.Flags().GetString("provider")
	validate, _ := cmd.Flags().GetBool("validate")
	var readSecret func() (string, error)
	if term.IsTerminal(os.Stdin.Fd()) {
		readSecret = func() (string, error) {
			value, err := term.ReadPassword(os.Stdin.Fd())
			return string(value), err
		}
	}
	return commands.ModelOptions{
		NonInteractive: nonInteractive,
		Provider:       provider,
		Stdin:          os.Stdin,
		ReadSecret:     readSecret,
		Validate:       validate,
	}
}
