// Package screens defines the bubbletea sub-models that back individual
// rich-UI prompts. Each screen is short-lived: a fresh tea.Program is
// started for each call to PromptIO.<method>, runs to user response, and
// terminates.
//
// All visible labels resolve via internal/i18n.
package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

// Choice is a single selectable option presented to the user.
type Choice struct {
	Label  string
	Value  string
	Hotkey string
	Hint   string
	Tone   string
}

// ChoiceModel is the bubbletea model for a discrete-decision prompt.
//
// The model exposes its result via the SelectedIndex / Cancelled fields after
// tea.Program.Run returns.
type ChoiceModel struct {
	header      string
	title       string
	choices     []Choice
	cursor      int
	selected    int
	done        bool
	cancel      bool
	help        string
	details     string
	showDetails bool
}

func (m ChoiceModel) WithDetails(details string) ChoiceModel {
	m.details = details
	m.help = i18n.T("ui.rich.help.choice_details")
	return m
}

func (m ChoiceModel) WithCursor(index int) ChoiceModel {
	if index >= 0 && index < len(m.choices) {
		m.cursor = index
	}
	return m
}

// NewChoiceModel builds a ChoiceModel.
//
// `header` is the pre-rendered banner string (proposal+safety pane); it is
// printed above the list. Pass "" to omit.
func NewChoiceModel(header, title string, choices []Choice) ChoiceModel {
	return ChoiceModel{
		header:  header,
		title:   title,
		choices: choices,
		help:    i18n.T("ui.rich.help.choice"),
	}
}

func (m ChoiceModel) Init() tea.Cmd { return nil }

// SelectedIndex returns the user's chosen option after Run finishes.
func (m ChoiceModel) SelectedIndex() int { return m.selected }

// Cancelled reports whether the user pressed Esc / Ctrl+C.
func (m ChoiceModel) Cancelled() bool { return m.cancel }

func (m ChoiceModel) DetailsVisible() bool { return m.showDetails }

func (m ChoiceModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, tea.Quit
	}
	if mouse, ok := msg.(tea.MouseMsg); ok {
		if mouse.Action == tea.MouseActionPress && mouse.Button == tea.MouseButtonLeft {
			if index, found := m.choiceAt(mouse.Y); found {
				m.cursor = index
				m.selected = index
				m.done = true
				return m, tea.Quit
			}
		}
		return m, nil
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch keyMsg.String() {
	case "ctrl+c", "esc":
		m.cancel = true
		m.done = true
		return m, tea.Quit
	case "up", "left", "shift+tab", "k":
		if m.cursor == 0 {
			m.cursor = len(m.choices) - 1
		} else {
			m.cursor--
		}
		return m, nil
	case "down", "right", "tab", "j":
		m.cursor = (m.cursor + 1) % len(m.choices)
		return m, nil
	case "enter":
		m.selected = m.cursor
		m.done = true
		return m, tea.Quit
	case "d":
		if m.details != "" {
			m.showDetails = !m.showDetails
			return m, nil
		}
	}
	// Hotkey jump.
	s := keyMsg.String()
	if len(s) == 1 {
		k := strings.ToLower(s)
		for i, c := range m.choices {
			if c.Hotkey != "" && c.Hotkey == k {
				m.selected = i
				m.done = true
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m ChoiceModel) choiceAt(y int) (int, bool) {
	start := 1
	if m.header != "" {
		start += lipgloss.Height(m.header)
	}
	if m.showDetails {
		start += lipgloss.Height(m.details) + 1
	}
	index := y - start
	if index < 0 || index >= len(m.choices) {
		return 0, false
	}
	return index, true
}

func (m ChoiceModel) View() string {
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	if m.showDetails {
		parts = append(parts, m.details, "")
	}
	titleStyle := lipgloss.NewStyle().Foreground(theme.White).Bold(true)
	parts = append(parts, titleStyle.Render(m.title))
	for i, c := range m.choices {
		marker := "  "
		if i == m.cursor {
			marker = "❯ "
		}
		var line strings.Builder
		line.WriteString(marker)
		if c.Hotkey != "" {
			tag := lipgloss.NewStyle().Foreground(theme.Accent).Render("[" + c.Hotkey + "] ")
			line.WriteString(tag)
		}
		if i == m.cursor {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.White).Bold(true).Render(c.Label))
		} else if c.Tone == "warn" {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.Warn).Render(c.Label))
		} else {
			line.WriteString(c.Label)
		}
		if c.Hint != "" {
			line.WriteString(lipgloss.NewStyle().Foreground(theme.Muted).Render("  " + c.Hint))
		}
		parts = append(parts, line.String())
	}
	help := m.help
	if m.showDetails {
		help = i18n.T("ui.rich.help.choice_details_hide")
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(theme.Muted).Render(help))
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}
