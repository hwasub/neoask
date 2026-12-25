package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/i18n"
	_ "github.com/hwasub/neoask/internal/llm/adapters" // registers built-in adapters
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/version"
)

// Execute parses os.Args and runs the appropriate subcommand. Returns an
// error if the command failed; main() is responsible for printing it.
func Execute() error {
	language := "auto"
	if cfg, err := config.Load(""); err == nil {
		language = cfg.UI.Language
	}
	if err := i18n.Load(i18n.ResolveLocale(language, platform.DetectLocale(envMap()))); err != nil {
		_ = i18n.Load(i18n.DefaultLocale)
	}
	root := buildRoot(os.Stdout, os.Stderr)
	return root.Execute()
}

func buildRoot(stdout, stderr io.Writer) *cobra.Command {
	root := newCommand("neoask", "cli.root.short", "cli.root.long")
	root.Example = i18n.T("cli.ask.examples")
	root.Version = version.Version
	root.SetVersionTemplate(i18n.T("version.line", version.Version) + "\n")
	root.SilenceUsage = true
	root.SilenceErrors = true
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetFlagErrorFunc(flagError)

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
	localizeGeneratedHelp(root)

	return root
}

func localizeGeneratedHelp(root *cobra.Command) {
	root.SetUsageTemplate(localizedUsageTemplate())
	root.SetHelpTemplate(`{{with (or .Long .Short)}}{{. | trimTrailingWhitespaces}}

{{end}}{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}`)
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	root.InitDefaultVersionFlag()

	for _, command := range root.Commands() {
		switch command.Name() {
		case "help":
			command.Short = i18n.T("cli.help.command.short")
			command.Long = i18n.T("cli.help.command.long")
		case "completion":
			command.Short = i18n.T("cli.completion.command.short")
			command.Long = i18n.T("cli.completion.command.long", root.Name())
			for _, shellCommand := range command.Commands() {
				shellCommand.Short = i18n.T("cli.completion.shell.short", shellCommand.Name())
				shellCommand.Long = shellCommand.Short
			}
		}
	}
	localizeHelpFlags(root)
	if flag := root.Flags().Lookup("version"); flag != nil {
		flag.Usage = i18n.T("cli.help.flag.version", root.Name())
	}
}

func localizeHelpFlags(command *cobra.Command) {
	command.InitDefaultHelpFlag()
	if flag := command.Flags().Lookup("help"); flag != nil {
		flag.Usage = i18n.T("cli.help.flag.help", command.CommandPath())
	}
	for _, child := range command.Commands() {
		localizeHelpFlags(child)
	}
}

func localizedUsageTemplate() string {
	return i18n.T("cli.help.usage") + `:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

` + i18n.T("cli.help.aliases") + `:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

` + i18n.T("cli.help.examples") + `:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

` + i18n.T("cli.help.available_commands") + `:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

` + i18n.T("cli.help.additional_commands") + `:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

` + i18n.T("cli.help.flags") + `:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

` + i18n.T("cli.help.global_flags") + `:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

` + i18n.T("cli.help.additional_topics") + `:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

` + i18n.T("cli.help.more_info", "{{.CommandPath}}") + `{{end}}
`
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
