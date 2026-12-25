package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui"
)

func buildHistoryCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("history", "cli.cmd.history.short", "")
	c.Flags().Int("limit", 20, i18n.T("cli.flag.limit"))
	c.Flags().String("since", "", i18n.T("cli.flag.since"))
	c.Flags().String("grep", "", i18n.T("cli.flag.grep"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		return runHistoryList(cmd, stdout, stderr)
	}
	listCmd := &cobra.Command{
		Use:   "list",
		Short: i18n.T("cli.cmd.history.list.short"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runHistoryList(cmd, stdout, stderr)
		},
	}
	listCmd.Flags().Int("limit", 20, i18n.T("cli.flag.limit"))
	listCmd.Flags().String("since", "", i18n.T("cli.flag.since"))
	listCmd.Flags().String("grep", "", i18n.T("cli.flag.grep"))

	c.AddCommand(
		listCmd,
		&cobra.Command{
			Use:   "show <id>",
			Short: i18n.T("cli.cmd.history.show.short"),
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return commands.RunHistoryShow(commands.HistoryOptions{}, args[0], stdout, stderr)
			},
		},
		&cobra.Command{
			Use:   "clear",
			Short: i18n.T("cli.cmd.history.clear.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunHistoryClear(commands.HistoryOptions{}, stdout, stderr)
			},
		},
	)
	return c
}

func runHistoryList(cmd *cobra.Command, stdout, stderr io.Writer) error {
	limit, _ := cmd.Flags().GetInt("limit")
	since, _ := cmd.Flags().GetString("since")
	grep, _ := cmd.Flags().GetString("grep")
	colorSetting := "auto"
	if cfg, err := config.Load(""); err == nil {
		colorSetting = cfg.UI.Color
	}
	env := envMap()
	styled := ui.ColorEnabled(colorSetting, env, isStdoutTTY())
	if styled {
		stdout = ui.ColorWriter(colorSetting, env, stdout)
	}
	return commands.RunHistoryList(commands.HistoryOptions{
		Limit:  limit,
		Since:  since,
		Grep:   grep,
		Styled: styled,
	}, stdout, stderr)
}
