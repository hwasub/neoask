package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/runctx"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui"
	"github.com/hwasub/neoask/internal/ui/plain"
	"github.com/hwasub/neoask/internal/ui/rich"
)

func buildAskCommand(stdout, stderr io.Writer) *cobra.Command {
	c := newCommand("ask [request...]", "cli.cmd.ask.short", "")
	addAskFlags(c)
	c.Args = cobra.ArbitraryArgs
	c.Example = i18n.T("cli.ask.examples")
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
	if err := validateAskFlags(options); err != nil {
		return err
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	cfg.Stdin = effectiveStdinConfig(cfg.Stdin, options)
	env := envMap()

	registry := llm.RegistryOptions{Env: llm.OSEnv(), Debug: newRequestDiagnostics(stderr, options.Verbose)}
	backend, err := llm.CreateLLMBackend(cfg.LLM, registry)
	if err != nil {
		return wrapAskSetupError(err)
	}
	reviewerBackend, err := llm.CreateLLMBackend(config.ClassifierModel(cfg), registry)
	if err != nil {
		return wrapAskSetupError(err)
	}

	safetyEngine := safety.CreateSafetyEngine(safety.SafetyRegistryOptions{})
	prefetcher := classifier.NewPrefetcher(classifier.NewEngine(safetyEngine, reviewerBackend))

	stdinTTY := isStdinTTY()
	canPrompt := isStdoutTTY() && isStderrTTY() && !platform.IsCI(env)
	input, err := selectAskInput(options, cfg.Stdin.Enabled && !stdinTTY, canPrompt, openControlTerminal)
	if err != nil {
		return err
	}
	if input.terminal != nil {
		defer input.terminal.Close()
	}
	readStdin := func(context.Context) (llm.StdinContext, error) {
		return runctx.ReadStdin(cfg.Stdin, runctx.ReadStdinOptions{IsTTY: stdinTTY})
	}
	var stdinCtx llm.StdinContext
	if cfg.Stdin.Enabled && !stdinTTY && isStderrTTY() && !platform.IsCI(env) && env["TERM"] != "dumb" && !options.Verbose {
		stdinCtx, err = plain.WithStatus(ctx, i18n.T("ui.plain.status.reading_stdin"), stderr, true, readStdin)
	} else {
		stdinCtx, err = readStdin(ctx)
	}
	if err != nil {
		return apperrors.LLM("error.ask.stdin_read_failed", err.Error()).WithCause(err)
	}

	if stdinCtx.Truncated {
		// Release a producer that could otherwise block while we wait for approval.
		_ = os.Stdin.Close()
	}
	cwd, _ := os.Getwd()
	mode := llm.ModeCommand
	if options.Answer {
		mode = llm.ModeAnswer
	}

	uiOpts := ui.SelectOptions{
		UI:          cfg.UI,
		Stdin:       input.reader,
		Stdout:      stdout,
		Stderr:      stderr,
		StdinIsTTY:  stdinTTY,
		StdoutIsTTY: isStdoutTTY(),
		StderrIsTTY: isStderrTTY(),
		Env:         env,
		Verbose:     options.Verbose,
		DryRun:      options.DryRun,
		Plain:       options.Plain,
		Rich:        options.Rich,
		Width:       terminalWidth(),
		Request:     request,
		StdinCtx:    &stdinCtx,
	}
	promptIO, proposalRenderer, renderer, answerRenderer, uiMode := ui.SelectPromptIO(uiOpts)
	if uiMode == ui.ModeRich {
		stdout = ui.ColorWriter(cfg.UI.Color, env, stdout)
		stderr = ui.ColorWriter(cfg.UI.Color, env, stderr)
	}
	secretDisclosureGate := ask.NewSecretDisclosureGate(input.disclosurePrompt(promptIO), string(backend.Provider()), backend.Model())

	refreshContext := func(ctx context.Context) (llm.RuntimeContext, error) {
		collect := func(ctx context.Context) (llm.RuntimeContext, error) {
			return runctx.CollectRuntimeContext(ctx, cfg.Context, runctx.CollectOptions{
				Cwd:        cwd,
				Env:        env,
				UserPrompt: request,
			})
		}
		if uiMode == ui.ModeRich {
			return rich.WithStatus(ctx, i18n.T("cli.collecting_context"), stderr, collect)
		}
		return collect(ctx)
	}
	rctx, err := refreshContext(ctx)
	if err != nil {
		return apperrors.LLM("error.ask.context_collection_failed", err.Error()).WithCause(err)
	}

	animate := uiOpts.StderrIsTTY && !options.Verbose
	rt := &ask.Runtime{
		Request:      request,
		Options:      options,
		Config:       cfg,
		ResponseMode: mode,
		Cwd:          cwd,
		Context:      rctx,
		Stdin:        stdinCtx,
		LLM:          backend,
		Classifier: &statusCommandClassifier{
			inner: prefetcher, mode: uiMode,
			stream: stderr, isTTY: animate,
		},
		Prefetcher: prefetcher,
		Continue: func(ctx context.Context, input llm.ConversationInput, status string) (llm.LLMResponse, error) {
			return withStatus(ctx, uiMode, status, stderr, animate, func(ctx context.Context) (llm.LLMResponse, error) {
				return backend.ContinueConversation(ctx, input)
			})
		},
		Output:               stdout,
		ErrorOutput:          stderr,
		PromptIO:             promptIO,
		AppendHistory:        appendHistoryFn(cfg),
		Execute:              executeFn(cfg, input.reader, ui.ColorProfile(cfg.UI.Color, env, os.Stdout) > colorprofile.ASCII),
		RefreshContext:       refreshContext,
		SecretDisclosureGate: secretDisclosureGate,
		AutoContextEnabled:   cfg.Context.Enabled && !options.DryRun && uiOpts.Interactive(),
		ExecuteContextProbe:  executeContextProbeFn(cwd),
		ProposalRenderer:     proposalRenderer,
		Renderer:             renderer,
		AnswerRenderer:       answerRenderer,
	}
	if uiMode == ui.ModeRich {
		rt.ExecutionRenderer = func(result *executor.ExecutionResult) string {
			return rich.RenderExecutionResult(terminalWidth(), result)
		}
	} else {
		rt.ExecutionRenderer = plain.RenderExecutionResult
	}

	if mode == llm.ModeAnswer {
		input := llm.CommandGenerationInput{
			UserPrompt: request, ResponseMode: mode, Context: rctx,
		}
		if stdinCtx.Present {
			input.Stdin = &stdinCtx
		}
		input, err = secretDisclosureGate.PrepareCommandGeneration(ctx, input)
		if err != nil {
			return err
		}
		ans, err := withStatus(ctx, uiMode, plain.AskingModelLabel(), stderr, animate, func(ctx context.Context) (llm.AnswerResponse, error) {
			return backend.GenerateAnswer(ctx, input)
		})
		if err != nil {
			return wrapAskLLMError(err)
		}
		return ask.RunAnswerMode(ctx, rt, ans)
	}
	conversation := llm.ConversationInput{
		UserMessage: request, ResponseMode: string(llm.ModeCommand), Context: rctx,
	}
	if stdinCtx.Present {
		conversation.Stdin = &stdinCtx
	}
	response, err := ask.ContinueWithContext(ctx, rt, conversation, ask.RequestEvidence(request), plain.AskingModelLabel())
	if err != nil {
		return wrapAskLLMError(err)
	}
	if response.Kind != llm.KindCommand || response.Command == nil {
		return apperrors.Schema("error.ask.unknown_response_kind")
	}
	return ask.RunCommandMode(ctx, rt, *response.Command)
}

func wrapAskSetupError(err error) error {
	var ae *apperrors.Error
	if errors.As(err, &ae) {
		return ae
	}
	return err
}

func wrapAskLLMError(err error) error {
	var ae *apperrors.Error
	if errors.As(err, &ae) {
		return ae
	}
	return apperrors.LLM("error.ask.proposal_failed", apperrors.Brief(err)).WithCause(err)
}

type statusCommandClassifier struct {
	inner  classifier.CommandClassifier
	mode   ui.Mode
	stream io.Writer
	isTTY  bool
}

func (s *statusCommandClassifier) ClassifyCommand(ctx context.Context, input classifier.ReviewInput) classifier.Result {
	var completed classifier.Result
	result, err := withStatus(ctx, s.mode, plain.CheckingClassificationLabel(), s.stream, s.isTTY, func(ctx context.Context) (classifier.Result, error) {
		completed = s.inner.ClassifyCommand(ctx, input)
		return completed, nil
	})
	if err != nil && completed.ActionKey != "" {
		return completed
	}
	return result
}

func validateAskFlags(options ask.AskCliOptions) error {
	switch {
	case options.Command && options.Answer:
		return apperrors.Usage("error.cli.conflicting_flags", "--command", "--answer")
	case options.Stdin && options.NoStdin:
		return apperrors.Usage("error.cli.conflicting_flags", "--stdin", "--no-stdin")
	case options.Plain && options.Rich:
		return apperrors.Usage("error.cli.conflicting_flags", "--plain", "--rich")
	default:
		return nil
	}
}

func effectiveStdinConfig(stdin config.StdinConfig, options ask.AskCliOptions) config.StdinConfig {
	if options.Stdin {
		stdin.Enabled = true
	}
	if options.NoStdin {
		stdin.Enabled = false
	}
	return stdin
}

// withStatus forwards to the selected UI status renderer. Keeping the logic
// in one helper keeps the answer/command branches symmetric.
func withStatus[T any](
	ctx context.Context,
	mode ui.Mode,
	label string,
	stream io.Writer,
	isTTY bool,
	runner func(context.Context) (T, error),
) (T, error) {
	switch mode {
	case ui.ModePlain:
		return plain.WithStatus(ctx, label, stream, isTTY, runner)
	case ui.ModeRich:
		return rich.WithStatus(ctx, label, stream, runner)
	default:
		return runner(ctx)
	}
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
		return history.Append(cfg.History.Path, e, cfg.History.MaxBytes)
	}
}

func executeFn(cfg config.Config, stdin io.Reader, keepColor bool) func(context.Context, *llm.CommandProposal) (*executor.ExecutionResult, error) {
	return func(ctx context.Context, p *llm.CommandProposal) (*executor.ExecutionResult, error) {
		return executor.ExecuteCommand(ctx, p, executor.Options{
			MaxStdoutPreviewBytes: cfg.History.MaxStdoutPreviewBytes,
			MaxStderrPreviewBytes: cfg.History.MaxStderrPreviewBytes,
			InstallSigintHandler:  true,
			Stdin:                 stdin,
			KeepColor:             keepColor,
		})
	}
}

func executeContextProbeFn(cwd string) func(context.Context, llm.ContextRequest) (*executor.ExecutionResult, error) {
	return func(ctx context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		interruptible, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		proposal := &llm.CommandProposal{
			Command: request.Command, ExecutionMode: request.ExecutionMode,
			Argv: &llm.CommandArgv{Program: request.Argv.Program, Args: append([]string(nil), request.Argv.Args...)},
		}
		result, err := executor.ExecuteCommand(interruptible, proposal, executor.Options{
			Cwd: cwd, Stdout: io.Discard, Stderr: io.Discard, Stdin: strings.NewReader(""),
			MaxStdoutPreviewBytes: 8192, MaxStderrPreviewBytes: 8192,
			RetainRawPreview: true, Isolated: true,
		})
		if interruptible.Err() != nil && ctx.Err() == nil {
			return nil, apperrors.UserCancelled("")
		}
		return result, err
	}
}
