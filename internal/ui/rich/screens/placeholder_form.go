package screens

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/ui/rich/theme"
)

// PlaceholderField describes one entry in the placeholder form.
type PlaceholderField struct {
	Name        string
	Description string
	Default     string
}

// PlaceholderFormModel is the multi-input form for collecting placeholder
// values.
type PlaceholderFormModel struct {
	header    string
	fields    []PlaceholderField
	inputs    []textinput.Model
	focused   int
	showError bool
	cancel    bool
	back      bool
	submitted bool
	width     int
	height    int
}

// NewPlaceholderFormModel constructs a model with a textinput per field.
func NewPlaceholderFormModel(header string, fields []PlaceholderField) PlaceholderFormModel {
	inputs := make([]textinput.Model, len(fields))
	for i, f := range fields {
		ti := newInput(1024)
		ti.SetValue(f.Default)
		if i == 0 {
			ti.Focus()
		}
		inputs[i] = ti
	}
	return PlaceholderFormModel{header: header, fields: fields, inputs: inputs}
}

func (m PlaceholderFormModel) Back() bool { return m.back }

func (m PlaceholderFormModel) Init() tea.Cmd { return nil }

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
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		for i := range m.inputs {
			fitInput(&m.inputs[i], m.width-2*inputBoxInset)
		}
		return m, nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "ctrl+c", "esc":
			m.back = k.String() == "esc"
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

// inputBoxInset is the border plus padding on each side of a value.
const inputBoxInset = 2

func (m PlaceholderFormModel) View() tea.View {
	inputRow := 0
	fieldStart := 0
	parts := []string{}
	if m.header != "" {
		parts = append(parts, m.header)
	}
	parts = append(parts,
		lipgloss.NewStyle().Foreground(theme.Accent).Bold(true).Render(wrap(i18n.T("ui.rich.placeholder_form.heading"), m.width)),
	)
	for i, f := range m.fields {
		isFocused := i == m.focused
		nameStyle := lipgloss.NewStyle().Bold(true)
		if isFocused {
			nameStyle = nameStyle.Foreground(theme.Allow)
		} else {
			nameStyle = nameStyle.Foreground(theme.Accent)
		}
		desc := f.Description
		header := nameStyle.Render("<" + f.Name + ">")
		if desc != "" {
			header = wrap(header+"  "+lipgloss.NewStyle().Foreground(theme.Muted).Render(desc), m.width)
		}
		borderColor := theme.Muted
		if isFocused {
			borderColor = theme.Allow
		}
		valueEmpty := len(stringTrim(m.inputs[i].Value())) == 0
		if m.showError && valueEmpty {
			borderColor = theme.Block
		}
		box := lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(borderColor).
			Padding(0, 1).
			Render(m.inputs[i].View())
		parts = append(parts, "", header)
		if isFocused {
			inputRow = lipgloss.Height(strings.Join(parts, "\n")) + 1
			fieldStart = inputRow - 1 - lipgloss.Height(header)
		}
		parts = append(parts, box)
	}
	lines := linesOf(strings.Join(parts, "\n"))
	limit := availableRows(m.height, false)
	var tail []string
	if m.showError {
		tail = linesOf(lipgloss.NewStyle().Foreground(theme.Block).Render(wrap(i18n.T("ui.rich.placeholder_form.error_required"), m.width)))
		tail = tail[:min(len(tail), max(0, limit-4))]
	}
	footer := lipgloss.NewStyle().Foreground(theme.Allow).Render(i18n.T("ui.rich.placeholder_form.next_or_submit")) +
		lipgloss.NewStyle().Foreground(theme.Muted).Render("  "+i18n.T("ui.rich.placeholder_form.help_keys"))
	hints := linesOf(wrap(footer, m.width))
	if len(tail)+len(hints)+1+inputRow-fieldStart+2 <= limit {
		tail = append(tail, "")
		tail = append(tail, hints...)
	}
	room := limit - len(tail)
	if len(lines) > room {
		start := min(max(0, fieldStart-1), len(lines)-room)
		start = max(start, inputRow+min(room, 2)-room)
		lines = lines[start : start+room]
		inputRow -= start
	}
	view := screenView(strings.Join(append(lines, tail...), "\n"), false)
	view.Cursor = inputCursor(m.inputs[m.focused], inputBoxInset, inputRow)
	return view
}
