package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/runctx"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui"
	"github.com/hwasub/neoask/internal/ui/plain"
)

func buildAskCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("ask [request...]", "cli.cmd.ask.short", "")
	addAskFlags(c)
	c.Args = cobra.ArbitraryArgs
	c.RunE = func(cmd *cobra.Command, args []string) error {
		return runAsk(cmd, args, stdout, stderr)
	}
	return c
}

// runAsk wires the full ask flow: load config, build LLM + safety, collect
// runtime context, ask the model, and hand off to the state machine.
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
	env := envMap()
	rctx, err := runctx.CollectRuntimeContext(ctx, cfg.Context, runctx.CollectOptions{
		Cwd:        cwd,
		Env:        env,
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
		Env:         env,
		Verbose:     options.Verbose,
		Plain:       options.Plain,
		Rich:        options.Rich,
		Width:       terminalWidth(),
		Request:     request,
		StdinCtx:    &stdinCtx,
	}
	promptIO, renderer, answerRenderer, uiMode := ui.SelectPromptIO(uiOpts)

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

	// In plain mode, wrap the long-running LLM call so the user gets a
	// progress signal on a TTY (and a single label line otherwise). In rich
	// mode, the bubbletea program owns its own spinner.
	withStatus := uiMode == ui.ModePlain
	if mode == llm.ModeAnswer {
		ans, err := withStatusIfPlain(ctx, withStatus, plain.AskingModelLabel(), stderr, isStderrTTY(), func(ctx context.Context) (llm.AnswerResponse, error) {
			return backend.GenerateAnswer(ctx, input)
		})
		if err != nil {
			return apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
		}
		return ask.RunAnswerMode(ctx, rt, ans)
	}
	proposal, err := withStatusIfPlain(ctx, withStatus, plain.AskingModelLabel(), stderr, isStderrTTY(), func(ctx context.Context) (llm.CommandProposal, error) {
		return backend.GenerateCommandProposal(ctx, input)
	})
	if err != nil {
		return apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	return ask.RunCommandMode(ctx, rt, proposal)
}

// withStatusIfPlain forwards to plain.WithStatus when the active UI is plain,
// otherwise runs the task directly. Keeping the logic in a single helper
// keeps the answer/command branches symmetric.
func withStatusIfPlain[T any](
	ctx context.Context,
	plainMode bool,
	label string,
	stream io.Writer,
	isTTY bool,
	runner func(context.Context) (T, error),
) (T, error) {
	if !plainMode {
		return runner(ctx)
	}
	return plain.WithStatus(ctx, label, stream, isTTY, runner)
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
