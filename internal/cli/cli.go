package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/version"
)

// Execute parses os.Args and runs the appropriate subcommand. Returns an
// error if the command failed; main() is responsible for printing it.
func Execute() error {
	root := buildRoot(os.Stdout, os.Stderr)
	return root.Execute()
}

func buildRoot(stdout, stderr io.Writer) *cobra.Command {
	root := newCommand("neoask", "cli.root.short", "cli.root.long")
	root.Version = version.Version
	root.SilenceUsage = true
	root.SilenceErrors = true
	root.SetOut(stdout)
	root.SetErr(stderr)

	addAskFlags(root)
	root.Args = cobra.ArbitraryArgs
	root.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			fmt.Fprintln(stderr, i18n.T("cli.root.help_when_no_request"))
			return cmd.Help()
		}
		return runStub(cmd)
	}

	root.AddCommand(buildAskCommand())
	root.AddCommand(buildModelCommand())
	root.AddCommand(buildConfigCommand())
	root.AddCommand(buildHistoryCommand())
	root.AddCommand(buildSafetyCommand())
	root.AddCommand(buildDoctorCommand())
	root.AddCommand(buildVersionCommand(stdout))

	return root
}

func newCommand(use, shortKey, longKey string) *cobra.Command {
	c := &cobra.Command{Use: use}
	if shortKey != "" {
		c.Short = i18n.T(shortKey)
	}
	if longKey != "" && i18n.Has(longKey) {
		c.Long = i18n.T(longKey)
	}
	return c
}

func addAskFlags(c *cobra.Command) {
	c.Flags().Bool("command", false, i18n.T("cli.flag.command"))
	c.Flags().Bool("answer", false, i18n.T("cli.flag.answer"))
	c.Flags().Bool("stdin", false, i18n.T("cli.flag.stdin"))
	c.Flags().Bool("no-stdin", false, i18n.T("cli.flag.no_stdin"))
	c.Flags().Bool("dry-run", false, i18n.T("cli.flag.dry_run"))
	c.Flags().Bool("verbose", false, i18n.T("cli.flag.verbose"))
	c.Flags().Bool("plain", false, i18n.T("cli.flag.plain"))
	c.Flags().Bool("rich", false, i18n.T("cli.flag.rich"))
}

func buildAskCommand() *cobra.Command {
	c := newCommand("ask [request...]", "cli.cmd.ask.short", "")
	addAskFlags(c)
	c.Args = cobra.ArbitraryArgs
	c.RunE = func(cmd *cobra.Command, args []string) error {
		return runStub(cmd)
	}
	return c
}

func buildModelCommand() *cobra.Command {
	c := newCommand("model", "cli.cmd.model.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	return c
}

func buildConfigCommand() *cobra.Command {
	c := newCommand("config", "cli.cmd.config.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	c.AddCommand(
		stubLeaf("show", "cli.cmd.config.show.short"),
		stubLeaf("path", "cli.cmd.config.path.short"),
		stubLeaf("edit", "cli.cmd.config.edit.short"),
		stubLeaf("reset", "cli.cmd.config.reset.short"),
	)
	return c
}

func buildHistoryCommand() *cobra.Command {
	c := newCommand("history", "cli.cmd.history.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	c.AddCommand(
		stubLeaf("list", "cli.cmd.history.list.short"),
		argLeaf("show <id>", "cli.cmd.history.show.short", "cli.arg.id"),
		stubLeaf("clear", "cli.cmd.history.clear.short"),
	)
	return c
}

func buildSafetyCommand() *cobra.Command {
	c := newCommand("safety", "cli.cmd.safety.short", "")
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	c.AddCommand(
		stubLeaf("status", "cli.cmd.safety.status.short"),
		argLeaf("check <command...>", "cli.cmd.safety.check.short", "cli.arg.command"),
		stubLeaf("path", "cli.cmd.safety.path.short"),
		stubLeaf("install", "cli.cmd.safety.install.short"),
		stubLeaf("update", "cli.cmd.safety.update.short"),
	)
	return c
}

func buildDoctorCommand() *cobra.Command {
	c := newCommand("doctor", "cli.cmd.doctor.short", "")
	c.Flags().Bool("offline", false, i18n.T("cli.flag.offline"))
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	return c
}

func buildVersionCommand(stdout io.Writer) *cobra.Command {
	c := newCommand("version", "cli.cmd.version.short", "")
	c.RunE = func(_ *cobra.Command, _ []string) error {
		fmt.Fprintln(stdout, version.Version)
		return nil
	}
	return c
}

func stubLeaf(use, shortKey string) *cobra.Command {
	c := newCommand(use, shortKey, "")
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	return c
}

func argLeaf(use, shortKey, _argKey string) *cobra.Command {
	c := newCommand(use, shortKey, "")
	c.Args = cobra.ArbitraryArgs
	c.RunE = func(cmd *cobra.Command, _ []string) error { return runStub(cmd) }
	return c
}

func runStub(cmd *cobra.Command) error {
	fmt.Fprintln(cmd.ErrOrStderr(), i18n.T("stub.not_implemented"))
	return nil
}
