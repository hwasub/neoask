package errors

import (
	"errors"
	"strings"

	"github.com/hwasub/neoask/internal/i18n"
)

type Kind string

// ReportedExit carries the process status when the UI already displayed the outcome.
type ReportedExit int

func (e ReportedExit) Error() string { return i18n.T("error.exit_status", int(e)) }

const (
	KindConfig           Kind = "ConfigError"
	KindLLM              Kind = "LLMError"
	KindSchemaValidation Kind = "SchemaValidationError"
	KindSafety           Kind = "SafetyError"
	KindExecution        Kind = "ExecutionError"
	KindUserCancelled    Kind = "UserCancelledError"
	KindUsage            Kind = "UsageError"
)

type Error struct {
	kind     Kind
	msgKey   string
	msgArgs  []any
	cause    error
	provider string
	model    string
}

type Option func(*Error)

func WithCause(err error) Option          { return func(e *Error) { e.cause = err } }
func WithProvider(provider string) Option { return func(e *Error) { e.provider = provider } }
func WithModel(model string) Option       { return func(e *Error) { e.model = model } }

func New(kind Kind, msgKey string, args []any, opts ...Option) *Error {
	e := &Error{kind: kind, msgKey: msgKey, msgArgs: args}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

func Config(msgKey string, args ...any) *Error {
	return New(KindConfig, msgKey, args)
}

func LLM(msgKey string, args ...any) *Error {
	return New(KindLLM, msgKey, args)
}

func Schema(msgKey string, args ...any) *Error {
	return New(KindSchemaValidation, msgKey, args)
}

func Safety(msgKey string, args ...any) *Error {
	return New(KindSafety, msgKey, args)
}

func Execution(msgKey string, args ...any) *Error {
	return New(KindExecution, msgKey, args)
}

func UserCancelled(msgKey string, args ...any) *Error {
	if msgKey == "" {
		msgKey = "error.user_cancelled.default"
	}
	return New(KindUserCancelled, msgKey, args)
}

func IsUserCancelled(err error) bool {
	var ne *Error
	return errors.As(err, &ne) && ne.kind == KindUserCancelled
}

// Brief returns a single-line summary suitable for nesting inside another
// user-facing Reason field, avoiding duplicated multi-line Reason frames.
func Brief(err error) string {
	if err == nil {
		return ""
	}
	var ne *Error
	if errors.As(err, &ne) {
		msg := ne.message()
		if i := strings.Index(msg, "\n"); i >= 0 {
			return strings.TrimSpace(msg[:i])
		}
		return msg
	}
	msg := err.Error()
	if i := strings.Index(msg, "\n"); i >= 0 {
		return strings.TrimSpace(msg[:i])
	}
	return msg
}

func Usage(msgKey string, args ...any) *Error {
	return New(KindUsage, msgKey, args)
}

func (e *Error) Kind() Kind       { return e.kind }
func (e *Error) Provider() string { return e.provider }
func (e *Error) Model() string    { return e.model }
func (e *Error) Unwrap() error    { return e.cause }

func (e *Error) Error() string {
	return e.message()
}

func (e *Error) message() string {
	if e.msgKey == "" {
		if e.cause != nil {
			return e.cause.Error()
		}
		return string(e.kind)
	}
	return i18n.T(e.msgKey, e.msgArgs...)
}

func (e *Error) WithCause(err error) *Error   { e.cause = err; return e }
func (e *Error) WithProvider(p string) *Error { e.provider = p; return e }
func (e *Error) WithModel(m string) *Error    { e.model = m; return e }

func FormatUserFacing(err error) string {
	var ne *Error
	if errors.As(err, &ne) {
		var lines []string
		lines = append(lines, ne.message())
		if ne.provider != "" {
			lines = append(lines, "", i18n.T("error.label.provider", ne.provider))
		}
		if ne.model != "" {
			lines = append(lines, i18n.T("error.label.model", ne.model))
		}
		if next := nextStepFor(ne); next != "" {
			lines = append(lines, "", next)
		}
		return strings.Join(lines, "\n")
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func nextStepFor(e *Error) string {
	if strings.HasPrefix(e.msgKey, "error.next_step.") {
		return ""
	}
	switch e.kind {
	case KindConfig:
		if strings.HasPrefix(e.msgKey, "error.config.") || e.msgKey == "llm.error.unknown_provider" {
			return i18n.T("error.next_step.config")
		}
	case KindLLM:
		switch e.msgKey {
		case "llm.error.request_failed", "error.ask.proposal_failed", "llm.error.stream_truncated":
			return i18n.T("error.next_step.connection")
		}
	case KindSchemaValidation:
		if strings.HasPrefix(e.msgKey, "error.config.") {
			return i18n.T("error.next_step.config")
		}
		return i18n.T("error.next_step.schema")
	case KindSafety:
		return i18n.T("error.next_step.safety")
	case KindExecution:
		if e.msgKey == "error.ask.execution_failed" {
			return i18n.T("error.next_step.execution")
		}
	}
	return ""
}
