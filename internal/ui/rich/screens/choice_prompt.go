// Package screens defines the bubbletea sub-models that back individual
// rich-UI prompts. Each screen is short-lived: a fresh tea.Program is
// started for each call to PromptIO.<method>, runs to user response, and
// terminates. This mirrors the per-prompt render/unmount pattern in
// src/ui/rich/promptPrimitives.tsx.
//
// All visible labels resolve via internal/i18n.
package screens

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sheeki03/neoask/internal/i18n"
)

// Choice is a single selectable option presented to the user.
type Choice struct {
	Label  string
	Value  string
	Hotkey string // optional single-rune hotkey; lowercase
}

// ChoiceModel is the bubbletea model for a discrete-decision prompt.
//
// The model exposes its result via the SelectedIndex / Cancelled fields after
// tea.Program.Run returns.
type ChoiceModel struct {
	header   string
	title    string
	choices  []Choice
	cursor   int
	selected int
	done     bool
	cancel   bool
	help     string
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

func (m ChoiceModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, tea.Quit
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

func (m ChoiceModel) View() string {
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	titleStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	parts = append(parts, titleStyle.Render(m.title))
	for i, c := range m.choices {
		marker := "  "
		if i == m.cursor {
			marker = "> "
		}
		var line strings.Builder
		line.WriteString(marker)
		if c.Hotkey != "" {
			tag := lipgloss.NewStyle().Foreground(lipgloss.Color("51")).Render("[" + c.Hotkey + "] ")
			line.WriteString(tag)
		}
		if i == m.cursor {
			line.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render(c.Label))
		} else {
			line.WriteString(c.Label)
		}
		parts = append(parts, line.String())
	}
	parts = append(parts, lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(m.help))
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}
