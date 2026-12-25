package rich

import (
	"io"

	"github.com/charmbracelet/colorprofile"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/ui/plain"
)

// BuildOptions is the surface required to construct a rich UI runtime. When
// any of `StdinIsTTY/StdoutIsTTY/StderrIsTTY` is false, BuildRichPromptIO
// falls back to plain.New so the caller can treat rich/plain selection as a
// single decision point.
type BuildOptions struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	StdinIsTTY  bool
	StdoutIsTTY bool
	StderrIsTTY bool
	Width       int
	Request     string
	Mouse       bool
	DryRun      bool
	Profile     colorprofile.Profile

	StdinCtx *llm.StdinContext
}

// Built bundles the constructed PromptIO + matching renderers.
//
// The renderers produce strings that internal/ask flow.go prints through
// runtime.Output before each prompt is invoked. Rich prompts only redraw the
// interactive controls, so the larger proposal banner remains stable in the
// terminal scrollback.
//
// `Rich` is the *rich.PromptIO (which directly satisfies ask.PromptIO) when
// Mode == "rich"; nil otherwise. `Plain` is the ask.PromptIO returned by
// plain.New when Mode == "plain"; nil otherwise. Exactly one of
// {Rich, Plain} is non-nil.
type Built struct {
	Rich             *PromptIO
	Plain            ask.PromptIO
	ProposalRenderer func(*llm.CommandProposal, []FollowUpNote, *ask.CommandChange) string
	Renderer         func(*llm.CommandProposal, *classifier.Result, []FollowUpNote) string
	AnswerRenderer   func(*llm.AnswerResponse) string
	Mode             string // "rich" | "plain"
}

// BuildRichPromptIO constructs a rich UI prompt implementation OR a plain
// fallback when TTY/term conditions aren't met.
//
// Returning the plain implementation here lets the caller treat rich/plain
// selection as a single decision point — see TUI14 in the test matrix.
func BuildRichPromptIO(opts BuildOptions) Built {
	if !(opts.StdinIsTTY && opts.StdoutIsTTY && opts.StderrIsTTY) {
		return buildPlainFallback(opts)
	}
	pio := New(opts.Stdin, opts.Stderr, opts.Width, opts.Mouse, opts.Profile)
	proposalRenderer := func(proposal *llm.CommandProposal, notes []FollowUpNote, change *ask.CommandChange) string {
		return RenderProposalPreview(opts.Width, opts.Request, proposal, opts.StdinCtx, notes, change)
	}
	bannerRenderer := func(proposal *llm.CommandProposal, result *classifier.Result, notes []FollowUpNote) string {
		if result == nil {
			return RenderProposal(opts.Width, opts.Request, proposal, nil, opts.StdinCtx, notes)
		}
		if opts.DryRun {
			return plain.RenderClassification(*result)
		}
		return ""
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		// Answer mode is short-lived; for rich mode we render once to
		// stdout via lipgloss styling. flow.go calls AnswerRenderer and
		// prints to runtime.Output directly.
		return RenderAnswer(opts.Width, answer)
	}
	return Built{
		Rich:             pio,
		ProposalRenderer: proposalRenderer,
		Renderer:         bannerRenderer,
		AnswerRenderer:   answerRenderer,
		Mode:             "rich",
	}
}

func buildPlainFallback(opts BuildOptions) Built {
	plainIO := plain.New(opts.Stdin, opts.Stderr)
	proposalRenderer := func(proposal *llm.CommandProposal, notes []FollowUpNote, _ *ask.CommandChange) string {
		return plain.RenderProposal(proposal, nil, opts.StdinCtx, notes)
	}
	bannerRenderer := func(proposal *llm.CommandProposal, result *classifier.Result, notes []FollowUpNote) string {
		if result == nil {
			return plain.RenderProposal(proposal, nil, opts.StdinCtx, notes)
		}
		return plain.RenderClassification(*result)
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		return plain.RenderAnswer(answer, nil)
	}
	return Built{
		Plain:            plainIO,
		ProposalRenderer: proposalRenderer,
		Renderer:         bannerRenderer,
		AnswerRenderer:   answerRenderer,
		Mode:             "plain",
	}
}
