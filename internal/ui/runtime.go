// Package ui hosts shared UI runtime helpers: deciding plain vs rich based on
// flags, env, and TTY state.
//
// In S4, "rich" mode falls back to plain. S5 will swap the rich case to a
// bubbletea-backed implementation.
package ui

import (
	"context"
	"io"

	"github.com/sheeki03/neoask/internal/ask"
	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
	"github.com/sheeki03/neoask/internal/ui/plain"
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
}

// SelectPromptIO returns the appropriate ask.PromptIO and renderers for the
// proposal banner / answer screen. In S4 the rich path falls back to plain;
// S5 will replace this with the rich UI implementation.
func SelectPromptIO(opts SelectOptions) (
	ask.PromptIO,
	func(*llm.CommandProposal, *safety.SafetyCheckResult, []ask.FollowUpNote) string,
	func(*llm.AnswerResponse) string,
) {
	// useRichUI is consulted but currently unused in S4 — when S5 wires the
	// rich implementation it will branch here.
	_ = useRichUI(opts)
	plainIO := plain.New(opts.Stdin, opts.Stderr)
	renderer := func(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []ask.FollowUpNote) string {
		converted := make([]plain.FollowUpNote, len(notes))
		for i, n := range notes {
			converted[i] = plain.FollowUpNote{Question: n.Question, Answer: n.Answer}
		}
		return plain.RenderProposal(proposal, result, nil, converted)
	}
	answerRenderer := func(answer *llm.AnswerResponse) string {
		return plain.RenderAnswer(answer, nil)
	}
	return askAdapter{plain: plainIO}, renderer, answerRenderer
}

// useRichUI mirrors src/ui/runtime.ts shouldUseRichUI.
func useRichUI(opts SelectOptions) bool {
	if opts.Verbose {
		return false
	}
	if opts.UI.Mode == "plain" || opts.Plain {
		return false
	}
	if opts.Env != nil {
		if v := opts.Env["CI"]; v != "" && v != "false" {
			return false
		}
		if opts.Env["TERM"] == "dumb" {
			return false
		}
	}
	tty := opts.StdinIsTTY && opts.StdoutIsTTY && opts.StderrIsTTY
	if opts.UI.Mode == "rich" || opts.Rich {
		return tty
	}
	return tty
}

// askAdapter bridges plain.PromptIO to ask.PromptIO.
type askAdapter struct {
	plain plain.PromptIO
}

func (a askAdapter) Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.plain.Decision(ctx, result, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a askAdapter) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	d, err := a.plain.PlaceholderDecision(ctx, proposal)
	return ask.Decision{Type: ask.DecisionType(d.Type), Index: d.Index}, err
}

func (a askAdapter) Edit(ctx context.Context, current string) (string, error) {
	return a.plain.Edit(ctx, current)
}

func (a askAdapter) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	return a.plain.Clarification(ctx, question, options)
}

func (a askAdapter) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	return a.plain.PlaceholderValues(ctx, placeholders)
}

func (a askAdapter) FollowUp(ctx context.Context) (string, error) {
	return a.plain.FollowUp(ctx)
}
