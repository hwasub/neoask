package ask

import (
	"context"
	"fmt"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/session"
)

// commandFlowState mirrors the TS flow's per-iteration state.
type commandFlowState struct {
	proposal            llm.CommandProposal
	session             session.Session
	activeSafety        *safety.SafetyCheckResult
	activeSafetyCommand string
	followUpNotes       []FollowUpNote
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
	state := commandFlowState{
		proposal: initial,
		session: session.RecordProposal(
			session.AddTurn(session.CreateSession(), llm.ConversationTurn{Role: "user", Content: runtime.Request}),
			initial,
		),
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

		stateWithSafety, err := ensureSafety(ctx, runtime, state)
		if err != nil {
			return err
		}
		state = stateWithSafety

		r, err := handleSafetyDecision(ctx, runtime, state)
		if err != nil {
			return err
		}
		if r.done {
			return nil
		}
		state = r.state
	}
}

// RunAnswerMode is the entrypoint for answer-mode ask flows.
func RunAnswerMode(ctx context.Context, runtime *Runtime, answer llm.AnswerResponse) error {
	if runtime == nil {
		return apperrors.Execution("error.ask.proposal_failed", "nil runtime")
	}
	if runtime.AnswerRenderer != nil {
		fmt.Fprintln(runtime.Output, runtime.AnswerRenderer(&answer))
	}
	return runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, llm.ModeAnswer, runtime.Cwd, runtime.Stdin, historyValues{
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
	convInput := llm.ConversationInput{
		SessionID:    state.session.ID,
		UserMessage:  clarification,
		ResponseMode: string(llm.ModeCommand),
		Cwd:          runtime.Cwd,
		OS:           runtime.Context.OS,
		Shell:        runtime.Context.Shell,
		Context:      runtime.Context,
		Turns:        sessionWithQuestion.Turns,
		LastProposal: &state.proposal,
	}
	if state.activeSafety != nil {
		convInput.LastSafetyResult = state.activeSafety
	}
	response, err := runtime.LLM.ContinueConversation(ctx, convInput)
	if err != nil {
		return stepResult{}, apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	handled, err := handleContinuationResponse(runtime, response, session.AddTurn(sessionWithQuestion, llm.ConversationTurn{Role: "user", Content: clarification}), clarification)
	if err != nil {
		return stepResult{}, err
	}
	if handled.kind == "answer" {
		fmt.Fprintln(runtime.Output, runtime.Renderer(&state.proposal, nil, append(append([]FollowUpNote{}, state.followUpNotes...), handled.note)))
		return stepResult{done: true}, nil
	}
	return stepResult{state: resetForNewProposal(state, handled.proposal, handled.session)}, nil
}

func handlePlaceholderDecision(ctx context.Context, runtime *Runtime, state commandFlowState, unresolved []llm.CommandPlaceholder) (stepResult, error) {
	if runtime.Renderer != nil {
		fmt.Fprintln(runtime.Output, runtime.Renderer(&state.proposal, nil, state.followUpNotes))
	}
	if runtime.Options.DryRun {
		// Dry-run with unresolved placeholders also records cancelled history.
		fmt.Fprintln(runtime.Output, dryRunMessage())
		err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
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
		proposal := ProposalFromPlaceholderValues(state.proposal, values)
		newSession := session.RecordProposal(
			session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.fill_placeholders_label") + " " + joinPlaceholderNames(values)}),
			proposal,
		)
		return stepResult{state: commandFlowState{proposal: proposal, session: newSession, followUpNotes: state.followUpNotes}}, nil
	case DecisionEdit:
		return handleEditDecision(ctx, runtime, state, nil)
	case DecisionRunAlternative:
		return handleAlternativeDecision(ctx, runtime, state, decision, nil)
	case DecisionFollowUp:
		return handleFollowUpDecision(ctx, runtime, state, nil)
	default:
		err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
			Proposal: &state.proposal,
			Decision: history.DecisionCancelled,
		}))
		return stepResult{done: true}, err
	}
}

func ensureSafety(ctx context.Context, runtime *Runtime, state commandFlowState) (commandFlowState, error) {
	if state.activeSafety != nil && state.activeSafetyCommand == state.proposal.Command {
		return state, nil
	}
	result, err := runtime.Safety.CheckCommand(ctx, state.proposal.Command)
	if err != nil {
		return state, apperrors.Safety("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	state.activeSafety = &result
	state.activeSafetyCommand = state.proposal.Command
	state.session = session.RecordSafety(session.RecordProposal(state.session, state.proposal), result)
	return state, nil
}

func handleSafetyDecision(ctx context.Context, runtime *Runtime, state commandFlowState) (stepResult, error) {
	safetyResult := state.activeSafety
	if runtime.Renderer != nil {
		fmt.Fprintln(runtime.Output, runtime.Renderer(&state.proposal, safetyResult, state.followUpNotes))
	}

	if runtime.Options.DryRun {
		fmt.Fprintln(runtime.Output, dryRunMessage())
		err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
			Proposal: &state.proposal,
			Safety:   safetyResult,
			Decision: history.DecisionCancelled,
		}))
		return stepResult{done: true}, err
	}

	decision, err := runtime.PromptIO.Decision(ctx, safetyResult, &state.proposal)
	if err != nil {
		return stepResult{}, err
	}

	switch decision.Type {
	case DecisionRetrySafety:
		state.activeSafety = nil
		state.activeSafetyCommand = ""
		return stepResult{state: state}, nil
	case DecisionRun:
		execution, err := runtime.Execute(ctx, &state.proposal)
		if err != nil {
			return stepResult{}, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
		}
		fmt.Fprintln(runtime.Output, executedMessage(state.proposal.Command))
		hErr := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
			Proposal:  &state.proposal,
			Safety:    safetyResult,
			Decision:  history.DecisionRan,
			Execution: execution,
		}))
		return stepResult{done: true}, hErr
	case DecisionEdit:
		return handleEditDecision(ctx, runtime, state, safetyResult)
	case DecisionRunAlternative:
		return handleAlternativeDecision(ctx, runtime, state, decision, safetyResult)
	case DecisionSaferAlternative:
		return handleSaferAlternativeDecision(ctx, runtime, state, *safetyResult)
	case DecisionFollowUp:
		return handleFollowUpDecision(ctx, runtime, state, safetyResult)
	default:
		dec := history.DecisionCancelled
		if safetyResult != nil && safetyResult.Verdict == safety.VerdictBlock {
			dec = history.DecisionBlocked
		}
		hErr := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
			Proposal: &state.proposal,
			Safety:   safetyResult,
			Decision: dec,
		}))
		return stepResult{done: true}, hErr
	}
}

func handleEditDecision(ctx context.Context, runtime *Runtime, state commandFlowState, safetyResult *safety.SafetyCheckResult) (stepResult, error) {
	edited, err := runtime.PromptIO.Edit(ctx, state.proposal.Command)
	if err != nil {
		return stepResult{}, err
	}
	if edited == state.proposal.Command {
		// User dismissed the edit without changing the command (empty input or
		// identical text). No "edited" history row — the safety verdict still
		// stands; loop back to the same Decision prompt.
		return stepResult{state: state}, nil
	}
	proposal := ProposalFromEditedCommand(state.proposal, edited, runtime.Context.Shell)
	if err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
		Proposal: &proposal,
		Safety:   safetyResult,
		Decision: history.DecisionEdited,
	})); err != nil {
		return stepResult{}, err
	}
	newSession := session.RecordProposal(
		session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.edit_command_label") + " " + edited}),
		proposal,
	)
	return stepResult{state: commandFlowState{proposal: proposal, session: newSession}}, nil
}

func handleAlternativeDecision(ctx context.Context, runtime *Runtime, state commandFlowState, decision Decision, safetyResult *safety.SafetyCheckResult) (stepResult, error) {
	if decision.Index < 0 || decision.Index >= len(state.proposal.Alternatives) {
		return stepResult{}, apperrors.Execution(
			"error.ask.alternative_index_out_of_range",
			fmt.Sprintf("alternative index %d out of range [0,%d)", decision.Index, len(state.proposal.Alternatives)),
		)
	}
	selected := state.proposal.Alternatives[decision.Index]
	proposal := ProposalFromSuggestedCommand(state.proposal, selected.Command)
	if err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
		Proposal: &proposal,
		Safety:   safetyResult,
		Decision: history.DecisionEdited,
	})); err != nil {
		return stepResult{}, err
	}
	newSession := session.RecordProposal(
		session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: i18n.T("ui.plain.followup.select_label", string(decision.Type)) + " " + selected.Command}),
		proposal,
	)
	return stepResult{state: commandFlowState{proposal: proposal, session: newSession}}, nil
}

func handleSaferAlternativeDecision(ctx context.Context, runtime *Runtime, state commandFlowState, safetyResult safety.SafetyCheckResult) (stepResult, error) {
	if err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
		Proposal: &state.proposal,
		Safety:   &safetyResult,
		Decision: history.DecisionFollowedUp,
	})); err != nil {
		return stepResult{}, err
	}
	base := llm.ConversationInput{
		SessionID: state.session.ID,
		Cwd:       runtime.Cwd,
		OS:        runtime.Context.OS,
		Shell:     runtime.Context.Shell,
		Context:   runtime.Context,
		Turns:     state.session.Turns,
	}
	convInput := llm.BuildSaferAlternativeConversationInput(base, state.proposal, safetyResult)
	response, err := runtime.LLM.ContinueConversation(ctx, convInput)
	if err != nil {
		return stepResult{}, apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	handled, err := handleContinuationResponse(runtime, response, state.session, i18n.T("ui.plain.followup.safer_alternative_label"))
	if err != nil {
		return stepResult{}, err
	}
	return stepResult{state: applyContinuation(state, handled)}, nil
}

func handleFollowUpDecision(ctx context.Context, runtime *Runtime, state commandFlowState, safetyResult *safety.SafetyCheckResult) (stepResult, error) {
	if err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, runtime.ResponseMode, runtime.Cwd, runtime.Stdin, historyValues{
		Proposal: &state.proposal,
		Safety:   safetyResult,
		Decision: history.DecisionFollowedUp,
	})); err != nil {
		return stepResult{}, err
	}
	followUp, err := runtime.PromptIO.FollowUp(ctx)
	if err != nil {
		return stepResult{}, err
	}
	convInput := llm.ConversationInput{
		SessionID:    state.session.ID,
		UserMessage:  followUp,
		Cwd:          runtime.Cwd,
		OS:           runtime.Context.OS,
		Shell:        runtime.Context.Shell,
		Context:      runtime.Context,
		Turns:        state.session.Turns,
		LastProposal: &state.proposal,
	}
	if safetyResult != nil {
		convInput.LastSafetyResult = safetyResult
	}
	response, err := runtime.LLM.ContinueConversation(ctx, convInput)
	if err != nil {
		return stepResult{}, apperrors.LLM("error.ask.proposal_failed", err.Error()).WithCause(err)
	}
	handled, err := handleContinuationResponse(runtime, response, session.AddTurn(state.session, llm.ConversationTurn{Role: "user", Content: followUp}), followUp)
	if err != nil {
		return stepResult{}, err
	}
	return stepResult{state: applyContinuation(state, handled)}, nil
}

func handleContinuationResponse(runtime *Runtime, response llm.LLMResponse, sess session.Session, question string) (continuationResult, error) {
	switch response.Kind {
	case llm.KindAnswer:
		if response.Answer == nil {
			return continuationResult{}, apperrors.Schema("error.ask.unknown_response_kind")
		}
		answer := *response.Answer
		if err := runtime.AppendHistory(baseHistoryEntry(runtime.Config, runtime.Request, llm.ModeAnswer, runtime.Cwd, runtime.Stdin, historyValues{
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
		proposal := *response.Command
		return continuationResult{
			kind:     "command",
			proposal: proposal,
			session:  session.RecordProposal(session.AddTurn(sess, session.SummarizeAssistantTurn(session.SummarizeAssistantTurnInput{Proposal: &proposal})), proposal),
		}, nil
	default:
		return continuationResult{}, apperrors.Schema("error.ask.unknown_response_kind")
	}
}

func applyContinuation(state commandFlowState, handled continuationResult) commandFlowState {
	if handled.kind == "answer" {
		return commandFlowState{
			proposal:            state.proposal,
			session:             handled.session,
			activeSafety:        state.activeSafety,
			activeSafetyCommand: state.activeSafetyCommand,
			followUpNotes:       append(append([]FollowUpNote{}, state.followUpNotes...), handled.note),
		}
	}
	return resetForNewProposal(state, handled.proposal, handled.session)
}

func resetForNewProposal(state commandFlowState, proposal llm.CommandProposal, sess session.Session) commandFlowState {
	return commandFlowState{
		proposal:            proposal,
		session:             sess,
		activeSafety:        nil,
		activeSafetyCommand: "",
		followUpNotes:       nil,
	}
}

func joinPlaceholderNames(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	first := true
	out := ""
	for k := range values {
		if !first {
			out += ", "
		}
		out += k
		first = false
	}
	return out
}
