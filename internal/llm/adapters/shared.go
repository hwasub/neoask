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
	"net/http"
	"regexp"
	"strings"

	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

const (
	schemaCauseTailBytes      = 400
	schemaPreviewTailBytes    = 200
)

// AdapterValidationResult mirrors the TS shared module's discriminated
// success/error tuple. Generic version drops in cleanly via Go 1.18+.
type AdapterValidationResult[T any] struct {
	OK    bool
	Value T
	Err   error
}

// DebugEmitter is the per-adapter debug callback. It mirrors the TS
// AdapterDebugEmitter; phase + message + optional structured data.
type DebugEmitter func(phase, message string, data any)

// SchemaRepairOptions bundles every knob requestAndValidateWithRepair needs.
//
// `Request` is invoked once with InitialInput and (on first failure) again
// with RepairInput — the latter typically appends a schema-repair prompt
// message. `Validate` re-validates the assembled provider output against the
// expected schema and returns the typed result on success.
type SchemaRepairOptions[TInput any, TOutput any, TValue any] struct {
	Provider             string
	Model                string
	InitialInput         TInput
	RepairInput          TInput
	Request              func(ctx context.Context, in TInput) (TOutput, error)
	Validate             func(out TOutput) AdapterValidationResult[TValue]
	FirstFailureMessage  string
	RepairFailureMessage string
	FinalFailureMessage  string
	Debug                DebugEmitter
	SummarizeOutput      func(out TOutput) any
}

// RequestAndValidateWithRepair mirrors src/llm/adapters/shared.ts
// requestAndValidateWithRepair.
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
	emitValidationDebug(opts.Debug, opts.FirstFailureMessage, firstResult.Err, first, opts.SummarizeOutput)

	second, err := opts.Request(ctx, opts.RepairInput)
	if err != nil {
		return zero, err
	}
	secondResult := opts.Validate(second)
	if secondResult.OK {
		return secondResult.Value, nil
	}
	emitValidationDebug(opts.Debug, opts.RepairFailureMessage, secondResult.Err, second, opts.SummarizeOutput)

	finalMsg := composeSchemaFailureMessage(opts.FinalFailureMessage, secondResult.Err, opts.SummarizeOutput, second)
	return zero, llm.WithProviderModel(
		llm.NewSchemaError("llm.error.schema_validation_failed", finalMsg),
		opts.Provider, opts.Model,
	).WithCause(secondResult.Err)
}

// composeSchemaFailureMessage builds the user-facing message for a final
// schema-validation failure. The base message is augmented with the (redacted,
// bounded) schema-validator error and a (redacted, bounded) tail of the
// provider output so users have something actionable beyond "invalid output".
func composeSchemaFailureMessage[TOutput any](base string, cause error, summarize func(TOutput) any, output TOutput) string {
	parts := []string{base}
	if cause != nil {
		detail := redact.Text(redact.TruncateUTF8(cause.Error(), schemaCauseTailBytes))
		if detail != "" {
			parts = append(parts, "", i18n.T("llm.error.schema_validation.detail_label", detail))
		}
	}
	if summarize != nil {
		if preview := outputPreview(summarize(output)); preview != "" {
			parts = append(parts, i18n.T("llm.error.schema_validation.preview_label", preview))
		}
	}
	return strings.Join(parts, "\n")
}

func outputPreview(summary any) string {
	if summary == nil {
		return ""
	}
	blob, err := json.Marshal(summary)
	if err != nil {
		return ""
	}
	return redact.Text(redact.TruncateUTF8(string(blob), schemaPreviewTailBytes))
}

func emitValidationDebug[TOutput any](
	debug DebugEmitter,
	message string,
	err error,
	output TOutput,
	summarize func(TOutput) any,
) {
	if debug == nil {
		return
	}
	data := map[string]any{
		"error": errorMessage(err),
	}
	if summarize != nil {
		data["output"] = summarize(output)
	}
	debug("validation", message, data)
}

func errorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// WithTransientRetry mirrors src/llm/adapters/shared.ts withTransientRetry.
//
// Auth errors (401/403) are not retried; other errors that look transient
// (network, timeout, 5xx, 408/409/429) get one retry. mapError is invoked on
// the failing error before it surfaces to the caller, allowing adapters to
// turn raw transport errors into typed LLMErrors with provider/model labels.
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
	value, err = op(ctx)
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
	status int
	cause  error
}

// NewHTTPStatusError attaches an HTTP status to an underlying error so the
// retry helper can introspect it. The error's message comes from the cause.
func NewHTTPStatusError(status int, cause error) error {
	return &httpStatusError{status: status, cause: cause}
}

func (e *httpStatusError) Error() string     { return e.cause.Error() }
func (e *httpStatusError) Unwrap() error     { return e.cause }
func (e *httpStatusError) HTTPStatus() int   { return e.status }

// IsAuthError reports whether err carries a 401 or 403 status (mirrors TS).
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		return status == http.StatusUnauthorized || status == http.StatusForbidden
	}
	return false
}

// IsTransientError mirrors src/llm/adapters/shared.ts isTransientError.
func IsTransientError(err error) bool {
	if err == nil {
		return false
	}
	if status, ok := errorStatus(err); ok {
		return status == 408 || status == 409 || status == 429 || status >= 500
	}
	msg := err.Error()
	if matchTransient.MatchString(msg) {
		return true
	}
	// In the TS code, `error instanceof TypeError` (network-layer issues from
	// fetch) was treated as transient. Go's net.OpError fills that role; we
	// detect it by the error message above.
	return false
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

// ValidationReason mirrors src/llm/adapters/shared.ts validationReason.
func ValidationReason(err error) string {
	if err == nil {
		return "unknown provider error"
	}
	if status, ok := errorStatus(err); ok {
		switch {
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return fmt.Sprintf("authentication failed (HTTP %d)", status)
		case status == http.StatusRequestTimeout:
			return "timeout"
		}
	}
	msg := redact.Text(err.Error())
	if matchTimeout.MatchString(msg) {
		return "timeout: " + msg
	}
	if msg == "" {
		return "unknown provider error"
	}
	return msg
}

var matchTimeout = regexp.MustCompile(`(?i)timeout`)

// NormalizeLLMError mirrors src/llm/adapters/shared.ts normalizeLLMError.
//
// If err is already a typed *LLMError, return it unchanged; otherwise build
// a typed error keyed by `llm.error.request_failed` with a redacted message.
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

// ValidationLLMError mirrors src/llm/adapters/shared.ts validationLLMError.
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

// ResolveAPIKey mirrors src/llm/adapters/shared.ts resolveApiKey.
//
// Pulls the key from cfg.APIKey (literal) or cfg.APIKeyEnv (env name) via the
// hermetic Env. Returns a typed ConfigError if neither yields a non-empty
// value.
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

// StripJSONFence mirrors src/llm/adapters/shared.ts stripJsonFence (private).
//
// Removes a single optional ```json ... ``` fence, then trims whitespace.
func StripJSONFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if m := jsonFencePattern.FindStringSubmatch(trimmed); m != nil {
		return strings.TrimSpace(m[1])
	}
	return trimmed
}

// (?is) flags = case-insensitive, dot-matches-newlines.
var jsonFencePattern = regexp.MustCompile("(?is)^```(?:json)?\\s*([\\s\\S]*?)\\s*```$")

// ValidateProviderJSON mirrors src/llm/adapters/shared.ts validateProviderJson
// for a CommandProposal- or AnswerResponse-typed result.
//
// It strips an optional JSON fence, parses strictly, and runs the schema
// validator. Returns a tagged result that the caller hands to the
// schema-repair retry helper.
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
// OpenAI-compatible response envelope. It checks the four shapes both
// adapters need (Responses API parsed/text, Chat Completions content/parsed,
// and the legacy `output[0].content[0].text` shape) before falling back to a
// JSON dump of the entire envelope.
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
	if s, ok := getPath(response, []any{"output", 0, "content", 0, "text"}).(string); ok {
		return s
	}
	b, _ := json.Marshal(response)
	return string(b)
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
