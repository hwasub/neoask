package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/i18n"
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
		return commands.RunDoctor(ctx, commands.DoctorOptions{Offline: offline}, stdout, stderr)
	}
	return c
}
