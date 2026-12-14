package plain

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func TestRenderProposalContainsCommandAndExplanation(t *testing.T) {
	p := &llm.CommandProposal{
		Intent:        "list files",
		Command:       "ls -la",
		ExecutionMode: "argv",
		Explanation:   "shows files",
	}
	r := classificationResult(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "stub"})
	out := RenderProposal(p, r, nil, nil)
	assert.Contains(t, out, "ls -la")
	assert.Contains(t, out, "shows files")
	assert.Contains(t, out, i18n.T("ui.plain.section.command"))
	assert.Contains(t, out, i18n.T("ui.plain.section.why"))
	assert.Contains(t, out, i18n.T("ui.plain.safety.verdict.allow"))
}

// UI3: warn classification verdict snapshot.
func TestUI3WarnVerdict(t *testing.T) {
	p := &llm.CommandProposal{Intent: "warn", Command: "rm x", ExecutionMode: "argv", Explanation: "warn case"}
	r := classificationResult(classifier.VerdictWarn, safety.SafetyCheckResult{Verdict: safety.VerdictWarn, Source: "stub", Findings: []safety.SafetyFinding{{
		RuleID: "x", Severity: safety.SeverityMedium, Title: "T", Message: "M",
	}}})
	out := RenderProposal(p, r, nil, nil)
	assert.Contains(t, out, i18n.T("ui.plain.safety.verdict.warn"))
	assert.Contains(t, out, "1 finding")
	assert.Contains(t, out, "[MEDIUM]")
	assert.Contains(t, out, "x - T")
}

// UI4: block classification verdict snapshot includes notice and verdict.
func TestUI4BlockVerdict(t *testing.T) {
	p := &llm.CommandProposal{Intent: "block", Command: "rm -rf /", ExecutionMode: "shell", Explanation: "block case"}
	r := classificationResult(classifier.VerdictBlock, safety.SafetyCheckResult{Verdict: safety.VerdictBlock, Source: "stub", Findings: []safety.SafetyFinding{{
		RuleID: "rm_rf_root", Severity: safety.SeverityCritical, Title: "T", Message: "M",
	}}})
	out := RenderProposal(p, r, nil, nil)
	assert.Contains(t, out, i18n.T("ui.plain.safety.verdict.block"))
	assert.Contains(t, out, i18n.T("ui.plain.safety.block_notice"))
}

func classificationResult(verdict classifier.Verdict, native safety.SafetyCheckResult) *classifier.Result {
	return &classifier.Result{
		Verdict: verdict,
		Native:  native,
		LLM: &classifier.Assessment{
			RiskLevel: classifier.RiskLow, Authorization: classifier.AuthorizationMedium,
			Outcome: classifier.OutcomeAllow, Rationale: "read-only command",
		},
		ActionKey: "test", PolicyVersion: classifier.PolicyVersion,
	}
}

// UI1: every visible string in plain UI source comes from the i18n bundle.
//
// We grep for known English UI strings in non-test plain Go source and assert
// they only appear inside i18n.T(...) calls.
func TestUI1NoInlineEnglishLabelsInPlainPackage(t *testing.T) {
	// Plain UI source files (non-test).
	pkgDir := plainPkgDir(t)
	bannedSubstrings := []string{
		"Run this command",
		"Edit command:",
		"Cancel",
		"Run alternative",
	}
	files := goSourceFiles(t, pkgDir)
	pattern := regexp.MustCompile(`i18n\.T\(`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		text := string(data)
		for _, banned := range bannedSubstrings {
			if !strings.Contains(text, banned) {
				continue
			}
			// If banned text appears, it must be inside an i18n key string —
			// crude check: the same line should contain `i18n.T(` OR the
			// banned text must be inside a quoted string that's the argument
			// to i18n.T (we can't fully parse, so be lenient and require the
			// containing line to look like an i18n call).
			lines := strings.Split(text, "\n")
			for _, line := range lines {
				if strings.Contains(line, banned) && !pattern.MatchString(line) && !strings.Contains(line, "value:") {
					t.Logf("file %s contains likely inline string: %q", file, line)
					t.Fail()
				}
			}
		}
	}
}

func plainPkgDir(t *testing.T) string {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Dir(file)
}

func goSourceFiles(t *testing.T, dir string) []string {
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".go") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// UI2: non-TTY fallback — RenderProposal works without any TTY context.
func TestUI2RenderWithoutTTY(t *testing.T) {
	p := &llm.CommandProposal{Intent: "i", Command: "ls", ExecutionMode: "argv", Explanation: "ex"}
	out := RenderProposal(p, nil, nil, nil)
	// pending safety should appear when result is nil.
	assert.Contains(t, out, i18n.T("ui.plain.proposal.pending_label"))
	assert.Contains(t, out, i18n.T("ui.plain.proposal.analyzing_message"))
}

func TestRenderAnswerFormatsCitationsAndWarnings(t *testing.T) {
	a := &llm.AnswerResponse{
		Intent: "i", Answer: "the answer",
		Citations: []string{"src1", "src2"},
		Warnings:  []string{"w1"},
	}
	out := RenderAnswer(a, nil)
	assert.Contains(t, out, "the answer")
	assert.Contains(t, out, "src1")
	assert.Contains(t, out, "w1")
	assert.Contains(t, out, i18n.T("ui.plain.section.citations"))
	assert.Contains(t, out, i18n.T("ui.plain.section.warnings"))
}

func TestAnswerShowsTruncatedInputAlongsideModelSummary(t *testing.T) {
	summary := "Log excerpt"
	output := RenderAnswer(&llm.AnswerResponse{InputSummary: &summary}, &llm.StdinContext{Present: true, Truncated: true, Bytes: 65536})
	assert.Contains(t, output, summary)
	assert.Contains(t, output, i18n.T("ui.plain.proposal.stdin_truncated_suffix"))
}
