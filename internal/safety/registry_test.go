package safety

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type scriptedEngine struct {
	result SafetyCheckResult
}

func (s *scriptedEngine) Name() string { return "scripted" }
func (s *scriptedEngine) IsAvailable(_ context.Context) (bool, error) {
	return true, nil
}
func (s *scriptedEngine) CheckCommand(_ context.Context, _ string) (SafetyCheckResult, error) {
	return s.result, nil
}

func TestCreateSafetyEngine_DefaultsToNative(t *testing.T) {
	engine := CreateSafetyEngine(SafetyRegistryOptions{})
	require.Equal(t, "native", engine.Name())
}

func TestCreateSafetyEngine_UsesInjectedEngine(t *testing.T) {
	injected := &scriptedEngine{result: SafetyCheckResult{Verdict: VerdictAllow, Source: "scripted"}}
	engine := CreateSafetyEngine(SafetyRegistryOptions{Engine: injected})
	require.Same(t, injected, engine)
}
