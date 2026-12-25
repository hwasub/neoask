package llm

import (
	"bytes"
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
	contextPayload := map[string]any{
		"responseMode":   string(input.ResponseMode),
		"runtimeContext": input.Context,
	}
	addStdin(contextPayload, input.Stdin)

	system := BuildSystemInstruction(input.ResponseMode)

	userPrompt := redact.TruncateUTF8(input.UserPrompt, turnContentTruncationBytes)

	userBody := strings.Join([]string{
		"Runtime context:",
		EncodePromptJSON(contextPayload),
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

	if input.RemainingContextProbes > 0 {
		system += "\n" + i18n.T("llm.prompt.probes.remaining", input.RemainingContextProbes)
	} else {
		system += "\n" + i18n.T("llm.prompt.probes.disabled")
	}

	contextPayload := map[string]any{
		"runtimeContext": input.Context,
	}
	addStdin(contextPayload, input.Stdin)
	if input.LastProposal != nil {
		contextPayload["lastProposal"] = ProposalForPrompt(*input.LastProposal)
	}
	if input.LastClassificationResult != nil {
		contextPayload["lastClassificationResult"] = input.LastClassificationResult
	}
	if input.LastExecutionResult != nil {
		contextPayload["lastExecutionResult"] = input.LastExecutionResult
	}
	if len(input.ContextResults) > 0 {
		contextPayload["contextResults"] = input.ContextResults
	}

	messages := []PromptMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: EncodePromptJSON(contextPayload)},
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

// EncodePromptJSON encodes value for a prompt with one field per line and no
// indentation. The line breaks matter: some secret patterns run to the end of
// a line, so they must not reach into the next field.
func EncodePromptJSON(value any) string {
	var compact, lines bytes.Buffer
	encoder := json.NewEncoder(&compact)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(value) != nil || json.Indent(&lines, compact.Bytes(), "", "") != nil {
		return "{}"
	}
	return strings.TrimSpace(lines.String())
}

func addStdin(payload map[string]any, stdin *StdinContext) {
	if stdin == nil || !stdin.Present {
		return
	}
	content := stdin.ContentPreview
	if stdin.Content != nil {
		content = *stdin.Content
	}
	payload["stdin"] = map[string]any{
		"bytes":     stdin.Bytes,
		"truncated": stdin.Truncated,
		"content":   content,
	}
}
