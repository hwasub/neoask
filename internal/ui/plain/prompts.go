package plain

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	decisionpolicy "github.com/hwasub/neoask/internal/ui/decision"
)

// New constructs an ask.PromptIO backed by stdin (line-based) + the given
// output writer for prompts.
//
// Tests can pass io.Pipe-backed reader/writer pairs; production wiring uses
// os.Stdin / os.Stderr. The writer is the place prompts are emitted; the
// banner / proposal output goes through the runtime's Output writer.
func New(in io.Reader, out io.Writer) ask.PromptIO {
	return newPrompter(in, out, false)
}

func NewInteractive(in io.Reader, out io.Writer) ask.PromptIO {
	return newPrompter(in, out, true)
}

func newPrompter(in io.Reader, out io.Writer, canCopy bool) *prompter {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stderr
	}
	return &prompter{
		source:  in,
		in:      bufio.NewReader(in),
		out:     out,
		canCopy: canCopy,
	}
}

type prompter struct {
	source  io.Reader
	canCopy bool
	in      *bufio.Reader
	out     io.Writer
}

func (p *prompter) freshInput() error {
	fresh, err := decisionpolicy.FreshInput(p.source)
	if fresh {
		p.in.Reset(p.source)
	}
	return err
}

func (p *prompter) Decision(ctx context.Context, result *classifier.Result, proposal *llm.CommandProposal, options ask.DecisionContext) (ask.Decision, error) {
	policyOptions := decisionpolicy.Options{CanGoBack: options.CanGoBack, CanCopy: p.canCopy}
	policyChoices := decisionpolicy.Choices(result, proposal, policyOptions)
	choices := adaptDecisionChoices(policyChoices)
	if result != nil && ask.RequiresHighRiskConfirmation(result) {
		fmt.Fprintln(p.out, i18n.T("ui.shared.numeric_confirmation"))
	}
	defaultIndex := decisionpolicy.DefaultIndex(result, policyChoices)
	for {
		idx, err := p.selectChoice(ctx, i18n.T("ui.plain.decision.message"), choices, defaultIndex)
		if err != nil {
			return ask.Decision{}, err
		}
		chosen := policyChoices[idx].Value
		switch chosen {
		case decisionpolicy.Copy:
			fmt.Fprintln(p.out, decisionpolicy.RequestCopy(p.out, proposal.Command))
		case ask.DecisionRunAlternative:
			altIdx, err := p.selectAlternative(ctx, proposal)
			if err != nil {
				return ask.Decision{}, err
			}
			return ask.Decision{Type: chosen, Index: altIdx}, nil
		default:
			return ask.Decision{Type: chosen}, nil
		}
	}
}

func (p *prompter) ConfirmHighRisk(ctx context.Context, _ *classifier.Result, _ *llm.CommandProposal, challenge ask.ConfirmationChallenge) (ask.ConfirmationResult, error) {
	return p.confirmNumeric(ctx, i18n.T("ui.shared.confirmation.heading"), i18n.T("ui.shared.confirmation.warning"), "", challenge)
}

func (p *prompter) SelectSecretDisclosure(ctx context.Context, request ask.SecretDisclosureRequest) (ask.SecretDisclosureSelection, error) {
	fmt.Fprintln(p.out, i18n.T("ui.shared.secret.detected", len(request.Findings), request.Provider, request.Model))
	for index, finding := range request.Findings {
		fmt.Fprintf(p.out, "  [%d] %s · %s · %s · %s\n", index+1, finding.Kind, finding.Confidence, finding.Masked, finding.Fingerprint)
	}
	for {
		fmt.Fprint(p.out, i18n.T("ui.plain.secret.selection_prompt")+" ")
		value, err := p.readLine(ctx)
		if err != nil {
			return ask.SecretDisclosureSelection{}, err
		}
		selection, valid := parseSecretSelection(value, request.Findings)
		if valid {
			return selection, nil
		}
		fmt.Fprintln(p.out, i18n.T("ui.plain.prompt.invalid_selection"))
	}
}

func (p *prompter) ConfirmSecretDisclosure(ctx context.Context, request ask.SecretDisclosureRequest, selected []redact.Finding, challenge ask.ConfirmationChallenge) (ask.ConfirmationResult, error) {
	return p.confirmNumeric(
		ctx,
		i18n.T("ui.shared.secret.confirm_heading"),
		i18n.T("ui.shared.secret.confirm_warning"),
		i18n.T("ui.shared.secret.confirm_subject", len(selected), request.Provider, request.Model),
		challenge,
	)
}

func (p *prompter) confirmNumeric(ctx context.Context, heading, warning, subject string, challenge ask.ConfirmationChallenge) (ask.ConfirmationResult, error) {
	fmt.Fprintln(p.out, heading)
	fmt.Fprintln(p.out, warning)
	if subject != "" {
		fmt.Fprintln(p.out, "❯ "+subject)
	}
	if err := p.freshInput(); err != nil {
		return ask.ConfirmationResult{}, err
	}
	fmt.Fprintln(p.out, i18n.T("ui.shared.confirmation.target", challenge.Expected))
	fmt.Fprintln(p.out, formatConfirmationChoices(challenge.Choices))
	for {
		fmt.Fprint(p.out, i18n.T("ui.shared.confirmation.prompt")+" ")
		value, err := p.readLine(ctx)
		if err != nil {
			return ask.ConfirmationResult{}, err
		}
		if value == challenge.Expected {
			return ask.ConfirmationResult{Confirmed: true, Method: ask.ConfirmationTyped}, nil
		}
		fmt.Fprintln(p.out, i18n.T("ui.shared.confirmation.mismatch"))
	}
}

func parseSecretSelection(value string, findings []redact.Finding) (ask.SecretDisclosureSelection, bool) {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	switch decisionpolicy.LatinKeys(trimmed) {
	case "":
		return ask.SecretDisclosureSelection{}, true
	case "q", "quit", "cancel":
		return ask.SecretDisclosureSelection{Aborted: true}, true
	case "all":
		approved := make([]string, len(findings))
		for index, finding := range findings {
			approved[index] = finding.Fingerprint
		}
		return ask.SecretDisclosureSelection{ApprovedFingerprints: approved}, true
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool { return r == ',' || r == ' ' })
	if len(parts) == 0 {
		return ask.SecretDisclosureSelection{}, false
	}
	approved := make([]string, 0, len(parts))
	seen := map[int]struct{}{}
	for _, part := range parts {
		index, err := strconv.Atoi(part)
		if err != nil || index < 1 || index > len(findings) {
			return ask.SecretDisclosureSelection{}, false
		}
		if _, exists := seen[index]; exists {
			continue
		}
		seen[index] = struct{}{}
		approved = append(approved, findings[index-1].Fingerprint)
	}
	return ask.SecretDisclosureSelection{ApprovedFingerprints: approved}, true
}

func formatConfirmationChoices(choices []string) string {
	formatted := make([]string, len(choices))
	for index, choice := range choices {
		formatted[index] = "[" + choice + "]"
	}
	return strings.Join(formatted, " ")
}

func (p *prompter) ExecutionFailure(ctx context.Context, failure ask.ExecutionFailure, _ *llm.CommandProposal) (ask.Decision, error) {
	if failure.StartError != "" {
		fmt.Fprintln(p.out, failure.StartError)
	}
	choices := []choice{
		{label: i18n.T("ui.shared.decision.follow_up_error"), value: string(ask.DecisionFollowUp)},
		{label: i18n.T("ui.shared.decision.edit_retry"), value: string(ask.DecisionEdit)},
		{label: i18n.T("ui.shared.decision.close"), value: string(ask.DecisionCancel)},
	}
	index, err := p.selectChoice(ctx, i18n.T("ui.plain.execution.failure_actions"), choices, 0)
	if err != nil {
		return ask.Decision{}, err
	}
	return ask.Decision{Type: ask.DecisionType(choices[index].value)}, nil
}

func (p *prompter) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	choices := placeholderDecisionChoices(proposal)
	idx, err := p.selectChoice(ctx, i18n.T("ui.plain.decision.placeholder_message"), choices, 0)
	if err != nil {
		return ask.Decision{}, err
	}
	chosen := choices[idx]
	if chosen.value == "run_alternative" {
		altIdx, err := p.selectAlternative(ctx, proposal)
		if err != nil {
			return ask.Decision{}, err
		}
		return ask.Decision{Type: ask.DecisionType(chosen.value), Index: altIdx}, nil
	}
	return ask.Decision{Type: ask.DecisionType(chosen.value)}, nil
}

func (p *prompter) Edit(ctx context.Context, current string) (string, error) {
	// Render the current command on its own line(s) and accept input on a
	// clean cue. The bracketed-default form ("Edit command [<long cmd>]: ")
	// wrapped unpredictably for long commands and broke entirely on commands
	// containing newlines.
	fmt.Fprintln(p.out, i18n.T("ui.plain.edit.prompt"))
	fmt.Fprintln(p.out, i18n.T("ui.plain.edit.current_label"))
	fmt.Fprintln(p.out, Indent(current, 2))
	fmt.Fprintln(p.out, i18n.T("ui.plain.edit.unchanged_hint"))
	fmt.Fprint(p.out, i18n.T("ui.plain.edit.input_cue"))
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
	idx, err := p.selectChoice(ctx, question, choices, 0)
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
		for {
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
			if line != "" {
				values[ph.Name] = line
				break
			}
			fmt.Fprintln(p.out, i18n.T("ui.plain.prompt.value_required"))
		}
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

func (p *prompter) selectChoice(ctx context.Context, message string, choices []choice, defaultIndex int) (int, error) {
	if len(choices) == 0 {
		return 0, fmt.Errorf("plain: no choices available")
	}
	for {
		fmt.Fprintln(p.out, message)
		for i, c := range choices {
			fmt.Fprintf(p.out, "  %d) %s\n", i+1, c.label)
		}
		// The visual order is stable, while defaultIndex follows the verdict.
		// Echo the effective default so Enter is never ambiguous.
		if err := p.freshInput(); err != nil {
			return 0, err
		}
		fmt.Fprint(p.out, i18n.T("ui.plain.prompt.choice_input", len(choices), choices[defaultIndex].label))
		line, err := p.readLine(ctx)
		if err != nil {
			return 0, err
		}
		if line == "" {
			return defaultIndex, nil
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
	return p.selectChoice(ctx, i18n.T("ui.plain.alternative.message"), choices, 0)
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

func placeholderDecisionChoices(proposal *llm.CommandProposal) []choice {
	return adaptDecisionChoices(decisionpolicy.PlaceholderChoices(proposal))
}

func adaptDecisionChoices(in []decisionpolicy.Choice) []choice {
	out := make([]choice, len(in))
	for i, c := range in {
		out[i] = choice{label: c.Label, value: string(c.Value)}
	}
	return out
}
