package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/llm/adapters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// roundTripFunc lets a test inline-define an http.RoundTripper.
type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newFakeClient(rt roundTripFunc) *http.Client {
	return &http.Client{Transport: rt, Timeout: 5 * time.Second}
}

func sptr(s string) *string { return &s }

func newJSONResponse(status int, body any) *http.Response {
	b, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func newSSEResponse(events []string) *http.Response {
	body := strings.Join(events, "")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(bytes.NewReader([]byte(body))),
	}
}

// validCommandProposalJSON is a CommandProposal payload that round-trips
// through llm.ValidateCommandProposal cleanly.
func validCommandProposalJSON() string {
	payload := map[string]any{
		"intent":                "list",
		"command":               "ls -la",
		"executionMode":         "shell",
		"argv":                  nil,
		"cwdRequired":           false,
		"explanation":           "List long format.",
		"requiresClarification": false,
		"clarificationQuestion": nil,
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// validAnswerResponseJSON returns a minimal AnswerResponse JSON body.
func validAnswerResponseJSON() string {
	payload := map[string]any{
		"intent":                "summarize",
		"answer":                "Looks good.",
		"inputSummary":          nil,
		"requiresClarification": false,
		"clarificationQuestion": nil,
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func validClassifierAssessmentJSON() string {
	payload := map[string]any{
		"riskLevel":         "low",
		"userAuthorization": "medium",
		"outcome":           "allow",
		"rationale":         "The command reads file metadata in the requested scope.",
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func classifierInput() classifier.ReviewInput {
	return classifier.ReviewInput{
		UserEvidence: []classifier.UserEvidence{{Source: classifier.EvidencePrompt, Content: "find files larger than 100MB here"}},
		Action: classifier.Action{
			Command:       "find . -size +100M",
			ExecutionMode: "argv",
			Program:       "find",
			Args:          []string{".", "-size", "+100M"},
			CWD:           "/tmp/work",
			OS:            "darwin",
			Shell:         "zsh",
		},
	}
}

// AD1 — Anthropic adapter: tool-call response mapped to CommandProposal.
func TestAdapterAD1_AnthropicToolCallToCommandProposal(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		// Verify headers carry the API key and version header.
		assert.Equal(t, "sk-ant-test123456789", req.Header.Get("x-api-key"))
		assert.Equal(t, "2023-06-01", req.Header.Get("anthropic-version"))
		body := map[string]any{
			"content": []map[string]any{
				{
					"type":  "tool_use",
					"name":  "propose_command",
					"input": json.RawMessage(validCommandProposalJSON()),
				},
			},
		}
		return newJSONResponse(http.StatusOK, body), nil
	})

	cfg := config.ModelConfig{
		Provider:     config.ProviderAnthropic,
		Model:        "claude-opus-4-7",
		APIKeyEnv:    sptr("ANTHROPIC_API_KEY"),
		TimeoutMs:    30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true, Streaming: true},
	}
	adapter, err := adapters.NewAnthropicAdapter(cfg, adapters.AnthropicOptions{
		Env:    llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt:   "list",
		ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
}

func TestAnthropicContinuationAcceptsContextRequestTool(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var request map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
		tools, ok := request["tools"].([]any)
		require.True(t, ok)
		require.Len(t, tools, 3)
		return newJSONResponse(http.StatusOK, map[string]any{
			"content": []map[string]any{{
				"type": "tool_use", "name": "context_request",
				"input": map[string]any{
					"command": "git status --short", "executionMode": "argv",
					"argv":   map[string]any{"program": "git", "args": []string{"status", "--short"}},
					"reason": "Inspect the worktree.",
				},
			}},
		}), nil
	})
	cfg := config.ModelConfig{
		Provider: config.ProviderAnthropic, Model: "claude-opus-4-7",
		APIKeyEnv: sptr("ANTHROPIC_API_KEY"), TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true},
	}
	adapter, err := adapters.NewAnthropicAdapter(cfg, adapters.AnthropicOptions{
		Env: llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"}, Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	response, err := adapter.ContinueConversation(context.Background(), llm.ConversationInput{UserMessage: "inspect", RemainingContextProbes: 3})
	require.NoError(t, err)
	assert.Equal(t, llm.KindContextRequest, response.Kind)
	require.NotNil(t, response.ContextRequest)
	assert.Equal(t, "git", response.ContextRequest.Argv.Program)
}

func TestOpenAICompatibleContinuationAcceptsContextRequest(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		content := `{"kind":"context_request","command":"git status --short","executionMode":"argv","argv":{"program":"git","args":["status","--short"]},"reason":"Inspect the worktree."}`
		return newJSONResponse(http.StatusOK, map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		}), nil
	})
	cfg := config.ModelConfig{
		Provider: config.ProviderOpenAICompatible, Model: "test-model",
		APIKeyEnv: sptr("TEST_API_KEY"), BaseURL: sptr("https://example.test/v1"), TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{JSONMode: true},
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env: llm.MapEnv{"TEST_API_KEY": "test-token-123456789"}, Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	response, err := adapter.ContinueConversation(context.Background(), llm.ConversationInput{UserMessage: "inspect", RemainingContextProbes: 3})
	require.NoError(t, err)
	assert.Equal(t, llm.KindContextRequest, response.Kind)
}

// AD2 — Anthropic adapter: streaming chunks assembled correctly.
//
// Note: our Anthropic adapter currently consumes a non-streaming JSON envelope
// (the SDK's tool-use API doesn't require streaming). AD2 in this Go port
// asserts that the assembly path tolerates the typical JSON-array shape with
// multiple content blocks; only the matching tool_use block is selected.
func TestAdapterAD2_AnthropicMultipleContentBlocks(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "I'll propose a command."},
				{
					"type":  "tool_use",
					"name":  "propose_command",
					"input": json.RawMessage(validCommandProposalJSON()),
				},
			},
		}
		return newJSONResponse(http.StatusOK, body), nil
	})

	cfg := config.ModelConfig{
		Provider:     config.ProviderAnthropic,
		Model:        "claude-opus-4-7",
		APIKeyEnv:    sptr("ANTHROPIC_API_KEY"),
		TimeoutMs:    30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true, Streaming: true},
	}
	adapter, err := adapters.NewAnthropicAdapter(cfg, adapters.AnthropicOptions{
		Env:    llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt:   "list",
		ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
}

// AD3 — Anthropic adapter: rate-limit (429) → typed LLMError after one retry.
func TestAdapterAD3_AnthropicRateLimit(t *testing.T) {
	calls := 0
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		// Both calls fail with 429 — the retry helper retries once.
		return newJSONResponse(http.StatusTooManyRequests, map[string]any{"error": "rate limited"}), nil
	})

	cfg := config.ModelConfig{
		Provider:     config.ProviderAnthropic,
		Model:        "claude-opus-4-7",
		APIKeyEnv:    sptr("ANTHROPIC_API_KEY"),
		TimeoutMs:    30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true, Streaming: true},
	}
	adapter, err := adapters.NewAnthropicAdapter(cfg, adapters.AnthropicOptions{
		Env:    llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	_, err = adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt:   "list",
		ResponseMode: llm.ModeCommand,
	})
	require.Error(t, err)
	var typed *apperrors.Error
	require.ErrorAs(t, err, &typed)
	// Two attempts: first call + one retry on transient 429.
	assert.Equal(t, 2, calls)
}

// AD4 — OAI-compatible adapter: SSE chunk > 64 KB parses correctly. We emit
// a single chunk whose `delta.content` is 200 KB of "x", to exceed the
// default Scanner buffer (64 KB).
func TestAdapterAD4_OpenAICompatibleLargeSSEChunk(t *testing.T) {
	bigContent := strings.Repeat("x", 200*1024)
	delta := map[string]any{
		"choices": []map[string]any{
			{"delta": map[string]any{"content": bigContent}},
		},
	}
	deltaBytes, _ := json.Marshal(delta)
	events := []string{
		"data: " + string(deltaBytes) + "\n\n",
		"data: [DONE]\n\n",
	}

	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return newSSEResponse(events), nil
	})

	cfg := config.ModelConfig{
		Provider:     config.ProviderOpenAICompatible,
		Model:        "openrouter/auto",
		APIKeyEnv:    sptr("OPENROUTER_API_KEY"),
		BaseURL:      sptr("https://openrouter.ai/api/v1"),
		TimeoutMs:    30000,
		Capabilities: config.ProviderCapabilities{Streaming: true},
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env:    llm.MapEnv{"OPENROUTER_API_KEY": "or-test12345678901234"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	// Run continueConversation: it accumulates `delta.content` text. The body
	// won't validate against LLMResponse, but the assembly path must complete.
	_, err = adapter.ContinueConversation(context.Background(), llm.ConversationInput{
		SessionID:   "s",
		UserMessage: "x",
		Cwd:         "/tmp",
		Context:     llm.RuntimeContext{},
	})
	// We expect the validate step to fail (200 KB of "x" is not valid JSON);
	// the meaningful assertion is that the read didn't error mid-stream.
	require.Error(t, err)
	require.NotContains(t, err.Error(), "EOF")
	require.NotContains(t, err.Error(), "buffer")
	// Confirm the error is the schema validation failure, not a transport fail.
	var typed *apperrors.Error
	if errors.As(err, &typed) {
		assert.Equal(t, apperrors.KindSchemaValidation, typed.Kind())
	}
}

func TestOpenAICompatibleUsesProviderDefaultBaseURL(t *testing.T) {
	var gotURL string
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotURL = req.URL.String()
		return newJSONResponse(http.StatusOK, map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": validCommandProposalJSON()}},
			},
		}), nil
	})

	cfg := config.ModelConfig{
		Provider:  config.ProviderOpenAICompatible,
		Model:     "openrouter/auto",
		APIKeyEnv: sptr("OPENROUTER_API_KEY"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{
			JSONMode: true,
		},
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env:    llm.MapEnv{"OPENROUTER_API_KEY": "or-test12345678901234"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	_, err = adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt:   "list",
		ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "https://openrouter.ai/api/v1/chat/completions", gotURL)
}

// AD5 — OAI-compatible adapter: SSE [DONE] terminator ends the stream cleanly.
func TestAdapterAD5_OpenAICompatibleSSEDone(t *testing.T) {
	events := []string{
		"data: " + sseTextDelta(validCommandProposalJSON()) + "\n\n",
		"data: [DONE]\n\n",
	}
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return newSSEResponse(events), nil
	})
	adapter := mustNewOpenAICompatible(t, rt, false)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt:   "x",
		ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
}

// AD6 — OAI-compatible adapter: HTTP 401 → typed error with provider/model.
func TestAdapterAD6_OpenAICompatibleAuthError(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Header:     http.Header{"Content-Type": []string{"text/plain"}},
			Body:       io.NopCloser(bytes.NewReader([]byte("invalid api key"))),
		}, nil
	})
	adapter := mustNewOpenAICompatible(t, rt, false)

	_, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "x", ResponseMode: llm.ModeCommand,
	})
	require.Error(t, err)
	var typed *apperrors.Error
	require.ErrorAs(t, err, &typed)
	assert.Equal(t, apperrors.KindLLM, typed.Kind())
	assert.Equal(t, "openai-compatible", typed.Provider())
	assert.Equal(t, "openrouter/auto", typed.Model())
}

// AD7 — OAI-compatible adapter: malformed JSON in delta. The accumulator
// preserves prior content; final parse fails, repair retry runs, and returns
// the typed schema-validation error after the second failure.
func TestAdapterAD7_OpenAICompatibleMalformedDeltaThenRepair(t *testing.T) {
	calls := 0
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		// Both attempts produce a malformed delta + a partially-valid trailing
		// chunk. The validate step should fail, the helper should retry once,
		// and then surface a typed schema-validation error.
		events := []string{
			"data: {bad json}\n\n",
			"data: " + sseTextDelta("partial") + "\n\n",
			"data: [DONE]\n\n",
		}
		return newSSEResponse(events), nil
	})
	adapter := mustNewOpenAICompatible(t, rt, false)

	_, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "x", ResponseMode: llm.ModeCommand,
	})
	require.Error(t, err)
	assert.Equal(t, 2, calls, "expected schema-repair retry to run once")
	// The bad-JSON delta count rides on the final schema error preview so a
	// stream-corruption case is distinguishable from a model that emitted
	// invalid structured output.
	assert.Contains(t, err.Error(), "sse_drops")
}

// AD8 — OAI-compatible adapter: partial SSE event split across reads.
//
// We use a synthetic Reader that yields bytes a few at a time to ensure the
// adapter assembles them into events correctly.
func TestAdapterAD8_OpenAICompatibleSplitReads(t *testing.T) {
	body := "data: " + sseTextDelta(validCommandProposalJSON()) + "\n\n" +
		"data: [DONE]\n\n"

	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(&choppyReader{src: []byte(body), chunk: 7}),
		}, nil
	})
	adapter := mustNewOpenAICompatible(t, rt, false)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "x", ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
}

// AD9 — OpenAI adapter: Responses API path returns parsed text.
func TestAdapterAD9_OpenAIResponsesAPI(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/responses", req.URL.Path)
		body := map[string]any{
			"output_text": validCommandProposalJSON(),
		}
		return newJSONResponse(http.StatusOK, body), nil
	})
	adapter := mustNewOpenAI(t, rt, true)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "list", ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
}

// AD10 — OpenAI adapter: Responses API rejects structured output → falls
// back to Chat Completions JSON Schema.
func TestAdapterAD10_OpenAIFallbackToChatJSONSchema(t *testing.T) {
	calls := []string{}
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		switch req.URL.Path {
		case "/v1/responses":
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"unsupported json_schema in responses"}`)),
			}, nil
		case "/v1/chat/completions":
			body := map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"content": validCommandProposalJSON()},
				}},
			}
			return newJSONResponse(http.StatusOK, body), nil
		}
		return nil, fmt.Errorf("unexpected path %s", req.URL.Path)
	})
	adapter := mustNewOpenAI(t, rt, true)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "list", ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
	assert.Equal(t, []string{"/v1/responses", "/v1/chat/completions"}, calls)
}

// AD11 — OpenAI adapter: chat JSON Schema rejected → falls back to json_object.
func TestAdapterAD11_OpenAIFallbackToJSONObject(t *testing.T) {
	calls := []string{}
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		switch len(calls) {
		case 1:
			// Responses API rejects.
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"unsupported json_schema"}`)),
			}, nil
		case 2:
			// Chat JSON Schema also rejects.
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"unsupported json_schema"}`)),
			}, nil
		case 3:
			// Final json_object call succeeds.
			body := map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"content": validCommandProposalJSON()},
				}},
			}
			return newJSONResponse(http.StatusOK, body), nil
		}
		return nil, fmt.Errorf("unexpected call %d", len(calls))
	})
	adapter := mustNewOpenAI(t, rt, true)

	cp, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "list", ResponseMode: llm.ModeCommand,
	})
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
	require.Len(t, calls, 3)
}

// AD12 — OpenAI adapter: schema-repair retries once. Both attempts return
// invalid JSON; the second failure surfaces a typed SchemaValidation error.
func TestAdapterAD12_OpenAISchemaRepair(t *testing.T) {
	attempts := 0
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		attempts++
		body := map[string]any{
			"output_text": `{"intent":"x"}`, // missing required fields → invalid
		}
		return newJSONResponse(http.StatusOK, body), nil
	})
	adapter := mustNewOpenAI(t, rt, true)

	_, err := adapter.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: "x", ResponseMode: llm.ModeCommand,
	})
	require.Error(t, err)
	var typed *apperrors.Error
	require.ErrorAs(t, err, &typed)
	assert.Equal(t, apperrors.KindSchemaValidation, typed.Kind())
	assert.Equal(t, 2, attempts, "expected exactly two attempts (initial + repair)")
	// The user-facing error must surface a hint about which field/rule
	// failed — not just "invalid output". The schema validator complains
	// about a missing `command` field, so the message should mention it.
	assert.Contains(t, typed.Error(), "Schema details:")
	assert.Contains(t, typed.Error(), "command")
}

func TestAnthropicReviewCommandUsesClassifierTool(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		choice, ok := body["tool_choice"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "classify_command", choice["name"])
		return newJSONResponse(http.StatusOK, map[string]any{
			"content": []map[string]any{{
				"type":  "tool_use",
				"name":  "classify_command",
				"input": json.RawMessage(validClassifierAssessmentJSON()),
			}},
		}), nil
	})
	cfg := config.ModelConfig{
		Provider: config.ProviderAnthropic, Model: "claude-opus-4-7",
		APIKeyEnv: sptr("ANTHROPIC_API_KEY"), TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{ToolUse: true},
	}
	adapter, err := adapters.NewAnthropicAdapter(cfg, adapters.AnthropicOptions{
		Env: llm.MapEnv{"ANTHROPIC_API_KEY": "sk-ant-test123456789"}, Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	got, err := adapter.ReviewCommand(context.Background(), classifierInput())
	require.NoError(t, err)
	assert.Equal(t, classifier.RiskLow, got.RiskLevel)
}

func TestOpenAICompatibleReviewCommandUsesClassifierSchema(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		responseFormat, ok := body["response_format"].(map[string]any)
		require.True(t, ok)
		jsonSchema, ok := responseFormat["json_schema"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "classify_command", jsonSchema["name"])
		return newJSONResponse(http.StatusOK, map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": validClassifierAssessmentJSON()}}},
		}), nil
	})
	cfg := config.ModelConfig{
		Provider: config.ProviderOpenAICompatible, Model: "test-model",
		APIKeyEnv: sptr("TEST_API_KEY"), BaseURL: sptr("https://example.test/v1"), TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{StructuredOutput: true},
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env: llm.MapEnv{"TEST_API_KEY": "test-token-123456789"}, Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	got, err := adapter.ReviewCommand(context.Background(), classifierInput())
	require.NoError(t, err)
	assert.Equal(t, classifier.AuthorizationMedium, got.Authorization)
}

func TestOpenAICompatibleValidationProbeUsesBoundedReasoningBudget(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/chat/completions", req.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		assert.Equal(t, float64(128), body["max_completion_tokens"])
		messages, ok := body["messages"].([]any)
		require.True(t, ok)
		require.Len(t, messages, 1)
		message, ok := messages[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "Reply with only OK.", message["content"])
		return newJSONResponse(http.StatusOK, map[string]any{}), nil
	})
	cfg := config.ModelConfig{
		Provider: config.ProviderOpenAICompatible, Model: "reasoning-model",
		APIKeyEnv: sptr("TEST_API_KEY"), BaseURL: sptr("https://example.test/v1"), TimeoutMs: 30000,
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env: llm.MapEnv{"TEST_API_KEY": "test-token-123456789"}, Client: newFakeClient(rt),
	})
	require.NoError(t, err)

	result, err := adapter.ValidateConfig(context.Background(), cfg)
	require.NoError(t, err)
	assert.True(t, result.OK)
}

func TestOpenAIReviewCommandUsesClassifierSchema(t *testing.T) {
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/responses", req.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		textConfig, ok := body["text"].(map[string]any)
		require.True(t, ok)
		format, ok := textConfig["format"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "classify_command", format["name"])
		return newJSONResponse(http.StatusOK, map[string]any{"output_text": validClassifierAssessmentJSON()}), nil
	})
	adapter := mustNewOpenAI(t, rt, true)

	got, err := adapter.ReviewCommand(context.Background(), classifierInput())
	require.NoError(t, err)
	assert.Equal(t, classifier.OutcomeAllow, got.Outcome)
}

// --- helpers ---

func mustNewOpenAICompatible(t *testing.T, rt roundTripFunc, toolUse bool) *adapters.OpenAICompatibleAdapter {
	t.Helper()
	cfg := config.ModelConfig{
		Provider:     config.ProviderOpenAICompatible,
		Model:        "openrouter/auto",
		APIKeyEnv:    sptr("OPENROUTER_API_KEY"),
		BaseURL:      sptr("https://openrouter.ai/api/v1"),
		TimeoutMs:    30000,
		Capabilities: config.ProviderCapabilities{ToolUse: toolUse, Streaming: true},
	}
	adapter, err := adapters.NewOpenAICompatibleAdapter(cfg, adapters.OpenAICompatibleOptions{
		Env:    llm.MapEnv{"OPENROUTER_API_KEY": "or-test12345678901234"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)
	return adapter
}

func mustNewOpenAI(t *testing.T, rt roundTripFunc, structured bool) *adapters.OpenAIAdapter {
	t.Helper()
	cfg := config.ModelConfig{
		Provider:  config.ProviderOpenAI,
		Model:     "gpt-5.2",
		APIKeyEnv: sptr("OPENAI_API_KEY"),
		BaseURL:   sptr("https://api.openai.com/v1"),
		TimeoutMs: 30000,
		Capabilities: config.ProviderCapabilities{
			StructuredOutput: structured,
			ToolUse:          true,
			JSONMode:         true,
			Streaming:        true,
		},
	}
	adapter, err := adapters.NewOpenAIAdapter(cfg, adapters.OpenAIOptions{
		Env:    llm.MapEnv{"OPENAI_API_KEY": "sk-test123456789012345"},
		Client: newFakeClient(rt),
	})
	require.NoError(t, err)
	return adapter
}

// sseTextDelta wraps a JSON content payload as the `delta.content` of a
// streaming chat-completions chunk.
func sseTextDelta(content string) string {
	delta := map[string]any{
		"choices": []map[string]any{
			{"delta": map[string]any{"content": content}},
		},
	}
	b, _ := json.Marshal(delta)
	return string(b)
}

// choppyReader yields `chunk` bytes per Read to simulate split network reads.
type choppyReader struct {
	src   []byte
	off   int
	chunk int
}

func (r *choppyReader) Read(p []byte) (int, error) {
	if r.off >= len(r.src) {
		return 0, io.EOF
	}
	end := r.off + r.chunk
	if end > len(r.src) {
		end = len(r.src)
	}
	n := copy(p, r.src[r.off:end])
	r.off += n
	if r.off >= len(r.src) {
		return n, io.EOF
	}
	return n, nil
}
