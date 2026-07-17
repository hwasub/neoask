package classifier

import (
	"context"

	"github.com/hwasub/neoask/internal/safety"
)

type Engine struct {
	native   safety.SafetyEngine
	reviewer LLMReviewer
}

func NewEngine(native safety.SafetyEngine, reviewer LLMReviewer) *Engine {
	return &Engine{native: native, reviewer: reviewer}
}

func (e *Engine) ClassifyCommand(ctx context.Context, input ReviewInput) Result {
	actionKey := ActionKey(input)
	nativeResult, nativeErr := e.native.CheckCommand(ctx, input.Action.Command)
	assessment, llmErr := e.reviewer.ReviewCommand(ctx, input)

	if nativeResult.Source == "" {
		nativeResult.Source = e.native.Name()
	}
	if nativeErr != nil {
		nativeResult.Verdict = safety.VerdictError
	}

	var assessmentPtr *Assessment
	if llmErr == nil {
		assessmentPtr = &assessment
	}
	result := Combine(nativeResult, assessmentPtr, llmErr, actionKey)
	if nativeErr != nil {
		result.NativeError = nativeErr.Error()
	}
	return result
}
