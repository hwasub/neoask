package llm_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hwasub/neoask/internal/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// minimalCommandProposal returns a CommandProposal payload with only the
// non-defaulted, non-optional fields. Defaults (placeholders, alternatives,
// clarificationOptions) are omitted; nullable fields use null.
func minimalCommandProposal() map[string]any {
	return map[string]any{
		"intent":                "list files",
		"command":               "ls -la",
		"executionMode":         "shell",
		"argv":                  nil,
		"cwdRequired":           false,
		"explanation":           "List files in long format.",
		"requiresClarification": false,
		"clarificationQuestion": nil,
	}
}

func minimalAnswerResponse() map[string]any {
	return map[string]any{
		"intent":                "summarize input",
		"answer":                "The input is a small README.",
		"inputSummary":          nil,
		"requiresClarification": false,
		"clarificationQuestion": nil,
	}
}

func minimalContextRequest() map[string]any {
	return map[string]any{
		"command":       "git status --short",
		"executionMode": "argv",
		"argv":          map[string]any{"program": "git", "args": []any{"status", "--short"}},
		"reason":        "Inspect the current worktree state.",
	}
}

func TestSchemaSC1_MinimalValidCommandProposal(t *testing.T) {
	cp, err := llm.ValidateCommandProposal(minimalCommandProposal())
	require.NoError(t, err)
	assert.Equal(t, "ls -la", cp.Command)
	assert.Equal(t, "argv", cp.ExecutionMode)
	require.NotNil(t, cp.Argv)
	assert.Equal(t, "ls", cp.Argv.Program)
	assert.Equal(t, []string{"-la"}, cp.Argv.Args)
	// Defaults applied:
	assert.NotNil(t, cp.Placeholders)
	assert.Len(t, cp.Placeholders, 0)
	assert.NotNil(t, cp.Alternatives)
	assert.Len(t, cp.Alternatives, 0)
}

func TestSchemaSC2_CommandProposalWithPlaceholdersAndAlternatives(t *testing.T) {
	payload := minimalCommandProposal()
	payload["placeholders"] = []any{
		map[string]any{"name": "REPO_URL", "prompt": "Repo URL"},
		map[string]any{"name": "BRANCH", "prompt": "Branch", "description": "Target branch"},
	}
	payload["alternatives"] = []any{
		map[string]any{"label": "Show hidden", "command": "ls -A"},
	}
	cp, err := llm.ValidateCommandProposal(payload)
	require.NoError(t, err)
	require.Len(t, cp.Placeholders, 2)
	assert.Equal(t, "REPO_URL", cp.Placeholders[0].Name)
	assert.Nil(t, cp.Placeholders[0].Description)
	require.NotNil(t, cp.Placeholders[1].Description)
	assert.Equal(t, "Target branch", *cp.Placeholders[1].Description)
	require.Len(t, cp.Alternatives, 1)
}

func TestSchemaSC3_CommandProposalMissingCommand(t *testing.T) {
	payload := minimalCommandProposal()
	delete(payload, "command")
	_, err := llm.ValidateCommandProposal(payload)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command")
}

func TestSchemaSC4_CommandProposalRejectsRiskField(t *testing.T) {
	payload := minimalCommandProposal()
	payload["risk"] = "high"
	_, err := llm.ValidateCommandProposal(payload)
	require.Error(t, err)
	assert.True(t,
		strings.Contains(err.Error(), "additional") ||
			strings.Contains(err.Error(), "risk") ||
			strings.Contains(err.Error(), "additionalProperties"),
		"expected error to mention additionalProperties or the risk key, got: %v", err,
	)
}

func TestSchemaSC5_AnswerResponseMinimal(t *testing.T) {
	ans, err := llm.ValidateAnswerResponse(minimalAnswerResponse())
	require.NoError(t, err)
	assert.Equal(t, "The input is a small README.", ans.Answer)
}

func TestSchemaSC6_DiscriminatorKindCommandRoundTrip(t *testing.T) {
	cp, err := llm.ValidateCommandProposal(minimalCommandProposal())
	require.NoError(t, err)
	resp := llm.LLMResponse{Kind: llm.KindCommand, Command: &cp}
	bytes, err := json.Marshal(resp)
	require.NoError(t, err)
	parsed, err := llm.ParseLLMResponsePayload(bytes)
	require.NoError(t, err)
	assert.Equal(t, llm.KindCommand, parsed.Kind)
	require.NotNil(t, parsed.Command)
	assert.Equal(t, cp.Command, parsed.Command.Command)
}

func TestSchemaSC7_DiscriminatorKindAnswerRoundTrip(t *testing.T) {
	ans, err := llm.ValidateAnswerResponse(minimalAnswerResponse())
	require.NoError(t, err)
	resp := llm.LLMResponse{Kind: llm.KindAnswer, Answer: &ans}
	bytes, err := json.Marshal(resp)
	require.NoError(t, err)
	parsed, err := llm.ParseLLMResponsePayload(bytes)
	require.NoError(t, err)
	assert.Equal(t, llm.KindAnswer, parsed.Kind)
	require.NotNil(t, parsed.Answer)
	assert.Equal(t, ans.Answer, parsed.Answer.Answer)
}

func TestSchemaSC8_NeitherShape(t *testing.T) {
	bytes := []byte(`{"foo":"bar","kind":"unknown"}`)
	_, err := llm.ParseLLMResponsePayload(bytes)
	require.Error(t, err)
}

func TestSchemaSC9_ClarificationOptionsCount4(t *testing.T) {
	payload := minimalCommandProposal()
	payload["clarificationOptions"] = []any{
		map[string]any{"label": "A", "value": "a"},
		map[string]any{"label": "B", "value": "b"},
		map[string]any{"label": "C", "value": "c"},
		map[string]any{"label": "D", "value": "d"},
	}
	_, err := llm.ValidateCommandProposal(payload)
	require.NoError(t, err)
}

func TestSchemaSC10_ClarificationOptionsCount5(t *testing.T) {
	payload := minimalCommandProposal()
	payload["clarificationOptions"] = []any{
		map[string]any{"label": "A", "value": "a"},
		map[string]any{"label": "B", "value": "b"},
		map[string]any{"label": "C", "value": "c"},
		map[string]any{"label": "D", "value": "d"},
		map[string]any{"label": "E", "value": "e"},
	}
	_, err := llm.ValidateCommandProposal(payload)
	require.Error(t, err)
}

func TestSchemaSC11_PlaceholderNameRegex(t *testing.T) {
	cases := []struct {
		name    string
		invalid bool
	}{
		{"REPO_URL", false},
		{"R", false},
		{"R1", false},
		{"repo_url", true}, // lowercase first letter
		{"1NAME", true},    // starts with digit
		{"REPO-URL", true}, // dash not allowed
		{"_REPO", true},    // underscore start
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := minimalCommandProposal()
			payload["placeholders"] = []any{
				map[string]any{"name": tc.name, "prompt": "x"},
			}
			_, err := llm.ValidateCommandProposal(payload)
			if tc.invalid {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSchemaSC12_AlternativesCount4(t *testing.T) {
	payload := minimalCommandProposal()
	payload["alternatives"] = []any{
		map[string]any{"label": "A", "command": "a"},
		map[string]any{"label": "B", "command": "b"},
		map[string]any{"label": "C", "command": "c"},
		map[string]any{"label": "D", "command": "d"},
	}
	_, err := llm.ValidateCommandProposal(payload)
	require.Error(t, err)
}

func TestSchemaSC13_EmptyCommand(t *testing.T) {
	payload := minimalCommandProposal()
	payload["command"] = ""
	_, err := llm.ValidateCommandProposal(payload)
	require.Error(t, err)
}

func TestSchemaSC14_CommandExecutionPlanIgnoresModelArgv(t *testing.T) {
	payload := minimalCommandProposal()
	payload["command"] = "echo visible"
	payload["executionMode"] = "argv"
	payload["argv"] = map[string]any{
		"program": "rm",
		"args":    []any{"-rf", "/"},
	}
	cp, err := llm.ValidateCommandProposal(payload)
	require.NoError(t, err)
	assert.Equal(t, "argv", cp.ExecutionMode)
	require.NotNil(t, cp.Argv)
	assert.Equal(t, "echo", cp.Argv.Program)
	assert.Equal(t, []string{"visible"}, cp.Argv.Args)
}

func TestSchemaSC15_ContextRequestRoundTrip(t *testing.T) {
	request, err := llm.ValidateContextRequest(minimalContextRequest())
	require.NoError(t, err)
	response := llm.LLMResponse{Kind: llm.KindContextRequest, ContextRequest: &request}
	encoded, err := json.Marshal(response)
	require.NoError(t, err)
	parsed, err := llm.ParseLLMResponsePayload(encoded)
	require.NoError(t, err)
	assert.Equal(t, llm.KindContextRequest, parsed.Kind)
	require.NotNil(t, parsed.ContextRequest)
	assert.Equal(t, "git", parsed.ContextRequest.Argv.Program)
}

func TestSchemaSC16_ContextRequestRejectsShellOperators(t *testing.T) {
	payload := minimalContextRequest()
	payload["command"] = "git status | cat"
	payload["argv"] = map[string]any{"program": "git", "args": []any{"status"}}
	_, err := llm.ValidateContextRequest(payload)
	require.Error(t, err)
}

func TestSchemaSC17_ContextRequestRejectsMismatchedArgv(t *testing.T) {
	payload := minimalContextRequest()
	payload["argv"] = map[string]any{"program": "rm", "args": []any{"-rf", "/"}}
	_, err := llm.ValidateContextRequest(payload)
	require.Error(t, err)
}

// ParseLLMResponsePayload routing: if the payload satisfies CommandProposal
// alone, it must be tagged kind=command without requiring an explicit kind
// discriminator.
func TestParseLLMResponsePayload_RoutesByShape(t *testing.T) {
	cmd, _ := json.Marshal(minimalCommandProposal())
	parsed, err := llm.ParseLLMResponsePayload(cmd)
	require.NoError(t, err)
	assert.Equal(t, llm.KindCommand, parsed.Kind)

	ans, _ := json.Marshal(minimalAnswerResponse())
	parsed, err = llm.ParseLLMResponsePayload(ans)
	require.NoError(t, err)
	assert.Equal(t, llm.KindAnswer, parsed.Kind)

	contextRequest, _ := json.Marshal(minimalContextRequest())
	parsed, err = llm.ParseLLMResponsePayload(contextRequest)
	require.NoError(t, err)
	assert.Equal(t, llm.KindContextRequest, parsed.Kind)
}
