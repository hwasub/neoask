package llm

import (
	"github.com/sheeki03/neoask/internal/errors"
)

// LLMError wraps an internal/errors.Error tagged with KindLLM.
//
// Most adapters either return an *errors.Error directly (via errors.LLM(...))
// or call NewLLMError to construct one with provider/model context attached.
//
// This file exposes typed constructors so callers don't have to import
// internal/errors directly.
type LLMError = errors.Error

// NewLLMError returns a typed LLM error keyed by an i18n message key.
func NewLLMError(msgKey string, args ...any) *LLMError {
	return errors.LLM(msgKey, args...)
}

// NewSchemaError returns a typed schema-validation error keyed by an i18n key.
func NewSchemaError(msgKey string, args ...any) *LLMError {
	return errors.Schema(msgKey, args...)
}

// NewConfigError returns a typed config error (e.g., unknown provider).
func NewConfigError(msgKey string, args ...any) *LLMError {
	return errors.Config(msgKey, args...)
}

// WithProviderModel applies provider/model labels to an error returned from
// adapter code. Returns the same pointer for chaining.
func WithProviderModel(err *LLMError, provider, model string) *LLMError {
	if err == nil {
		return nil
	}
	return err.WithProvider(provider).WithModel(model)
}

// WithCause attaches an underlying cause (e.g., HTTP failure) to a typed error.
func WithCause(err *LLMError, cause error) *LLMError {
	if err == nil {
		return nil
	}
	return err.WithCause(cause)
}
