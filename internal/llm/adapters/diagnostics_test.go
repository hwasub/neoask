package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
)

func diagnosticBackend(t *testing.T, provider config.LLMProvider, rt roundTripFunc, events *[]llm.DebugEvent) llm.LLMBackend {
	t.Helper()
	cfg := config.ModelConfig{
		Provider: provider, Model: "private-model", APIKeyEnv: sptr("TEST_API_KEY"),
		BaseURL: sptr("https://private.example.test"), TimeoutMs: 5000,
		Capabilities: config.ProviderCapabilities{Streaming: true},
	}
	backend, err := llm.CreateLLMBackend(cfg, llm.RegistryOptions{
		Env:        llm.MapEnv{"TEST_API_KEY": "private-header"},
		HTTPClient: newFakeClient(rt),
		Debug:      func(event llm.DebugEvent) { *events = append(*events, event) },
	})
	require.NoError(t, err)
	return backend
}

func TestApprovedSecretIsStillRedactedFromDebugOutput(t *testing.T) {
	const secret = "sk-approved-debug-secret-abcdefghijklm"
	input := llm.ConversationInput{UserMessage: "private-request " + secret}
	findings := llm.FindConversationSecrets(input)
	require.Len(t, findings, 1)
	input.ApprovedSecretFingerprints = []string{findings[0].Fingerprint}

	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderOpenAICompatible, func(req *http.Request) (*http.Response, error) {
		request, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Contains(t, string(request), secret)
		time.Sleep(2 * time.Millisecond) // Windows clocks can report zero for shorter calls.
		switch len(events) {
		case 0:
			return newJSONResponse(503, map[string]any{"error": "private-response " + secret}), nil
		case 1:
			return newJSONResponse(200, map[string]any{"output_text": "private-output " + secret, "usage": map[string]any{"total_tokens": "private-usage"}}), nil
		default:
			return newSSEResponse([]string{
				"data: " + sseTextDelta(validCommandProposalJSON()) + "\n\n",
				"data: {\"usage\":{\"total_tokens\":32}}\n\ndata: [DONE]\n\n",
			}), nil
		}
	}, &events)
	_, err := backend.ContinueConversation(t.Context(), input)
	require.NoError(t, err)
	require.Len(t, events, 3)
	for i, reason := range []llm.RetryReason{llm.InitialRequest, llm.TransientRetry, llm.SchemaRetry} {
		assert.Equal(t, reason, events[i].Retry)
		assert.Equal(t, llm.ProposalRequest, events[i].Phase)
		assert.Positive(t, events[i].Elapsed)
	}
	assert.Equal(t, 503, events[0].HTTPStatus)
	assert.Nil(t, events[1].Tokens)
	require.NotNil(t, events[2].Tokens)
	assert.EqualValues(t, 32, *events[2].Tokens)
	encoded, err := json.Marshal(events)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), secret)
	assert.NotContains(t, string(encoded), "private-")
	assert.NotContains(t, string(encoded), "private.example")
}

func TestReviewAndAnswerDiagnostics(t *testing.T) {
	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderAnthropic, func(*http.Request) (*http.Response, error) {
		return newJSONResponse(200, map[string]any{
			"content": []map[string]any{{"type": "tool_use", "name": "classify_command", "input": json.RawMessage(validClassifierAssessmentJSON())}},
			"usage":   map[string]any{"input_tokens": 12, "output_tokens": 9},
		}), nil
	}, &events)
	_, err := backend.ReviewCommand(t.Context(), classifierInput())
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, llm.ReviewRequest, events[0].Phase)
	require.NotNil(t, events[0].Tokens)
	assert.EqualValues(t, 21, *events[0].Tokens)

	backend = diagnosticBackend(t, config.ProviderOpenAI, func(*http.Request) (*http.Response, error) {
		if len(events) == 1 {
			return newJSONResponse(404, map[string]any{"error": "private-output"}), nil
		}
		return newJSONResponse(200, map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": validAnswerResponseJSON()}}},
			"usage":   map[string]any{"prompt_tokens": 8, "completion_tokens": 7},
		}), nil
	}, &events)
	_, err = backend.GenerateAnswer(t.Context(), llm.CommandGenerationInput{ResponseMode: llm.ModeAnswer})
	require.NoError(t, err)
	require.Len(t, events, 3)
	assert.Equal(t, llm.AnswerRequest, events[1].Phase)
	assert.Equal(t, llm.ProviderFallback, events[2].Retry)
	assert.Equal(t, 200, events[2].HTTPStatus)
	require.NotNil(t, events[2].Tokens)
	assert.EqualValues(t, 15, *events[2].Tokens)
}

func TestDiagnosticsFailuresOmitPayloadsAndURLs(t *testing.T) {
	for _, tc := range []struct {
		label    string
		status   int
		attempts int
	}{
		{"timeout", 0, 2}, {"credentials", 401, 1}, {"http error", 400, 1}, {"schema", 200, 2},
	} {
		t.Run(tc.label, func(t *testing.T) {
			var events []llm.DebugEvent
			backend := diagnosticBackend(t, config.ProviderOpenAICompatible, func(*http.Request) (*http.Response, error) {
				if tc.status == 0 {
					return nil, context.DeadlineExceeded
				}
				return newJSONResponse(tc.status, map[string]any{"output_text": "private-output"}), nil
			}, &events)
			_, err := backend.GenerateAnswer(t.Context(), llm.CommandGenerationInput{ResponseMode: llm.ModeAnswer})
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "private-output")
			assert.NotContains(t, err.Error(), "private.example")
			require.Len(t, events, tc.attempts)
			assert.Equal(t, tc.status, events[0].HTTPStatus)
			if tc.status == 0 {
				assert.True(t, errors.Is(err, context.DeadlineExceeded))
				assert.Contains(t, err.Error(), "timed out")
			}
		})
	}
}

func TestAnthropicOmitsUnavailableProbeTool(t *testing.T) {
	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderAnthropic, func(req *http.Request) (*http.Response, error) {
		var payload struct{ Tools []struct{ Name string } }
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		require.Len(t, payload.Tools, 2)
		for _, tool := range payload.Tools {
			require.NotEqual(t, "context_request", tool.Name)
		}
		return newJSONResponse(200, map[string]any{"content": []map[string]any{{"type": "tool_use", "name": "propose_command", "input": json.RawMessage(validCommandProposalJSON())}}}), nil
	}, &events)
	_, err := backend.ContinueConversation(t.Context(), llm.ConversationInput{UserMessage: "list"})
	require.NoError(t, err)
}

func TestRetryNotificationPrecedesNextRequest(t *testing.T) {
	var events []llm.DebugEvent
	var reasons []llm.RetryReason
	ctx := llm.WithRetryObserver(t.Context(), func(r llm.RetryReason) { reasons = append(reasons, r) })
	backend := diagnosticBackend(t, config.ProviderOpenAICompatible, func(*http.Request) (*http.Response, error) {
		if len(events) == 0 {
			require.Empty(t, reasons)
			return newJSONResponse(503, nil), nil
		}
		require.Equal(t, []llm.RetryReason{llm.TransientRetry}, reasons)
		return newJSONResponse(200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": validCommandProposalJSON()}}}}), nil
	}, &events)
	_, err := backend.ContinueConversation(ctx, llm.ConversationInput{})
	require.NoError(t, err)
	require.Len(t, events, 2)
}
