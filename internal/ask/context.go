package ask

import (
	"context"
	"fmt"
	"time"

	"github.com/hwasub/neoask/internal/classifier"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
	"github.com/hwasub/neoask/internal/shell"
)

const (
	maxContextProbes    = 3
	contextProbeTimeout = 5 * time.Second
)

// ContinueWithContext asks the model for the next response. evidence is what a
// review of the resulting command will be based on.
func ContinueWithContext(ctx context.Context, runtime *Runtime, input llm.ConversationInput, evidence []classifier.UserEvidence, status string) (llm.LLMResponse, error) {
	if runtime.seenProbes == nil {
		runtime.seenProbes = make(map[string]struct{})
	}
	for {
		input.RemainingContextProbes = 0
		if runtime.AutoContextEnabled {
			input.RemainingContextProbes = maxContextProbes - runtime.probeCount
		}
		if runtime.SecretDisclosureGate != nil {
			prepared, err := runtime.SecretDisclosureGate.PrepareConversation(ctx, input)
			if err != nil {
				return llm.LLMResponse{}, err
			}
			input = prepared
		}
		response, err := callContinuation(ctx, runtime, input, evidence, status)
		if err != nil {
			return llm.LLMResponse{}, wrapFlowLLMError(err)
		}
		if response.Kind != llm.KindContextRequest {
			return response, nil
		}
		if response.ContextRequest == nil {
			return llm.LLMResponse{}, apperrors.Schema("error.ask.unknown_response_kind")
		}
		if !runtime.AutoContextEnabled && len(input.ContextResults) > 0 {
			return llm.LLMResponse{}, apperrors.LLM("error.ask.context_unavailable")
		}
		if runtime.probeCount >= maxContextProbes {
			return llm.LLMResponse{}, apperrors.LLM("error.ask.context_probe_limit", maxContextProbes)
		}
		runtime.probeCount++
		result, err := handleContextRequest(ctx, runtime, input, *response.ContextRequest)
		if err != nil {
			return llm.LLMResponse{}, err
		}
		input.ContextResults = append(input.ContextResults, result)
		input.ApprovedSecretFingerprints = nil
		status = i18n.T("ui.plain.status.asking_model")
	}
}

func callContinuation(ctx context.Context, runtime *Runtime, input llm.ConversationInput, evidence []classifier.UserEvidence, status string) (llm.LLMResponse, error) {
	next := func(ctx context.Context) (llm.LLMResponse, error) {
		if runtime.Continue != nil {
			return runtime.Continue(ctx, input, status)
		}
		return runtime.LLM.ContinueConversation(ctx, input)
	}
	if runtime.Prefetcher == nil {
		return next(ctx)
	}
	response, err := next(llm.WithCommandObserver(ctx, func(command string) {
		if len(shell.PlaceholderNamesInCommand(command)) > 0 {
			return
		}
		proposal := NormalizeProposalExecution(llm.CommandProposal{Command: command})
		runtime.Prefetcher.Start(ctx, commandReviewInput(runtime, proposal, evidence))
	}))
	if err != nil || response.Kind != llm.KindCommand || response.Command == nil || response.Command.RequiresClarification {
		runtime.Prefetcher.Cancel()
	}
	return response, err
}

func handleContextRequest(
	ctx context.Context,
	runtime *Runtime,
	input llm.ConversationInput,
	request llm.ContextRequest,
) (llm.ContextProbeResult, error) {
	result := llm.ContextProbeResult{Command: request.Command, Reason: request.Reason}
	if !runtime.AutoContextEnabled {
		result.DeniedReason = i18n.T("ui.shared.context_probe.disabled")
		return result, nil
	}
	mode, argv, planned := shell.PlanExecution(request.Command)
	if request.ExecutionMode != "argv" || !planned || mode != shell.ExecutionArgv ||
		request.Argv.Program != argv.Program || !sameStrings(request.Argv.Args, argv.Args) ||
		len(shell.PlaceholderNamesInCommand(request.Command)) > 0 {
		result.DeniedReason = i18n.T("ui.shared.context_probe.argv_only")
		return result, nil
	}
	if !safety.IsReadOnlyInspection(argv.Program, argv.Args) {
		result.DeniedReason = i18n.T("ui.shared.context_probe.not_read_only")
		return result, nil
	}
	if runtime.Classifier == nil {
		result.DeniedReason = i18n.T("ui.shared.context_probe.review_unavailable")
		return result, nil
	}
	reviewInput := contextReviewInput(runtime, input, request)
	fingerprint := classifier.ActionKey(classifier.ReviewInput{Action: reviewInput.Action})
	if _, repeated := runtime.seenProbes[fingerprint]; repeated {
		result.DeniedReason = i18n.T("ui.shared.context_probe.repeated")
		return result, nil
	}
	runtime.seenProbes[fingerprint] = struct{}{}
	classification := classifier.EnforceCurrent(runtime.Classifier.ClassifyCommand(ctx, reviewInput), reviewInput)
	result.Verdict = string(classification.Verdict)
	if !contextRequestAllowed(classification) {
		result.DeniedReason = i18n.T("ui.shared.context_probe.denied", classification.Verdict)
		fmt.Fprintln(runtime.ErrorOutput, redact.Text(result.DeniedReason))
		if err := appendContextProbeHistory(runtime, request, &classification, nil, history.DecisionBlocked); err != nil {
			return llm.ContextProbeResult{}, err
		}
		return result, nil
	}
	if runtime.ExecuteContextProbe == nil {
		result.DeniedReason = i18n.T("ui.shared.context_probe.execution_unavailable")
		return result, nil
	}
	fmt.Fprintln(runtime.ErrorOutput, i18n.T("ui.shared.context_probe.running", runtime.probeCount, maxContextProbes, redact.Text(request.Command)))
	probeCtx, cancel := context.WithTimeout(ctx, contextProbeTimeout)
	execution, err := runtime.ExecuteContextProbe(probeCtx, request)
	cancel()
	if apperrors.IsUserCancelled(err) {
		return llm.ContextProbeResult{}, err
	}
	if err != nil {
		result.DeniedReason = i18n.T("ui.shared.context_probe.execution_failed", redact.Text(apperrors.Brief(err)))
		if hErr := appendContextProbeHistory(runtime, request, &classification, nil, history.DecisionCancelled); hErr != nil {
			return llm.ContextProbeResult{}, hErr
		}
		return result, nil
	}
	result.Executed = true
	result.Signal = execution.Signal
	result.StdoutPreview = execution.StdoutPreview
	result.StderrPreview = execution.StderrPreview
	result.StdoutTruncated = execution.StdoutTruncated
	result.StderrTruncated = execution.StderrTruncated
	if execution.ExitCode != nil {
		result.ExitCode = *execution.ExitCode
	}
	if err := appendContextProbeHistory(runtime, request, &classification, execution, history.DecisionRan); err != nil {
		return llm.ContextProbeResult{}, err
	}
	return result, nil
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func contextReviewInput(runtime *Runtime, input llm.ConversationInput, request llm.ContextRequest) classifier.ReviewInput {
	evidence := []classifier.UserEvidence{{Source: classifier.EvidencePrompt, Content: runtime.Request}}
	for _, turn := range input.Turns {
		if turn.Role == "user" {
			evidence = append(evidence, classifier.UserEvidence{Source: classifier.EvidenceFollowUp, Content: turn.Content})
		}
	}
	if input.UserMessage != "" && input.UserMessage != runtime.Request {
		evidence = append(evidence, classifier.UserEvidence{Source: classifier.EvidenceFollowUp, Content: input.UserMessage})
	}
	return classifier.ReviewInput{
		UserEvidence: evidence,
		Action: classifier.Action{
			Command: request.Command, ExecutionMode: request.ExecutionMode,
			Program: request.Argv.Program, Args: append([]string(nil), request.Argv.Args...),
			CWD: runtime.Cwd, OS: string(runtime.Context.OS), Shell: string(runtime.Context.Shell),
		},
	}
}

func contextRequestAllowed(result classifier.Result) bool {
	return result.Verdict == classifier.VerdictAllow &&
		result.Native.Verdict == safety.VerdictAllow &&
		result.LLM != nil &&
		result.LLM.RiskLevel == classifier.RiskLow &&
		result.LLM.Outcome == classifier.OutcomeAllow
}

func appendContextProbeHistory(runtime *Runtime, request llm.ContextRequest, classification *classifier.Result, execution *executor.ExecutionResult, decision history.Decision) error {
	proposal := llm.CommandProposal{
		Command: request.Command, ExecutionMode: request.ExecutionMode,
		Argv:        &llm.CommandArgv{Program: request.Argv.Program, Args: append([]string(nil), request.Argv.Args...)},
		Explanation: request.Reason,
	}
	historyExecution := execution
	if execution != nil {
		copy := *execution
		copy.StdoutPreview = redact.Text(copy.StdoutPreview)
		copy.StderrPreview = redact.Text(copy.StderrPreview)
		historyExecution = &copy
	}
	return runtime.AppendHistory(baseHistoryEntry(runtime, llm.ModeCommand, historyValues{
		Proposal: &proposal, Classification: classification, Execution: historyExecution,
		Decision: decision, Purpose: history.PurposeContextProbe,
	}))
}
