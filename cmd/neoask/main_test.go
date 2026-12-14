package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	apperrors "github.com/hwasub/neoask/internal/errors"
)

func TestReportFailurePreservesReportedExitWithoutRepeatingOutput(t *testing.T) {
	var stderr strings.Builder
	err := fmt.Errorf("command: %w", apperrors.ReportedExit(42))
	assert.Equal(t, 42, reportFailure(&stderr, err))
	assert.Empty(t, stderr.String())
}

func TestReportFailureRedactsProviderErrors(t *testing.T) {
	var stderr strings.Builder
	const secret = "sk-testfixtureabcdefgh"
	err := apperrors.LLM("llm.error.request_failed", secret)
	assert.Equal(t, 1, reportFailure(&stderr, err))
	assert.NotContains(t, stderr.String(), secret)
	assert.Contains(t, stderr.String(), "neoask doctor")
}
