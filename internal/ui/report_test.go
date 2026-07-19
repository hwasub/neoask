package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
)

func sampleSections() []Section {
	return []Section{
		{Title: "First", Checks: []Check{
			{Status: CheckOK, Label: "Version", Detail: "1.0.0"},
			{Status: CheckFail, Label: "API key", Detail: "missing", Hint: "Next: set it."},
		}},
		{Title: "Second", Checks: []Check{
			{Status: CheckWarn, Label: "Config", Detail: "defaults"},
			{Status: CheckSkip, Label: "Probe", Detail: "--offline"},
		}},
	}
}

func TestRenderReportUnstyledUsesBadgesAndNoANSI(t *testing.T) {
	out := RenderReport(sampleSections(), false)
	assert.Contains(t, out, "[OK]")
	assert.Contains(t, out, "[FAIL]")
	assert.Contains(t, out, "[WARN]")
	assert.Contains(t, out, "[SKIP]")
	assert.NotContains(t, out, "\x1b[")
	assert.Contains(t, out, "      Next: set it.")
	assert.Contains(t, out, "1 ok · 1 warn · 1 failed · 1 skipped")
}

func TestRenderReportStyledUsesGlyphs(t *testing.T) {
	out := RenderReport(sampleSections(), true)
	assert.Contains(t, out, "●")
	assert.Contains(t, out, "■")
	assert.Contains(t, out, "▲")
	assert.Contains(t, out, "○")
	assert.NotContains(t, out, "[OK]")
}

func TestRenderReportAlignsLabelsWithinSection(t *testing.T) {
	out := RenderReport([]Section{{Title: "S", Checks: []Check{
		{Status: CheckOK, Label: "A", Detail: "x"},
		{Status: CheckOK, Label: "Longer label", Detail: "y"},
	}}}, false)
	var xCol, yCol int
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "x"); i >= 0 && strings.Contains(line, "[OK]") && strings.Contains(line, " A") {
			xCol = i
		}
		if i := strings.Index(line, "y"); i >= 0 && strings.Contains(line, "Longer label") {
			yCol = i
		}
	}
	assert.NotZero(t, xCol)
	assert.Equal(t, xCol, yCol, "details must start in the same column")
}

func TestReportHasFailure(t *testing.T) {
	assert.True(t, ReportHasFailure(sampleSections()))
	assert.False(t, ReportHasFailure([]Section{{Title: "S", Checks: []Check{{Status: CheckOK, Label: "A"}}}}))
	assert.False(t, ReportHasFailure([]Section{{Title: "S", Checks: []Check{{Status: CheckWarn, Label: "A"}}}}))
}

func TestRenderReportAlignsCJKLabelCells(t *testing.T) {
	out := RenderReport([]Section{{Title: "환경", Checks: []Check{
		{Status: CheckOK, Label: "버전", Detail: "1.0"},
		{Status: CheckOK, Label: "플랫폼 종류", Detail: "darwin"},
	}}}, false)
	lines := strings.Split(out, "\n")
	var columns []int
	for _, line := range lines {
		for _, detail := range []string{"1.0", "darwin"} {
			if index := strings.Index(line, detail); index >= 0 {
				columns = append(columns, lipgloss.Width(line[:index]))
			}
		}
	}
	assert.Equal(t, []int{22, 22}, columns)
}
