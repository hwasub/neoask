package ask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/hwasub/neoask/internal/classifier"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/session"
)

// commandFlowState is the per-iteration state of the command-mode loop.
type commandFlowState struct {
	proposal                llm.CommandProposal
	session                 session.Session
	activeClassification    *classifier.Result
	activeActionKey         string
	userEvidence            []classifier.UserEvidence
	followUpNotes           []FollowUpNote
	proposalPresented       bool
	classificationPresented bool
	change                  *CommandChange
	returnProposal          *llm.CommandProposal
	startError              error
}

type stepResult struct {
	done  bool
	state commandFlowState
}

type continuationResult struct {
	kind     string // "command" or "answer"
	proposal llm.CommandProposal
	note     FollowUpNote
	session  session.Session
}

// RunCommandMode is the entrypoint for command-mode ask flows. It loops the
// state machine until it terminates and returns nil on a clean termination,
// or an error when an unrecoverable failure occurred.
func RunCommandMode(ctx context.Context, runtime *Runtime, initial llm.CommandProposal) error {
	if runtime == nil {
		return apperrors.Execution("error.ask.proposal_failed", "nil runtime")
	}
	initial = NormalizeProposalExecution(initial)
	state := commandFlowState{
		proposal: initial,
		session: session.RecordProposal(
			session.AddTurn(session.CreateSession(), llm.ConversationTurn{Role: "user", Content: runtime.Request}),
			initial,
		),
		userEvidence: RequestEvidence(runtime.Request),
	}
	for {
		// Clarification path.
		if state.proposal.RequiresClarification {
			r, err := handleClarification(ctx, runtime, state)
			if err != nil {
				return err
			}
			if r.done {
				return nil
			}
			state = r.state
			continue
		}

		unresolved := PlaceholdersForCommand(&state.proposal)
		if len(unresolved) > 0 {
			r, err := handlePlaceholderDecision(ctx, runtime, state, unresolved)
			if err != nil {
				return err
			}
			if r.done {
				return nil
			}
			state = r.state
			continue
		}

		if !state.proposalPresented && runtime.ProposalRenderer != nil {
			printRendered(runtime.Output, runtime.ProposalRenderer(&state.proposal, state.followUpNotes, state.change))
			state.proposalPresented = true
		}

		stateWithClassification, err := ensureClassification(ctx, runtime, state)
		if err != nil {
			return err
		}
		state = stateWithClassification

		r, err := handleClassificationDecision(ctx, runtime, state)
		if err != nil {
			return err
		}
		if r.done {
			return nil
		}
		state = r.state
	}
}

// RequestEvidence is the user evidence behind the first proposal.
func RequestEvidence(request string) []classifier.UserEvidence {
	return []classifier.UserEvidence{{Source: classifier.EvidencePrompt, Content: request}}
}

// RunAnswerMode is the entrypoint for answer-mode ask flows.
func RunAnswerMode(ctx context.Context, runtime *Runtime, answer llm.AnswerResponse) error {
	if runtime == nil {
		return apperrors.Execution("error.ask.proposal_failed", "nil runtime")
	}
	if runtime.AnswerRenderer != nil {
		fmt.Fprintln(runtime.Output, runtime.AnswerRenderer(&answer))
	}
	return runtime.AppendHistory(baseHistoryEntry(runtime, llm.ModeAnswer, historyValues{
		Answer:   &answer,
		Decision: history.DecisionAnswered,
	}))
}

func handleClarification(ctx context.Context, runtime *Runtime, state commandFlowState) (stepResult, error) {
	question := ""
	if state.proposal.ClarificationQuestion != nil {
		question = *state.proposal.ClarificationQuestion
	}
	if question == "" {
		question = i18n.T("ui.plain.clarification.default_question")
	}
	sessionWithQuestion := session.AddTurn(state.session, session.SummarizeAssistantTurn(session.SummarizeAssistantTurnInput{Proposal: &state.proposal}))
	clarification, err := runtime.PromptIO.Clarification(ctx, question, state.proposal.ClarificationOptions)
	if err != nil {
		return stepResult{}, err
	}
	convInput, err := buildConversationInput(ctx, runtime, state, clarification)
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	convInput.ResponseMode = string(llm.ModeCommand)
	convInput.Turns = sessionWithQuestion.Turns
	evidence := appendEvidence(state.userEvidence, classifier.EvidenceClarification, clarification)
	response, err := ContinueWithContext(ctx, runtime, convInput, evidence, i18n.T("ui.plain.status.asking_model"))
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	handled, err := handleContinuationResponse(runtime, response, session.AddTurn(sessionWithQuestion, llm.ConversationTurn{Role: "user", Content: clarification}), clarification)
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	if handled.kind == "answer" {
		fmt.Fprintln(runtime.Output, runtime.Renderer(&state.proposal, nil, append(append([]FollowUpNote{}, state.followUpNotes...), handled.note)))
		return finishCommand(state, nil)
	}
	state.userEvidence = evidence
	return stepResult{state: resetForNewProposal(state, handled.proposal, handled.session)}, nil
}

func handlePlaceholderDecision(ctx context.Context, runtime *Runtime, state commandFlowState, unresolved []llm.CommandPlaceholder) (stepResult, error) {
	if !state.proposalPresented && runtime.Renderer != nil {
		printRendered(runtime.Output, runtime.Renderer(&state.proposal, nil, state.followUpNotes))
		state.proposalPresented = true
	}
	if runtime.Options.DryRun {
		// Dry-run with unresolved placeholders also records cancelled history.
		fmt.Fprintln(runtime.Output, dryRunMessage(nil))
		err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
			Proposal: &state.proposal,
			Decision: history.DecisionCancelled,
		}))
		return stepResult{done: true}, err
	}
	decision, err := runtime.PromptIO.PlaceholderDecision(ctx, &state.proposal)
	if err != nil {
		return stepResult{}, err
	}
	switch decision.Type {
	case DecisionRun:
		values, err := runtime.PromptIO.PlaceholderValues(ctx, unresolved)
		if err != nil {
			return stepResult{}, err
		}
		if values == nil {
			return stepResult{state: state}, nil
		}
		proposal := ProposalFromPlaceholderValues(state.proposal, values)
		newSession := session.RecordProposal(
			session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.fill_placeholders_label") + " " + joinPlaceholderNames(values)}),
			proposal,
		)
		state.userEvidence = appendEvidence(state.userEvidence, classifier.EvidencePlaceholder, "filled placeholders: "+joinPlaceholderNames(values))
		next := resetForNewProposal(state, proposal, newSession)
		next.returnProposal = state.returnProposal
		return stepResult{state: next}, nil
	case DecisionEdit:
		return handleEditDecision(ctx, runtime, state)
	case DecisionRunAlternative:
		return handleAlternativeDecision(ctx, runtime, state, decision)
	case DecisionFollowUp:
		return handleFollowUpDecision(ctx, runtime, state, nil)
	default:
		err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
			Proposal: &state.proposal,
			Decision: history.DecisionCancelled,
		}))
		return finishCommand(state, err)
	}
}

func ensureClassification(ctx context.Context, runtime *Runtime, state commandFlowState) (commandFlowState, error) {
	if runtime.Classifier == nil {
		return state, apperrors.Safety("error.ask.proposal_failed", "command classifier is not configured")
	}
	input := commandReviewInput(runtime, state.proposal, state.userEvidence)
	actionKey := classifier.ActionKey(input)
	if state.activeClassification != nil && state.activeActionKey == actionKey && state.activeClassification.Matches(input) {
		return state, nil
	}
	result := classifier.EnforceCurrent(runtime.Classifier.ClassifyCommand(ctx, input), input)
	state.activeClassification = &result
	state.activeActionKey = actionKey
	state.classificationPresented = false
	state.session = session.RecordClassification(session.RecordProposal(state.session, state.proposal), result)
	return state, nil
}

func handleClassificationDecision(ctx context.Context, runtime *Runtime, state commandFlowState) (stepResult, error) {
	classification := state.activeClassification
	if !state.classificationPresented && runtime.Renderer != nil {
		printRendered(runtime.Output, runtime.Renderer(&state.proposal, classification, state.followUpNotes))
		state.classificationPresented = true
	}

	if runtime.Options.DryRun {
		fmt.Fprintln(runtime.Output, dryRunMessage(classification))
		err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
			Proposal:       &state.proposal,
			Classification: classification,
			Decision:       history.DecisionCancelled,
		}))
		if err == nil && classification.Verdict == classifier.VerdictError {
			err = apperrors.ReportedExit(1)
		}
		return stepResult{done: true}, err
	}

	decision, err := runtime.PromptIO.Decision(ctx, classification, &state.proposal, DecisionContext{
		CanGoBack:     state.returnProposal != nil,
		FollowUpNotes: state.followUpNotes,
	})
	if err != nil {
		return stepResult{}, err
	}

	switch decision.Type {
	case DecisionRetryClassification:
		state.activeClassification = nil
		state.activeActionKey = ""
		state.classificationPresented = false
		return stepResult{state: state}, nil
	case DecisionRun:
		if classification == nil || classification.Verdict == classifier.VerdictError {
			return stepResult{}, apperrors.Safety("error.ask.proposal_failed", "classification verdict does not permit execution")
		}
		confirmation := &history.ExecutionConfirmation{}
		if RequiresHighRiskConfirmation(classification) {
			confirmation.Required = true
			challenge, err := confirmationChallenge(runtime)
			if err != nil {
				return stepResult{}, err
			}
			result, err := runtime.PromptIO.ConfirmHighRisk(ctx, classification, &state.proposal, challenge)
			if err != nil {
				return stepResult{}, err
			}
			if !result.Confirmed {
				return stepResult{state: state}, nil
			}
			confirmation.Acknowledged = true
			confirmation.Method = string(result.Method)
		}
		execution, err := runtime.Execute(ctx, &state.proposal)
		if err != nil {
			var typed *apperrors.Error
			if !errors.As(err, &typed) {
				typed = apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
			}
			if execution != nil {
				return stepResult{}, typed
			}
			state.startError = typed
			message := redact.Text(typed.Error())
			state.session.LastExecutionResult = nil
			state.session = session.AddTurn(state.session, llm.ConversationTurn{Role: "assistant", Content: message})
			return recoverExecution(ctx, runtime, state, ExecutionFailure{StartError: message})
		}
		state.startError = nil
		state.session = session.RecordExecution(
			session.AddTurn(state.session, session.SummarizeAssistantTurn(session.SummarizeAssistantTurnInput{Execution: execution})),
			*execution,
		)
		if runtime.ExecutionRenderer != nil {
			printRendered(runtime.Output, runtime.ExecutionRenderer(execution))
		}
		if !confirmation.Required {
			confirmation = nil
		}
		hErr := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
			Proposal:       &state.proposal,
			Classification: classification,
			Decision:       history.DecisionRan,
			Execution:      execution,
			Confirmation:   confirmation,
		}))
		if hErr != nil {
			return stepResult{}, hErr
		}
		if execution.Signal != "" || executionSucceeded(execution) {
			return finishCommand(state, nil)
		}
		return recoverExecution(ctx, runtime, state, ExecutionFailure{Result: execution})
	case DecisionEdit:
		return handleEditDecision(ctx, runtime, state)
	case DecisionRunAlternative:
		return handleAlternativeDecision(ctx, runtime, state, decision)
	case DecisionSaferAlternative:
		return handleSaferAlternativeDecision(ctx, runtime, state, classification)
	case DecisionFollowUp:
		return handleFollowUpDecision(ctx, runtime, state, classification)
	case DecisionBack:
		if state.returnProposal == nil {
			return stepResult{}, apperrors.Execution("error.ask.proposal_failed", "no previous command is available")
		}
		proposal := *state.returnProposal
		newSession := session.RecordProposal(
			session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.back_label")}),
			proposal,
		)
		state.userEvidence = appendEvidence(state.userEvidence, classifier.EvidenceAlternative, i18n.T("ui.plain.followup.back_label"))
		return stepResult{state: resetForChangedProposal(state, proposal, newSession, "back", state.proposal.Command, nil)}, nil
	default:
		dec := history.DecisionCancelled
		if classification != nil && classification.Verdict == classifier.VerdictBlock {
			dec = history.DecisionBlocked
		}
		hErr := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
			Proposal:       &state.proposal,
			Classification: classification,
			Decision:       dec,
		}))
		return finishCommand(state, hErr)
	}
}

func recoverExecution(ctx context.Context, runtime *Runtime, state commandFlowState, failure ExecutionFailure) (stepResult, error) {
	for {
		choice, err := runtime.PromptIO.ExecutionFailure(ctx, failure, &state.proposal)
		if errors.Is(err, io.EOF) || apperrors.IsUserCancelled(err) {
			return finishCommand(state, nil)
		}
		if err != nil {
			return stepResult{}, err
		}
		var next stepResult
		switch choice.Type {
		case DecisionEdit:
			next, err = handleEditDecision(ctx, runtime, state)
		case DecisionFollowUp:
			next, err = handleFollowUpDecision(ctx, runtime, state, state.activeClassification)
		default:
			return finishCommand(state, nil)
		}
		// Back from a subprompt leaves the existing classification intact.
		if err != nil || next.state.activeClassification == nil {
			return next, err
		}
	}
}

func finishCommand(state commandFlowState, err error) (stepResult, error) {
	done := stepResult{done: true}
	if err == nil && state.startError != nil {
		return done, state.startError
	}
	last := state.session.LastExecutionResult
	if err != nil || last == nil || executionSucceeded(last) {
		return done, err
	}
	if last.ExitCode != nil && *last.ExitCode > 0 {
		return done, apperrors.ReportedExit(*last.ExitCode)
	}
	switch last.Signal {
	case "SIGHUP":
		return done, apperrors.ReportedExit(129)
	case "SIGINT":
		return done, apperrors.ReportedExit(130)
	case "SIGQUIT":
		return done, apperrors.ReportedExit(131)
	case "SIGKILL":
		return done, apperrors.ReportedExit(137)
	case "SIGTERM":
		return done, apperrors.ReportedExit(143)
	default:
		return done, apperrors.ReportedExit(1)
	}
}

func confirmationChallenge(runtime *Runtime) (ConfirmationChallenge, error) {
	if runtime.NewConfirmationChallenge != nil {
		return runtime.NewConfirmationChallenge()
	}
	challenge, err := NewNumericConfirmationChallenge(nil)
	if err != nil {
		return ConfirmationChallenge{}, apperrors.Execution("error.ask.confirmation_failed", err.Error()).WithCause(err)
	}
	return challenge, nil
}

func handleEditDecision(ctx context.Context, runtime *Runtime, state commandFlowState) (stepResult, error) {
	edited, err := runtime.PromptIO.Edit(ctx, state.proposal.Command)
	if err != nil {
		return stepResult{}, err
	}
	if edited == state.proposal.Command {
		// User dismissed the edit without changing the command (empty input or
		// identical text). No "edited" history row — the classification still
		// stands; loop back to the same Decision prompt.
		return stepResult{state: state}, nil
	}
	proposal := ProposalFromEditedCommand(state.proposal, edited, runtime.Context.Shell)
	if err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
		Proposal: &proposal,
		Decision: history.DecisionEdited,
	})); err != nil {
		return stepResult{}, err
	}
	newSession := session.RecordProposal(
		session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.edit_command_label") + " " + edited}),
		proposal,
	)
	state.userEvidence = appendEvidence(state.userEvidence, classifier.EvidenceEdit, edited)
	return stepResult{state: resetForChangedProposal(state, proposal, newSession, "edit", state.proposal.Command, nil)}, nil
}

func handleAlternativeDecision(ctx context.Context, runtime *Runtime, state commandFlowState, decision Decision) (stepResult, error) {
	if decision.Index < 0 || decision.Index >= len(state.proposal.Alternatives) {
		return stepResult{}, apperrors.Execution(
			"error.ask.alternative_index_out_of_range",
			fmt.Sprintf("alternative index %d out of range [0,%d)", decision.Index, len(state.proposal.Alternatives)),
		)
	}
	selected := state.proposal.Alternatives[decision.Index]
	proposal := ProposalFromSuggestedCommand(state.proposal, selected.Command)
	if err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
		Proposal: &proposal,
		Decision: history.DecisionEdited,
	})); err != nil {
		return stepResult{}, err
	}
	newSession := session.RecordProposal(
		session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.select_label", string(decision.Type)) + " " + selected.Command}),
		proposal,
	)
	state.userEvidence = appendEvidence(state.userEvidence, classifier.EvidenceAlternative, selected.Command)
	previous := state.proposal
	return stepResult{state: resetForChangedProposal(state, proposal, newSession, "alternative", previous.Command, &previous)}, nil
}

func handleSaferAlternativeDecision(ctx context.Context, runtime *Runtime, state commandFlowState, classification *classifier.Result) (stepResult, error) {
	if err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
		Proposal:       &state.proposal,
		Classification: classification,
		Decision:       history.DecisionFollowedUp,
	})); err != nil {
		return stepResult{}, err
	}
	base, err := buildConversationInput(ctx, runtime, state, "")
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	convInput := llm.BuildSaferAlternativeConversationInput(base, state.proposal, *classification)
	evidence := appendEvidence(state.userEvidence, classifier.EvidenceSaferAlternative, i18n.T("ui.plain.followup.safer_alternative_label"))
	response, err := ContinueWithContext(ctx, runtime, convInput, evidence, i18n.T("ui.plain.status.asking_safer_alternative"))
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	handled, err := handleContinuationResponse(runtime, response, state.session, i18n.T("ui.plain.followup.safer_alternative_label"))
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	state.userEvidence = evidence
	return stepResult{state: applyContinuation(state, handled, "alternative")}, nil
}

func handleFollowUpDecision(ctx context.Context, runtime *Runtime, state commandFlowState, classification *classifier.Result) (stepResult, error) {
	followUp, err := runtime.PromptIO.FollowUp(ctx)
	if err != nil {
		return stepResult{}, err
	}
	if followUp == "" {
		return stepResult{state: state}, nil
	}
	if err := runtime.AppendHistory(baseHistoryEntry(runtime, runtime.ResponseMode, historyValues{
		Proposal:       &state.proposal,
		Classification: classification,
		Decision:       history.DecisionFollowedUp,
	})); err != nil {
		return stepResult{}, err
	}
	convInput, err := buildConversationInput(ctx, runtime, state, followUp)
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	if classification != nil {
		convInput.LastClassificationResult = classification
	}
	evidence := appendEvidence(state.userEvidence, classifier.EvidenceFollowUp, followUp)
	response, err := ContinueWithContext(ctx, runtime, convInput, evidence, i18n.T("ui.plain.status.asking_model"))
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	handled, err := handleContinuationResponse(runtime, response, session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: followUp}), followUp)
	if err != nil {
		return keepCommandAfterModelError(ctx, runtime, state, err)
	}
	state.userEvidence = evidence
	return stepResult{state: applyContinuation(state, handled, "")}, nil
}

func handleContinuationResponse(runtime *Runtime, response llm.LLMResponse, sess session.Session, question string) (continuationResult, error) {
	switch response.Kind {
	case llm.KindAnswer:
		if response.Answer == nil {
			return continuationResult{}, apperrors.Schema("error.ask.unknown_response_kind")
		}
		answer := *response.Answer
		if err := runtime.AppendHistory(baseHistoryEntry(runtime, llm.ModeAnswer, historyValues{
			Answer:   &answer,
			Decision: history.DecisionAnswered,
		})); err != nil {
			return continuationResult{}, err
		}
		return continuationResult{
			kind:    "answer",
			note:    FollowUpNote{Question: question, Answer: answer.Answer},
			session: session.AddTurn(sess, session.SummarizeAssistantTurn(session.SummarizeAssistantTurnInput{Answer: &answer})),
		}, nil
	case llm.KindCommand:
		if response.Command == nil {
			return continuationResult{}, apperrors.Schema("error.ask.unknown_response_kind")
		}
		proposal := NormalizeProposalExecution(*response.Command)
		return continuationResult{
			kind:     "command",
			proposal: proposal,
			session:  session.RecordProposal(session.AddTurn(sess, session.SummarizeAssistantTurn(session.SummarizeAssistantTurnInput{Proposal: &proposal})), proposal),
		}, nil
	default:
		return continuationResult{}, apperrors.Schema("error.ask.unknown_response_kind")
	}
}

func applyContinuation(state commandFlowState, handled continuationResult, changeKind string) commandFlowState {
	if handled.kind == "answer" {
		return commandFlowState{
			proposal:       state.proposal,
			startError:     state.startError,
			returnProposal: state.returnProposal,
			session:        handled.session,
			userEvidence:   append([]classifier.UserEvidence(nil), state.userEvidence...),
			followUpNotes:  append(append([]FollowUpNote{}, state.followUpNotes...), handled.note),
		}
	}
	if changeKind == "alternative" {
		previous := state.proposal
		return resetForChangedProposal(state, handled.proposal, handled.session, changeKind, previous.Command, &previous)
	}
	return resetForNewProposal(state, handled.proposal, handled.session)
}

func resetForNewProposal(state commandFlowState, proposal llm.CommandProposal, sess session.Session) commandFlowState {
	return commandFlowState{
		proposal:      proposal,
		startError:    state.startError,
		session:       sess,
		userEvidence:  append([]classifier.UserEvidence(nil), state.userEvidence...),
		followUpNotes: append([]FollowUpNote(nil), state.followUpNotes...),
	}
}

func resetForChangedProposal(state commandFlowState, proposal llm.CommandProposal, sess session.Session, kind, previousCommand string, returnProposal *llm.CommandProposal) commandFlowState {
	reset := resetForNewProposal(state, proposal, sess)
	reset.change = &CommandChange{Kind: kind, PreviousCommand: previousCommand}
	reset.returnProposal = returnProposal
	if kind == "alternative" && state.returnProposal != nil {
		reset.returnProposal = state.returnProposal
	}
	return reset
}

func executionSucceeded(result *executor.ExecutionResult) bool {
	return result != nil && result.ExitCode != nil && *result.ExitCode == 0 && result.Signal == ""
}

func executionResultForLLM(result *executor.ExecutionResult) *llm.ExecutionResult {
	if result == nil {
		return nil
	}
	exitCode := -1
	if result.ExitCode != nil {
		exitCode = *result.ExitCode
	}
	started, startErr := time.Parse(time.RFC3339Nano, result.StartedAt)
	ended, endErr := time.Parse(time.RFC3339Nano, result.EndedAt)
	duration := int64(0)
	if startErr == nil && endErr == nil {
		duration = ended.Sub(started).Milliseconds()
	}
	return &llm.ExecutionResult{
		Command: result.Command, ExecutionMode: result.ExecutionMode, Cwd: result.Cwd,
		ExitCode: exitCode, Signal: result.Signal,
		StdoutPreview: result.StdoutPreview, StderrPreview: result.StderrPreview,
		DurationMs: duration, StdoutTruncated: result.StdoutTruncated, StderrTruncated: result.StderrTruncated,
	}
}

func buildConversationInput(ctx context.Context, runtime *Runtime, state commandFlowState, userMessage string) (llm.ConversationInput, error) {
	if runtime.RefreshContext != nil {
		latest, err := runtime.RefreshContext(ctx)
		if err != nil {
			return llm.ConversationInput{}, apperrors.LLM("error.ask.context_collection_failed", err.Error()).WithCause(err)
		}
		runtime.Context = latest
	}
	input := llm.ConversationInput{
		SessionID: state.session.ID, UserMessage: userMessage,
		Context: runtime.Context, Turns: state.session.Turns, LastProposal: &state.proposal,
		LastClassificationResult: state.activeClassification,
	}
	if runtime.Stdin.Present {
		stdin := runtime.Stdin
		input.Stdin = &stdin
	}
	if state.session.LastExecutionResult != nil {
		input.LastExecutionResult = executionResultForLLM(state.session.LastExecutionResult)
	}
	return input, nil
}

// keepCommandAfterModelError reports a failed model call and returns to the
// command under review. Local failures and cancellation still end the flow.
func keepCommandAfterModelError(ctx context.Context, runtime *Runtime, state commandFlowState, err error) (stepResult, error) {
	var typed *apperrors.Error
	if ctx.Err() != nil || !errors.As(err, &typed) ||
		(typed.Kind() != apperrors.KindLLM && typed.Kind() != apperrors.KindSchemaValidation) {
		return stepResult{}, err
	}
	fmt.Fprintf(runtime.ErrorOutput, "%s\n\n", redact.Text(apperrors.FormatUserFacing(typed)))
	return stepResult{state: state}, nil
}

func printRendered(output io.Writer, rendered string) {
	if rendered != "" {
		fmt.Fprintln(output, rendered)
	}
}

func wrapFlowLLMError(err error) error {
	var ae *apperrors.Error
	if errors.As(err, &ae) {
		return ae
	}
	return apperrors.LLM("error.ask.proposal_failed", apperrors.Brief(err)).WithCause(err)
}

func joinPlaceholderNames(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	first := true
	out := ""
	for _, k := range names {
		if !first {
			out += ", "
		}
		out += k
		first = false
	}
	return out
}

func commandReviewInput(runtime *Runtime, proposal llm.CommandProposal, evidence []classifier.UserEvidence) classifier.ReviewInput {
	action := classifier.Action{
		Command:       proposal.Command,
		ExecutionMode: proposal.ExecutionMode,
		CWD:           runtime.Cwd,
		OS:            string(runtime.Context.OS),
		Shell:         string(runtime.Context.Shell),
	}
	if proposal.Argv != nil {
		action.Program = proposal.Argv.Program
		action.Args = append([]string(nil), proposal.Argv.Args...)
	}
	return classifier.ReviewInput{
		UserEvidence: append([]classifier.UserEvidence(nil), evidence...),
		Action:       action,
	}
}

func appendEvidence(existing []classifier.UserEvidence, source classifier.EvidenceSource, content string) []classifier.UserEvidence {
	return append(append([]classifier.UserEvidence(nil), existing...), classifier.UserEvidence{Source: source, Content: content})
}
