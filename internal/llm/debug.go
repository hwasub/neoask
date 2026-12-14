package llm

import "time"

type RequestPhase uint8

const (
	ProposalRequest RequestPhase = iota
	AnswerRequest
	ReviewRequest
)

type RetryReason uint8

const (
	InitialRequest RetryReason = iota
	TransientRetry
	SchemaRetry
	ProviderFallback
)

// DebugEvent deliberately excludes strings, even when disclosure of a secret was approved.
type DebugEvent struct {
	Phase      RequestPhase
	Retry      RetryReason
	HTTPStatus int
	Elapsed    time.Duration
	Tokens     *int64
}

type DebugLogger func(event DebugEvent)
