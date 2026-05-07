package plain

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
)

// PromptIO matches internal/ask.PromptIO. Keeping a local copy avoids an
// import cycle (internal/ask depends on internal/ui/plain only via the
// runtime wiring in internal/cli — never directly). The signatures must stay
// in lockstep.
type PromptIO interface {
	Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (Decision, error)
	PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (Decision, error)
	Edit(ctx context.Context, current string) (string, error)
	Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error)
	PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error)
	FollowUp(ctx context.Context) (string, error)
}

// Decision mirrors ask.Decision; defined here to avoid an import cycle.
type Decision struct {
	Type  string
	Index int
}

// New constructs a PromptIO backed by stdin (line-based) + the given output
// writer for prompts.
//
// Tests can pass io.Pipe-backed reader/writer pairs; production wiring uses
// os.Stdin / os.Stderr. The writer is the place prompts are emitted; the
// banner / proposal output goes through the runtime's Output writer.
func New(in io.Reader, out io.Writer) PromptIO {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stderr
	}
	return &prompter{
		in:  bufio.NewReader(in),
		out: out,
	}
}

type prompter struct {
	in  *bufio.Reader
	out io.Writer
}

func (p *prompter) Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (Decision, error) {
	choices := decisionChoices(result, proposal)
	idx, err := p.selectChoice(ctx, i18n.T("ui.plain.decision.message"), choices)
	if err != nil {
		return Decision{}, err
	}
	chosen := choices[idx]
	if chosen.value == "run_alternative" {
		altIdx, err := p.selectAlternative(ctx, proposal)
		if err != nil {
			return Decision{}, err
		}
		return Decision{Type: chosen.value, Index: altIdx}, nil
	}
	return Decision{Type: chosen.value}, nil
}

func (p *prompter) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (Decision, error) {
	choices := placeholderDecisionChoices(proposal)
	idx, err := p.selectChoice(ctx, i18n.T("ui.plain.decision.placeholder_message"), choices)
	if err != nil {
		return Decision{}, err
	}
	chosen := choices[idx]
	if chosen.value == "run_alternative" {
		altIdx, err := p.selectAlternative(ctx, proposal)
		if err != nil {
			return Decision{}, err
		}
		return Decision{Type: chosen.value, Index: altIdx}, nil
	}
	return Decision{Type: chosen.value}, nil
}

func (p *prompter) Edit(ctx context.Context, current string) (string, error) {
	fmt.Fprintf(p.out, "%s [%s]: ", i18n.T("ui.plain.edit.prompt"), current)
	line, err := p.readLine(ctx)
	if err != nil {
		return "", err
	}
	if line == "" {
		return current, nil
	}
	return line, nil
}

func (p *prompter) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	if len(options) == 0 {
		fmt.Fprintf(p.out, "%s: ", question)
		return p.readNonEmpty(ctx)
	}
	choices := make([]choice, 0, len(options)+1)
	for i, opt := range options {
		label := strconv.Itoa(i+1) + ". " + opt.Label
		choices = append(choices, choice{label: label, value: opt.Value})
	}
	choices = append(choices, choice{label: i18n.T("ui.plain.clarification.option_other"), value: "__neoask_other__"})
	idx, err := p.selectChoice(ctx, question, choices)
	if err != nil {
		return "", err
	}
	if choices[idx].value == "__neoask_other__" {
		fmt.Fprintf(p.out, "%s: ", i18n.T("ui.plain.clarification.option_other"))
		return p.readNonEmpty(ctx)
	}
	return choices[idx].value, nil
}

func (p *prompter) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	values := make(map[string]string, len(placeholders))
	for _, ph := range placeholders {
		var prompt string
		if ph.Description != nil && *ph.Description != "" {
			prompt = i18n.T("ui.plain.placeholder.value_prompt_with_description", ph.Prompt, *ph.Description)
		} else {
			prompt = i18n.T("ui.plain.placeholder.value_prompt", ph.Prompt)
		}
		def := ""
		if ph.DefaultValue != nil {
			def = *ph.DefaultValue
		}
		if def != "" {
			fmt.Fprintf(p.out, "%s [%s]: ", prompt, def)
		} else {
			fmt.Fprintf(p.out, "%s: ", prompt)
		}
		line, err := p.readLine(ctx)
		if err != nil {
			return nil, err
		}
		if line == "" {
			line = def
		}
		values[ph.Name] = line
	}
	return values, nil
}

func (p *prompter) FollowUp(ctx context.Context) (string, error) {
	fmt.Fprintf(p.out, "%s: ", i18n.T("ui.plain.follow_up.prompt"))
	return p.readNonEmpty(ctx)
}

// ---- selection helpers ----

type choice struct {
	label string
	value string
}

func (p *prompter) selectChoice(ctx context.Context, message string, choices []choice) (int, error) {
	if len(choices) == 0 {
		return 0, fmt.Errorf("plain: no choices available")
	}
	for {
		fmt.Fprintln(p.out, message)
		for i, c := range choices {
			fmt.Fprintf(p.out, "  %d) %s\n", i+1, c.label)
		}
		fmt.Fprintf(p.out, "[1-%d] (default 1): ", len(choices))
		line, err := p.readLine(ctx)
		if err != nil {
			return 0, err
		}
		if line == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 1 || n > len(choices) {
			fmt.Fprintln(p.out, i18n.T("ui.plain.prompt.invalid_selection"))
			continue
		}
		return n - 1, nil
	}
}

func (p *prompter) selectAlternative(ctx context.Context, proposal *llm.CommandProposal) (int, error) {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return 0, fmt.Errorf("plain: %s", i18n.T("ui.plain.error.no_alternatives"))
	}
	if len(proposal.Alternatives) == 1 {
		return 0, nil
	}
	choices := make([]choice, len(proposal.Alternatives))
	for i, a := range proposal.Alternatives {
		choices[i] = choice{label: strconv.Itoa(i+1) + ". " + a.Label + " — " + a.Command, value: strconv.Itoa(i)}
	}
	return p.selectChoice(ctx, i18n.T("ui.plain.alternative.message"), choices)
}

func (p *prompter) readLine(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	line, err := p.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (p *prompter) readNonEmpty(ctx context.Context) (string, error) {
	for {
		line, err := p.readLine(ctx)
		if err != nil {
			return "", err
		}
		if line != "" {
			return line, nil
		}
		fmt.Fprintln(p.out, i18n.T("ui.plain.prompt.value_required"))
	}
}

// ---- decision choice tables ----

func decisionChoices(result *safety.SafetyCheckResult, proposal *llm.CommandProposal) []choice {
	suggestion := suggestionChoices(proposal)
	verdict := safety.VerdictAllow
	if result != nil {
		verdict = result.Verdict
	}
	switch verdict {
	case safety.VerdictAllow:
		return concat(
			[]choice{{label: i18n.T("ui.plain.decision.run"), value: "run"}},
			suggestion,
			[]choice{
				{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
				{label: i18n.T("ui.plain.decision.follow_up"), value: "follow_up"},
				{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
			},
		)
	case safety.VerdictWarn:
		return concat(
			[]choice{
				{label: i18n.T("ui.plain.decision.safer_alternative"), value: "safer_alternative"},
				{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			},
			suggestion,
			[]choice{
				{label: i18n.T("ui.plain.decision.run"), value: "run"},
				{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
			},
		)
	case safety.VerdictBlock:
		return []choice{
			{label: i18n.T("ui.plain.decision.safer_alternative"), value: "safer_alternative"},
			{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		}
	default: // error
		return []choice{
			{label: i18n.T("ui.plain.decision.retry_safety"), value: "retry_safety"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		}
	}
}

func placeholderDecisionChoices(proposal *llm.CommandProposal) []choice {
	suggestion := suggestionChoices(proposal)
	return concat(
		[]choice{{label: i18n.T("ui.plain.decision.fill_and_run"), value: "run"}},
		suggestion,
		[]choice{
			{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			{label: i18n.T("ui.plain.decision.follow_up"), value: "follow_up"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		},
	)
}

func suggestionChoices(proposal *llm.CommandProposal) []choice {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return nil
	}
	return []choice{{label: i18n.T("ui.plain.decision.run_alternative"), value: "run_alternative"}}
}

func concat(parts ...[]choice) []choice {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]choice, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
