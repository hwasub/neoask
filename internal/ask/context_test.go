package ask

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func TestContinueWithContextRunsOnlyAllowedProbeAndReturnsCommand(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	h.llm.queue = []llm.LLMResponse{
		contextResponse("git status --short", "git", []string{"status", "--short"}),
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("git diff --stat"))},
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	probeCalls := 0
	h.runtime.ExecuteContextProbe = func(_ context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		probeCalls++
		exitCode := 0
		return &executor.ExecutionResult{
			Command: request.Command, ExecutionMode: "argv", Cwd: h.runtime.Cwd,
			ExitCode: &exitCode, StdoutPreview: " M internal/ask/context.go",
		}, nil
	}

	response, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{
		UserMessage: h.runtime.Request, ResponseMode: string(llm.ModeCommand),
	}, nil, "asking")
	require.NoError(t, err)
	require.Equal(t, llm.KindCommand, response.Kind)
	assert.Equal(t, 1, probeCalls)
	assert.Contains(t, h.output.String(), "Inspecting context 1/3 · git status --short")
	require.Len(t, h.llm.conversationInputs, 2)
	require.Len(t, h.llm.conversationInputs[1].ContextResults, 1)
	assert.True(t, h.llm.conversationInputs[1].ContextResults[0].Executed)
	assert.Contains(t, h.llm.conversationInputs[1].ContextResults[0].StdoutPreview, "context.go")
	require.Len(t, h.llm.reviewInputs, 1)
	assert.NotContains(t, h.llm.reviewInputs[0].UserEvidence[0].Content, "context.go")
	require.Len(t, h.history, 1)
	assert.Equal(t, history.PurposeContextProbe, h.history[0].Purpose)
}

func TestContinueWithContextDoesNotRunWarnProbe(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	h.llm.queue = []llm.LLMResponse{
		contextResponse("find . -ls", "find", []string{".", "-ls"}),
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("find . -print"))},
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictWarn, Source: "stub"}}
	h.runtime.ExecuteContextProbe = func(context.Context, llm.ContextRequest) (*executor.ExecutionResult, error) {
		t.Fatal("warn context probe executed")
		return nil, nil
	}

	response, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.NoError(t, err)
	assert.Equal(t, llm.KindCommand, response.Kind)
	require.Len(t, h.llm.conversationInputs, 2)
	result := h.llm.conversationInputs[1].ContextResults[0]
	assert.False(t, result.Executed)
	assert.Equal(t, string(classifier.VerdictWarn), result.Verdict)
	assert.NotEmpty(t, result.DeniedReason)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionBlocked, h.history[0].Decision)
}

func TestContinueWithContextRejectsProbeOutsideReadOnlyList(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	h.llm.queue = []llm.LLMResponse{
		contextResponse("python3 notes.py", "python3", []string{"notes.py"}),
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("pwd"))},
	}
	h.runtime.ExecuteContextProbe = func(context.Context, llm.ContextRequest) (*executor.ExecutionResult, error) {
		t.Fatal("probe outside the read-only list executed")
		return nil, nil
	}

	_, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.NoError(t, err)
	assert.Contains(t, h.llm.conversationInputs[1].ContextResults[0].DeniedReason, "known to read")
	assert.Empty(t, h.llm.reviewInputs)
}

func TestContinueWithContextRejectsRepeatedProbe(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	request := contextResponse("git status --short", "git", []string{"status", "--short"})
	h.llm.queue = []llm.LLMResponse{
		request,
		request,
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("git diff --stat"))},
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	probeCalls := 0
	h.runtime.ExecuteContextProbe = func(_ context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		probeCalls++
		exitCode := 0
		return &executor.ExecutionResult{Command: request.Command, ExitCode: &exitCode}, nil
	}

	_, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.NoError(t, err)
	assert.Equal(t, 1, probeCalls)
	require.Len(t, h.llm.conversationInputs, 3)
	results := h.llm.conversationInputs[2].ContextResults
	require.Len(t, results, 2)
	assert.Contains(t, results[1].DeniedReason, "already requested")
}

func TestContinueWithContextDoesNotAutoRunWhenDisabled(t *testing.T) {
	h := newHarness()
	h.llm.queue = []llm.LLMResponse{
		contextResponse("git status --short", "git", []string{"status", "--short"}),
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("git status --short"))},
	}
	h.runtime.ExecuteContextProbe = func(context.Context, llm.ContextRequest) (*executor.ExecutionResult, error) {
		t.Fatal("disabled context probe executed")
		return nil, nil
	}

	_, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.NoError(t, err)
	result := h.llm.conversationInputs[1].ContextResults[0]
	assert.False(t, result.Executed)
	assert.Contains(t, result.DeniedReason, "unavailable")
}

func TestContinueWithContextStopsAfterThreeProbes(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	for index := 0; index < 4; index++ {
		command := "printf " + string(rune('a'+index))
		h.llm.queue = append(h.llm.queue, contextResponse(command, "printf", []string{string(rune('a' + index))}))
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	probeCalls := 0
	h.runtime.ExecuteContextProbe = func(_ context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		probeCalls++
		exitCode := 0
		return &executor.ExecutionResult{Command: request.Command, ExitCode: &exitCode}, nil
	}

	_, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.Error(t, err)
	assert.Equal(t, 3, probeCalls)
}

func TestContextProbeHistoryRedactsRawPreview(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	h.llm.queue = []llm.LLMResponse{
		contextResponse("git show HEAD", "git", []string{"show", "HEAD"}),
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("true"))},
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	secret := "sk-probe-history-secret-abcdefghijklm"
	h.runtime.ExecuteContextProbe = func(_ context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		exitCode := 0
		return &executor.ExecutionResult{Command: request.Command, ExitCode: &exitCode, StdoutPreview: secret}, nil
	}

	_, err := ContinueWithContext(context.Background(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, nil, "asking")
	require.NoError(t, err)
	require.Len(t, h.history, 1)
	require.NotNil(t, h.history[0].Execution)
	assert.NotContains(t, h.history[0].Execution.StdoutPreview, secret)
	assert.Contains(t, h.history[0].Execution.StdoutPreview, "[REDACTED_SECRET:")
}

func contextResponse(command, program string, args []string) llm.LLMResponse {
	request := &llm.ContextRequest{
		Command: command, ExecutionMode: "argv",
		Argv: llm.CommandArgv{Program: program, Args: args}, Reason: "Inspect missing local context.",
	}
	return llm.LLMResponse{Kind: llm.KindContextRequest, ContextRequest: request}
}

func proposalPointer(proposal llm.CommandProposal) *llm.CommandProposal { return &proposal }

func TestDisabledProbesStopAfterOneDenial(t *testing.T) {
	h := newHarness()
	probe := contextResponse("pwd", "pwd", nil)
	h.llm.queue = []llm.LLMResponse{probe, probe, probe}
	_, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{}, nil, "")
	require.ErrorContains(t, err, "unavailable")
	require.Len(t, h.llm.conversationInputs, 2)
	require.Empty(t, h.llm.reviewInputs)
	for _, input := range h.llm.conversationInputs {
		require.Contains(t, llm.BuildConversationMessages(input)[0].Content, "Do not return context_request")
	}
}

func TestProbeBudgetAndDuplicateDetectionSurviveFollowUps(t *testing.T) {
	h := newHarness()
	h.runtime.AutoContextEnabled = true
	probe := contextResponse("git status", "git", []string{"status"})
	command := llm.LLMResponse{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("ls"))}
	h.llm.queue = []llm.LLMResponse{probe, command, probe, contextResponse("git log", "git", []string{"log"}), command, probe}
	h.runtime.ExecuteContextProbe = func(_ context.Context, request llm.ContextRequest) (*executor.ExecutionResult, error) {
		return &executor.ExecutionResult{Command: request.Command}, nil
	}
	for _, msg := range []string{"check", "check again"} {
		_, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{UserMessage: msg}, nil, "")
		require.NoError(t, err)
	}
	_, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{UserMessage: "another question"}, nil, "")
	require.ErrorContains(t, err, "more than 3")
	require.Len(t, h.llm.reviewInputs, 2)
	require.Len(t, h.llm.conversationInputs, 6)
	require.Contains(t, h.llm.conversationInputs[3].ContextResults[0].DeniedReason, "already requested")
	require.Contains(t, llm.BuildConversationMessages(h.llm.conversationInputs[0])[0].Content, "remaining: 3")
	for i, want := range []int{3, 2, 2, 1, 0, 0} {
		require.Equal(t, want, h.llm.conversationInputs[i].RemainingContextProbes)
	}
}

func TestAlternativeBackAfterPlaceholderAndQuestion(t *testing.T) {
	h := newHarness()
	h.prompt.placeholderDecisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.placeholderValueMaps = []map[string]string{{"NAME": "world"}}
	h.prompt.followUps = []string{"why?"}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionSaferAlternative}},
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionBack}},
		{decision: Decision{Type: DecisionCancel}},
	}
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("echo <NAME>"))},
		{Kind: llm.KindAnswer, Answer: &llm.AnswerResponse{Answer: "prints the name"}},
	}
	require.NoError(t, RunCommandMode(t.Context(), h.runtime, basicProposal("pwd")))
	require.Equal(t, "pwd", h.prompt.lastDecisionProposal.Command)
	require.Len(t, h.llm.reviewInputs, 4)
	require.Empty(t, h.executions)
}
