package safety

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func intPtr(i int) *int { return &i }

func TestParseTirithResult_P1_AllowJSON(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   `{"verdict":"allow","findings":[]}`,
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictAllow, r.Verdict)
	require.Equal(t, "tirith", r.Source)
}

func TestParseTirithResult_P2_ArrayShapeWithHighSeverity(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   `[{"ruleId":"x","severity":"high","title":"y","message":"z"}]`,
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictBlock, r.Verdict)
	require.Equal(t, "tirith", r.Source)
	require.Len(t, r.Findings, 1)
	require.Equal(t, "x", r.Findings[0].RuleID)
}

func TestParseTirithResult_P3_NestedResultObject(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   `{"result":{"verdict":"warn","findings":[]}}`,
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictWarn, r.Verdict)
}

func TestParseTirithResult_P4_JSONUnsupported(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stderr:   "unknown option --format",
		ExitCode: intPtr(2),
	})
	require.Equal(t, VerdictError, r.Verdict)
	require.Len(t, r.Findings, 1)
	require.Equal(t, "tirith_json_unsupported", r.Findings[0].RuleID)
}

func TestParseTirithResult_P5_TimedOut(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{TimedOut: true})
	require.Equal(t, VerdictError, r.Verdict)
	require.Len(t, r.Findings, 1)
	require.Equal(t, "tirith_timeout", r.Findings[0].RuleID)
}

func TestParseTirithResult_P6_TextWarningExit0(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   "warning: be careful",
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictWarn, r.Verdict)
}

func TestParseTirithResult_P7_TextBlockedExit1(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   "blocked: nope",
		ExitCode: intPtr(1),
	})
	require.Equal(t, VerdictBlock, r.Verdict)
}

func TestParseTirithResult_P8_EmptyStdoutExit0(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{ExitCode: intPtr(0)})
	require.Equal(t, VerdictAllow, r.Verdict)
}

func TestParseTirithResult_P9_EmptyStdoutExit1(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{ExitCode: intPtr(1)})
	require.Equal(t, VerdictBlock, r.Verdict)
	require.Equal(t, "tirith_block", r.Findings[0].RuleID)
}

func TestParseTirithResult_P10_MalformedJSONFallsBackToText(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   "{not valid json",
		ExitCode: intPtr(0),
	})
	// '{' prefix is JSON-ish but parsing fails; should fall through to text
	// heuristics. No warn/block keywords → exit 0 → allow.
	require.Equal(t, VerdictAllow, r.Verdict)

	rWarn := ParseTirithResult(TirithProcessResult{
		Stdout:   "{warning oh no",
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictWarn, rWarn.Verdict)

	rBlock := ParseTirithResult(TirithProcessResult{
		Stdout:   "{blocked oh no",
		ExitCode: intPtr(1),
	})
	require.Equal(t, VerdictBlock, rBlock.Verdict)
}

func TestParseTirithResult_P11_VerdictSynonyms(t *testing.T) {
	cases := []struct {
		raw  string
		want SafetyVerdict
	}{
		{"clean", VerdictAllow},
		{"safe", VerdictAllow},
		{"caution", VerdictWarn},
		{"failed", VerdictBlock},
		{"unsupported", VerdictError},
	}
	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			r := ParseTirithResult(TirithProcessResult{
				Stdout:   `{"verdict":"` + c.raw + `","findings":[]}`,
				ExitCode: intPtr(0),
			})
			require.Equal(t, c.want, r.Verdict)
		})
	}
}

func TestParseTirithResult_BooleanBlockedField(t *testing.T) {
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   `{"blocked":true,"findings":[]}`,
		ExitCode: intPtr(1),
	})
	require.Equal(t, VerdictBlock, r.Verdict)

	r2 := ParseTirithResult(TirithProcessResult{
		Stdout:   `{"blocked":false,"findings":[]}`,
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictAllow, r2.Verdict)
}

func TestParseTirithResult_FindingsNormalization(t *testing.T) {
	// Missing fields, alternative names, missing severity → defaults applied.
	r := ParseTirithResult(TirithProcessResult{
		Stdout:   `{"verdict":"warn","issues":[{"rule_id":"a","description":"d"}]}`,
		ExitCode: intPtr(0),
	})
	require.Equal(t, VerdictWarn, r.Verdict)
	require.Len(t, r.Findings, 1)
	require.Equal(t, "a", r.Findings[0].RuleID)
	require.Equal(t, SeverityMedium, r.Findings[0].Severity)
	require.Equal(t, "d", r.Findings[0].Message)
}
