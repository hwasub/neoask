package llm

import (
	"encoding/json"
	"strings"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
)

// PromptMessage mirrors src/llm/prompt.ts PromptMessage. Roles are constrained
// to "system" | "user" | "assistant".
type PromptMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// turnContentTruncationBytes mirrors the 12 000-byte UTF-8 truncation cap
// the TS prompt builder applies to every conversation turn.
const turnContentTruncationBytes = 12000

// BuildSystemInstruction mirrors src/llm/prompt.ts buildSystemInstruction.
//
// All strings are looked up via i18n keys so future locales can localize the
// model contract; the assembly order is fixed.
func BuildSystemInstruction(mode ResponseMode) string {
	preamble := i18n.T("llm.prompt.system.preamble")
	if mode == ModeAnswer {
		return preamble + "\n" + i18n.T("llm.prompt.system.answer_mode")
	}
	return preamble + "\n" + i18n.T("llm.prompt.system.command_mode")
}

// BuildContinuationSystemInstruction mirrors
// src/llm/prompt.ts buildContinuationSystemInstruction.
func BuildContinuationSystemInstruction() string {
	return i18n.T("llm.prompt.system.preamble") + "\n" + i18n.T("llm.prompt.system.continuation_mode")
}

// BuildPromptMessages mirrors src/llm/prompt.ts buildPromptMessages.
//
// Every turn's content is redacted, and the user-controlled portions are
// UTF-8-truncated to 12 000 bytes. UserPrompt and conversation-turn content
// are user-controlled and bounded here; the embedded stdin payload has its
// own (larger) cap in buildStdinPayload, and the runtime-context JSON is
// bounded by its struct shape.
func BuildPromptMessages(input CommandGenerationInput) []PromptMessage {
	stdinPayload := buildStdinPayload(input.Stdin)

	contextPayload := map[string]any{
		"responseMode":   string(input.ResponseMode),
		"cwd":            input.Cwd,
		"os":             input.OS,
		"osVersion":      input.Context.OSVersion,
		"arch":           input.Arch,
		"shell":          input.Shell,
		"runtimeContext": input.Context,
		"stdin":          stdinPayload,
	}

	contextJSON, err := json.MarshalIndent(contextPayload, "", "  ")
	if err != nil {
		// JSON marshalling of basic types/maps shouldn't fail; if it does,
		// fall back to an empty payload rather than panicking.
		contextJSON = []byte("{}")
	}

	system := BuildSystemInstruction(input.ResponseMode)

	userPrompt := redact.TruncateUTF8(input.UserPrompt, turnContentTruncationBytes)

	userBody := strings.Join([]string{
		"Runtime context:",
		string(contextJSON),
		"",
		"User prompt:",
		userPrompt,
	}, "\n")

	messages := []PromptMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: redact.Text(userBody)},
	}

	for _, turn := range input.Conversation {
		messages = append(messages, PromptMessage{
			Role:    turn.Role,
			Content: redact.Text(redact.TruncateUTF8(turn.Content, turnContentTruncationBytes)),
		})
	}
	return messages
}

// BuildConversationMessages mirrors src/llm/prompt.ts buildConversationMessages.
func BuildConversationMessages(input ConversationInput) []PromptMessage {
	var system string
	switch input.ResponseMode {
	case string(ModeCommand), string(ModeAnswer):
		system = BuildSystemInstruction(ResponseMode(input.ResponseMode))
	default:
		system = BuildContinuationSystemInstruction()
	}

	contextPayload := map[string]any{
		"cwd":              input.Cwd,
		"os":               input.OS,
		"osVersion":        input.Context.OSVersion,
		"arch":             input.Context.Arch,
		"shell":            input.Shell,
		"runtimeContext":   input.Context,
		"lastProposal":     input.LastProposal,
		"lastSafetyResult": input.LastSafetyResult,
		"lastExecutionResult": input.LastExecutionResult,
	}

	contextJSON, err := json.MarshalIndent(contextPayload, "", "  ")
	if err != nil {
		contextJSON = []byte("{}")
	}

	messages := []PromptMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: redact.Text(string(contextJSON))},
	}

	for _, turn := range input.Turns {
		messages = append(messages, PromptMessage{
			Role:    turn.Role,
			Content: redact.Text(redact.TruncateUTF8(turn.Content, turnContentTruncationBytes)),
		})
	}
	messages = append(messages, PromptMessage{
		Role:    "user",
		Content: redact.Text(redact.TruncateUTF8(input.UserMessage, turnContentTruncationBytes)),
	})
	return messages
}

// SaferAlternativeUserMessage mirrors src/llm/prompt.ts saferAlternativeUserMessage.
func SaferAlternativeUserMessage() string {
	return i18n.T("llm.prompt.safer_alternative_user")
}

// BuildSaferAlternativeConversationInput mirrors
// src/llm/prompt.ts buildSaferAlternativeConversationInput.
//
// The base input is copied and userMessage / lastProposal / lastSafetyResult /
// responseMode are overridden.
func BuildSaferAlternativeConversationInput(
	base ConversationInput,
	lastProposal CommandProposal,
	lastSafetyResult safety.SafetyCheckResult,
) ConversationInput {
	base.UserMessage = SaferAlternativeUserMessage()
	base.ResponseMode = string(ModeCommand)
	base.LastProposal = &lastProposal
	summary := SummarizeSafetyForPrompt(lastSafetyResult)
	base.LastSafetyResult = &summary
	return base
}

// SummarizeSafetyForPrompt mirrors src/llm/prompt.ts summarizeSafetyForPrompt.
//
// Findings are reduced to the four-field core; messages are truncated at 300
// UTF-8 bytes; verdict, source, and fallbackUsed (when present) survive.
func SummarizeSafetyForPrompt(result safety.SafetyCheckResult) safety.SafetyCheckResult {
	out := safety.SafetyCheckResult{
		Verdict: result.Verdict,
		Source:  result.Source,
	}
	out.Findings = make([]safety.SafetyFinding, 0, len(result.Findings))
	for _, finding := range result.Findings {
		out.Findings = append(out.Findings, safety.SafetyFinding{
			RuleID:   finding.RuleID,
			Severity: finding.Severity,
			Title:    finding.Title,
			Message:  redact.TruncateUTF8(finding.Message, 300),
		})
	}
	if result.FallbackUsed {
		out.FallbackUsed = result.FallbackUsed
	}
	return out
}

// SchemaRepairInstruction mirrors src/llm/prompt.ts schemaRepairInstruction.
func SchemaRepairInstruction() PromptMessage {
	return PromptMessage{
		Role:    "user",
		Content: i18n.T("llm.prompt.schema_repair"),
	}
}

// buildStdinPayload mirrors the inline `stdin` object the TS prompt builder
// constructs. When stdin is absent or `present == false`, it returns
// `{ "present": false }`. Otherwise it includes the byte count, truncation
// flag, and a UTF-8-bounded content slice (preview length + 65 536 cap).
func buildStdinPayload(stdin *StdinContext) any {
	if stdin == nil || !stdin.Present {
		return map[string]any{"present": false}
	}
	source := stdin.ContentPreview
	if stdin.Content != nil {
		source = *stdin.Content
	}
	cap := len(stdin.ContentPreview) + 65536
	content := redact.TruncateUTF8(source, cap)
	return map[string]any{
		"bytes":     stdin.Bytes,
		"truncated": stdin.Truncated,
		"content":   content,
	}
}
