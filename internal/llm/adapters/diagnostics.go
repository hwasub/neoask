package adapters

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
)

type retryKey struct{}

func dispatchModelRequest[T any](
	req *http.Request,
	client *http.Client,
	cfg config.ModelConfig,
	debug llm.DebugLogger,
	toolName string,
	decode func(*http.Response, *llm.DebugEvent) (T, error),
) (T, error) {
	var zero T
	var event llm.DebugEvent
	event.Retry, _ = req.Context().Value(retryKey{}).(llm.RetryReason)
	if event.Retry != llm.InitialRequest {
		llm.NotifyRetry(req.Context(), event.Retry)
	}
	if debug != nil {
		switch toolName {
		case classifyCommandTool:
			event.Phase = llm.ReviewRequest
		case answerResponseTool:
			event.Phase = llm.AnswerRequest
		}
		start := time.Now()
		defer func() {
			event.Elapsed = time.Since(start)
			debug(event)
		}()
	}

	resp, err := client.Do(req)
	if err != nil {
		return zero, transportError(cfg, err)
	}
	defer resp.Body.Close()
	event.HTTPStatus = resp.StatusCode
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return zero, httpLLMError(string(cfg.Provider), cfg.Model, resp.StatusCode, string(body))
	}
	value, err := decode(resp, &event)
	if err != nil {
		if requestTimedOut(err) {
			return zero, transportError(cfg, err)
		}
		return zero, llm.WithProviderModel(llm.NewLLMError("diagnostics.invalid_response"), string(cfg.Provider), cfg.Model).WithCause(err)
	}
	// The connection is only reused for the next request, usually the review,
	// once this response has been read to the end.
	_, _ = io.CopyN(io.Discard, resp.Body, 4<<10)
	return value, nil
}

func requestTimedOut(err error) bool {
	var timed interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timed) && timed.Timeout())
}

func transportError(cfg config.ModelConfig, err error) error {
	reason := "diagnostics.transport"
	if requestTimedOut(err) || matchTimeout.MatchString(err.Error()) {
		reason = "diagnostics.timeout"
	}
	return llm.WithProviderModel(llm.NewLLMError("llm.error.request_failed", i18n.T(reason)), string(cfg.Provider), cfg.Model).WithCause(err)
}

func reportedTokens(usage any) *int64 {
	fields, _ := usage.(map[string]any)
	count := func(key string) (int64, bool) {
		value, ok := fields[key].(float64)
		if !ok || value < 0 || value > 1<<53 || math.Trunc(value) != value {
			return 0, false
		}
		return int64(value), true
	}
	if total, ok := count("total_tokens"); ok {
		return &total
	}
	for _, keys := range [][2]string{{"input_tokens", "output_tokens"}, {"prompt_tokens", "completion_tokens"}} {
		in, hasIn := count(keys[0])
		out, hasOut := count(keys[1])
		if hasIn && hasOut {
			total := in + out
			return &total
		}
	}
	return nil
}
