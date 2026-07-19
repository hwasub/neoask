package screens

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/require"
)

// TUI4: hotkey "1" selects first option.
func TestChoicePromptHotkeySelectsFirst(t *testing.T) {
	t.Parallel()
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
		{Label: "Cancel", Value: "cancel", Hotkey: "q"},
	}
	model := NewChoiceModel("HEADER", "title", choices)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 30))

	tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final, ok := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, ok)
	require.False(t, final.Cancelled())
	require.Equal(t, 0, final.SelectedIndex())
}

// TUI5: arrow keys + enter.
func TestChoicePromptArrowKeysAndEnter(t *testing.T) {
	t.Parallel()
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
		{Label: "Cancel", Value: "cancel", Hotkey: "q"},
	}
	model := NewChoiceModel("", "title", choices)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 30))

	tm.Send(tea.KeyMsg{Type: tea.KeyDown})
	tm.Send(tea.KeyMsg{Type: tea.KeyDown})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final, ok := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, ok)
	require.False(t, final.Cancelled())
	require.Equal(t, 2, final.SelectedIndex())
}

// Esc cancels the prompt.
func TestChoicePromptEscCancels(t *testing.T) {
	t.Parallel()
	choices := []Choice{{Label: "A", Value: "a"}, {Label: "B", Value: "b"}}
	model := NewChoiceModel("", "title", choices)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, final.Cancelled())
}

func TestChoicePromptTogglesDetailsWithoutSelecting(t *testing.T) {
	t.Parallel()
	model := NewChoiceModel("", "Next action", []Choice{{Label: "Run", Value: "run", Hotkey: "r"}}).WithDetails("DETAIL CONTENT")
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, final.DetailsVisible())
	require.True(t, final.Cancelled())
	require.Contains(t, final.View(), "DETAIL CONTENT")
}

// View renders all choice labels and hotkeys.
func TestChoicePromptViewRendersChoices(t *testing.T) {
	t.Parallel()
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r", Hint: "Recommended"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
	}
	v := NewChoiceModel("HDR", "Run this command?", choices).View()
	require.Contains(t, v, "Run this command?")
	require.Contains(t, v, "Run")
	require.Contains(t, v, "Edit")
	require.Contains(t, v, "[r]")
	require.Contains(t, v, "[e]")
	require.Contains(t, v, "Recommended")
	require.True(t, strings.Contains(v, "HDR"))
}

func TestChoicePromptUsesConfiguredDefaultCursor(t *testing.T) {
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
		{Label: "Safer", Value: "safer", Hotkey: "s", Hint: "Recommended"},
	}
	model := NewChoiceModel("", "Next action", choices).WithCursor(2)
	require.Contains(t, model.View(), "❯ [s] Safer")

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	final := updated.(ChoiceModel)
	require.Equal(t, 2, final.SelectedIndex())
}

func TestChoicePromptMouseClickSelectsRow(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run"},
		{Label: "Edit", Value: "edit"},
		{Label: "Cancel", Value: "cancel"},
	})
	updated, cmd := model.Update(tea.MouseMsg{X: 4, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	final := updated.(ChoiceModel)

	require.Equal(t, 1, final.SelectedIndex())
	require.NotNil(t, cmd)
}
