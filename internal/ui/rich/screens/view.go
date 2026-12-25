package screens

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func screenView(content string, mouse bool) tea.View {
	view := tea.NewView(content + "\n")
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
