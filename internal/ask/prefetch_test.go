package ask

import (
	"context"
	"testing"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newPrefetchHarness announces each queued command the way a streaming adapter
// does, and waits for that review so the counts below are exact.
func newPrefetchHarness(announce func(command string) string) *harness {
	h := newHarness()
	started := make(chan struct{}, 8)
	inner := h.runtime.Classifier
	h.runtime.Prefetcher = classifier.NewPrefetcher(classifierFunc(func(ctx context.Context, input classifier.ReviewInput) classifier.Result {
		defer func() { started <- struct{}{} }()
		return inner.ClassifyCommand(ctx, input)
	}))
	h.runtime.Classifier = h.runtime.Prefetcher
	h.runtime.Continue = func(ctx context.Context, input llm.ConversationInput, _ string) (llm.LLMResponse, error) {
		if next := h.llm.queue[0]; next.Command != nil {
			if command := announce(next.Command.Command); command != "" {
				llm.CommandObserver(ctx)(command)
				<-started
			}
		}
		return h.llm.ContinueConversation(ctx, input)
	}
	return h
}

type classifierFunc func(context.Context, classifier.ReviewInput) classifier.Result

func (f classifierFunc) ClassifyCommand(ctx context.Context, input classifier.ReviewInput) classifier.Result {
	return f(ctx, input)
}

func runFromRequest(t *testing.T, h *harness) error {
	t.Helper()
	response, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{UserMessage: h.runtime.Request}, RequestEvidence(h.runtime.Request), "")
	require.NoError(t, err)
	return RunCommandMode(t.Context(), h.runtime, *response.Command)
}

func TestReviewStartedDuringTheResponseIsUsedForTheSameCommand(t *testing.T) {
	h := newPrefetchHarness(func(command string) string { return command })
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("ls -la"))},
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("ls -la /tmp | head"))},
		{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("ls"))},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionSaferAlternative}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.followUps = []string{"in /tmp"}
	require.NoError(t, runFromRequest(t, h))
	require.Len(t, h.llm.reviewInputs, 3, "each command is reviewed exactly once")
	assert.Equal(t, "ls", h.llm.reviewInputs[2].Action.Command)
	assert.Len(t, h.llm.reviewInputs[2].UserEvidence, 3)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls", h.executions[0].Command)
	assert.Equal(t, history.DecisionRan, h.history[len(h.history)-1].Decision)
}

func TestReviewOfADifferentCommandIsNotUsed(t *testing.T) {
	h := newPrefetchHarness(func(string) string { return "ls" })
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("rm -rf build"))}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionCancel}}}
	require.NoError(t, runFromRequest(t, h))
	require.Len(t, h.llm.reviewInputs, 2)
	assert.Equal(t, "rm -rf build", h.llm.reviewInputs[1].Action.Command)
}

func TestCommandWithPlaceholdersIsNotReviewedEarly(t *testing.T) {
	h := newPrefetchHarness(func(string) string { return "" })
	h.runtime.Continue = func(ctx context.Context, _ llm.ConversationInput, _ string) (llm.LLMResponse, error) {
		llm.CommandObserver(ctx)("git clone <REPO_URL>")
		return llm.LLMResponse{Kind: llm.KindCommand, Command: proposalPointer(basicProposal("git clone <REPO_URL>"))}, nil
	}
	_, err := ContinueWithContext(t.Context(), h.runtime, llm.ConversationInput{}, nil, "")
	require.NoError(t, err)
	h.runtime.Prefetcher.Cancel()
	assert.Empty(t, h.llm.reviewInputs)
}
