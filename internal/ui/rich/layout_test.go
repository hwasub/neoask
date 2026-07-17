package rich

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

func sampleProposal() *llm.CommandProposal {
	return &llm.CommandProposal{
		Intent:      "list files",
		Command:     "ls -la",
		Explanation: "list everything",
		Alternatives: []llm.CommandAlternative{
			{Label: "long form", Command: "ls --all -l"},
		},
	}
}

// TUI1: ProposalScreen with allow verdict, narrow term renders the
// allow-tagged safety section and the proposal label.
func TestRenderProposalAllowNarrow(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "native"})
	out := RenderProposal(80, "list files", sampleProposal(), result, nil, nil)
	require.Contains(t, out, i18n.T("ui.rich.heading.proposed_command"))
	require.Contains(t, out, "ls -la")
	require.Contains(t, out, "ALLOW")
	require.Contains(t, out, i18n.T("ui.rich.heading.classification"))
}

// TUI2: ProposalScreen with warn verdict, wide term puts proposal and
// safety side-by-side.
func TestRenderProposalWarnWide(t *testing.T) {
	result := richClassification(classifier.VerdictWarn, safety.SafetyCheckResult{
		Verdict: safety.VerdictWarn,
		Source:  "native",
		Findings: []safety.SafetyFinding{
			{RuleID: "sudo", Severity: safety.SeverityMedium, Title: "sudo", Message: "elevated"},
		},
	})
	out := RenderProposal(120, "wat", sampleProposal(), result, nil, nil)
	require.Contains(t, out, "WARN")
	require.Contains(t, out, "sudo")
}

// TUI3: ProposalScreen with block verdict surfaces the block notice.
func TestRenderProposalBlockShowsBlockNotice(t *testing.T) {
	result := richClassification(classifier.VerdictBlock, safety.SafetyCheckResult{
		Verdict: safety.VerdictBlock,
		Source:  "native",
	})
	out := RenderProposal(120, "rm -rf /", sampleProposal(), result, nil, nil)
	require.Contains(t, out, "BLOCK")
	require.Contains(t, out, i18n.T("ui.rich.label.block_notice"))
}

// TUI15: width=80 should produce a column layout (proposal pane stacked
// above the safety pane). Detect by inspecting that the proposal heading
// appears on a different line than "BLOCK"/classification verdict, with significant
// vertical space between.
func TestLayoutWidth80IsColumn(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "native"})
	out := RenderProposal(80, "x", sampleProposal(), result, nil, nil)
	lines := strings.Split(out, "\n")
	heading := lineIndexContaining(lines, i18n.T("ui.rich.heading.proposed_command"))
	verdict := lineIndexContaining(lines, "ALLOW")
	require.NotEqual(t, -1, heading)
	require.NotEqual(t, -1, verdict)
	// Column layout: classification verdict appears on a later line than the
	// proposal heading by more than the safety panel height (>= ~5 lines).
	// Practically: heading < verdict is enough; detect column by the gap.
	require.Less(t, heading, verdict)
	require.Greater(t, verdict-heading, 4)
}

// TUI16: width=120 should produce a row layout. Detect by checking that
// "ALLOW" appears on roughly the same line as "Proposed command".
func TestLayoutWidth120IsRow(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "native"})
	out := RenderProposal(120, "x", sampleProposal(), result, nil, nil)
	lines := strings.Split(out, "\n")
	heading := lineIndexContaining(lines, i18n.T("ui.rich.heading.proposed_command"))
	verdict := lineIndexContaining(lines, "ALLOW")
	require.NotEqual(t, -1, heading)
	require.NotEqual(t, -1, verdict)
	// Row layout: heading and verdict are within a few lines of each other
	// because both panes start at the top of the body.
	delta := verdict - heading
	if delta < 0 {
		delta = -delta
	}
	require.LessOrEqual(t, delta, 4)
}

func TestWideLayoutFitsInsideFrameContent(t *testing.T) {
	layout := computeProposalLayout(120)
	frameContentWidth := contentWidth(layout.frameWidth, defaultStyles.Frame)
	leftTotalWidth := layout.leftWidth + defaultStyles.Panel.GetHorizontalFrameSize()

	require.True(t, layout.horizontal)
	require.Equal(t, frameContentWidth, leftTotalWidth+2+classificationPaneWidth)
}

func TestRenderProposalStaysWithinTerminalWidth(t *testing.T) {
	proposal := sampleProposal()
	proposal.Explanation = strings.Repeat("현재 폴더를 안전하게 확인합니다. ", 8)
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{
		Verdict: safety.VerdictAllow,
		Source:  "native",
	})
	result.LLM.Rationale = strings.Repeat("This is a read-only command with no destructive side effects. ", 20)

	for _, width := range []int{80, 120, 160} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			out := RenderProposal(width, "현재 폴더의 파일목록보기", proposal, result, nil, nil)
			for _, line := range strings.Split(out, "\n") {
				require.LessOrEqual(t, lipgloss.Width(line), width)
			}
		})
	}
}

func TestRenderClassificationRationaleIsBounded(t *testing.T) {
	result := richClassification(classifier.VerdictAllow, safety.SafetyCheckResult{Verdict: safety.VerdictAllow})
	result.LLM.Rationale = strings.Repeat("long rationale ", 100)

	out := RenderProposal(120, "list files", sampleProposal(), result, nil, nil)
	require.NotContains(t, out, strings.Repeat("long rationale ", 20))
	require.Contains(t, out, "…")
}

func richClassification(verdict classifier.Verdict, native safety.SafetyCheckResult) *classifier.Result {
	return &classifier.Result{
		Verdict: verdict,
		Native:  native,
		LLM: &classifier.Assessment{
			RiskLevel: classifier.RiskLow, Authorization: classifier.AuthorizationMedium,
			Outcome: classifier.OutcomeAllow, Rationale: "read-only command",
		},
	}
}

func lineIndexContaining(lines []string, needle string) int {
	for i, l := range lines {
		if strings.Contains(l, needle) {
			return i
		}
	}
	return -1
}
