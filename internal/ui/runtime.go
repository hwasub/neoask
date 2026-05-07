// Package ui hosts shared UI runtime helpers: deciding plain vs rich based on
// flags, env, and TTY state.
//
// Selection decision points (TUI9..TUI13 / shouldUseRichUI):
//   --plain flag -> plain
//   --verbose flag -> plain (debug output is line-oriented)
//   ui.mode=plain -> plain
//   CI env (CI=true || GITHUB_ACTIONS=true) -> plain
//   TERM=dumb -> plain
//   TTY missing on stdin/stdout/stderr -> plain
//   --rich flag OR ui.mode=rich OR ui.mode=auto -> rich (subject to above)
package ui

import (
	"context"
	"io"

	"github.com/sheeki03/neoask/internal/ask"
	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/ui/plain"
	"github.com/sheeki03/neoask/internal/ui/rich"
)

// SelectOptions wires runtime data into the UI selector.
type SelectOptions struct {
	UI          config.UIConfig
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	StdinIsTTY  bool
	StdoutIsTTY bool
	StderrIsTTY bool
	Env         map[string]string
	Verbose     bool
	Plain       bool
	Rich        bool
	Width       int
	Request     string
	StdinCtx    *llm.StdinContext
}

// Mode is the selected UI mode.
type Mode string

const (
	ModePlain Mode = "plain"
	ModeRich  Mode = "rich"
)

// SelectPromptIO returns the appropriate ask.PromptIO and renderers.
//
// In S5, when shouldUseRichUI returns true AND every stream is a TTY, the
// rich bubbletea-backed PromptIO is constructed. Otherwise the plain
// implementation is used unchanged.
func SelectPromptIO(opts SelectOptions) (
	ask.PromptIO,
	func(*llm.CommandProposal, *safety.SafetyCheckResult, []ask.FollowUpNote) string,
	func(*llm.AnswerResponse) string,
	Mode,
) {
	if useRichUI(opts) {
		built := rich.BuildRichPromptIO(rich.BuildOptions{
			Stdin:       opts.Stdin,
			Stdout:      opts.Stdout,
			Stderr:      opts.Stderr,
			StdinIsTTY:  opts.StdinIsTTY,
			StdoutIsTTY: opts.StdoutIsTTY,
			StderrIsTTY: opts.StderrIsTTY,
			Width:       opts.Width,
			Request:     opts.Request,
			StdinCtx:    opts.StdinCtx,
		})
		renderer := func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []ask.FollowUpNote) string {
			converted := make([]rich.FollowUpNote, len(notes))
			for i, n := range notes {
				converted[i] = rich.FollowUpNote{Question: n.Question, Answer: n.Answer}
			}
			return built.Renderer(proposal, result, converted)
		}
		if built.Mode == "rich" {
			return richAskAdapter{rich: built.Rich}, renderer, built.AnswerRenderer, ModeRich
		}
		return plainAskAdapter{plain: built.Plain}, renderer, built.AnswerRenderer, ModePlain
	}
	return buildPlain(opts)
}

func buildPlain(opts SelectOptions) (
	ask.PromptIO,
	func(*llm.CommandProposal, *safety.SafetyCheckResult, []ask.FollowUpNote) string,
	func(*llm.AnswerResponse) string,
	Mode,
) {
	plainIO := plain.New(opts.Stdin, opts.Stderr)
	renderer := func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []ask.FollowUpNote) string {
		converted := make([]plain.FollowUpNote, len(notes))
		for i, n := range notes {
			converted[i] = plain.FollowUpNote{Question: n.Question, Answer: n.Answer}
		}
		return plain.RenderProposal(proposal, result, opts.StdinCtx, converted)
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		return plain.RenderAnswer(answer, nil)
	}
	return plainAskAdapter{plain: plainIO}, renderer, answerRenderer, ModePlain
}

// useRichUI mirrors src/ui/runtime.ts shouldUseRichUI.
//
// Decision priority (matches TUI9..TUI13):
//   verbose -> plain
//   --plain -> plain
//   ui.mode=plain -> plain
//   CI env -> plain
//   TERM=dumb -> plain
//   --rich OR ui.mode=rich -> rich (subject to TTY)
//   ui.mode=auto -> rich when TTY else plain
func useRichUI(opts SelectOptions) bool {
	if opts.Verbose {
		return false
	}
	if opts.Plain {
		return false
	}
	if opts.UI.Mode == "plain" {
		return false
	}
	if opts.Env != nil {
		if v := opts.Env["CI"]; v != "" && v != "false" {
			return false
		}
		if v := opts.Env["GITHUB_ACTIONS"]; v != "" && v != "false" {
			return false
		}
		if opts.Env["TERM"] == "dumb" {
			return false
		}
	}
	tty := opts.StdinIsTTY && opts.StdoutIsTTY && opts.StderrIsTTY
	if !tty {
		return false
	}
	return opts.UI.Mode == "rich" || opts.Rich || opts.UI.Mode == "auto" || opts.UI.Mode == ""
}

// plainAskAdapter bridges plain.PromptIO to ask.PromptIO.
type plainAskAdapter struct {
	plain plain.PromptIO
}

func (a plainAskAdapter) Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.plain.Decision(ctx, result, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a plainAskAdapter) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.plain.PlaceholderDecision(ctx, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a plainAskAdapter) Edit(ctx context.Context, current string) (string, error) {
	return a.plain.Edit(ctx, current)
}

func (a plainAskAdapter) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	return a.plain.Clarification(ctx, question, options)
}

func (a plainAskAdapter) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	return a.plain.PlaceholderValues(ctx, placeholders)
}

func (a plainAskAdapter) FollowUp(ctx context.Context) (string, error) {
	return a.plain.FollowUp(ctx)
}

// richAskAdapter bridges *rich.PromptIO to ask.PromptIO.
type richAskAdapter struct {
	rich *rich.PromptIO
}

func (a richAskAdapter) Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.rich.Decision(ctx, result, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a richAskAdapter) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.rich.PlaceholderDecision(ctx, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a richAskAdapter) Edit(ctx context.Context, current string) (string, error) {
	return a.rich.Edit(ctx, current)
}

func (a richAskAdapter) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	return a.rich.Clarification(ctx, question, options)
}

func (a richAskAdapter) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	return a.rich.PlaceholderValues(ctx, placeholders)
}

func (a richAskAdapter) FollowUp(ctx context.Context) (string, error) {
	return a.rich.FollowUp(ctx)
}
