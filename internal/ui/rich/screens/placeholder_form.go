package screens

import (
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/hwasub/neoask/internal/i18n"
)

// PlaceholderField describes one entry in the placeholder form.
type PlaceholderField struct {
	Name        string
	Description string
	Default     string
}

// PlaceholderFormModel is the multi-input form for collecting placeholder
// values. Mirrors src/ui/rich/placeholderForm.tsx.
type PlaceholderFormModel struct {
	header      string
	fields      []PlaceholderField
	inputs      []textinput.Model
	focused     int
	showError   bool
	cancel      bool
	submitted   bool
}

// NewPlaceholderFormModel constructs a model with a textinput per field.
func NewPlaceholderFormModel(header string, fields []PlaceholderField) PlaceholderFormModel {
	inputs := make([]textinput.Model, len(fields))
	for i, f := range fields {
		ti := textinput.New()
		ti.SetValue(f.Default)
		ti.CharLimit = 1024
		if i == 0 {
			ti.Focus()
		}
		inputs[i] = ti
	}
	return PlaceholderFormModel{header: header, fields: fields, inputs: inputs}
}

func (m PlaceholderFormModel) Init() tea.Cmd { return textinput.Blink }

// Cancelled reports whether the user aborted the form.
func (m PlaceholderFormModel) Cancelled() bool { return m.cancel }

// Values returns the submitted values keyed by placeholder name.
func (m PlaceholderFormModel) Values() map[string]string {
	out := make(map[string]string, len(m.fields))
	for i, f := range m.fields {
		out[f.Name] = m.inputs[i].Value()
	}
	return out
}

func (m *PlaceholderFormModel) advance() {
	if m.focused < len(m.fields)-1 {
		m.inputs[m.focused].Blur()
		m.focused++
		m.inputs[m.focused].Focus()
	}
}

func (m *PlaceholderFormModel) retreat() {
	if m.focused > 0 {
		m.inputs[m.focused].Blur()
		m.focused--
		m.inputs[m.focused].Focus()
	}
}

func (m PlaceholderFormModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c", "esc":
			m.cancel = true
			return m, tea.Quit
		case "tab", "down":
			m.advance()
			return m, nil
		case "shift+tab", "up":
			m.retreat()
			return m, nil
		case "enter":
			if m.focused < len(m.fields)-1 {
				m.advance()
				return m, nil
			}
			// Final field: validate.
			missing := -1
			for i := range m.fields {
				if len(stringTrim(m.inputs[i].Value())) == 0 {
					missing = i
					break
				}
			}
			if missing >= 0 {
				m.inputs[m.focused].Blur()
				m.focused = missing
				m.inputs[m.focused].Focus()
				m.showError = true
				return m, nil
			}
			m.submitted = true
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.inputs[m.focused], cmd = m.inputs[m.focused].Update(msg)
	// Clear the error banner only once *all* fields are non-empty, not as
	// soon as the focused field has any text. The previous behaviour cleared
	// the banner the moment a single character was typed, hiding the fact
	// that other required fields were still empty until the user hit Enter
	// again on the last field.
	if m.showError && m.allFieldsFilled() {
		m.showError = false
	}
	return m, cmd
}

// allFieldsFilled reports whether every input has a non-empty trimmed value.
// Used by Update to decide when an "All values are required" banner can be
// safely retracted.
func (m PlaceholderFormModel) allFieldsFilled() bool {
	for i := range m.fields {
		if len(stringTrim(m.inputs[i].Value())) == 0 {
			return false
		}
	}
	return true
}

func (m PlaceholderFormModel) View() string {
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	parts = append(parts,
		lipgloss.NewStyle().Foreground(lipgloss.Color("51")).Bold(true).Render(i18n.T("ui.rich.placeholder_form.heading")),
	)
	for i, f := range m.fields {
		isFocused := i == m.focused
		nameStyle := lipgloss.NewStyle().Bold(true)
		if isFocused {
			nameStyle = nameStyle.Foreground(lipgloss.Color("46"))
		} else {
			nameStyle = nameStyle.Foreground(lipgloss.Color("51"))
		}
		desc := f.Description
		header := nameStyle.Render("<"+f.Name+">")
		if desc != "" {
			header += "  " + lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(desc)
		}
		borderColor := lipgloss.Color("245")
		if isFocused {
			borderColor = lipgloss.Color("46")
		}
		valueEmpty := len(stringTrim(m.inputs[i].Value())) == 0
		if m.showError && valueEmpty {
			borderColor = lipgloss.Color("196")
		}
		box := lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(borderColor).
			Padding(0, 1).
			Render(m.inputs[i].View())
		parts = append(parts, "", header, box)
	}
	if m.showError {
		parts = append(parts, lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Render(i18n.T("ui.rich.placeholder_form.error_required")))
	}
	footer := lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render(i18n.T("ui.rich.placeholder_form.next_or_submit")) +
		lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render("  "+i18n.T("ui.rich.placeholder_form.help_keys"))
	parts = append(parts, "", footer)
	return lipgloss.JoinVertical(lipgloss.Left, parts...) + "\n"
}
