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
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

const (
	openAIDefaultBaseURL = "https://api.openai.com/v1"
	openAIResponsesPath  = "/responses"
	openAIChatPath       = "/chat/completions"
)

// OpenAIAdapter speaks the OpenAI API with a three-tier fallback strategy:
// Responses API structured output → Chat Completions JSON Schema → Chat
// Completions json_object + repair prompt. We attempt them in order based on
// capabilities + the schema being requested.
type OpenAIAdapter struct {
	cfg     config.ModelConfig
	apiKey  string
	client  *http.Client
	baseURL string
	env     llm.Env
	debug   llm.DebugLogger

	temperature temperatureSupport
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
	return requestAndValidateOpenAI(ctx, a, messages, "command_proposal", llm.ValidateCommandProposal)
}

// GenerateAnswer sends an answer-mode prompt with the AnswerResponse schema
// attached and validates the returned JSON.
func (a *OpenAIAdapter) GenerateAnswer(ctx context.Context, input llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	messages := llm.BuildPromptMessages(input)
	return requestAndValidateOpenAI(ctx, a, messages, "answer_response", llm.ValidateAnswerResponse)
}

// ContinueConversation uses json_object mode because strict schemas cannot have
// a union at the top level. The prompt carries the schema, and the response is
// validated through the union helper.
func (a *OpenAIAdapter) ContinueConversation(ctx context.Context, input llm.ConversationInput) (llm.LLMResponse, error) {
	messages := llm.BuildConversationMessages(input)
	opts := SchemaRepairOptions[[]llm.PromptMessage, string, llm.LLMResponse]{
		Provider:     string(a.Provider()),
		Model:        a.Model(),
		InitialInput: messages,
		RepairInput:  SchemaRepairMessages(messages),
		Request: func(ctx context.Context, in []llm.PromptMessage) (string, error) {
			return WithTransientRetry(ctx,
				func(ctx context.Context) (string, error) {
					return a.requestText(ctx, in, continueResponseTool)
				},
				func(err error) error { return NormalizeLLMError(err, string(a.Provider()), a.Model()) },
			)
		},
		Validate: ValidateContinuationText,
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

func (a *OpenAIAdapter) ReviewCommand(ctx context.Context, input classifier.ReviewInput) (classifier.Assessment, error) {
	messages := llm.BuildClassificationMessages(input)
	return requestAndValidateOpenAI(ctx, a, messages, classifyCommandTool, classifier.ValidateAssessment)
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
		Message: i18n.T("diagnostics.validated", cfg.Provider, cfg.Model),
	}, nil
}

// ListModels is unsupported in this stage. cmd-side wiring may invoke
// /v1/models in S6 if needed.
func (a *OpenAIAdapter) ListModels(ctx context.Context) ([]llm.ModelInfo, error) {
	return nil, nil
}

func requestAndValidateOpenAI[T any](
	ctx context.Context,
	a *OpenAIAdapter,
	messages []llm.PromptMessage,
	schemaName string,
	validate func(any) (T, error),
) (T, error) {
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
	}
	return RequestAndValidateWithRepair(ctx, opts)
}

// requestText implements the three-tier fallback. We attempt the Responses
// API first when the provider exposes structured output; on certain fallback
// signals (501/422 with structured-output errors) we drop down to
// chat/completions JSON Schema; finally we fall through to json_object.
// The downgrade is driven by status codes / error bodies returned by the
// server.
func (a *OpenAIAdapter) requestText(ctx context.Context, messages []llm.PromptMessage, schemaName string) (string, error) {
	useStructured := a.cfg.Capabilities.StructuredOutput && schemaName != continueResponseTool

	// Tier 1 — Responses API w/ structured output.
	if useStructured {
		text, err := a.requestResponses(ctx, messages, schemaName, true)
		if err == nil {
			return text, nil
		}
		if !isStructuredOutputDowngrade(err) {
			return "", err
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
	}

	ctx = context.WithValue(ctx, retryKey{}, llm.ProviderFallback)
	// Tier 2 — Chat Completions JSON Schema.
	if useStructured {
		text, err := a.requestChat(ctx, messages, schemaName, true)
		if err == nil {
			return text, nil
		}
		if !isStructuredOutputDowngrade(err) {
			return "", err
		}
	}

	// Tier 3 — Chat Completions json_object.
	return a.requestChat(ctx, messages, schemaName, false)
}

func (a *OpenAIAdapter) requestResponses(ctx context.Context, messages []llm.PromptMessage, schemaName string, structured bool) (string, error) {
	body := map[string]any{
		"model": a.cfg.Model,
		"input": messages,
		"store": false,
	}
	if structured {
		body["text"] = map[string]any{
			"format": map[string]any{
				"type":   "json_schema",
				"name":   schemaName,
				"schema": strictToolSchemaJSON(schemaName),
				"strict": true,
			},
		}
	} else {
		body["input"] = withJSONSchemaInstruction(messages, schemaName)
		body["text"] = map[string]any{
			"format": map[string]any{"type": "json_object"},
		}
	}
	return a.requestResponseText(ctx, openAIResponsesPath, schemaName, body)
}

func (a *OpenAIAdapter) requestChat(ctx context.Context, messages []llm.PromptMessage, schemaName string, structured bool) (string, error) {
	body := map[string]any{
		"model":    a.cfg.Model,
		"messages": messages,
	}
	if structured {
		body["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   schemaName,
				"strict": true,
				"schema": strictToolSchemaJSON(schemaName),
			},
		}
	} else {
		body["messages"] = withJSONSchemaInstruction(messages, schemaName)
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	return a.requestResponseText(ctx, openAIChatPath, schemaName, body)
}

func (a *OpenAIAdapter) requestResponseText(ctx context.Context, path, schemaName string, body map[string]any) (string, error) {
	var response any
	err := a.temperature.send(ctx, body, func(ctx context.Context) (err error) {
		response, err = a.dispatch(ctx, path, schemaName, body)
		return err
	})
	if err != nil {
		return "", err
	}
	if responseRefused(response) {
		return "", modelError(a.cfg, "llm.error.refused")
	}
	return extractTextFromResponse(response), nil
}

func (a *OpenAIAdapter) dispatch(ctx context.Context, path, schemaName string, body map[string]any) (any, error) {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request body: %w", err)
	}
	url := strings.TrimRight(a.baseURL, "/") + path
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(a.cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, transportError(a.cfg, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return dispatchModelRequest(req, a.client, a.cfg, a.debug, schemaName, func(resp *http.Response, event *llm.DebugEvent) (any, error) {
		var parsed any
		err := json.NewDecoder(resp.Body).Decode(&parsed)
		event.Tokens = reportedTokens(getPath(parsed, []any{"usage"}))
		return parsed, err
	})
}

func (a *OpenAIAdapter) validationProbe(ctx context.Context, cfg config.ModelConfig, apiKey string) error {
	body := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]any{
			{"role": "user", "content": validationProbePrompt},
		},
		"max_completion_tokens": validationProbeMaxTokens,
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
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return httpLLMError(string(cfg.Provider), cfg.Model, resp.StatusCode, string(respBody))
	}
	return nil
}

// isStructuredOutputDowngrade returns true when an error indicates the server
// rejected our structured-output payload (404 not found, 422 unprocessable,
// 400 with body containing "json_schema").
func isStructuredOutputDowngrade(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		switch status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
			var failure *httpStatusError
			return errors.As(err, &failure) && failure.schemaRejected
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
