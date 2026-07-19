package adapters

import (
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
	"github.com/hwasub/neoask/internal/llm"
)

const (
	anthropicDefaultBaseURL = "https://api.anthropic.com"
	anthropicMessagesPath   = "/v1/messages"
	anthropicAPIVersion     = "2023-06-01"
	anthropicMaxTokens      = 2048
)

// AnthropicAdapter speaks the Anthropic Messages API.
//
// Tool-use API enforces structured output: we declare a tool whose
// `input_schema` is the CommandProposal (or AnswerResponse) JSON Schema and
// force `tool_choice: {type: "tool", name: <tool>}`.
type AnthropicAdapter struct {
	cfg     config.ModelConfig
	apiKey  string
	client  *http.Client
	baseURL string
	env     llm.Env
	debug   llm.DebugLogger
}

// AnthropicOptions bundles the per-instance knobs.
type AnthropicOptions struct {
	Env     llm.Env
	Debug   llm.DebugLogger
	Client  *http.Client
	BaseURL string // overrides the API endpoint; useful in tests
}

// NewAnthropicAdapter constructs the adapter or returns a typed error.
func NewAnthropicAdapter(cfg config.ModelConfig, opts AnthropicOptions) (*AnthropicAdapter, error) {
	apiKey, err := ResolveAPIKey(cfg, opts.Env)
	if err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: time.Duration(cfg.TimeoutMs) * time.Millisecond}
	}
	baseURL := anthropicDefaultBaseURL
	if cfg.BaseURL != nil && *cfg.BaseURL != "" {
		baseURL = *cfg.BaseURL
	}
	if opts.BaseURL != "" {
		baseURL = opts.BaseURL
	}
	return &AnthropicAdapter{
		cfg:     cfg,
		apiKey:  apiKey,
		client:  client,
		baseURL: baseURL,
		env:     opts.Env,
		debug:   opts.Debug,
	}, nil
}

// Provider returns the adapter's provider tag.
func (a *AnthropicAdapter) Provider() llm.Provider { return llm.ProviderAnthropic }

// Model returns the configured model id.
func (a *AnthropicAdapter) Model() string { return a.cfg.Model }

// GenerateCommandProposal emits a tool-use request constrained to the
// CommandProposal schema and validates the assembled tool input.
func (a *AnthropicAdapter) GenerateCommandProposal(ctx context.Context, input llm.CommandGenerationInput) (llm.CommandProposal, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateAnthropic(ctx, a, messages, proposeCommandTool, llm.ValidateCommandProposal,
		"Anthropic returned invalid CommandProposal tool output after one repair retry.")
}

// GenerateAnswer emits a tool-use request constrained to the AnswerResponse
// schema and validates the assembled tool input.
func (a *AnthropicAdapter) GenerateAnswer(ctx context.Context, input llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateAnthropic(ctx, a, messages, answerResponseTool, llm.ValidateAnswerResponse,
		"Anthropic returned invalid AnswerResponse tool output after one repair retry.")
}

// ContinueConversation declares both proposal and answer tools and lets the
// model pick one (`tool_choice: {type:"auto"}`).
func (a *AnthropicAdapter) ContinueConversation(ctx context.Context, input llm.ConversationInput) (llm.LLMResponse, error) {
	messages := llm.BuildConversationMessages(input)
	debug := a.debugEmitter()
	opts := SchemaRepairOptions[[]llm.PromptMessage, anthropicResponse, llm.LLMResponse]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (anthropicResponse, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (anthropicResponse, error) {
					return a.requestContinuationTool(ctx, in)
				},
				func(err error) error { return NormalizeLLMError(err, string(a.Provider()), a.Model()) },
			)
		},
		Validate: func(out anthropicResponse) AdapterValidationResult[llm.LLMResponse] {
			input, name, err := extractAnthropicContinuationInput(out)
			if err != nil {
				return AdapterValidationResult[llm.LLMResponse]{Err: err}
			}
			switch name {
			case proposeCommandTool:
				cmd, err := llm.ValidateCommandProposal(input)
				if err != nil {
					return AdapterValidationResult[llm.LLMResponse]{Err: err}
				}
				return AdapterValidationResult[llm.LLMResponse]{
					OK: true, Value: llm.LLMResponse{Kind: llm.KindCommand, Command: &cmd},
				}
			case answerResponseTool:
				ans, err := llm.ValidateAnswerResponse(input)
				if err != nil {
					return AdapterValidationResult[llm.LLMResponse]{Err: err}
				}
				return AdapterValidationResult[llm.LLMResponse]{
					OK: true, Value: llm.LLMResponse{Kind: llm.KindAnswer, Answer: &ans},
				}
			case contextRequestTool:
				request, err := llm.ValidateContextRequest(input)
				if err != nil {
					return AdapterValidationResult[llm.LLMResponse]{Err: err}
				}
				return AdapterValidationResult[llm.LLMResponse]{
					OK: true, Value: llm.LLMResponse{Kind: llm.KindContextRequest, ContextRequest: &request},
				}
			default:
				return AdapterValidationResult[llm.LLMResponse]{
					Err: fmt.Errorf("unexpected continuation tool name %q", name),
				}
			}
		},
		FirstFailureMessage:  "First continuation tool output failed schema validation; retrying with repair instruction.",
		RepairFailureMessage: "Repaired continuation tool output failed schema validation.",
		FinalFailureMessage:  "Anthropic returned invalid continuation tool output after one repair retry.",
		Debug:                debug,
		SummarizeOutput: func(r anthropicResponse) any {
			return map[string]any{"content": r.Content}
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

func (a *AnthropicAdapter) ReviewCommand(ctx context.Context, input classifier.ReviewInput) (classifier.Assessment, error) {
	messages := llm.BuildClassificationMessages(input)
	return requestAndValidateAnthropic(ctx, a, messages, classifyCommandTool, classifier.ValidateAssessment,
		"Anthropic returned an invalid classifier assessment after one repair retry.")
}

// ValidateConfig probes the API with a single-token request.
func (a *AnthropicAdapter) ValidateConfig(ctx context.Context, cfg config.ModelConfig) (llm.ModelValidationResult, error) {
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
		Message: fmt.Sprintf("Validated %s model %s.", cfg.Provider, cfg.Model),
	}, nil
}

// ListModels is unsupported for now — Anthropic exposes a /v1/models endpoint
// but we don't surface model selection through the API yet.
func (a *AnthropicAdapter) ListModels(ctx context.Context) ([]llm.ModelInfo, error) {
	return nil, nil
}

func (a *AnthropicAdapter) debugEmitter() DebugEmitter {
	if a.debug == nil {
		return nil
	}
	provider := string(a.Provider())
	model := a.Model()
	return func(phase, message string, data any) {
		a.debug(llm.DebugEvent{
			Provider: provider,
			Model:    model,
			Phase:    phase,
			Message:  message,
			Data:     data,
		})
	}
}

func requestAndValidateAnthropic[T any](
	ctx context.Context,
	a *AnthropicAdapter,
	messages []llm.PromptMessage,
	toolName string,
	validate func(any) (T, error),
	finalFailureMessage string,
) (T, error) {
	debug := a.debugEmitter()
	opts := SchemaRepairOptions[[]llm.PromptMessage, anthropicResponse, T]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (anthropicResponse, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (anthropicResponse, error) {
					return a.requestTool(ctx, in, toolName)
				},
				func(err error) error { return NormalizeLLMError(err, string(a.Provider()), a.Model()) },
			)
		},
		Validate: func(out anthropicResponse) AdapterValidationResult[T] {
			input, err := extractAnthropicToolInput(out, toolName)
			if err != nil {
				return AdapterValidationResult[T]{Err: err}
			}
			v, err := validate(input)
			if err != nil {
				return AdapterValidationResult[T]{Err: err}
			}
			return AdapterValidationResult[T]{OK: true, Value: v}
		},
		FirstFailureMessage:  "First tool output failed schema validation; retrying with repair instruction.",
		RepairFailureMessage: "Repaired tool output failed schema validation.",
		FinalFailureMessage:  finalFailureMessage,
		Debug:                debug,
		SummarizeOutput: func(r anthropicResponse) any {
			return map[string]any{"content": r.Content}
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

// anthropicResponse is the trimmed Messages API response shape we care about.
//
// The full SDK response carries usage metrics, stop_reason, etc.; for our
// purposes only `content` (the array of content blocks) matters because that's
// where tool_use blocks live.
type anthropicResponse struct {
	Content []anthropicContentBlock `json:"content"`
}

type anthropicContentBlock struct {
	Type  string          `json:"type"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	Text  string          `json:"text,omitempty"`
}

func (a *AnthropicAdapter) requestTool(ctx context.Context, messages []llm.PromptMessage, toolName string) (anthropicResponse, error) {
	system, body := splitSystemAndBody(messages)
	payload := map[string]any{
		"model":      a.cfg.Model,
		"max_tokens": anthropicMaxTokens,
		"system":     system,
		"messages":   body,
		"tools":      []map[string]any{buildAnthropicTool(toolName)},
		"tool_choice": map[string]any{
			"type": "tool",
			"name": toolName,
		},
	}
	return a.dispatch(ctx, payload, "messages_tool_use")
}

func (a *AnthropicAdapter) requestContinuationTool(ctx context.Context, messages []llm.PromptMessage) (anthropicResponse, error) {
	system, body := splitSystemAndBody(messages)
	payload := map[string]any{
		"model":      a.cfg.Model,
		"max_tokens": anthropicMaxTokens,
		"system":     system,
		"messages":   body,
		"tools": []map[string]any{
			buildAnthropicTool(proposeCommandTool),
			buildAnthropicTool(answerResponseTool),
			buildAnthropicTool(contextRequestTool),
		},
		"tool_choice": map[string]any{"type": "auto"},
	}
	return a.dispatch(ctx, payload, "messages_continuation_tools")
}

func (a *AnthropicAdapter) dispatch(ctx context.Context, payload map[string]any, debugPath string) (anthropicResponse, error) {
	if emit := a.debugEmitter(); emit != nil {
		emit("request", "Sending Messages API tool-use request.", map[string]any{
			"path": debugPath,
			"body": payload,
		})
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return anthropicResponse{}, fmt.Errorf("marshal request body: %w", err)
	}
	url := strings.TrimRight(a.baseURL, "/") + anthropicMessagesPath

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(a.cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return anthropicResponse{}, fmt.Errorf("build HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", a.apiKey)
	req.Header.Set("anthropic-version", anthropicAPIVersion)

	resp, err := a.client.Do(req)
	if err != nil {
		return anthropicResponse{}, llm.WithProviderModel(
			llm.NewLLMError("llm.error.request_failed", err.Error()),
			string(a.Provider()), a.Model(),
		).WithCause(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return anthropicResponse{}, httpLLMError(string(a.Provider()), a.Model(), resp.StatusCode, string(body))
	}
	var parsed anthropicResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return anthropicResponse{}, fmt.Errorf("decode Anthropic response: %w", err)
	}
	if emit := a.debugEmitter(); emit != nil {
		emit("response", "Provider returned Messages API response.", parsed)
	}
	return parsed, nil
}

func (a *AnthropicAdapter) validationProbe(ctx context.Context, cfg config.ModelConfig, apiKey string) error {
	payload := map[string]any{
		"model":      cfg.Model,
		"max_tokens": validationProbeMaxTokens,
		"messages": []map[string]any{
			{"role": "user", "content": validationProbePrompt},
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	url := strings.TrimRight(a.baseURL, "/") + anthropicMessagesPath
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", anthropicAPIVersion)
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return httpLLMError(string(cfg.Provider), cfg.Model, resp.StatusCode, string(body))
	}
	return nil
}

// splitSystemAndBody pulls the system content out of the message list.
// The Messages API takes `system` as a top-level string and the rest as a
// message list. We concatenate consecutive system prompts with `\n\n`.
func splitSystemAndBody(messages []llm.PromptMessage) (string, []map[string]any) {
	var systemParts []string
	body := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			systemParts = append(systemParts, m.Content)
			continue
		}
		body = append(body, map[string]any{"role": m.Role, "content": m.Content})
	}
	return strings.Join(systemParts, "\n\n"), body
}

func buildAnthropicTool(name string) map[string]any {
	return map[string]any{
		"name":         name,
		"description":  toolDescription(name),
		"input_schema": json.RawMessage(toolSchemaJSON(name)),
	}
}

func extractAnthropicToolInput(resp anthropicResponse, toolName string) (any, error) {
	if len(resp.Content) == 0 {
		return nil, errors.New("Anthropic response did not contain content blocks")
	}
	for _, block := range resp.Content {
		if block.Type != "tool_use" || block.Name != toolName {
			continue
		}
		var value any
		if err := json.Unmarshal(block.Input, &value); err != nil {
			return nil, fmt.Errorf("decode Anthropic tool_use input: %w", err)
		}
		return value, nil
	}
	return nil, fmt.Errorf("Anthropic response did not include a %s tool_use block", toolName)
}

func extractAnthropicContinuationInput(resp anthropicResponse) (any, string, error) {
	if len(resp.Content) == 0 {
		return nil, "", errors.New("Anthropic response did not contain content blocks")
	}
	for _, block := range resp.Content {
		if block.Type != "tool_use" {
			continue
		}
		var value any
		if err := json.Unmarshal(block.Input, &value); err != nil {
			return nil, block.Name, fmt.Errorf("decode Anthropic tool_use input: %w", err)
		}
		return value, block.Name, nil
	}
	return nil, "", errors.New("Anthropic response did not include continuation tool_use output")
}
