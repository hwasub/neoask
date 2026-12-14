package ask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/llm/adapters"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/safety"
)

func TestE2EProposalThroughCombinedClassification(t *testing.T) {
	t.Parallel()
	checkProposalAndReview(t)
}

func BenchmarkOfflineProposalAndReview(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		checkProposalAndReview(b)
	}
}

func checkProposalAndReview(t testing.TB) {
	t.Helper()
	requestedSchemas := []string{}
	client := &http.Client{Transport: e2eRoundTripper(func(r *http.Request) (*http.Response, error) {
		var request map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		responseFormat, ok := request["response_format"].(map[string]any)
		require.True(t, ok)
		jsonSchema, ok := responseFormat["json_schema"].(map[string]any)
		require.True(t, ok)
		schemaName, ok := jsonSchema["name"].(string)
		require.True(t, ok)
		requestedSchemas = append(requestedSchemas, schemaName)

		var content any
		switch schemaName {
		case "propose_command":
			content = map[string]any{
				"intent": "find large files", "command": "find . -type f -size +100M -print",
				"executionMode": "argv", "argv": map[string]any{
					"program": "find", "args": []string{".", "-type", "f", "-size", "+100M", "-print"},
				},
				"cwdRequired": false, "explanation": "Find large files recursively.",
				"placeholders": []any{}, "alternatives": []any{},
				"requiresClarification": false, "clarificationQuestion": nil,
				"clarificationOptions": []any{},
			}
		case "classify_command":
			content = map[string]any{
				"riskLevel": "low", "userAuthorization": "medium", "outcome": "allow",
				"rationale": "The command only reads file metadata in the explicitly requested directory tree.",
			}
		default:
			t.Fatalf("unexpected schema %q", schemaName)
		}
		encodedContent, err := json.Marshal(content)
		require.NoError(t, err)
		envelope, err := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(encodedContent)}}},
		})
		require.NoError(t, err)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(envelope))),
		}, nil
	})}

	apiKeyEnv := "E2E_API_KEY"
	baseURL := "https://e2e.invalid/v1"
	modelConfig := config.ModelConfig{
		Provider: config.ProviderOpenAICompatible, Model: "e2e-model",
		APIKeyEnv: &apiKeyEnv, BaseURL: &baseURL, TimeoutMs: 5000,
		Capabilities: config.ProviderCapabilities{StructuredOutput: true},
	}
	backend, err := adapters.NewOpenAICompatibleAdapter(modelConfig, adapters.OpenAICompatibleOptions{
		Env: llm.MapEnv{apiKeyEnv: "e2e-token-value"}, Client: client,
	})
	require.NoError(t, err)

	request := "find files larger than 100MB here and all subdirectories"
	proposal, err := backend.GenerateCommandProposal(context.Background(), llm.CommandGenerationInput{
		UserPrompt: request, ResponseMode: llm.ModeCommand, Cwd: "/tmp/work",
		OS: platform.OSLinux, Shell: platform.ShellBash,
	})
	require.NoError(t, err)

	appConfig := config.Default()
	appConfig.LLM = modelConfig
	var output bytes.Buffer
	var entries []history.Entry
	runtime := &Runtime{
		Request: request, Options: AskCliOptions{DryRun: true}, Config: appConfig,
		ResponseMode: llm.ModeCommand, Cwd: "/tmp/work",
		Context: llm.RuntimeContext{Cwd: "/tmp/work", OS: platform.OSLinux, Shell: platform.ShellBash},
		LLM:     backend, Classifier: classifier.NewEngine(safety.NewNativeSafetyEngine(), backend),
		Output: &output, ErrorOutput: &output, PromptIO: &stubPromptIO{},
		Renderer: func(proposal *llm.CommandProposal, result *classifier.Result, notes []FollowUpNote) string {
			return fmt.Sprintf("Classification\n%s risk=%s", result.Verdict, result.LLM.RiskLevel)
		},
		AppendHistory: func(entry history.Entry) error {
			entries = append(entries, entry)
			return nil
		},
		Execute: func(context.Context, *llm.CommandProposal) (*executor.ExecutionResult, error) {
			t.Fatal("dry-run executed a command")
			return nil, nil
		},
	}
	require.NoError(t, RunCommandMode(context.Background(), runtime, proposal))

	assert.Equal(t, []string{"propose_command", "classify_command"}, requestedSchemas)
	require.Len(t, entries, 1)
	require.NotNil(t, entries[0].Proposal)
	assert.Equal(t, "find . -type f -size +100M -print", entries[0].Proposal.Command)
	require.NotNil(t, entries[0].Classification)
	assert.Equal(t, classifier.VerdictAllow, entries[0].Classification.Verdict)
	assert.Equal(t, safety.VerdictAllow, entries[0].Classification.Native.Verdict)
	assert.Equal(t, classifier.RiskLow, entries[0].Classification.LLM.RiskLevel)
	assert.NotEmpty(t, entries[0].Classification.ActionKey)
	assert.Contains(t, output.String(), "Classification")
	assert.Contains(t, output.String(), "risk=low")
}

type e2eRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip e2eRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}
