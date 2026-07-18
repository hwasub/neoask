package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui"
)

func buildDoctorCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("doctor", "cli.cmd.doctor.short", "")
	c.Flags().Bool("offline", false, i18n.T("cli.flag.offline"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		offline, _ := cmd.Flags().GetBool("offline")
		colorSetting := "auto"
		if cfg, err := config.Load(""); err == nil {
			colorSetting = cfg.UI.Color
		}
		outcome, err := commands.RunDoctor(ctx, commands.DoctorOptions{
			Offline: offline,
			Styled:  ui.ColorEnabled(colorSetting, envMap(), isStdoutTTY()),
		}, stdout, stderr)
		if err != nil {
			return err
		}
		if outcome.Failed {
			return errDoctorChecksFailed
		}
		return nil
	}
	return c
}
