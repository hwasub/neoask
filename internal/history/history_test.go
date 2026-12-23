package history

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func TestNewIDIsUnique(t *testing.T) {
	now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
	a := NewID(now)
	b := NewID(now)
	assert.NotEqual(t, a, b)
	assert.True(t, strings.HasPrefix(a, "2026-05-07T12:00:00"))
}

func TestAppendCreatesFileWithRestrictedPerms(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	entry := Entry{
		ID:           "test-id",
		Timestamp:    "2026-05-07T12:00:00Z",
		CWD:          "/tmp",
		OS:           "linux",
		Shell:        "bash",
		UserPrompt:   "list files",
		ResponseMode: "command",
		Decision:     DecisionRan,
		Provider:     "openai",
		Model:        "gpt-4o",
	}
	require.NoError(t, Append(path, entry, testMaxBytes))

	if runtime.GOOS != "windows" {
		info, err := osStat(path)
		require.NoError(t, err)
		mode := info.Mode().Perm()
		assert.Equal(t, "-rw-------", "-"+mode.String()[1:])
	}
}

func TestAppendThenReadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	e1 := Entry{ID: "a", Timestamp: "t1", CWD: "/x", OS: "linux", Shell: "bash", UserPrompt: "p1", ResponseMode: "answer", Decision: DecisionAnswered, Provider: "openai", Model: "m"}
	e2 := Entry{ID: "b", Timestamp: "t2", CWD: "/x", OS: "linux", Shell: "bash", UserPrompt: "p2", ResponseMode: "command", Decision: DecisionRan, Provider: "openai", Model: "m"}
	require.NoError(t, Append(path, e1, testMaxBytes))
	require.NoError(t, Append(path, e2, testMaxBytes))

	got, err := readAll(path)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "a", got[0].ID)
	assert.Equal(t, "b", got[1].ID)
}

func TestReadMissingFileReturnsEmpty(t *testing.T) {
	got, err := readAll(filepath.Join(t.TempDir(), "missing.jsonl"))
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRedactsSecretsInPromptAndProposal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	proposal := &llm.CommandProposal{
		Intent:        "echo a token",
		Command:       "echo sk-abcdefghijklmnop123",
		ExecutionMode: "argv",
		Explanation:   "echo a known token",
	}
	e := Entry{
		ID: "x", Timestamp: "t", CWD: "/", OS: "linux", Shell: "bash",
		UserPrompt:   "use sk-abcdefghijklmnop123",
		ResponseMode: "command",
		Proposal:     proposal,
		Decision:     DecisionRan,
		Provider:     "openai",
		Model:        "m",
		Classification: &classifier.Result{
			Verdict: classifier.VerdictWarn,
			Native: safety.SafetyCheckResult{Verdict: safety.VerdictWarn, Findings: []safety.SafetyFinding{{
				RuleID: "secret", Severity: safety.SeverityHigh, Title: "sk-abcdefghijklmnop123", Message: "sk-abcdefghijklmnop123",
			}}},
			LLM: &classifier.Assessment{RiskLevel: classifier.RiskMedium, Authorization: classifier.AuthorizationMedium, Outcome: classifier.OutcomeAllow, Rationale: "sk-abcdefghijklmnop123"},
		},
	}
	require.NoError(t, Append(path, e, testMaxBytes))

	got, err := readAll(path)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.NotContains(t, got[0].UserPrompt, "sk-abcdefghijklmnop123")
	require.NotNil(t, got[0].Proposal)
	b, err := json.Marshal(got[0].Proposal)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "sk-abcdefghijklmnop123")
	require.NotNil(t, got[0].Classification)
	b, err = json.Marshal(got[0].Classification)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "sk-abcdefghijklmnop123")
}
