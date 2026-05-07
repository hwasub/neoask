package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/commands"
)

func buildVersionCommand(stdout io.Writer) *cobra.Command {
	c := newCommand("version", "cli.cmd.version.short", "")
	c.RunE = func(_ *cobra.Command, _ []string) error {
		return commands.RunVersion(stdout)
	}
	return c
}
