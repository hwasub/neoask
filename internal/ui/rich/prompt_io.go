package rich

import (
	"context"
	"io"
	"strconv"

	"github.com/hwasub/neoask/internal/ask"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/ui/rich/screens"
)

// PromptIO is the rich (bubbletea) implementation of ask.PromptIO.
//
// It is constructed by BuildRichPromptIO. Each method spins up a short-lived
// tea.Program for that prompt, captures the result, and returns. The latest
// proposal/safety/notes are remembered so subsequent prompts can render the
// full proposal banner inside the prompt screen.
type PromptIO struct {
	in    io.Reader
	out   io.Writer
	width int

	// Latest banner state, populated as Decision/PlaceholderDecision are
	// invoked. Used to render the screen header inside follow-up prompts
	// (Edit/Clarification/PlaceholderValues/FollowUp).
	bannerRequest string
	bannerStdin   *llm.StdinContext
	bannerProposal *llm.CommandProposal
	bannerSafety   *safety.SafetyCheckResult
	bannerNotes    []FollowUpNote
}

// New constructs a PromptIO.
//
// `width` is the terminal width; 0 means "auto-detect inside the program".
func New(in io.Reader, out io.Writer, width int) *PromptIO {
	if width <= 0 {
		width = 100
	}
	return &PromptIO{in: in, out: out, width: width}
}

// SetRequest is called by the runtime wiring once the request is known so the
// banner shows it from the first prompt onwards.
func (p *PromptIO) SetRequest(request string, stdin *llm.StdinContext) {
	p.bannerRequest = request
	p.bannerStdin = stdin
}

func (p *PromptIO) updateBanner(proposal *llm.CommandProposal, result *safety.SafetyCheckResult, notes []FollowUpNote) {
	p.bannerProposal = proposal
	p.bannerSafety = result
	p.bannerNotes = append(p.bannerNotes[:0:0], notes...)
}

func (p *PromptIO) renderBanner() string {
	if p.bannerProposal == nil {
		return ""
	}
	return RenderProposal(p.width, p.bannerRequest, p.bannerProposal, p.bannerSafety, p.bannerStdin, p.bannerNotes)
}

// Decision implements ask.PromptIO.Decision.
func (p *PromptIO) Decision(ctx context.Context, result *safety.SafetyCheckResult, proposal *llm.CommandProposal) (ask.Decision, error) {
	if err := ctx.Err(); err != nil {
		return ask.Decision{}, err
	}
	notes := p.bannerNotes
	p.updateBanner(proposal, result, notes)
	choices := decisionChoices(result, proposal)
	return p.runDecision(i18n.T("ui.rich.prompt.decision_title"), choices, proposal)
}

// PlaceholderDecision implements ask.PromptIO.PlaceholderDecision.
func (p *PromptIO) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	if err := ctx.Err(); err != nil {
		return ask.Decision{}, err
	}
	notes := p.bannerNotes
	p.updateBanner(proposal, nil, notes)
	choices := placeholderDecisionChoices(proposal)
	return p.runDecision(i18n.T("ui.rich.prompt.placeholder_title"), choices, proposal)
}

func (p *PromptIO) runDecision(title string, choices []choiceEntry, proposal *llm.CommandProposal) (ask.Decision, error) {
	view := make([]screens.Choice, len(choices))
	for i, c := range choices {
		view[i] = screens.Choice{Label: c.label, Value: c.value, Hotkey: decisionHotkey(c.value)}
	}
	model := screens.NewChoiceModel(p.renderBanner(), title, view)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return ask.Decision{}, err
	}
	cm := final.(screens.ChoiceModel)
	if cm.Cancelled() {
		return ask.Decision{Type: ask.DecisionCancel}, nil
	}
	chosen := choices[cm.SelectedIndex()]
	if chosen.value == "run_alternative" {
		altIdx, err := p.selectAlternative(proposal)
		if err != nil {
			return ask.Decision{}, err
		}
		return ask.Decision{Type: ask.DecisionType(chosen.value), Index: altIdx}, nil
	}
	return ask.Decision{Type: ask.DecisionType(chosen.value)}, nil
}

func (p *PromptIO) selectAlternative(proposal *llm.CommandProposal) (int, error) {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return 0, apperrors.UserCancelled("ui.plain.error.no_alternatives")
	}
	if len(proposal.Alternatives) == 1 {
		return 0, nil
	}
	view := make([]screens.Choice, len(proposal.Alternatives))
	for i, a := range proposal.Alternatives {
		view[i] = screens.Choice{
			Label:  strconv.Itoa(i+1) + ". " + a.Label + " — " + a.Command,
			Value:  strconv.Itoa(i),
			Hotkey: strconv.Itoa(i + 1),
		}
	}
	model := screens.NewChoiceModel(p.renderBanner(), i18n.T("ui.rich.prompt.alternative_title"), view)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return 0, err
	}
	cm := final.(screens.ChoiceModel)
	if cm.Cancelled() {
		return 0, nil
	}
	return cm.SelectedIndex(), nil
}

// Edit implements ask.PromptIO.Edit.
func (p *PromptIO) Edit(ctx context.Context, current string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	model := screens.NewTextInputModel(
		p.renderBanner(),
		i18n.T("ui.rich.prompt.edit_title"),
		i18n.T("ui.rich.prompt.edit_description"),
		current,
		i18n.T("ui.rich.prompt.edit_submit"),
		false,
	)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return "", err
	}
	tm := final.(screens.TextInputModel)
	if tm.Cancelled() {
		return current, apperrors.UserCancelled("error.user_cancelled.default")
	}
	if tm.Value() == "" {
		return current, nil
	}
	return tm.Value(), nil
}

// Clarification implements ask.PromptIO.Clarification.
func (p *PromptIO) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(options) == 0 {
		model := screens.NewTextInputModel(
			p.renderBanner(),
			question,
			"",
			"",
			i18n.T("ui.rich.prompt.continue_submit"),
			false,
		)
		final, err := runProgram(model, runOptions{in: p.in, out: p.out})
		if err != nil {
			return "", err
		}
		tm := final.(screens.TextInputModel)
		if tm.Cancelled() {
			return "", apperrors.UserCancelled("error.user_cancelled.default")
		}
		return tm.Value(), nil
	}
	view := make([]screens.Choice, 0, len(options)+1)
	for i, opt := range options {
		view = append(view, screens.Choice{
			Label:  strconv.Itoa(i+1) + ". " + opt.Label,
			Value:  opt.Value,
			Hotkey: strconv.Itoa(i + 1),
		})
	}
	otherSentinel := "__neoask_other__"
	view = append(view, screens.Choice{
		Label:  i18n.T("ui.plain.clarification.option_other"),
		Value:  otherSentinel,
		Hotkey: strconv.Itoa(len(options) + 1),
	})
	model := screens.NewChoiceModel(p.renderBanner(), question, view)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return "", err
	}
	cm := final.(screens.ChoiceModel)
	if cm.Cancelled() {
		return "", apperrors.UserCancelled("error.user_cancelled.default")
	}
	chosen := view[cm.SelectedIndex()]
	if chosen.Value == otherSentinel {
		freeModel := screens.NewTextInputModel(
			p.renderBanner(),
			i18n.T("ui.plain.clarification.option_other"),
			"",
			"",
			i18n.T("ui.rich.prompt.continue_submit"),
			false,
		)
		freeFinal, err := runProgram(freeModel, runOptions{in: p.in, out: p.out})
		if err != nil {
			return "", err
		}
		ftm := freeFinal.(screens.TextInputModel)
		if ftm.Cancelled() {
			return "", apperrors.UserCancelled("error.user_cancelled.default")
		}
		return ftm.Value(), nil
	}
	return chosen.Value, nil
}

// PlaceholderValues implements ask.PromptIO.PlaceholderValues.
func (p *PromptIO) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fields := make([]screens.PlaceholderField, len(placeholders))
	for i, ph := range placeholders {
		desc := ""
		if ph.Description != nil {
			desc = *ph.Description
		}
		def := ""
		if ph.DefaultValue != nil {
			def = *ph.DefaultValue
		}
		fields[i] = screens.PlaceholderField{Name: ph.Name, Description: desc, Default: def}
	}
	model := screens.NewPlaceholderFormModel(p.renderBanner(), fields)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return nil, err
	}
	pm := final.(screens.PlaceholderFormModel)
	if pm.Cancelled() {
		return nil, apperrors.UserCancelled("error.user_cancelled.default")
	}
	return pm.Values(), nil
}

// FollowUp implements ask.PromptIO.FollowUp.
func (p *PromptIO) FollowUp(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	model := screens.NewTextInputModel(
		p.renderBanner(),
		i18n.T("ui.rich.prompt.follow_up_title"),
		"",
		"",
		i18n.T("ui.rich.prompt.follow_up_submit"),
		false,
	)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return "", err
	}
	tm := final.(screens.TextInputModel)
	if tm.Cancelled() {
		return "", apperrors.UserCancelled("error.user_cancelled.default")
	}
	return tm.Value(), nil
}

// ---- decision choice tables ----------------------------------------------
//
// Mirrors plain.decisionChoices / plain.placeholderDecisionChoices but with
// the rich-UI labels + canonical hotkeys.

type choiceEntry struct {
	label string
	value string
}

func decisionChoices(result *safety.SafetyCheckResult, proposal *llm.CommandProposal) []choiceEntry {
	suggestion := suggestionChoices(proposal)
	verdict := safety.VerdictAllow
	if result != nil {
		verdict = result.Verdict
	}
	switch verdict {
	case safety.VerdictAllow:
		return concat(
			[]choiceEntry{{label: i18n.T("ui.plain.decision.run"), value: "run"}},
			suggestion,
			[]choiceEntry{
				{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
				{label: i18n.T("ui.plain.decision.follow_up"), value: "follow_up"},
				{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
			},
		)
	case safety.VerdictWarn:
		return concat(
			[]choiceEntry{
				{label: i18n.T("ui.plain.decision.safer_alternative"), value: "safer_alternative"},
				{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			},
			suggestion,
			[]choiceEntry{
				{label: i18n.T("ui.plain.decision.run"), value: "run"},
				{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
			},
		)
	case safety.VerdictBlock:
		return []choiceEntry{
			{label: i18n.T("ui.plain.decision.safer_alternative"), value: "safer_alternative"},
			{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		}
	default: // error
		return []choiceEntry{
			{label: i18n.T("ui.plain.decision.retry_safety"), value: "retry_safety"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		}
	}
}

func placeholderDecisionChoices(proposal *llm.CommandProposal) []choiceEntry {
	suggestion := suggestionChoices(proposal)
	return concat(
		[]choiceEntry{{label: i18n.T("ui.plain.decision.fill_and_run"), value: "run"}},
		suggestion,
		[]choiceEntry{
			{label: i18n.T("ui.plain.decision.edit"), value: "edit"},
			{label: i18n.T("ui.plain.decision.follow_up"), value: "follow_up"},
			{label: i18n.T("ui.plain.decision.cancel"), value: "cancel"},
		},
	)
}

func suggestionChoices(proposal *llm.CommandProposal) []choiceEntry {
	if proposal == nil || len(proposal.Alternatives) == 0 {
		return nil
	}
	return []choiceEntry{{label: i18n.T("ui.plain.decision.run_alternative"), value: "run_alternative"}}
}

func concat(parts ...[]choiceEntry) []choiceEntry {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make([]choiceEntry, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// decisionHotkey mirrors src/ui/rich/choiceHelpers.ts decisionHotkey. The
// switch is exhaustive over ask.DecisionType: a future variant added
// without a hotkey here would silently collide with cancel ("q"). The
// companion test TestDecisionHotkeyExhaustive asserts every DecisionType
// maps to a unique hotkey so that regression is caught at CI time.
func decisionHotkey(value string) string {
	switch ask.DecisionType(value) {
	case ask.DecisionRun:
		return "r"
	case ask.DecisionRunAlternative:
		return "a"
	case ask.DecisionEdit:
		return "e"
	case ask.DecisionFollowUp:
		return "f"
	case ask.DecisionSaferAlternative:
		return "s"
	case ask.DecisionRetrySafety:
		return "t"
	case ask.DecisionCancel:
		return "q"
	default:
		// Reached only if an unknown DecisionType slips in. Companion test
		// asserts no real type lands here; a runtime fall-through still
		// maps to cancel so the user can always quit.
		return "q"
	}
}
