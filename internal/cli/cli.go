package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/commands"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	_ "github.com/hwasub/neoask/internal/llm/adapters" // registers built-in adapters
	"github.com/hwasub/neoask/internal/runctx"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui"
	"github.com/hwasub/neoask/internal/version"
)

// termSize returns the current terminal size of stdout. Wrap so we can
// tweak the source without churning import lines.
func termSize() (int, int, error) {
	return term.GetSize(os.Stdout.Fd())
}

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
		return runAsk(cmd, args, stdout, stderr)
	}

	root.AddCommand(buildAskCommand(stdout, stderr))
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

func buildAskCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("ask [request...]", "cli.cmd.ask.short", "")
	addAskFlags(c)
	c.Args = cobra.ArbitraryArgs
	c.RunE = func(cmd *cobra.Command, args []string) error {
		return runAsk(cmd, args, stdout, stderr)
	}
	return c
}

func buildModelCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("model", "cli.cmd.model.short", "")
	c.Flags().Bool("non-interactive", false, i18n.T("cli.flag.non_interactive"))
	c.Flags().String("provider", "", i18n.T("cli.flag.provider"))
	c.Flags().Bool("validate", false, i18n.T("cli.flag.validate"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		nonInteractive, _ := cmd.Flags().GetBool("non-interactive")
		provider, _ := cmd.Flags().GetString("provider")
		validate, _ := cmd.Flags().GetBool("validate")
		return commands.RunModel(ctx, commands.ModelOptions{
			NonInteractive: nonInteractive,
			Provider:       provider,
			Stdin:          os.Stdin,
			Validate:       validate,
		}, stdout, stderr)
	}
	return c
}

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
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return commands.RunConfigSet(commands.ConfigOptions{}, args[0], args[1], stdout, stderr)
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
	return commands.RunHistoryList(commands.HistoryOptions{
		Limit: limit,
		Since: since,
		Grep:  grep,
	}, stdout, stderr)
}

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
		&cobra.Command{
			Use:   "path",
			Short: i18n.T("cli.cmd.safety.path.short"),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return commands.RunSafetyPath(commands.SafetyOptions{}, stdout, stderr)
			},
		},
		buildSafetyInstallCommand(stdout, stderr),
		buildSafetyUpdateCommand(stdout, stderr),
	)
	return c
}

func buildSafetyInstallCommand(stdout, stderr io.Writer) *cobra.Command {
	c := &cobra.Command{
		Use:   "install",
		Short: i18n.T("cli.cmd.safety.install.short"),
	}
	c.Flags().Bool("dry-run", false, i18n.T("cli.flag.dry_run"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		return commands.RunSafetyInstall(ctx, commands.SafetyOptions{DryRun: dryRun}, stdout, stderr)
	}
	return c
}

func buildSafetyUpdateCommand(stdout, stderr io.Writer) *cobra.Command {
	c := &cobra.Command{
		Use:   "update",
		Short: i18n.T("cli.cmd.safety.update.short"),
	}
	c.Flags().Bool("dry-run", false, i18n.T("cli.flag.dry_run"))
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		return commands.RunSafetyUpdate(ctx, commands.SafetyOptions{DryRun: dryRun}, stdout, stderr)
	}
	return c
}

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

func buildVersionCommand(stdout io.Writer) *cobra.Command {
	c := newCommand("version", "cli.cmd.version.short", "")
	c.RunE = func(_ *cobra.Command, _ []string) error {
		return commands.RunVersion(stdout)
	}
	return c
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

// runAsk wires the full ask flow: load config, build LLM + safety, collect
// runtime context, ask the model, and hand off to the state machine.
//
// In S4 the rich UI falls back to plain. Errors are translated to a
// user-facing message via i18n.
func runAsk(cmd *cobra.Command, args []string, stdout, stderr io.Writer) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	request := strings.TrimSpace(strings.Join(args, " "))
	if request == "" {
		fmt.Fprintln(stderr, i18n.T("cli.root.help_when_no_request"))
		return cmd.Help()
	}

	options := readAskFlags(cmd)
	cfg, err := config.Load("")
	if err != nil {
		return err
	}

	backend, err := llm.CreateLLMBackend(cfg.LLM, llm.RegistryOptions{Env: llm.OSEnv()})
	if err != nil {
		return err
	}

	safetyEngine := safety.CreateSafetyEngine(cfg.Safety, safety.SafetyRegistryOptions{})

	stdinCtx, err := runctx.ReadStdin(cfg.Stdin, runctx.ReadStdinOptions{IsTTY: isStdinTTY()})
	if err != nil {
		return apperrors.LLM("error.ask.stdin_read_failed", err.Error()).WithCause(err)
	}

	cwd, _ := os.Getwd()
	rctx, err := runctx.CollectRuntimeContext(ctx, cfg.Context, runctx.CollectOptions{
		Cwd:        cwd,
		UserPrompt: request,
	})
	if err != nil {
		return apperrors.LLM("error.ask.context_collection_failed", err.Error()).WithCause(err)
	}

	mode := llm.ModeCommand
	if options.Answer {
		mode = llm.ModeAnswer
	}

	uiOpts := ui.SelectOptions{
		UI:          cfg.UI,
		Stdin:       os.Stdin,
		Stdout:      stdout,
		Stderr:      stderr,
		StdinIsTTY:  isStdinTTY(),
		StdoutIsTTY: isStdoutTTY(),
		StderrIsTTY: isStderrTTY(),
		Env:         envMap(),
		Verbose:     options.Verbose,
		Plain:       options.Plain,
		Rich:        options.Rich,
		Width:       terminalWidth(),
		Request:     request,
		StdinCtx:    &stdinCtx,
	}
	promptIO, renderer, answerRenderer, _ := ui.SelectPromptIO(uiOpts)

	rt := &ask.Runtime{
		Request:        request,
		Options:        options,
		Config:         cfg,
		ResponseMode:   mode,
		Cwd:            cwd,
		Context:        rctx,
		Stdin:          stdinCtx,
		LLM:            backend,
		Safety:         safetyEngine,
		Output:         stdout,
		ErrorOutput:    stderr,
		PromptIO:       promptIO,
		AppendHistory:  appendHistoryFn(cfg),
		Execute:        executeFn(cfg),
		Renderer:       renderer,
		AnswerRenderer: answerRenderer,
	}

	input := llm.CommandGenerationInput{
		UserPrompt:   request,
		ResponseMode: mode,
		Cwd:          cwd,
		OS:           rctx.OS,
		Arch:         rctx.Arch,
		Shell:        rctx.Shell,
		Context:      rctx,
	}
	if stdinCtx.Present {
		input.Stdin = &stdinCtx
	}

	if mode == llm.ModeAnswer {
		ans, err := backend.GenerateAnswer(ctx, input)
		if err != nil {
			return apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
		}
		return ask.RunAnswerMode(ctx, rt, ans)
	}
	proposal, err := backend.GenerateCommandProposal(ctx, input)
	if err != nil {
		return apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	return ask.RunCommandMode(ctx, rt, proposal)
}

func readAskFlags(cmd *cobra.Command) ask.AskCliOptions {
	get := func(name string) bool {
		v, _ := cmd.Flags().GetBool(name)
		return v
	}
	return ask.AskCliOptions{
		Command: get("command"),
		Answer:  get("answer"),
		Stdin:   get("stdin"),
		NoStdin: get("no-stdin"),
		DryRun:  get("dry-run"),
		Verbose: get("verbose"),
		Plain:   get("plain"),
		Rich:    get("rich"),
	}
}

func appendHistoryFn(cfg config.Config) func(history.Entry) error {
	return func(e history.Entry) error {
		if !cfg.History.Enabled {
			return nil
		}
		return history.Append(cfg.History.Path, e)
	}
}

func executeFn(cfg config.Config) func(context.Context, *llm.CommandProposal) (*executor.ExecutionResult, error) {
	return func(ctx context.Context, p *llm.CommandProposal) (*executor.ExecutionResult, error) {
		return executor.ExecuteCommand(ctx, p, executor.Options{
			MaxStdoutPreviewBytes: cfg.History.MaxStdoutPreviewBytes,
			MaxStderrPreviewBytes: cfg.History.MaxStderrPreviewBytes,
			InstallSigintHandler:  true,
		})
	}
}

func envMap() map[string]string {
	out := make(map[string]string, 32)
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		out[kv[:eq]] = kv[eq+1:]
	}
	return out
}

// isStdinTTY / isStdoutTTY / isStderrTTY rely on charmbracelet/x/term's
// syscall-based check, which correctly distinguishes interactive terminals
// from character devices like /dev/null (the previous os.ModeCharDevice
// check returned true for /dev/null too).
func isStdinTTY() bool  { return term.IsTerminal(os.Stdin.Fd()) }
func isStdoutTTY() bool { return term.IsTerminal(os.Stdout.Fd()) }
func isStderrTTY() bool { return term.IsTerminal(os.Stderr.Fd()) }

// terminalWidth returns the current terminal width, falling back to 100
// when detection fails (e.g. non-TTY).
func terminalWidth() int {
	if w, _, err := termSize(); err == nil && w > 0 {
		return w
	}
	return 100
}
