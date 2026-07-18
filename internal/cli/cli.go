package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/i18n"
	_ "github.com/hwasub/neoask/internal/llm/adapters" // registers built-in adapters
	"github.com/hwasub/neoask/internal/version"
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
	root.SetVersionTemplate(i18n.T("version.line", version.Version) + "\n")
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
		return runAsk(cmd, args, stdout, stderr)
	}

	root.AddCommand(buildAskCommand(stdout, stderr))
	root.AddCommand(buildOnboardCommand(stdout, stderr))
	root.AddCommand(buildModelCommand(stdout, stderr))
	root.AddCommand(buildConfigCommand(stdout, stderr))
	root.AddCommand(buildHistoryCommand(stdout, stderr))
	root.AddCommand(buildSafetyCommand(stdout, stderr))
	root.AddCommand(buildDoctorCommand(stdout, stderr))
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

// errSafetyVerdictBlocking is returned by `safety check` when the verdict is
// `block` or `error`. main() maps it to exit code 1 without printing.
var errSafetyVerdictBlocking = errors.New("safety check returned a non-allow verdict")

// IsSafetyVerdictBlocking reports whether the error came from `safety check`
// with a block/error verdict. main() uses this to set exit 1 without printing
// the error message (the verdict was already rendered to stdout).
func IsSafetyVerdictBlocking(err error) bool {
	return errors.Is(err, errSafetyVerdictBlocking)
}

// errDoctorChecksFailed is returned by `doctor` when a hard check failed.
// main() maps it to exit code 1 without printing; the report already rendered.
var errDoctorChecksFailed = errors.New("doctor checks failed")

// IsDoctorFailure reports whether the error came from `doctor` with failed
// checks.
func IsDoctorFailure(err error) bool {
	return errors.Is(err, errDoctorChecksFailed)
}
