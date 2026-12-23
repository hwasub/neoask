package adapters_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
)

func requestBody(t *testing.T, req *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	return body
}

func requireEveryPropertyRequired(t *testing.T, schema any) {
	t.Helper()
	node, ok := schema.(map[string]any)
	if !ok {
		return
	}
	if properties, ok := node["properties"].(map[string]any); ok {
		required, _ := node["required"].([]any)
		require.Len(t, required, len(properties))
		for name, child := range properties {
			require.Contains(t, required, name)
			requireEveryPropertyRequired(t, child)
		}
	}
	requireEveryPropertyRequired(t, node["items"])
}

func TestStrictSchemasRequireEveryProperty(t *testing.T) {
	generate := func(backend llm.LLMBackend) {
		_, err := backend.GenerateCommandProposal(t.Context(), llm.CommandGenerationInput{ResponseMode: llm.ModeCommand})
		require.NoError(t, err)
	}
	generate(mustNewOpenAI(t, func(req *http.Request) (*http.Response, error) {
		format := requestBody(t, req)["text"].(map[string]any)["format"].(map[string]any)
		require.Equal(t, true, format["strict"])
		requireEveryPropertyRequired(t, format["schema"])
		return newJSONResponse(200, map[string]any{"output_text": validCommandProposalJSON()}), nil
	}, true))
	generate(mustNewOpenAICompatible(t, func(req *http.Request) (*http.Response, error) {
		function := requestBody(t, req)["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)
		require.Equal(t, true, function["strict"])
		requireEveryPropertyRequired(t, function["parameters"])
		return newJSONResponse(200, map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": "propose_command", "arguments": validCommandProposalJSON()}}},
		}}}}), nil
	}, true))
}

func TestOpenAIContinuationSendsSchemaAndReadsMessageAfterReasoning(t *testing.T) {
	adapter := mustNewOpenAI(t, func(req *http.Request) (*http.Response, error) {
		body := requestBody(t, req)
		assert.Equal(t, false, body["store"])
		input := body["input"].([]any)
		last := input[len(input)-1].(map[string]any)["content"].(string)
		assert.Contains(t, last, "JSON")
		assert.Contains(t, last, "context_request")
		return newJSONResponse(200, map[string]any{"output": []any{
			map[string]any{"type": "reasoning", "summary": []any{}},
			map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": validCommandProposalJSON()}}},
		}}), nil
	}, true)
	response, err := adapter.ContinueConversation(t.Context(), llm.ConversationInput{UserMessage: "list", ResponseMode: "command"})
	require.NoError(t, err)
	require.Equal(t, llm.KindCommand, response.Kind)
}

func TestTemperatureIsDroppedAfterModelRejectsIt(t *testing.T) {
	for name, build := range map[string]func(roundTripFunc) llm.LLMBackend{
		"openai":            func(rt roundTripFunc) llm.LLMBackend { return mustNewOpenAI(t, rt, true) },
		"openai-compatible": func(rt roundTripFunc) llm.LLMBackend { return mustNewOpenAICompatible(t, rt, false) },
	} {
		t.Run(name, func(t *testing.T) {
			var temperatures []any
			backend := build(func(req *http.Request) (*http.Response, error) {
				temperature := requestBody(t, req)["temperature"]
				temperatures = append(temperatures, temperature)
				if temperature != nil {
					return newJSONResponse(400, map[string]any{"error": map[string]any{"message": "Unsupported parameter: temperature"}}), nil
				}
				return newJSONResponse(200, map[string]any{"output_text": validCommandProposalJSON()}), nil
			})
			for range 2 {
				_, err := backend.GenerateCommandProposal(t.Context(), llm.CommandGenerationInput{ResponseMode: llm.ModeCommand})
				require.NoError(t, err)
			}
			assert.Equal(t, []any{float64(0), nil, nil}, temperatures)
		})
	}
}

func TestRefusalIsReportedWithoutRepairRequest(t *testing.T) {
	refusals := map[config.LLMProvider]any{
		config.ProviderAnthropic:        map[string]any{"stop_reason": "refusal", "content": []any{}},
		config.ProviderOpenAI:           map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "refusal", "refusal": "no"}}}}},
		config.ProviderOpenAICompatible: map[string]any{"choices": []any{map[string]any{"message": map[string]any{"refusal": "no"}}}},
	}
	for provider, body := range refusals {
		var events []llm.DebugEvent
		backend := diagnosticBackend(t, provider, func(*http.Request) (*http.Response, error) { return newJSONResponse(200, body), nil }, &events)
		_, err := backend.ReviewCommand(t.Context(), classifierInput())
		require.ErrorContains(t, err, "declined", provider)
		require.Len(t, events, 1, provider)
	}

	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderOpenAICompatible, func(*http.Request) (*http.Response, error) {
		return newSSEResponse([]string{"data: {\"choices\":[{\"delta\":{\"refusal\":\"no\"}}]}\n\n", "data: [DONE]\n\n"}), nil
	}, &events)
	_, err := backend.ReviewCommand(t.Context(), classifierInput())
	require.ErrorContains(t, err, "declined")
}

func TestAnthropicReportsOutputLimit(t *testing.T) {
	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderAnthropic, func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.True(t, strings.Contains(string(body), `"max_tokens":16000`))
		return newJSONResponse(200, map[string]any{"stop_reason": "max_tokens", "content": []any{}}), nil
	}, &events)
	_, err := backend.GenerateAnswer(t.Context(), llm.CommandGenerationInput{ResponseMode: llm.ModeAnswer})
	require.ErrorContains(t, err, "length limit")
	require.Len(t, events, 1)
}

func TestAnthropicCommandTurnOmitsAnswerTool(t *testing.T) {
	var events []llm.DebugEvent
	backend := diagnosticBackend(t, config.ProviderAnthropic, func(req *http.Request) (*http.Response, error) {
		tools := requestBody(t, req)["tools"].([]any)
		require.Len(t, tools, 1)
		require.Equal(t, "propose_command", tools[0].(map[string]any)["name"])
		return newJSONResponse(200, map[string]any{"content": []any{map[string]any{
			"type": "tool_use", "name": "propose_command", "input": json.RawMessage(validCommandProposalJSON()),
		}}}), nil
	}, &events)
	_, err := backend.ContinueConversation(t.Context(), llm.ConversationInput{UserMessage: "list", ResponseMode: string(llm.ModeCommand)})
	require.NoError(t, err)
}
