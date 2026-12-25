// Package ui hosts shared UI runtime helpers: deciding plain vs rich based on
// flags, env, and TTY state.
//
// Selection decision points (TUI9..TUI13 / shouldUseRichUI):
//
//	--plain flag -> plain
//	--verbose flag -> plain (debug output is line-oriented)
//	ui.mode=plain -> plain
//	CI env (CI=true || GITHUB_ACTIONS=true) -> plain
//	TERM=dumb -> plain
//	TTY missing on stdin/stdout/stderr -> plain
//	--rich flag OR ui.mode=rich OR ui.mode=auto -> rich (subject to above)
package ui

import (
	"io"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/ui/plain"
	"github.com/hwasub/neoask/internal/ui/rich"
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
	DryRun      bool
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
// When useRichUI returns true AND every stream is a TTY, the rich
// bubbletea-backed PromptIO is constructed. Otherwise the plain
// implementation is used.
func SelectPromptIO(opts SelectOptions) (
	ask.PromptIO,
	func(*llm.CommandProposal, []ask.FollowUpNote, *ask.CommandChange) string,
	func(*llm.CommandProposal, *classifier.Result, []ask.FollowUpNote) string,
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
			Mouse:       opts.UI.Mouse != "off",
			DryRun:      opts.DryRun,
			Profile:     ColorProfile(opts.UI.Color, opts.Env, opts.Stderr),
			StdinCtx:    opts.StdinCtx,
		})
		if built.Mode == "rich" {
			return built.Rich, built.ProposalRenderer, built.Renderer, built.AnswerRenderer, ModeRich
		}
		return built.Plain, built.ProposalRenderer, built.Renderer, built.AnswerRenderer, ModePlain
	}
	return buildPlain(opts)
}

func buildPlain(opts SelectOptions) (
	ask.PromptIO,
	func(*llm.CommandProposal, []ask.FollowUpNote, *ask.CommandChange) string,
	func(*llm.CommandProposal, *classifier.Result, []ask.FollowUpNote) string,
	func(*llm.AnswerResponse) string,
	Mode,
) {
	newPrompt := plain.New
	if opts.Interactive() {
		newPrompt = plain.NewInteractive
	}
	plainIO := newPrompt(opts.Stdin, opts.Stderr)
	proposalRenderer := func(proposal *llm.CommandProposal, notes []ask.FollowUpNote, _ *ask.CommandChange) string {
		return plain.RenderProposal(proposal, nil, opts.StdinCtx, notes)
	}
	renderer := func(proposal *llm.CommandProposal, result *classifier.Result, notes []ask.FollowUpNote) string {
		if result == nil {
			return plain.RenderProposal(proposal, nil, opts.StdinCtx, notes)
		}
		// Proposal already printed via ProposalRenderer; only append classification.
		return plain.RenderClassification(*result)
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		return plain.RenderAnswer(answer, opts.StdinCtx)
	}
	return plainIO, proposalRenderer, renderer, answerRenderer, ModePlain
}

// useRichUI returns true when rich UI should be used. See the package doc for
// the full decision priority.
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
	return opts.Interactive() && (opts.UI.Mode == "rich" || opts.Rich || opts.UI.Mode == "auto" || opts.UI.Mode == "")
}

func (opts SelectOptions) Interactive() bool {
	return opts.StdinIsTTY && opts.StdoutIsTTY && opts.StderrIsTTY &&
		!platform.IsCI(opts.Env) && opts.Env["TERM"] != "dumb"
}
