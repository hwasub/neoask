package session

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sheeki03/neoask/internal/executor"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/safety"
)

// SS1: addTurn redacts secrets.
func TestSS1AddTurnRedactsSecrets(t *testing.T) {
	s := CreateSession()
	s = AddTurn(s, llm.ConversationTurn{Role: "user", Content: "OPENAI_API_KEY=sk-abcdefghijklmnop123"})
	require.Len(t, s.Turns, 1)
	assert.NotContains(t, s.Turns[0].Content, "sk-abcdefghijklmnop123")
}

// SS2: summarizeAssistantTurn truncates to 12 000 bytes.
func TestSS2SummarizeAssistantTurnTruncates(t *testing.T) {
	bigText := strings.Repeat("a", 20000)
	answer := llm.AnswerResponse{Intent: "i", Answer: bigText}
	turn := SummarizeAssistantTurn(SummarizeAssistantTurnInput{Answer: &answer})
	assert.LessOrEqual(t, len(turn.Content), 12000)
	assert.Equal(t, "assistant", turn.Role)
}

// SS3: redact applied to lastSafetyResult.
func TestSS3RecordSafetyRedacts(t *testing.T) {
	s := CreateSession()
	r := safety.SafetyCheckResult{
		Verdict: safety.VerdictWarn,
		Source:  "stub",
		Findings: []safety.SafetyFinding{{
			RuleID:   "rule",
			Severity: safety.SeverityHigh,
			Title:    "title sk-abcdefghijklmnop123",
			Message:  "msg sk-abcdefghijklmnop123",
		}},
		Suggestion: "see sk-abcdefghijklmnop123",
	}
	s = RecordSafety(s, r)
	require.NotNil(t, s.LastSafetyResult)
	assert.NotContains(t, s.LastSafetyResult.Suggestion, "sk-abcdefghijklmnop123")
	require.Len(t, s.LastSafetyResult.Findings, 1)
	assert.NotContains(t, s.LastSafetyResult.Findings[0].Title, "sk-abcdefghijklmnop123")
	assert.NotContains(t, s.LastSafetyResult.Findings[0].Message, "sk-abcdefghijklmnop123")
}

// RecordExecution sanitizes preview fields and truncates them.
func TestRecordExecutionTruncatesPreview(t *testing.T) {
	big := strings.Repeat("a", 20000)
	e := executor.ExecutionResult{
		Command:       "ls",
		ExecutionMode: "argv",
		Cwd:           "/tmp",
		StdoutPreview: big,
		StderrPreview: big,
	}
	s := CreateSession()
	s = RecordExecution(s, e)
	require.NotNil(t, s.LastExecutionResult)
	assert.LessOrEqual(t, len(s.LastExecutionResult.StdoutPreview), 8192)
	assert.LessOrEqual(t, len(s.LastExecutionResult.StderrPreview), 8192)
}

// RecordProposal redacts secret in command.
func TestRecordProposalRedactsCommand(t *testing.T) {
	s := CreateSession()
	p := llm.CommandProposal{
		Intent:        "i",
		Command:       "echo sk-abcdefghijklmnop123",
		ExecutionMode: "argv",
		Explanation:   "ex sk-abcdefghijklmnop123",
	}
	s = RecordProposal(s, p)
	require.NotNil(t, s.LastProposal)
	assert.NotContains(t, s.LastProposal.Command, "sk-abcdefghijklmnop123")
	assert.NotContains(t, s.LastProposal.Explanation, "sk-abcdefghijklmnop123")
}
