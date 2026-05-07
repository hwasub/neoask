// Package session tracks the conversation state for an in-flight ask flow.
//
// All content that touches a turn is sanitized + redacted. The package is
// pure logic; callers (internal/ask) wire the session into the runtime.
package session

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/sheeki03/neoask/internal/executor"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/redact"
	"github.com/sheeki03/neoask/internal/safety"
)

const turnContentTruncationBytes = 12000
const previewTruncationBytes = 8192

// Session mirrors src/core/session.ts Session.
type Session struct {
	ID                  string
	Turns               []llm.ConversationTurn
	LastProposal        *llm.CommandProposal
	LastSafetyResult    *safety.SafetyCheckResult
	LastExecutionResult *executor.ExecutionResult
}

// CreateSession returns an empty session with a fresh UUID.
func CreateSession() Session {
	return Session{ID: uuid.NewString()}
}

// CreateSessionWithID lets tests fix the session ID.
func CreateSessionWithID(id string) Session {
	return Session{ID: id}
}

// AddTurn appends a sanitized turn to the session.
func AddTurn(s Session, turn llm.ConversationTurn) Session {
	s.Turns = append(append([]llm.ConversationTurn(nil), s.Turns...), sanitizeTurn(turn))
	return s
}

// RecordProposal stores a redacted copy of the latest proposal.
func RecordProposal(s Session, proposal llm.CommandProposal) Session {
	redacted := redactProposal(proposal)
	s.LastProposal = &redacted
	return s
}

// RecordSafety stores a redacted copy of the latest safety result.
func RecordSafety(s Session, result safety.SafetyCheckResult) Session {
	redacted := redactSafety(result)
	s.LastSafetyResult = &redacted
	return s
}

// RecordExecution stores a redacted+truncated copy of the latest execution
// result.
func RecordExecution(s Session, result executor.ExecutionResult) Session {
	redacted := sanitizeExecution(result)
	s.LastExecutionResult = &redacted
	return s
}

// SummarizeAssistantTurnInput mirrors the values param of summarizeAssistantTurn.
type SummarizeAssistantTurnInput struct {
	Proposal  *llm.CommandProposal
	Safety    *safety.SafetyCheckResult
	Execution *executor.ExecutionResult
	Answer    *llm.AnswerResponse
}

// SummarizeAssistantTurn mirrors src/core/session.ts summarizeAssistantTurn.
//
// The values are JSON-encoded into the assistant turn content, then redacted
// and truncated to 12 000 bytes (UTF-8 boundary safe).
func SummarizeAssistantTurn(values SummarizeAssistantTurnInput) llm.ConversationTurn {
	payload := map[string]any{}
	if values.Proposal != nil {
		payload["proposal"] = values.Proposal
	}
	if values.Safety != nil {
		payload["safety"] = values.Safety
	}
	if values.Execution != nil {
		payload["execution"] = sanitizeExecution(*values.Execution)
	}
	if values.Answer != nil {
		payload["answer"] = values.Answer
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		encoded = []byte("{}")
	}
	return llm.ConversationTurn{
		Role:    "assistant",
		Content: redact.Text(redact.TruncateUTF8(string(encoded), turnContentTruncationBytes)),
	}
}

func sanitizeTurn(turn llm.ConversationTurn) llm.ConversationTurn {
	return llm.ConversationTurn{
		Role:    turn.Role,
		Content: redact.Text(redact.TruncateUTF8(turn.Content, turnContentTruncationBytes)),
	}
}

func sanitizeExecution(e executor.ExecutionResult) executor.ExecutionResult {
	out := e
	out.StdoutPreview = redact.TruncateUTF8(redact.Text(e.StdoutPreview), previewTruncationBytes)
	out.StderrPreview = redact.TruncateUTF8(redact.Text(e.StderrPreview), previewTruncationBytes)
	return out
}

// redactProposal redacts string fields in a CommandProposal copy.
func redactProposal(p llm.CommandProposal) llm.CommandProposal {
	out := p
	out.Command = redact.Text(p.Command)
	out.Intent = redact.Text(p.Intent)
	out.Explanation = redact.Text(p.Explanation)
	if p.ClarificationQuestion != nil {
		q := redact.Text(*p.ClarificationQuestion)
		out.ClarificationQuestion = &q
	}
	if len(p.Alternatives) > 0 {
		alts := make([]llm.CommandAlternative, len(p.Alternatives))
		for i, a := range p.Alternatives {
			alts[i] = llm.CommandAlternative{
				Label:   redact.Text(a.Label),
				Command: redact.Text(a.Command),
			}
		}
		out.Alternatives = alts
	}
	return out
}

func redactSafety(r safety.SafetyCheckResult) safety.SafetyCheckResult {
	out := r
	out.Suggestion = redact.Text(r.Suggestion)
	if len(r.Findings) > 0 {
		findings := make([]safety.SafetyFinding, len(r.Findings))
		for i, f := range r.Findings {
			findings[i] = safety.SafetyFinding{
				RuleID:      f.RuleID,
				Severity:    f.Severity,
				Title:       redact.Text(f.Title),
				Message:     redact.Text(f.Message),
				Remediation: redact.Text(f.Remediation),
			}
		}
		out.Findings = findings
	}
	return out
}
