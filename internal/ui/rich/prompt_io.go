package rich

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/classifier"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	decisionpolicy "github.com/hwasub/neoask/internal/ui/decision"
	"github.com/hwasub/neoask/internal/ui/rich/screens"
)

// PromptIO is the rich (bubbletea) implementation of ask.PromptIO.
//
// It is constructed by BuildRichPromptIO. Each method spins up a short-lived
// tea.Program for the interactive controls, captures the result, and returns.
// Static proposal output is rendered separately so it is not redrawn on every
// key press.
type PromptIO struct {
	in    io.Reader
	out   io.Writer
	width int
	mouse bool
}

// New constructs a PromptIO.
func New(in io.Reader, out io.Writer, width int, mouse bool) *PromptIO {
	return &PromptIO{in: in, out: out, width: width, mouse: mouse}
}

// Decision implements ask.PromptIO.Decision.
func (p *PromptIO) Decision(ctx context.Context, result *classifier.Result, proposal *llm.CommandProposal, options ask.DecisionContext) (ask.Decision, error) {
	if err := ctx.Err(); err != nil {
		return ask.Decision{}, err
	}
	policyOptions := decisionpolicy.Options{CanGoBack: options.CanGoBack, CanCopy: true}
	policyChoices := decisionpolicy.Choices(result, proposal, policyOptions)
	choices := decisionChoices(result, policyChoices)
	defaultIndex := decisionpolicy.DefaultIndex(result, policyChoices)
	return p.runDecision(i18n.T("ui.rich.prompt.decision_title"), choices, proposal, defaultIndex, func(width int) (string, string) {
		return renderDecisionHeader(width, proposal, result, options.FollowUpNotes), RenderClassificationDetails(width, result)
	})
}

func (p *PromptIO) ConfirmHighRisk(ctx context.Context, _ *classifier.Result, proposal *llm.CommandProposal, challenge ask.ConfirmationChallenge) (ask.ConfirmationResult, error) {
	if err := ctx.Err(); err != nil {
		return ask.ConfirmationResult{}, err
	}
	model := screens.NewConfirmationModel(
		i18n.T("ui.shared.confirmation.heading"),
		i18n.T("ui.shared.confirmation.warning"),
		proposal.Command,
		challenge.Expected,
		challenge.Choices,
	).WithMouse(p.mouse)
	final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
	if err != nil {
		return ask.ConfirmationResult{}, err
	}
	resultModel := final.(screens.ConfirmationModel)
	if !resultModel.Confirmed() || resultModel.Cancelled() {
		return ask.ConfirmationResult{}, nil
	}
	method := ask.ConfirmationTyped
	if resultModel.Clicked() {
		method = ask.ConfirmationClicked
	}
	return ask.ConfirmationResult{Confirmed: true, Method: method}, nil
}

func (p *PromptIO) SelectSecretDisclosure(ctx context.Context, request ask.SecretDisclosureRequest) (ask.SecretDisclosureSelection, error) {
	if err := ctx.Err(); err != nil {
		return ask.SecretDisclosureSelection{}, err
	}
	header := renderSecretFindings(request)
	index, cancelled, err := p.runSecretChoice(header, i18n.T("ui.rich.secret.title"), []screens.Choice{
		{Label: i18n.T("ui.shared.secret.redact_all"), Value: "redact", Hotkey: "r", Hint: i18n.T("ui.rich.choice.recommended")},
		{Label: i18n.T("ui.shared.secret.choose"), Value: "choose", Hotkey: "s"},
		{Label: i18n.T("ui.shared.decision.cancel"), Value: "cancel", Hotkey: "q"},
	}, 0)
	if err != nil {
		return ask.SecretDisclosureSelection{}, err
	}
	if cancelled || index == 2 {
		return ask.SecretDisclosureSelection{Aborted: true}, nil
	}
	if index == 0 {
		return ask.SecretDisclosureSelection{}, nil
	}
	approved := make([]string, 0, len(request.Findings))
	for findingIndex, finding := range request.Findings {
		title := i18n.T("ui.rich.secret.item_title", findingIndex+1, len(request.Findings))
		itemHeader := formatSecretFinding(findingIndex, finding)
		choice, itemCancelled, err := p.runSecretChoice(itemHeader, title, []screens.Choice{
			{Label: i18n.T("ui.shared.secret.redact_one"), Value: "redact", Hotkey: "r", Hint: i18n.T("ui.rich.choice.recommended")},
			{Label: i18n.T("ui.shared.secret.send_once"), Value: "send", Hotkey: "s"},
			{Label: i18n.T("ui.shared.decision.cancel"), Value: "cancel", Hotkey: "q"},
		}, 0)
		if err != nil {
			return ask.SecretDisclosureSelection{}, err
		}
		if itemCancelled || choice == 2 {
			return ask.SecretDisclosureSelection{Aborted: true}, nil
		}
		if choice == 1 {
			approved = append(approved, finding.Fingerprint)
		}
	}
	return ask.SecretDisclosureSelection{ApprovedFingerprints: approved}, nil
}

func (p *PromptIO) ConfirmSecretDisclosure(ctx context.Context, request ask.SecretDisclosureRequest, selected []redact.Finding, challenge ask.ConfirmationChallenge) (ask.ConfirmationResult, error) {
	if err := ctx.Err(); err != nil {
		return ask.ConfirmationResult{}, err
	}
	subject := i18n.T("ui.shared.secret.confirm_subject", len(selected), request.Provider, request.Model)
	model := screens.NewConfirmationModel(
		i18n.T("ui.shared.secret.confirm_heading"),
		i18n.T("ui.shared.secret.confirm_warning"),
		subject,
		challenge.Expected,
		challenge.Choices,
	).WithMouse(p.mouse)
	final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
	if err != nil {
		return ask.ConfirmationResult{}, err
	}
	resultModel := final.(screens.ConfirmationModel)
	if !resultModel.Confirmed() || resultModel.Cancelled() {
		return ask.ConfirmationResult{}, nil
	}
	method := ask.ConfirmationTyped
	if resultModel.Clicked() {
		method = ask.ConfirmationClicked
	}
	return ask.ConfirmationResult{Confirmed: true, Method: method}, nil
}

func (p *PromptIO) runSecretChoice(header, title string, choices []screens.Choice, defaultIndex int) (int, bool, error) {
	model := screens.NewChoiceModel(header, title, choices).WithCursor(defaultIndex)
	final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
	if err != nil {
		return 0, false, err
	}
	result := final.(screens.ChoiceModel)
	return result.SelectedIndex(), result.Cancelled(), nil
}

func renderSecretFindings(request ask.SecretDisclosureRequest) string {
	var out strings.Builder
	out.WriteString(i18n.T("ui.shared.secret.detected", len(request.Findings), request.Provider, request.Model))
	for index, finding := range request.Findings {
		out.WriteString("\n")
		out.WriteString(formatSecretFinding(index, finding))
	}
	return out.String()
}

func formatSecretFinding(index int, finding redact.Finding) string {
	return fmt.Sprintf("  [%d] %s · %s · %s · %s", index+1, finding.Kind, finding.Confidence, finding.Masked, finding.Fingerprint)
}

func (p *PromptIO) ExecutionFailure(ctx context.Context, failure ask.ExecutionFailure, proposal *llm.CommandProposal) (ask.Decision, error) {
	if err := ctx.Err(); err != nil {
		return ask.Decision{}, err
	}
	choices := []choiceEntry{
		{label: i18n.T("ui.shared.decision.follow_up_error"), value: string(ask.DecisionFollowUp)},
		{label: i18n.T("ui.shared.decision.edit_retry"), value: string(ask.DecisionEdit)},
		{label: i18n.T("ui.shared.decision.close"), value: string(ask.DecisionCancel)},
	}
	return p.runDecision(i18n.T("ui.rich.prompt.failure_title"), choices, proposal, 0, func(width int) (string, string) {
		message := RenderExecutionResult(width, failure.Result)
		if failure.StartError != "" {
			message = defaultStyles.Error.Width(renderWidth(width)).Render(failure.StartError)
		}
		return renderCommandLine(width, proposal.Command) + "\n" + message, ""
	})
}

// PlaceholderDecision implements ask.PromptIO.PlaceholderDecision.
func (p *PromptIO) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (ask.Decision, error) {
	if err := ctx.Err(); err != nil {
		return ask.Decision{}, err
	}
	choices := placeholderDecisionChoices(proposal)
	return p.runDecision(i18n.T("ui.rich.prompt.placeholder_title"), choices, proposal, 0, func(width int) (string, string) {
		return RenderProposalPreview(width, "", proposal, nil, nil, nil), ""
	})
}

func (p *PromptIO) runDecision(title string, choices []choiceEntry, proposal *llm.CommandProposal, defaultIndex int, layout func(int) (string, string)) (ask.Decision, error) {
	view := decisionView(choices, defaultIndex)
	prompt := title
	for {
		model := screens.NewChoiceModel("", prompt, view).WithCursor(defaultIndex).WithLayout(p.width, layout)
		final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
		if err != nil {
			return ask.Decision{}, err
		}
		cm := final.(screens.ChoiceModel)
		if cm.Cancelled() {
			return ask.Decision{Type: ask.DecisionCancel}, nil
		}
		chosen := ask.DecisionType(choices[cm.SelectedIndex()].value)
		switch chosen {
		case decisionpolicy.Copy:
			prompt = title + " · " + decisionpolicy.RequestCopy(p.out, proposal.Command)
		case ask.DecisionRunAlternative:
			alternativeIndex, err := p.selectAlternative(proposal)
			if err != nil {
				return ask.Decision{}, err
			}
			if alternativeIndex < 0 {
				continue
			}
			return ask.Decision{Type: chosen, Index: alternativeIndex}, nil
		default:
			return ask.Decision{Type: chosen}, nil
		}
	}
}

func decisionView(choices []choiceEntry, defaultIndex int) []screens.Choice {
	view := make([]screens.Choice, len(choices))
	for i, c := range choices {
		view[i] = screens.Choice{
			Label: c.label, Value: c.value, Hotkey: decisionHotkey(c.value),
			Tone: c.tone, Hint: c.hint, ConfirmClick: c.confirmClick,
		}
	}
	if defaultIndex >= 0 && defaultIndex < len(view) {
		view[defaultIndex].Hint = i18n.T("ui.rich.choice.recommended")
	}
	return view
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
	model := screens.NewChoiceModel("", i18n.T("ui.rich.prompt.alternative_title"), view)
	final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
	if err != nil {
		return 0, err
	}
	cm := final.(screens.ChoiceModel)
	if cm.Cancelled() {
		return -1, nil
	}
	return cm.SelectedIndex(), nil
}

// Edit implements ask.PromptIO.Edit.
func (p *PromptIO) Edit(ctx context.Context, current string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	model := screens.NewTextInputModel(
		"",
		i18n.T("ui.rich.prompt.edit_title"),
		i18n.T("ui.rich.prompt.edit_description"),
		current,
		i18n.T("ui.rich.prompt.edit_submit"),
		false,
	).WithBack()
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return "", err
	}
	tm := final.(screens.TextInputModel)
	if tm.Back() {
		return current, nil
	}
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
			"",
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
	model := screens.NewChoiceModel("", question, view)
	final, err := runProgram(model, mouseRunOptions(p.in, p.out, p.mouse))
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
			"",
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
		desc := ph.Prompt
		if ph.Description != nil && *ph.Description != "" {
			desc = *ph.Description
		}
		def := ""
		if ph.DefaultValue != nil {
			def = *ph.DefaultValue
		}
		fields[i] = screens.PlaceholderField{Name: ph.Name, Description: desc, Default: def}
	}
	model := screens.NewPlaceholderFormModel("", fields)
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return nil, err
	}
	pm := final.(screens.PlaceholderFormModel)
	if pm.Back() {
		return nil, nil
	}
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
		"",
		i18n.T("ui.rich.prompt.follow_up_title"),
		"",
		"",
		i18n.T("ui.rich.prompt.follow_up_submit"),
		false,
	).WithBack()
	final, err := runProgram(model, runOptions{in: p.in, out: p.out})
	if err != nil {
		return "", err
	}
	tm := final.(screens.TextInputModel)
	if tm.Back() {
		return "", nil
	}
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
	label        string
	value        string
	tone         string
	hint         string
	confirmClick bool
}

func decisionChoices(result *classifier.Result, policyChoices []decisionpolicy.Choice) []choiceEntry {
	choices := adaptDecisionChoices(policyChoices)
	if result != nil {
		for index := range choices {
			if ask.DecisionType(choices[index].value) == ask.DecisionRun {
				switch result.Verdict {
				case classifier.VerdictWarn:
					choices[index].tone = "warn"
					choices[index].confirmClick = true
				case classifier.VerdictBlock:
					choices[index].tone = "block"
					choices[index].confirmClick = true
				}
				if ask.RequiresHighRiskConfirmation(result) {
					choices[index].hint = i18n.T("ui.rich.choice.confirmation_required")
				}
			}
		}
	}
	return choices
}

func mouseRunOptions(in io.Reader, out io.Writer, enabled bool) runOptions {
	options := runOptions{in: in, out: out}
	if enabled {
		options.teaOpt = []tea.ProgramOption{tea.WithAltScreen(), tea.WithMouseAllMotion()}
	}
	return options
}

func placeholderDecisionChoices(proposal *llm.CommandProposal) []choiceEntry {
	return adaptDecisionChoices(decisionpolicy.PlaceholderChoices(proposal))
}

func adaptDecisionChoices(in []decisionpolicy.Choice) []choiceEntry {
	out := make([]choiceEntry, len(in))
	for i, c := range in {
		out[i] = choiceEntry{label: c.Label, value: string(c.Value)}
	}
	return out
}

// decisionHotkey is exhaustive over ask.DecisionType: a future variant added
// without a hotkey here would silently collide with cancel ("q"). The
// companion test TestDecisionHotkeyExhaustive asserts every DecisionType
// maps to a unique hotkey so that regression is caught at CI time.
func decisionHotkey(value string) string {
	switch ask.DecisionType(value) {
	case ask.DecisionRun:
		return "r"
	case decisionpolicy.Copy:
		return "c"
	case ask.DecisionRunAlternative:
		return "a"
	case ask.DecisionBack:
		return "b"
	case ask.DecisionEdit:
		return "e"
	case ask.DecisionFollowUp:
		return "f"
	case ask.DecisionSaferAlternative:
		return "s"
	case ask.DecisionRetryClassification:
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
