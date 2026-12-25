package screens

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

func screenView(content string, mouse bool) tea.View {
	if !mouse {
		content += "\n"
	}
	view := tea.NewView(content)
	// Mouse coordinates only map to the model's rows on the alternate screen.
	if mouse {
		view.AltScreen = true
		view.MouseMode = tea.MouseModeAllMotion
	}
	return view
}

// newInput uses the terminal's own cursor: input methods draw the syllable
// being composed there, which a drawn cursor would leave in another row.
func newInput(limit int) textinput.Model {
	input := textinput.New()
	input.Prompt = ""
	input.CharLimit = limit
	input.SetVirtualCursor(false)
	styles := textinput.DefaultDarkStyles()
	styles.Focused.Text = lipgloss.NewStyle()
	styles.Blurred.Text = lipgloss.NewStyle()
	styles.Cursor.Color = nil
	input.SetStyles(styles)
	return input
}

func inputCursor(input textinput.Model, x, y int) *tea.Cursor {
	cursor := input.Cursor()
	if cursor != nil {
		cursor.X += x
		cursor.Y += y
	}
	return cursor
}

// fitInput leaves one spare column so the cursor can sit after the last cell.
func fitInput(input *textinput.Model, width int) {
	if width > 0 {
		input.SetWidth(max(1, width-1))
		// The visible window is only recalculated when the cursor moves.
		input.SetCursor(input.Position())
	}
}

func wrap(text string, width int) string {
	if width <= 0 {
		return text
	}
	return ansi.Wrap(text, width, "")
}

// hanging wraps text next to a prefix and indents the following rows to it.
func hanging(prefix, text string, width int) string {
	indent := lipgloss.Width(prefix)
	if width > 0 {
		text = wrap(text, max(1, width-indent))
	}
	return prefix + strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", indent))
}

// Inline prompts leave a row for the next shell output. AltScreen starts at (0,0).
func availableRows(height int, mouse bool) int {
	if height <= 0 {
		return 1 << 30
	}
	if !mouse {
		height--
	}
	return max(1, height)
}

func linesOf(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

type viewport struct {
	lines              []string
	page, last, pinned int
}

func scrollRows(lines []string, pinned, limit, offset, width int, mouse bool) viewport {
	if len(lines) <= limit {
		return viewport{lines: lines}
	}
	if limit <= 0 {
		return viewport{}
	}
	pinned = min(pinned, max(0, limit-2))
	page := max(1, limit-pinned-1)
	last := len(lines) - pinned - page
	start := pinned + min(max(0, offset), last)
	visible := append(lines[:pinned:pinned], lines[start:start+page]...)
	if len(visible) < limit {
		key := "ui.rich.scroll.position"
		if !mouse {
			key = "ui.rich.scroll.keyboard"
		}
		hint := i18n.T(key, start+1-pinned, start+page-pinned, len(lines)-pinned)
		if width > 0 {
			hint = ansi.Truncate(hint, width, "…")
		}
		visible = append(visible, lipgloss.NewStyle().Foreground(theme.Muted).Render(hint))
	}
	return viewport{lines: visible, page: page, last: last, pinned: pinned}
}

func (v viewport) move(offset, delta int) int {
	return min(max(0, offset+delta), v.last)
}
