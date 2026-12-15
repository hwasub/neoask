package llm

import (
	"context"
	"time"
)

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

type retryObserverKey struct{}

func WithRetryObserver(ctx context.Context, notify func(RetryReason)) context.Context {
	return context.WithValue(ctx, retryObserverKey{}, notify)
}

func NotifyRetry(ctx context.Context, reason RetryReason) {
	if notify, ok := ctx.Value(retryObserverKey{}).(func(RetryReason)); ok {
		notify(reason)
	}
}
