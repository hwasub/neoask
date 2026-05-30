package cli

import (
	"context"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/safety"
)

func buildSafetyCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("safety", "cli.cmd.safety.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		return commands.RunSafetyStatus(ctx, commands.SafetyOptions{}, stdout, stderr)
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: i18n.T("cli.cmd.safety.status.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				ctx := cmd.Context()
				if ctx == nil {
					ctx = context.Background()
				}
				return commands.RunSafetyStatus(ctx, commands.SafetyOptions{}, stdout, stderr)
			},
		},
		&cobra.Command{
			Use:   "check <command...>",
			Short: i18n.T("cli.cmd.safety.check.short"),
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ctx := cmd.Context()
				if ctx == nil {
					ctx = context.Background()
				}
				command := strings.Join(args, " ")
				outcome, err := commands.RunSafetyCheck(ctx, commands.SafetyOptions{}, command, stdout, stderr)
				if err != nil {
					return err
				}
				if outcome.Verdict == safety.VerdictBlock || outcome.Verdict == safety.VerdictError {
					return errSafetyVerdictBlocking
				}
				return nil
			},
		},
	)
	return c
}
