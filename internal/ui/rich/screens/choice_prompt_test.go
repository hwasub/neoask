package screens

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/require"
)

func TestChoicePromptHotkeyMovesThenEnterSelects(t *testing.T) {
	t.Parallel()
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
		{Label: "Cancel", Value: "cancel", Hotkey: "q"},
	}
	model := NewChoiceModel("HEADER", "title", choices)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(120, 30))

	tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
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

func TestChoicePromptMouseHoverMovesCursor(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run"},
		{Label: "Edit", Value: "edit"},
	})
	updated, cmd := model.Update(tea.MouseMsg{X: 4, Y: 2, Action: tea.MouseActionMotion})
	final := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.Contains(t, final.View(), "❯ Edit")
}

func TestChoicePromptRiskyMouseClickRequiresSecondClick(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run", ConfirmClick: true},
		{Label: "Cancel", Value: "cancel"},
	})
	updated, cmd := model.Update(tea.MouseMsg{X: 4, Y: 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	armed := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.Contains(t, armed.View(), "click again to continue")

	updated, cmd = armed.Update(tea.MouseMsg{X: 4, Y: 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	final := updated.(ChoiceModel)
	require.Equal(t, 0, final.SelectedIndex())
	require.NotNil(t, cmd)
}

func TestChoicePromptMouseClickTogglesDetails(t *testing.T) {
	model := NewChoiceModel("[d] Details", "Next action", []Choice{{Label: "Run", Value: "run"}}).
		WithDetails("DETAIL CONTENT")
	updated, cmd := model.Update(tea.MouseMsg{X: 2, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	final := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.True(t, final.DetailsVisible())
	require.Contains(t, final.View(), "DETAIL CONTENT")
}

func TestChoicePromptWheelScrollsLongContent(t *testing.T) {
	model := NewChoiceModel(strings.Join([]string{
		"line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7",
	}, "\n"), "Next action", []Choice{{Label: "Run", Value: "run"}})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	updated, _ = updated.(ChoiceModel).Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	final := updated.(ChoiceModel)

	require.Greater(t, final.ScrollOffset(), 0)
	require.Contains(t, final.View(), "wheel to scroll")
}

func TestChoicePromptKeyboardScrollsLongContent(t *testing.T) {
	model := NewChoiceModel(strings.Join([]string{
		"line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7",
	}, "\n"), "Next action", []Choice{{Label: "Run", Value: "run"}})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	updated, _ = updated.(ChoiceModel).Update(tea.KeyMsg{Type: tea.KeyPgDown})
	final := updated.(ChoiceModel)

	require.Greater(t, final.ScrollOffset(), 0)
	require.Contains(t, final.View(), "PgUp/PgDn")
}

func TestMouseOnlyTargetsVisibleLabelAndHotkey(t *testing.T) {
	model := NewChoiceModel("", "Next", []Choice{{Label: "실행", Hotkey: "r", Hint: "권장"}, {Label: "Edit"}}).WithCursor(1)
	for _, x := range []int{0, 1, 5, 10, 12, 74} {
		for _, action := range []tea.MouseAction{tea.MouseActionMotion, tea.MouseActionPress} {
			got, cmd := model.Update(tea.MouseMsg{X: x, Y: 1, Action: action, Button: tea.MouseButtonLeft})
			require.Nil(t, cmd)
			require.Equal(t, 1, got.(ChoiceModel).cursor)
		}
	}
	for _, x := range []int{2, 6, 9} {
		_, cmd := model.Update(tea.MouseMsg{X: x, Y: 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		require.NotNil(t, cmd)
	}
}
