// Package adapters contains the concrete LLMBackend implementations and the
// helpers they share (schema-repair retry, error normalization, JSON-fence
// stripping). It MUST NOT be imported by internal/cli, internal/ask, or
// internal/ui — it is reachable only via internal/llm.CreateLLMBackend.
package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

const (
	validationProbeMaxTokens = 128
	validationProbePrompt    = "Reply with only OK."
)

// AdapterValidationResult is the discriminated success/error tuple returned
// by per-adapter validation helpers.
type AdapterValidationResult[T any] struct {
	OK    bool
	Value T
	Err   error
}

// SchemaRepairOptions bundles every knob requestAndValidateWithRepair needs.
//
// `Request` is invoked once with InitialInput and (on first failure) again
// with RepairInput — the latter typically appends a schema-repair prompt
// message. `Validate` re-validates the assembled provider output against the
// expected schema and returns the typed result on success.
type SchemaRepairOptions[TInput any, TOutput any, TValue any] struct {
	Provider     string
	Model        string
	InitialInput TInput
	RepairInput  TInput
	Request      func(ctx context.Context, in TInput) (TOutput, error)
	Validate     func(out TOutput) AdapterValidationResult[TValue]
}

// RequestAndValidateWithRepair runs Request once; on validation failure it
// runs Request again with RepairInput (typically with a schema-repair user
// message appended) and validates the second response.
func RequestAndValidateWithRepair[TInput any, TOutput any, TValue any](
	ctx context.Context,
	opts SchemaRepairOptions[TInput, TOutput, TValue],
) (TValue, error) {
	var zero TValue

	first, err := opts.Request(ctx, opts.InitialInput)
	if err != nil {
		return zero, err
	}
	firstResult := opts.Validate(first)
	if firstResult.OK {
		return firstResult.Value, nil
	}

	second, err := opts.Request(context.WithValue(ctx, retryKey{}, llm.SchemaRetry), opts.RepairInput)
	if err != nil {
		return zero, err
	}
	secondResult := opts.Validate(second)
	if secondResult.OK {
		return secondResult.Value, nil
	}
	message := i18n.T("diagnostics.schema_failure")
	var validation *jsonschema.ValidationError
	if errors.As(secondResult.Err, &validation) {
		// Only schema-defined field names may be printed. The validator's full
		// error can contain values copied from the model response.
		for len(validation.Causes) != 0 {
			validation = validation.Causes[0]
		}
		if required, ok := validation.ErrorKind.(*kind.Required); ok {
			detail := i18n.T("diagnostics.missing", strings.Join(required.Missing, ", "))
			message += "\n" + i18n.T("llm.error.schema_validation.detail_label", detail)
		}
	}
	if out, ok := any(second).(providerOutput); ok && out.Dropped != 0 {
		message += fmt.Sprintf(" (sse_drops=%d)", out.Dropped)
	}
	return zero, llm.WithProviderModel(
		llm.NewSchemaError("llm.error.schema_validation_failed", message),
		opts.Provider, opts.Model,
	).WithCause(secondResult.Err)
}

// WithTransientRetry runs op once; on a transient error (network, timeout,
// 5xx, 408/409/429) it runs op a second time. Auth errors (401/403) are not
// retried. mapError is invoked on the failing error before it surfaces, so
// adapters can turn raw transport errors into typed LLMErrors.
func WithTransientRetry[T any](
	ctx context.Context,
	op func(ctx context.Context) (T, error),
	mapError func(err error) error,
) (T, error) {
	var zero T
	value, err := op(ctx)
	if err == nil {
		return value, nil
	}
	if IsAuthError(err) || !IsTransientError(err) {
		return zero, mapError(err)
	}
	value, err = op(context.WithValue(ctx, retryKey{}, llm.TransientRetry))
	if err == nil {
		return value, nil
	}
	return zero, mapError(err)
}

// HTTPStatusCarrier lets adapters expose an HTTP status on a wrapped error.
//
// IsAuthError / IsTransientError unwrap to find the status. The
// OpenAICompatible adapter uses this to attach 401/403/etc. so the retry
// helper can branch on it.
type HTTPStatusCarrier interface {
	HTTPStatus() int
}

type httpStatusError struct {
	schemaRejected      bool
	temperatureRejected bool
	status              int
	cause               error
}

func (e *httpStatusError) Error() string   { return e.cause.Error() }
func (e *httpStatusError) Unwrap() error   { return e.cause }
func (e *httpStatusError) HTTPStatus() int { return e.status }

// IsAuthError reports whether err carries a 401 or 403 status.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		return status == http.StatusUnauthorized || status == http.StatusForbidden
	}
	return false
}

// IsTransientError reports whether err is a network/timeout/5xx-class error
// that should be retried once.
func IsTransientError(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		return status == 408 || status == 409 || status == 429 || status >= 500
	}
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if matchTransient.MatchString(cause.Error()) {
			return true
		}
	}
	return requestTimedOut(err)
}

var matchTransient = regexp.MustCompile(`(?i)timeout|network|temporar`)

func errorStatus(err error) (int, bool) {
	var carrier HTTPStatusCarrier
	if errors.As(err, &carrier) {
		return carrier.HTTPStatus(), true
	}
	var ne *apperrors.Error
	if errors.As(err, &ne) {
		// internal/errors carries no status today; we keep the path so future
		// extensions can attach one without breaking call sites.
		_ = ne
	}
	return 0, false
}

// ValidationReason summarizes a provider validation error as a short string
// suitable for surfacing through ModelValidationResult.Message.
func ValidationReason(err error) string {
	if err == nil {
		return i18n.T("diagnostics.unknown")
	}
	if status, ok := errorStatus(err); ok {
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return i18n.T("diagnostics.auth", status)
		case status == http.StatusRequestTimeout:
			return i18n.T("diagnostics.timed_out")
		}
	}
	msg := redact.Text(err.Error())
	if matchTimeout.MatchString(msg) {
		return i18n.T("diagnostics.timed_out") + ": " + msg
	}
	if msg == "" {
		return i18n.T("diagnostics.unknown")
	}
	return msg
}

var matchTimeout = regexp.MustCompile(`(?i)timeout`)

// NormalizeLLMError returns err unchanged if it is already a typed *LLMError;
// otherwise it wraps it as `llm.error.request_failed` with a redacted message.
func NormalizeLLMError(err error, provider, model string) error {
	if err == nil {
		return nil
	}
	var lerr *llm.LLMError
	if errors.As(err, &lerr) && lerr.Kind() == apperrors.KindLLM {
		return lerr
	}
	msg := redact.Text(err.Error())
	return llm.WithProviderModel(
		llm.NewLLMError("llm.error.request_failed", msg),
		provider, model,
	).WithCause(err)
}

// ValidationLLMError wraps an error from a validation probe as a typed
// `llm.error.validation_failed` LLMError, preserving an existing typed error.
func ValidationLLMError(err error, provider, model string) error {
	if err == nil {
		return nil
	}
	var lerr *llm.LLMError
	if errors.As(err, &lerr) && lerr.Kind() == apperrors.KindLLM {
		// Already a typed validation error if it has the validation prefix.
		if strings.HasPrefix(lerr.Error(), "Model validation failed.") {
			return lerr
		}
	}
	reason := ValidationReason(err)
	return llm.WithProviderModel(
		llm.NewLLMError("llm.error.validation_failed", reason),
		provider, model,
	).WithCause(err)
}

// ResolveAPIKey pulls the key from cfg.APIKey (literal) or cfg.APIKeyEnv (env
// name) via the hermetic Env. Returns a typed ConfigError if neither yields a
// non-empty value.
func ResolveAPIKey(cfg config.ModelConfig, env llm.Env) (string, error) {
	if cfg.APIKey != nil && *cfg.APIKey != "" {
		return *cfg.APIKey, nil
	}
	if cfg.APIKeyEnv != nil && *cfg.APIKeyEnv != "" {
		if env != nil {
			if v, ok := env.Lookup(*cfg.APIKeyEnv); ok && v != "" {
				return v, nil
			}
		}
		return "", llm.WithProviderModel(
			llm.NewConfigError("llm.error.api_key_missing", *cfg.APIKeyEnv),
			string(cfg.Provider), cfg.Model,
		)
	}
	return "", llm.WithProviderModel(
		llm.NewConfigError("llm.error.api_key_missing", "configured API key"),
		string(cfg.Provider), cfg.Model,
	)
}

// StripJSONFence removes a single optional ```json ... ``` fence and trims
// whitespace.
func StripJSONFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if m := jsonFencePattern.FindStringSubmatch(trimmed); m != nil {
		return strings.TrimSpace(m[1])
	}
	return trimmed
}

// (?is) flags = case-insensitive, dot-matches-newlines.
var jsonFencePattern = regexp.MustCompile("(?is)^```(?:json)?\\s*([\\s\\S]*?)\\s*```$")

// ValidateFunc is invoked by ValidateProviderText after the JSON fence has
// been stripped and the body parsed; it runs the typed schema validator.
type ValidateFunc[T any] func(value any) (T, error)

// ValidateProviderText runs `validate` on the parsed JSON body of the text.
func ValidateProviderText[T any](text string, validate ValidateFunc[T]) AdapterValidationResult[T] {
	var zero T
	stripped := StripJSONFence(text)
	if stripped == "" {
		return AdapterValidationResult[T]{Err: errors.New("provider returned empty body")}
	}
	var raw any
	if err := json.Unmarshal([]byte(stripped), &raw); err != nil {
		return AdapterValidationResult[T]{Err: fmt.Errorf("failed to parse provider JSON: %w", err)}
	}
	value, err := validate(raw)
	if err != nil {
		return AdapterValidationResult[T]{Err: err}
	}
	_ = zero
	return AdapterValidationResult[T]{OK: true, Value: value}
}

// ValidateContinuationText parses a JSON string and routes it through
// llm.ParseLLMResponseValue (CommandProposal first, then AnswerResponse,
// then strict union).
func ValidateContinuationText(text string) AdapterValidationResult[llm.LLMResponse] {
	stripped := StripJSONFence(text)
	if stripped == "" {
		return AdapterValidationResult[llm.LLMResponse]{Err: errors.New("provider returned empty body")}
	}
	var raw any
	if err := json.Unmarshal([]byte(stripped), &raw); err != nil {
		return AdapterValidationResult[llm.LLMResponse]{Err: fmt.Errorf("failed to parse continuation JSON: %w", err)}
	}
	resp, err := llm.ParseLLMResponseValue(raw)
	if err != nil {
		return AdapterValidationResult[llm.LLMResponse]{Err: err}
	}
	return AdapterValidationResult[llm.LLMResponse]{OK: true, Value: resp}
}

// SchemaRepairMessages returns a copy of `messages` with a repair instruction
// appended. Used as the second-attempt input to RequestAndValidateWithRepair.
func SchemaRepairMessages(messages []llm.PromptMessage) []llm.PromptMessage {
	out := make([]llm.PromptMessage, len(messages)+1)
	copy(out, messages)
	out[len(messages)] = llm.SchemaRepairInstruction()
	return out
}

// getPath walks an already-decoded JSON value using a mixed string/int path
// (string keys for maps, ints for arrays). It returns nil if any segment is
// missing, out of range, or has the wrong shape.
func getPath(value any, path []any) any {
	current := value
	for _, segment := range path {
		switch idx := segment.(type) {
		case int:
			arr, ok := current.([]any)
			if !ok || idx < 0 || idx >= len(arr) {
				return nil
			}
			current = arr[idx]
		case string:
			m, ok := current.(map[string]any)
			if !ok {
				return nil
			}
			current = m[idx]
		default:
			return nil
		}
	}
	return current
}

// extractTextFromResponse pulls the assistant's text out of an OpenAI- or
// OpenAI-compatible response envelope: Responses API parsed/text, Chat
// Completions content/parsed, and the message items of a Responses API output,
// which may follow reasoning items.
func extractTextFromResponse(response any) string {
	if s, ok := response.(string); ok {
		return s
	}
	if response == nil {
		return ""
	}
	if v := getPath(response, []any{"output_parsed"}); v != nil {
		b, _ := json.Marshal(v)
		return string(b)
	}
	if s, ok := getPath(response, []any{"output_text"}).(string); ok {
		return s
	}
	if s, ok := getPath(response, []any{"choices", 0, "message", "content"}).(string); ok {
		return s
	}
	if v := getPath(response, []any{"choices", 0, "message", "parsed"}); v != nil {
		b, _ := json.Marshal(v)
		return string(b)
	}
	var text strings.Builder
	eachOutputContent(response, func(content any) {
		text.WriteString(stringDelta(content, []any{"text"}))
	})
	return text.String()
}

func eachOutputContent(response any, visit func(content any)) {
	items, _ := getPath(response, []any{"output"}).([]any)
	for _, item := range items {
		if kind := getPath(item, []any{"type"}); kind != nil && kind != "message" {
			continue
		}
		contents, _ := getPath(item, []any{"content"}).([]any)
		for _, content := range contents {
			visit(content)
		}
	}
}

// responseRefused reports an explicit refusal in either OpenAI envelope.
func responseRefused(response any) bool {
	refused := stringDelta(response, []any{"choices", 0, "message", "refusal"}) != ""
	eachOutputContent(response, func(content any) {
		refused = refused || getPath(content, []any{"type"}) == "refusal"
	})
	return refused
}

func modelError(cfg config.ModelConfig, key string) error {
	return llm.WithProviderModel(llm.NewLLMError(key), string(cfg.Provider), cfg.Model)
}

// strictToolSchemaJSON lists every property as required, which OpenAI strict
// mode demands. Local validation keeps accepting the optional ones as absent.
func strictToolSchemaJSON(name string) json.RawMessage {
	var schema any
	if err := json.Unmarshal(toolSchemaJSON(name), &schema); err != nil {
		panic(err)
	}
	requireAllProperties(schema)
	out, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return out
}

func requireAllProperties(schema any) {
	switch node := schema.(type) {
	case []any:
		for _, child := range node {
			requireAllProperties(child)
		}
	case map[string]any:
		if properties, ok := node["properties"].(map[string]any); ok {
			node["required"] = slices.Sorted(maps.Keys(properties))
		}
		for _, child := range node {
			requireAllProperties(child)
		}
	}
}

// temperatureSupport remembers that a model rejected the temperature setting.
type temperatureSupport struct{ rejected atomic.Bool }

// send runs request with temperature 0 and repeats it without a temperature
// when the model does not accept one.
func (t *temperatureSupport) send(ctx context.Context, body map[string]any, request func(context.Context) error) error {
	if t.rejected.Load() {
		return request(ctx)
	}
	body["temperature"] = 0
	err := request(ctx)
	var failure *httpStatusError
	if !errors.As(err, &failure) || !failure.temperatureRejected {
		return err
	}
	t.rejected.Store(true)
	delete(body, "temperature")
	return request(context.WithValue(ctx, retryKey{}, llm.ProviderFallback))
}

// stringDelta walks `path` on the given JSON value and returns the result
// when it's a string, "" otherwise.
func stringDelta(value any, path []any) string {
	v := getPath(value, path)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// isEventStream reports whether the response Content-Type header denotes an
// SSE stream.
func isEventStream(resp *http.Response) bool {
	ct := resp.Header.Get("Content-Type")
	return strings.Contains(strings.ToLower(ct), "text/event-stream")
}
