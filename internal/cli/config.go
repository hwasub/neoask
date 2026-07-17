package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/i18n"
)

func buildConfigCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("config", "cli.cmd.config.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		return commands.RunConfigShow(commands.ConfigOptions{}, stdout, stderr)
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: i18n.T("cli.cmd.config.show.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunConfigShow(commands.ConfigOptions{}, stdout, stderr)
			},
		},
		&cobra.Command{
			Use:   "path",
			Short: i18n.T("cli.cmd.config.path.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunConfigPath(commands.ConfigOptions{}, stdout)
			},
		},
		&cobra.Command{
			Use:   "get <key>",
			Short: i18n.T("cli.cmd.config.get.short"),
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return commands.RunConfigGet(commands.ConfigOptions{}, args[0], stdout, stderr)
			},
		},
		&cobra.Command{
			Use:   "set <key> <value>",
			Short: i18n.T("cli.cmd.config.set.short"),
			Long:  i18n.T("cli.cmd.config.set.long"),
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return commands.RunConfigSet(commands.ConfigOptions{}, args[0], args[1], stdout, stderr)
			},
		},
		&cobra.Command{
			Use:   "keys",
			Short: i18n.T("cli.cmd.config.keys.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunConfigKeys(commands.ConfigOptions{}, stdout)
			},
		},
		&cobra.Command{
			Use:   "reset",
			Short: i18n.T("cli.cmd.config.reset.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunConfigReset(commands.ConfigOptions{}, stdout, stderr)
			},
		},
	)
	return c
}
