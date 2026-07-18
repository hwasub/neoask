package plain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/safety"
)

// The rich and plain renderers must present the same one-line verdict
// headline; both resolve ui.shared.verdict.headline.<verdict>.
func TestRenderClassificationUsesSharedVerdictHeadlines(t *testing.T) {
	cases := []struct {
		verdict classifier.Verdict
		native  safety.SafetyVerdict
	}{
		{classifier.VerdictAllow, safety.VerdictAllow},
		{classifier.VerdictWarn, safety.VerdictWarn},
		{classifier.VerdictBlock, safety.VerdictBlock},
		{classifier.VerdictError, safety.VerdictError},
	}
	for _, tc := range cases {
		result := classifier.Result{
			Verdict: tc.verdict,
			Native:  safety.SafetyCheckResult{Verdict: tc.native, Source: "native"},
		}
		out := RenderClassification(result)
		headline := i18n.T("ui.shared.verdict.headline." + string(tc.verdict))
		assert.NotEqual(t, "ui.shared.verdict.headline."+string(tc.verdict), headline)
		assert.Contains(t, out, headline, "verdict %s", tc.verdict)
		assert.Contains(t, out, i18n.T("ui.plain.section.safety"))
	}
}

func TestRenderClassificationFrames(t *testing.T) {
	warn := classifier.Result{Verdict: classifier.VerdictWarn, Native: safety.SafetyCheckResult{Verdict: safety.VerdictWarn}}
	require.Contains(t, RenderClassification(warn), i18n.T("ui.shared.verdict.frame.warn"))

	block := classifier.Result{Verdict: classifier.VerdictBlock, Native: safety.SafetyCheckResult{Verdict: safety.VerdictBlock}}
	out := RenderClassification(block)
	require.Contains(t, out, i18n.T("ui.shared.verdict.frame.block"))
	require.Contains(t, out, i18n.T("ui.plain.safety.block_notice"))
}
