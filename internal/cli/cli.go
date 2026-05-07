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

	"github.com/sheeki03/neoask/internal/ask"
	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/executor"
	"github.com/sheeki03/neoask/internal/history"
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	_ "github.com/sheeki03/neoask/internal/llm/adapters" // registers built-in adapters
	"github.com/sheeki03/neoask/internal/runctx"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/ui"
	"github.com/sheeki03/neoask/internal/version"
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

func buildAskCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("ask [request...]", "cli.cmd.ask.short", "")
	addAskFlags(c)
	c.Args = cobra.ArbitraryArgs
	c.RunE = func(cmd *cobra.Command, args []string) error {
		return runAsk(cmd, args, stdout, stderr)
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
		return wrapErr(stderr, "error.ask.stdin_read_failed", err)
	}

	cwd, _ := os.Getwd()
	rctx, err := runctx.CollectRuntimeContext(ctx, cfg.Context, runctx.CollectOptions{
		Cwd:        cwd,
		UserPrompt: request,
	})
	if err != nil {
		return wrapErr(stderr, "error.ask.context_collection_failed", err)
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
			return wrapErr(stderr, "error.ask.proposal_failed", err)
		}
		return ask.RunAnswerMode(ctx, rt, ans)
	}
	proposal, err := backend.GenerateCommandProposal(ctx, input)
	if err != nil {
		return wrapErr(stderr, "error.ask.proposal_failed", err)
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

func wrapErr(_ io.Writer, key string, cause error) error {
	return errors.New(i18n.T(key, cause.Error()))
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

func isStdinTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func isStdoutTTY() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func isStderrTTY() bool {
	info, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

// terminalWidth returns the current terminal width, falling back to 100
// when detection fails (e.g. non-TTY).
func terminalWidth() int {
	if w, _, err := termSize(); err == nil && w > 0 {
		return w
	}
	return 100
}
