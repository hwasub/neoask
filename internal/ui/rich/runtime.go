package rich

import (
	"io"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui/plain"
)

// BuildOptions is the surface required to construct a rich UI runtime.
//
// `StdinIsTTY/StdoutIsTTY/StderrIsTTY` mirror what the CLI already detects.
// When any of them is false, BuildRichPromptIO falls back to plain.New so the
// caller can treat rich/plain selection as a single decision point.
type BuildOptions struct {
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	StdinIsTTY  bool
	StdoutIsTTY bool
	StderrIsTTY bool
	Width       int

	// Request and Stdin (LLM) are forwarded into the PromptIO so the banner
	// shows the original request from the first prompt onwards.
	Request   string
	StdinCtx  *llm.StdinContext
}

// Built bundles the constructed PromptIO + matching renderers.
//
// The renderers produce strings that internal/ask flow.go prints through
// runtime.Output BEFORE each prompt is invoked. In rich mode we return
// always-empty strings: the rich PromptIO renders the banner inside its own
// program. The proposal/safety/notes are still threaded through to the
// PromptIO for the screen header.
//
// `Rich` is the *rich.PromptIO (which directly satisfies ask.PromptIO) when
// Mode == "rich"; nil otherwise. `Plain` is the ask.PromptIO returned by
// plain.New when Mode == "plain"; nil otherwise. Exactly one of
// {Rich, Plain} is non-nil.
type Built struct {
	Rich           *PromptIO
	Plain          ask.PromptIO
	Renderer       func(*llm.CommandProposal, *safety.SafetyCheckResult, []FollowUpNote) string
	AnswerRenderer func(*llm.AnswerResponse) string
	Mode           string // "rich" | "plain"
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
	pio := New(opts.Stdin, opts.Stderr, opts.Width)
	pio.SetRequest(opts.Request, opts.StdinCtx)
	// Track the latest banner state so subsequent prompts can render the
	// proposal+safety pane as their header.
	bannerRenderer := func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []FollowUpNote) string {
		pio.updateBanner(proposal, result, notes)
		return "" // rich UI emits banners through the program, not stdout
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		// Answer mode is short-lived; for rich mode we render once to
		// stdout via lipgloss styling. flow.go calls AnswerRenderer and
		// prints to runtime.Output directly.
		return RenderAnswer(opts.Width, answer)
	}
	return Built{
		Rich:           pio,
		Renderer:       bannerRenderer,
		AnswerRenderer: answerRenderer,
		Mode:           "rich",
	}
}

func buildPlainFallback(opts BuildOptions) Built {
	plainIO := plain.New(opts.Stdin, opts.Stderr)
	bannerRenderer := func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []FollowUpNote) string {
		converted := make([]plain.FollowUpNote, len(notes))
		for i, n := range notes {
			converted[i] = plain.FollowUpNote{Question: n.Question, Answer: n.Answer}
		}
		return plain.RenderProposal(proposal, result, opts.StdinCtx, converted)
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		return plain.RenderAnswer(answer, nil)
	}
	return Built{
		Plain:          plainIO,
		Renderer:       bannerRenderer,
		AnswerRenderer: answerRenderer,
		Mode:           "plain",
	}
}
