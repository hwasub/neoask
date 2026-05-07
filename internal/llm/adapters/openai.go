package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	// Imported solely so the dependency is declared and ready for future
	// migration to typed SDK request shapes; the adapter itself uses
	// hand-rolled HTTP for testability and to keep all three adapters on the
	// same execution path.
	_ "github.com/openai/openai-go"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/llm"
)

const (
	openAIDefaultBaseURL    = "https://api.openai.com/v1"
	openAIResponsesPath     = "/responses"
	openAIChatPath          = "/chat/completions"
	openAIContinueSchemaTag = "continue_response"
)

// OpenAIAdapter mirrors src/llm/adapters/openai.ts with the same three-tier
// fallback strategy: Responses API structured output → Chat Completions
// JSON Schema → Chat Completions json_object + repair prompt.
//
// In practice we attempt them in order based on capabilities + the schema
// being requested.
type OpenAIAdapter struct {
	cfg     config.ModelConfig
	apiKey  string
	client  *http.Client
	baseURL string
	env     llm.Env
	debug   llm.DebugLogger
}

// OpenAIOptions bundles the per-instance knobs.
type OpenAIOptions struct {
	Env     llm.Env
	Debug   llm.DebugLogger
	Client  *http.Client
	BaseURL string
}

// NewOpenAIAdapter constructs the adapter or returns a typed error.
func NewOpenAIAdapter(cfg config.ModelConfig, opts OpenAIOptions) (*OpenAIAdapter, error) {
	apiKey, err := ResolveAPIKey(cfg, opts.Env)
	if err != nil {
		return nil, err
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: time.Duration(cfg.TimeoutMs) * time.Millisecond}
	}
	baseURL := openAIDefaultBaseURL
	if cfg.BaseURL != nil && *cfg.BaseURL != "" {
		baseURL = *cfg.BaseURL
	}
	if opts.BaseURL != "" {
		baseURL = opts.BaseURL
	}
	return &OpenAIAdapter{
		cfg:     cfg,
		apiKey:  apiKey,
		client:  client,
		baseURL: baseURL,
		env:     opts.Env,
		debug:   opts.Debug,
	}, nil
}

// Provider returns the adapter's provider tag.
func (a *OpenAIAdapter) Provider() llm.Provider { return llm.ProviderOpenAI }

// Model returns the configured model id.
func (a *OpenAIAdapter) Model() string { return a.cfg.Model }

// GenerateCommandProposal sends a command-mode prompt with the
// CommandProposal schema attached and validates the returned JSON.
func (a *OpenAIAdapter) GenerateCommandProposal(ctx context.Context, input llm.CommandGenerationInput) (llm.CommandProposal, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateOpenAI(ctx, a, messages, "command_proposal", llm.ValidateCommandProposal,
		"OpenAI returned invalid CommandProposal after one repair retry.")
}

// GenerateAnswer sends an answer-mode prompt with the AnswerResponse schema
// attached and validates the returned JSON.
func (a *OpenAIAdapter) GenerateAnswer(ctx context.Context, input llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateOpenAI(ctx, a, messages, "answer_response", llm.ValidateAnswerResponse,
		"OpenAI returned invalid AnswerResponse after one repair retry.")
}

// ContinueConversation uses json_object mode (no schema enforcement) so the
// model can pick CommandProposal or AnswerResponse freely; the response is
// validated through the union helper.
func (a *OpenAIAdapter) ContinueConversation(ctx context.Context, input llm.ConversationInput) (llm.LLMResponse, error) {
	messages := llm.BuildConversationMessages(input)
	debug := a.debugEmitter()
	opts := SchemaRepairOptions[[]llm.PromptMessage, string, llm.LLMResponse]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (string, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (string, error) {
					return a.requestText(ctx, in, openAIContinueSchemaTag)
				},
				func(err error) error { return NormalizeLLMError(err, string(a.Provider()), a.Model()) },
			)
		},
		Validate:             ValidateContinuationText,
		FirstFailureMessage:  "First continuation output failed schema validation; retrying with repair instruction.",
		RepairFailureMessage: "Repaired continuation output failed schema validation.",
		FinalFailureMessage:  "OpenAI returned invalid continuation output after one repair retry.",
		Debug:                debug,
		SummarizeOutput: func(text string) any {
			return map[string]any{"kind": "text", "text": text}
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

// ValidateConfig probes the API with a single-token request.
func (a *OpenAIAdapter) ValidateConfig(ctx context.Context, cfg config.ModelConfig) (llm.ModelValidationResult, error) {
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

// ListModels is unsupported in this stage. cmd-side wiring may invoke
// /v1/models in S6 if needed.
func (a *OpenAIAdapter) ListModels(ctx context.Context) ([]llm.ModelInfo, error) {
	return nil, nil
}

func (a *OpenAIAdapter) debugEmitter() DebugEmitter {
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

func requestAndValidateOpenAI[T any](
	ctx context.Context,
	a *OpenAIAdapter,
	messages []llm.PromptMessage,
	schemaName string,
	validate func(any) (T, error),
	finalFailureMessage string,
) (T, error) {
	debug := a.debugEmitter()
	opts := SchemaRepairOptions[[]llm.PromptMessage, string, T]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (string, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (string, error) {
					return a.requestText(ctx, in, schemaName)
				},
				func(err error) error { return NormalizeLLMError(err, string(a.Provider()), a.Model()) },
			)
		},
		Validate: func(text string) AdapterValidationResult[T] {
			return ValidateProviderText(text, validate)
		},
		FirstFailureMessage:  "First provider output failed schema validation; retrying with repair instruction.",
		RepairFailureMessage: "Repaired provider output failed schema validation.",
		FinalFailureMessage:  finalFailureMessage,
		Debug:                debug,
		SummarizeOutput: func(text string) any {
			return map[string]any{"kind": "text", "text": text}
		},
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

// requestText implements the three-tier fallback. We attempt the Responses
// API first when the provider exposes structured output; on certain
// fallback signals (501/422 with structured-output errors) we drop down to
// chat/completions JSON Schema; finally we fall through to json_object.
//
// The TS version dispatched on whether `client.responses?.parse` was present;
// we approximate that by always attempting Responses first when the model is
// configured for structured output. Since we hand-roll HTTP, the downgrade is
// driven by status codes / error bodies returned by the server.
func (a *OpenAIAdapter) requestText(ctx context.Context, messages []llm.PromptMessage, schemaName string) (string, error) {
	useStructured := a.cfg.Capabilities.StructuredOutput && schemaName != openAIContinueSchemaTag

	// Tier 1 — Responses API w/ structured output.
	if useStructured {
		text, err := a.requestResponses(ctx, messages, schemaName, true)
		if err == nil {
			return text, nil
		}
		if !isStructuredOutputDowngrade(err) {
			return "", err
		}
		if emit := a.debugEmitter(); emit != nil {
			emit("response", "Responses API rejected structured output; falling back to chat completions JSON Schema.",
				map[string]any{"error": err.Error()})
		}
	} else {
		// Tier 1 alternative — Responses API without structured output.
		text, err := a.requestResponses(ctx, messages, schemaName, false)
		if err == nil {
			return text, nil
		}
		if !isResponsesAPIDowngrade(err) {
			return "", err
		}
		if emit := a.debugEmitter(); emit != nil {
			emit("response", "Responses API unavailable; falling back to chat completions json_object.",
				map[string]any{"error": err.Error()})
		}
	}

	// Tier 2 — Chat Completions JSON Schema.
	if useStructured {
		text, err := a.requestChat(ctx, messages, schemaName, true)
		if err == nil {
			return text, nil
		}
		if !isStructuredOutputDowngrade(err) {
			return "", err
		}
		if emit := a.debugEmitter(); emit != nil {
			emit("response", "Chat completions rejected JSON Schema; falling back to json_object.",
				map[string]any{"error": err.Error()})
		}
	}

	// Tier 3 — Chat Completions json_object.
	return a.requestChat(ctx, messages, schemaName, false)
}

func (a *OpenAIAdapter) requestResponses(ctx context.Context, messages []llm.PromptMessage, schemaName string, structured bool) (string, error) {
	body := map[string]any{
		"model":       a.cfg.Model,
		"input":       messages,
		"temperature": 0,
	}
	if structured {
		body["text"] = map[string]any{
			"format": map[string]any{
				"type":   "json_schema",
				"name":   schemaName,
				"schema": json.RawMessage(toolSchemaJSON(schemaName)),
				"strict": true,
			},
		}
	} else {
		body["text"] = map[string]any{
			"format": map[string]any{"type": "json_object"},
		}
	}
	if emit := a.debugEmitter(); emit != nil {
		emit("request", "Sending Responses API request.", map[string]any{"path": "responses", "body": body})
	}
	respJSON, err := a.dispatch(ctx, openAIResponsesPath, body)
	if err != nil {
		return "", err
	}
	text := extractTextFromResponse(respJSON)
	if emit := a.debugEmitter(); emit != nil {
		emit("response", "Extracted text content from response envelope.", map[string]any{"kind": "text", "text": text})
	}
	return text, nil
}

func (a *OpenAIAdapter) requestChat(ctx context.Context, messages []llm.PromptMessage, schemaName string, structured bool) (string, error) {
	body := map[string]any{
		"model":       a.cfg.Model,
		"messages":    messages,
		"temperature": 0,
	}
	if structured {
		body["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   schemaName,
				"strict": true,
				"schema": json.RawMessage(toolSchemaJSON(schemaName)),
			},
		}
	} else {
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	if emit := a.debugEmitter(); emit != nil {
		emit("request", "Sending chat completions request.", map[string]any{
			"path": "chat_completions",
			"body": body,
		})
	}
	respJSON, err := a.dispatch(ctx, openAIChatPath, body)
	if err != nil {
		return "", err
	}
	text := extractTextFromResponse(respJSON)
	if emit := a.debugEmitter(); emit != nil {
		emit("response", "Extracted text content from response envelope.", map[string]any{"kind": "text", "text": text})
	}
	return text, nil
}

func (a *OpenAIAdapter) dispatch(ctx context.Context, path string, body map[string]any) (any, error) {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body: %w", err)
	}
	url := strings.TrimRight(a.baseURL, "/") + path
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(a.cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, llm.WithProviderModel(
			llm.NewLLMError("llm.error.request_failed", err.Error()),
			string(a.Provider()), a.Model(),
		).WithCause(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return nil, httpLLMError(string(a.Provider()), a.Model(), resp.StatusCode, string(respBody))
	}
	var parsed any
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return parsed, nil
}

func (a *OpenAIAdapter) validationProbe(ctx context.Context, cfg config.ModelConfig, apiKey string) error {
	body := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]any{
			{"role": "user", "content": "Reply with ok."},
		},
		"max_tokens": 1,
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return err
	}
	url := strings.TrimRight(a.baseURL, "/") + openAIChatPath
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return httpLLMError(string(cfg.Provider), cfg.Model, resp.StatusCode, string(respBody))
	}
	return nil
}

// isStructuredOutputDowngrade returns true when an error indicates the server
// rejected our structured-output payload (404 not found, 422 unprocessable,
// 400 with body containing "json_schema"). The TS adapter handled this by
// dispatching on which client method was available; here we inspect the
// returned error.
func isStructuredOutputDowngrade(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		switch status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			msg := strings.ToLower(err.Error())
			return strings.Contains(msg, "json_schema") || strings.Contains(msg, "schema") || strings.Contains(msg, "responses")
		}
	}
	return false
}

func isResponsesAPIDowngrade(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		return status == http.StatusNotFound
	}
	return false
}
