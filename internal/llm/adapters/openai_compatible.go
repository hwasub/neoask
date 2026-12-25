package adapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

// Tool names used in the request body.
const (
	proposeCommandTool   = "propose_command"
	answerResponseTool   = "answer_response"
	continueResponseTool = "continue_response"
	contextRequestTool   = "context_request"
	classifyCommandTool  = "classify_command"
)

// providerOutput is the assembled output of a single provider request. It is
// either a plain text body (we'll JSON-parse it) or a tool-call argument
// object (already a decoded JSON value).
type providerOutput struct {
	Kind string // "text" | "tool"
	Text string
	Tool any
	// Dropped is the number of SSE delta payloads that failed to parse as
	// JSON during stream assembly. Non-zero values are surfaced via the
	// final schema error so a stream-corruption case is
	// distinguishable from a model that emitted bad structured output.
	Dropped int
	Refused bool
}

// OpenAICompatibleAdapter speaks the OpenAI-compatible HTTP API.
//
// We deliberately avoid the official openai-go SDK here: many OpenAI-style
// providers (OpenRouter, vLLM, llama.cpp) don't honor SDK assumptions about
// streaming and structured-output. Hand-rolled net/http + manual SSE keeps
// the surface auditable and the buffer size explicit (1 MB; see scan loop).
type OpenAICompatibleAdapter struct {
	cfg    config.ModelConfig
	apiKey string
	client *http.Client
	env    llm.Env
	debug  llm.DebugLogger

	temperature temperatureSupport
}

// OpenAICompatibleOptions bundles the per-instance knobs.
type OpenAICompatibleOptions struct {
	Env    llm.Env
	Debug  llm.DebugLogger
	Client *http.Client
}

// NewOpenAICompatibleAdapter constructs an adapter or returns a typed error
// if the API key is missing.
func NewOpenAICompatibleAdapter(cfg config.ModelConfig, opts OpenAICompatibleOptions) (*OpenAICompatibleAdapter, error) {
	apiKey, err := ResolveAPIKey(cfg, opts.Env)
	if err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: time.Duration(cfg.TimeoutMs) * time.Millisecond}
	}
	return &OpenAICompatibleAdapter{
		cfg:    cfg,
		apiKey: apiKey,
		client: client,
		env:    opts.Env,
		debug:  opts.Debug,
	}, nil
}

// Provider returns the adapter's provider tag.
func (a *OpenAICompatibleAdapter) Provider() llm.Provider { return llm.ProviderOpenAICompatible }

// Model returns the configured model id.
func (a *OpenAICompatibleAdapter) Model() string { return a.cfg.Model }

// GenerateCommandProposal sends a command-mode prompt and validates the
// returned JSON against the CommandProposal schema.
func (a *OpenAICompatibleAdapter) GenerateCommandProposal(ctx context.Context, input llm.CommandGenerationInput) (llm.CommandProposal, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateOpenAICompatible(ctx, a, messages, proposeCommandTool, llm.ValidateCommandProposal)
}

// GenerateAnswer sends an answer-mode prompt and validates the returned JSON
// against the AnswerResponse schema.
func (a *OpenAICompatibleAdapter) GenerateAnswer(ctx context.Context, input llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateOpenAICompatible(ctx, a, messages, answerResponseTool, llm.ValidateAnswerResponse)
}

// ContinueConversation sends a multi-turn prompt and parses either a
// CommandProposal or an AnswerResponse out of the result.
func (a *OpenAICompatibleAdapter) ContinueConversation(ctx context.Context, input llm.ConversationInput) (llm.LLMResponse, error) {
	messages := llm.BuildConversationMessages(input)
	opts := SchemaRepairOptions[[]llm.PromptMessage, providerOutput, llm.LLMResponse]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (providerOutput, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (providerOutput, error) {
					return a.requestOutput(ctx, in, continueResponseTool)
				},
				func(err error) error { return err },
			)
		},
		Validate: func(out providerOutput) AdapterValidationResult[llm.LLMResponse] {
			if out.Kind == "tool" {
				resp, err := llm.ParseLLMResponseValue(out.Tool)
				if err != nil {
					return AdapterValidationResult[llm.LLMResponse]{Err: err}
				}
				return AdapterValidationResult[llm.LLMResponse]{OK: true, Value: resp}
			}
			return ValidateContinuationText(out.Text)
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

func (a *OpenAICompatibleAdapter) ReviewCommand(ctx context.Context, input classifier.ReviewInput) (classifier.Assessment, error) {
	messages := llm.BuildClassificationMessages(input)
	return requestAndValidateOpenAICompatible(ctx, a, messages, classifyCommandTool, classifier.ValidateAssessment)
}

// ValidateConfig probes the provider with a minimal request and reports OK
// if it returns 2xx.
func (a *OpenAICompatibleAdapter) ValidateConfig(ctx context.Context, cfg config.ModelConfig) (llm.ModelValidationResult, error) {
	apiKey, err := ResolveAPIKey(cfg, a.env)
	if err != nil {
		return llm.ModelValidationResult{}, err
	}
	probe := func(ctx context.Context) (struct{}, error) {
		return struct{}{}, a.validationProbe(ctx, cfg, apiKey)
	}
	if _, err := WithTransientRetry(ctx, probe, func(err error) error {
		return ValidationLLMError(err, string(cfg.Provider), cfg.Model)
	}); err != nil {
		return llm.ModelValidationResult{}, err
	}
	return llm.ModelValidationResult{
		OK:      true,
		Message: i18n.T("diagnostics.validated", cfg.Provider, cfg.Model),
	}, nil
}

// ListModels is unsupported for the OpenAI-compatible adapter — model
// catalogs vary wildly across servers (OpenRouter, vLLM, etc.).
func (a *OpenAICompatibleAdapter) ListModels(ctx context.Context) ([]llm.ModelInfo, error) {
	return nil, nil
}

// requestOutput builds, dispatches, and decodes one chat-completions request.
func (a *OpenAICompatibleAdapter) requestOutput(ctx context.Context, messages []llm.PromptMessage, toolName string) (providerOutput, error) {
	requestMessages := messages
	useNativeStructured := (a.cfg.Capabilities.ToolUse || a.cfg.Capabilities.StructuredOutput) && toolName != continueResponseTool
	if !useNativeStructured {
		requestMessages = withJSONSchemaInstruction(messages, toolName)
	}

	body := buildRequestBody(a.cfg.Model, requestMessages, toolName, a.cfg.Capabilities)
	var output providerOutput
	err := a.temperature.send(ctx, body, func(ctx context.Context) error {
		reqCtx, cancel := context.WithTimeout(ctx, time.Duration(a.cfg.TimeoutMs)*time.Millisecond)
		defer cancel()
		req, err := a.buildHTTPRequest(reqCtx, body)
		if err != nil {
			return err
		}
		output, err = dispatchModelRequest(req, a.client, a.cfg, a.debug, toolName, func(resp *http.Response, event *llm.DebugEvent) (providerOutput, error) {
			return a.decodeResponse(ctx, resp, toolName, event)
		})
		return err
	})
	if err == nil && output.Refused {
		return providerOutput{}, modelError(a.cfg, "llm.error.refused")
	}
	return output, err
}

func (a *OpenAICompatibleAdapter) buildHTTPRequest(ctx context.Context, body map[string]any) (*http.Request, error) {
	url := strings.TrimRight(resolveOpenAICompatibleBaseURL(a.cfg), "/") + "/chat/completions"
	reqBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, transportError(a.cfg, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return req, nil
}

func (a *OpenAICompatibleAdapter) decodeResponse(ctx context.Context, resp *http.Response, toolName string, event *llm.DebugEvent) (providerOutput, error) {
	if a.cfg.Capabilities.Streaming && isEventStream(resp) {
		return readStreamingOutput(resp.Body, a.cfg.Capabilities.ToolUse && toolName != continueResponseTool, event, llm.CommandObserver(ctx))
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return providerOutput{}, fmt.Errorf("read response body: %w", err)
	}
	var responseJSON any
	if err := json.Unmarshal(respBody, &responseJSON); err != nil {
		return providerOutput{}, fmt.Errorf("parse provider JSON envelope: %w", err)
	}

	event.Tokens = reportedTokens(getPath(responseJSON, []any{"usage"}))
	if responseRefused(responseJSON) {
		return providerOutput{Refused: true}, nil
	}
	if a.cfg.Capabilities.ToolUse && toolName != continueResponseTool {
		toolValue, err := extractToolInput(responseJSON, toolName)
		if err == nil {
			return providerOutput{Kind: "tool", Tool: toolValue}, nil
		}
		return providerOutput{Kind: "text", Text: ""}, nil
	}

	return providerOutput{Kind: "text", Text: extractTextFromResponse(responseJSON)}, nil
}

// validationProbe issues a bounded completion to confirm the model accepts
// requests. The budget leaves room for models that count internal reasoning.
func (a *OpenAICompatibleAdapter) validationProbe(ctx context.Context, cfg config.ModelConfig, apiKey string) error {
	url := strings.TrimRight(resolveOpenAICompatibleBaseURL(cfg), "/") + "/chat/completions"
	payload := map[string]any{
		"model":                 cfg.Model,
		"messages":              []map[string]any{{"role": "user", "content": validationProbePrompt}},
		"max_completion_tokens": validationProbeMaxTokens,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return transportError(cfg, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := a.client.Do(req)
	if err != nil {
		return transportError(cfg, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return httpLLMError(string(cfg.Provider), cfg.Model, resp.StatusCode, string(body))
	}
	return nil
}

// requestAndValidateOpenAICompatible is the generic wrapper for command/answer
// generation: build messages, dispatch, validate, repair-once-on-failure.
func requestAndValidateOpenAICompatible[T any](
	ctx context.Context,
	a *OpenAICompatibleAdapter,
	messages []llm.PromptMessage,
	toolName string,
	validate func(any) (T, error),
) (T, error) {
	opts := SchemaRepairOptions[[]llm.PromptMessage, providerOutput, T]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (providerOutput, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (providerOutput, error) {
					return a.requestOutput(ctx, in, toolName)
				},
				func(err error) error { return err },
			)
		},
		Validate: func(out providerOutput) AdapterValidationResult[T] {
			if out.Kind == "tool" {
				v, err := validate(out.Tool)
				if err != nil {
					return AdapterValidationResult[T]{Err: err}
				}
				return AdapterValidationResult[T]{OK: true, Value: v}
			}
			return ValidateProviderText(out.Text, validate)
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

func buildRequestBody(model string, messages []llm.PromptMessage, toolName string, caps config.ProviderCapabilities) map[string]any {
	body := map[string]any{
		"model":    model,
		"messages": messages,
	}
	if caps.Streaming {
		body["stream"] = true
	}

	if toolName == continueResponseTool {
		body["response_format"] = map[string]any{"type": "json_object"}
		return body
	}

	if caps.ToolUse {
		body["tools"] = []map[string]any{buildTool(toolName)}
		body["tool_choice"] = map[string]any{
			"type":     "function",
			"function": map[string]any{"name": toolName},
		}
		return body
	}

	if caps.StructuredOutput {
		body["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   toolName,
				"strict": true,
				"schema": strictToolSchemaJSON(toolName),
			},
		}
		return body
	}

	body["response_format"] = map[string]any{"type": "json_object"}
	return body
}

// withJSONSchemaInstruction adds a final user message that includes the JSON
// Schema for providers that don't support tool-use natively.
func withJSONSchemaInstruction(messages []llm.PromptMessage, toolName string) []llm.PromptMessage {
	out := make([]llm.PromptMessage, len(messages)+1)
	copy(out, messages)
	body := strings.Join([]string{
		fmt.Sprintf("Return only one valid JSON object for %s.", toolName),
		"Do not include markdown fences, prose, code blocks, or comments.",
		"The JSON object must validate against this JSON Schema:",
		string(toolSchemaJSON(toolName)),
	}, "\n")
	out[len(messages)] = llm.PromptMessage{Role: "user", Content: body}
	return out
}

func buildTool(name string) map[string]any {
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        name,
			"description": toolDescription(name),
			"parameters":  strictToolSchemaJSON(name),
			"strict":      true,
		},
	}
}

func toolDescription(name string) string {
	switch name {
	case answerResponseTool:
		return "Return one AnswerResponse for the user's answer-mode request."
	case continueResponseTool:
		return "Return one CommandProposal, AnswerResponse, or ContextRequest for the current conversation turn."
	case contextRequestTool:
		return "Request one read-only argv command to inspect missing local context."
	case classifyCommandTool:
		return "Return one risk and user-authorization assessment for the exact proposed command."
	default:
		return "Return one CommandProposal for the user's command-mode request."
	}
}

func toolSchemaJSON(name string) []byte {
	switch name {
	case answerResponseTool:
		return llm.AnswerResponseJSONSchema()
	case continueResponseTool:
		return llm.LLMResponseJSONSchema()
	case contextRequestTool:
		return llm.ContextRequestJSONSchema()
	case classifyCommandTool:
		return classifier.AssessmentJSONSchema()
	default:
		return llm.CommandProposalJSONSchema()
	}
}

// extractToolInput pulls choices[0].message.tool_calls[*] entries that match
// `name` and decodes their `arguments` (a JSON-encoded string) into a value.
func extractToolInput(response any, toolName string) (any, error) {
	toolCalls := getPath(response, []any{"choices", 0, "message", "tool_calls"})
	calls, ok := toolCalls.([]any)
	if !ok {
		return nil, errors.New("OpenAI-compatible response did not include tool_calls")
	}
	for _, raw := range calls {
		call, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		fn, ok := call["function"].(map[string]any)
		if !ok {
			continue
		}
		if fn["name"] != toolName {
			continue
		}
		return parseToolArguments(fn["arguments"])
	}
	return nil, fmt.Errorf("OpenAI-compatible response did not include %s tool arguments", toolName)
}

func parseToolArguments(value any) (any, error) {
	s, ok := value.(string)
	if !ok {
		return value, nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(s), &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

// getPath, extractTextFromResponse, stringDelta, and isEventStream are
// provider-agnostic envelope walkers that openai.go also uses; they live in
// shared.go.

// readStreamingOutput consumes an SSE stream from `body`, accumulating
// `delta.content` and (when toolUse) `delta.tool_calls[0].function.arguments`.
//
// We use bufio.Reader.ReadBytes('\n') so the buffer can grow past the default
// 64 KB (some providers emit single chunks > 64 KB). The reader's internal
// buffer expands as needed; the only bound is process memory.
func readStreamingOutput(body io.Reader, toolUse bool, event *llm.DebugEvent, onCommand func(string)) (providerOutput, error) {
	reader := bufio.NewReader(body)
	var (
		eventBuf      bytes.Buffer
		text          strings.Builder
		toolArguments strings.Builder
		droppedDeltas int
		refused       bool
		command       = commandScanner{notify: onCommand}
	)

	processEvent := func(rawEvent string) {
		for _, line := range strings.Split(rawEvent, "\n") {
			line = strings.TrimRight(line, "\r")
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			var parsed any
			if err := json.Unmarshal([]byte(data), &parsed); err != nil {
				// Malformed delta in the middle of the stream — keep prior
				// accumulated content; the caller will surface a schema error
				// after assembly. We don't abort here, but we do track the
				// drop count so the schema-repair path can distinguish
				// "model emitted invalid JSON" from "stream was corrupted".
				droppedDeltas++
				continue
			}
			if tokens := reportedTokens(getPath(parsed, []any{"usage"})); tokens != nil {
				event.Tokens = tokens
			}
			refused = refused || stringDelta(parsed, []any{"choices", 0, "delta", "refusal"}) != ""
			content := stringDelta(parsed, []any{"choices", 0, "delta", "content"})
			arguments := stringDelta(parsed, []any{"choices", 0, "delta", "tool_calls", 0, "function", "arguments"})
			text.WriteString(content)
			toolArguments.WriteString(arguments)
			if toolUse {
				command.write(arguments)
			} else {
				command.write(content)
			}
		}
	}

	for {
		// ReadBytes never truncates: it grows its internal slice as needed.
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			eventBuf.Write(line)
			// Event boundary is a blank line ("\n\n" or "\r\n\r\n").
			for {
				raw := eventBuf.Bytes()
				idx := indexEventBoundary(raw)
				if idx < 0 {
					break
				}
				event := string(raw[:idx])
				processEvent(event)
				// Discard the consumed event including its boundary newlines.
				eventBuf.Next(idx + boundaryLen(raw, idx))
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return providerOutput{}, fmt.Errorf("read SSE stream: %w", err)
		}
	}
	// Flush any trailing event without a boundary terminator.
	if eventBuf.Len() > 0 {
		processEvent(strings.TrimSpace(eventBuf.String()))
	}

	if refused {
		return providerOutput{Refused: true}, nil
	}
	if !toolUse {
		return providerOutput{Kind: "text", Text: text.String(), Dropped: droppedDeltas}, nil
	}
	parsed, err := parseToolArguments(toolArguments.String())
	if err != nil {
		// Pass the raw string through; downstream validation will reject it.
		return providerOutput{Kind: "tool", Tool: toolArguments.String(), Dropped: droppedDeltas}, nil
	}
	return providerOutput{Kind: "tool", Tool: parsed, Dropped: droppedDeltas}, nil
}

// indexEventBoundary returns the index of the first event-boundary newline
// pair ("\n\n" or "\r\n\r\n") in buf, or -1 if none.
func indexEventBoundary(buf []byte) int {
	if i := bytes.Index(buf, []byte("\r\n\r\n")); i >= 0 {
		return i
	}
	return bytes.Index(buf, []byte("\n\n"))
}

func boundaryLen(buf []byte, idx int) int {
	if idx+4 <= len(buf) && bytes.Equal(buf[idx:idx+4], []byte("\r\n\r\n")) {
		return 4
	}
	return 2
}

// resolveOpenAICompatibleBaseURL returns cfg.BaseURL when set, falling back
// to the provider default. The fallback covers
// configs (and ValidateConfig probes) that omit BaseURL.
func resolveOpenAICompatibleBaseURL(cfg config.ModelConfig) string {
	if cfg.BaseURL != nil && *cfg.BaseURL != "" {
		return *cfg.BaseURL
	}
	defaults := llm.GetProviderDefaults(llm.ProviderFromConfig(cfg.Provider), nil)
	if defaults.BaseURL != nil && *defaults.BaseURL != "" {
		return *defaults.BaseURL
	}
	return ""
}

func httpLLMError(provider, model string, status int, body string) error {
	var reason string
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		reason = i18n.T("diagnostics.auth", status)
	case http.StatusRequestTimeout:
		reason = fmt.Sprintf("%s (HTTP %d)", i18n.T("diagnostics.timeout"), status)
	default:
		reason = fmt.Sprintf("HTTP %d", status)
	}
	err := llm.WithProviderModel(
		llm.NewLLMError("llm.error.request_failed", reason),
		provider, model,
	)
	body = strings.ToLower(body)
	return &httpStatusError{
		status:              status,
		cause:               err,
		schemaRejected:      strings.Contains(body, "schema") || strings.Contains(body, "responses"),
		temperatureRejected: status == http.StatusBadRequest && strings.Contains(body, "temperature"),
	}
}
