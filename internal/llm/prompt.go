package llm

import (
	"encoding/json"
	"strings"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
)

// PromptMessage carries one role/content pair sent to the model. Roles are
// constrained to "system" | "user" | "assistant".
type PromptMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

const turnContentTruncationBytes = 12000

// BuildSystemInstruction returns the system message for the given mode.
// All strings are looked up via i18n keys; the assembly order is fixed.
func BuildSystemInstruction(mode ResponseMode) string {
	preamble := i18n.T("llm.prompt.system.preamble")
	if mode == ModeAnswer {
		return preamble + "\n" + i18n.T("llm.prompt.system.answer_mode")
	}
	return preamble + "\n" + i18n.T("llm.prompt.system.command_mode")
}

func BuildContinuationSystemInstruction() string {
	return i18n.T("llm.prompt.system.preamble") + "\n" + i18n.T("llm.prompt.system.continuation_mode")
}

func BuildPromptMessages(input CommandGenerationInput) []PromptMessage {
	return redactPromptMessages(buildRawPromptMessages(input), input.ApprovedSecretFingerprints)
}

func FindCommandGenerationSecrets(input CommandGenerationInput) []redact.Finding {
	return findPromptSecrets(buildRawPromptMessages(input))
}

func buildRawPromptMessages(input CommandGenerationInput) []PromptMessage {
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
		{Role: "user", Content: userBody},
	}

	for _, turn := range input.Conversation {
		messages = append(messages, PromptMessage{
			Role:    turn.Role,
			Content: redact.TruncateUTF8(turn.Content, turnContentTruncationBytes),
		})
	}
	return messages
}

func BuildConversationMessages(input ConversationInput) []PromptMessage {
	return redactPromptMessages(buildRawConversationMessages(input), input.ApprovedSecretFingerprints)
}

func FindConversationSecrets(input ConversationInput) []redact.Finding {
	return findPromptSecrets(buildRawConversationMessages(input))
}

func buildRawConversationMessages(input ConversationInput) []PromptMessage {
	var system string
	switch input.ResponseMode {
	case string(ModeCommand), string(ModeAnswer):
		system = BuildSystemInstruction(ResponseMode(input.ResponseMode))
	default:
		system = BuildContinuationSystemInstruction()
	}

	contextPayload := map[string]any{
		"cwd":                      input.Cwd,
		"os":                       input.OS,
		"osVersion":                input.Context.OSVersion,
		"arch":                     input.Context.Arch,
		"shell":                    input.Shell,
		"runtimeContext":           input.Context,
		"stdin":                    buildStdinPayload(input.Stdin),
		"lastProposal":             input.LastProposal,
		"lastClassificationResult": input.LastClassificationResult,
		"lastExecutionResult":      input.LastExecutionResult,
		"contextResults":           input.ContextResults,
	}

	contextJSON, err := json.MarshalIndent(contextPayload, "", "  ")
	if err != nil {
		contextJSON = []byte("{}")
	}

	messages := []PromptMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: string(contextJSON)},
	}

	for _, turn := range input.Turns {
		messages = append(messages, PromptMessage{
			Role:    turn.Role,
			Content: redact.TruncateUTF8(turn.Content, turnContentTruncationBytes),
		})
	}
	messages = append(messages, PromptMessage{
		Role:    "user",
		Content: redact.TruncateUTF8(input.UserMessage, turnContentTruncationBytes),
	})
	return messages
}

func redactPromptMessages(messages []PromptMessage, approvedFingerprints []string) []PromptMessage {
	out := make([]PromptMessage, len(messages))
	for index, message := range messages {
		out[index] = message
		out[index].Content = redact.TextWithApproved(message.Content, approvedFingerprints)
	}
	return out
}

func findPromptSecrets(messages []PromptMessage) []redact.Finding {
	var findings []redact.Finding
	seen := map[string]struct{}{}
	for _, message := range messages {
		if message.Role == "system" {
			continue
		}
		for _, finding := range redact.Scan(message.Content).Findings {
			if _, exists := seen[finding.Fingerprint]; exists {
				continue
			}
			seen[finding.Fingerprint] = struct{}{}
			findings = append(findings, finding)
		}
	}
	return findings
}

func SaferAlternativeUserMessage() string {
	return i18n.T("llm.prompt.safer_alternative_user")
}

// BuildSaferAlternativeConversationInput copies base and overrides
// userMessage / lastProposal / lastClassificationResult / responseMode.
func BuildSaferAlternativeConversationInput(
	base ConversationInput,
	lastProposal CommandProposal,
	lastClassificationResult classifier.Result,
) ConversationInput {
	base.UserMessage = SaferAlternativeUserMessage()
	base.ResponseMode = string(ModeCommand)
	base.LastProposal = &lastProposal
	summary := SummarizeClassificationForPrompt(lastClassificationResult)
	base.LastClassificationResult = &summary
	return base
}

func SummarizeClassificationForPrompt(result classifier.Result) classifier.Result {
	out := result
	out.Native.Findings = append([]safety.SafetyFinding(nil), result.Native.Findings...)
	for index := range out.Native.Findings {
		out.Native.Findings[index].Title = redact.TruncateUTF8(redact.Text(out.Native.Findings[index].Title), 300)
		out.Native.Findings[index].Message = redact.TruncateUTF8(redact.Text(out.Native.Findings[index].Message), 300)
		out.Native.Findings[index].Remediation = ""
	}
	if result.LLM != nil {
		assessment := *result.LLM
		assessment.Rationale = redact.TruncateUTF8(redact.Text(assessment.Rationale), 300)
		out.LLM = &assessment
	}
	out.NativeError = redact.TruncateUTF8(redact.Text(out.NativeError), 300)
	out.LLMError = redact.TruncateUTF8(redact.Text(out.LLMError), 300)
	return out
}

func SchemaRepairInstruction() PromptMessage {
	return PromptMessage{
		Role:    "user",
		Content: i18n.T("llm.prompt.schema_repair"),
	}
}

// buildStdinPayload returns `{ "present": false }` when stdin is absent.
// Otherwise it includes the byte count, truncation flag, and a UTF-8-bounded
// content slice (preview length + 65 536 cap).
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
