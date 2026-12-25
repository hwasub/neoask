package llm

import "context"

type commandObserverKey struct{}

// WithCommandObserver asks streaming adapters to report the proposed command
// as soon as it is complete, before the rest of the response has arrived. The
// text is unvalidated and may be reported again when a request is retried, so
// it may only be used to prepare work that is checked against the final
// response.
func WithCommandObserver(ctx context.Context, notify func(command string)) context.Context {
	return context.WithValue(ctx, commandObserverKey{}, notify)
}

// CommandObserver returns the observer in ctx, or nil.
func CommandObserver(ctx context.Context) func(command string) {
	notify, _ := ctx.Value(commandObserverKey{}).(func(string))
	return notify
}
