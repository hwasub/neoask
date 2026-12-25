package screens

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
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

	tm.Send(tea.KeyPressMsg{Text: "r"})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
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

	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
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
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, final.Cancelled())
}

func TestChoicePromptTogglesDetailsWithoutSelecting(t *testing.T) {
	t.Parallel()
	model := NewChoiceModel("", "Next action", []Choice{{Label: "Run", Value: "run", Hotkey: "r"}}).WithDetails("DETAIL CONTENT")
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyPressMsg{Text: "d"})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ChoiceModel)
	require.True(t, final.DetailsVisible())
	require.True(t, final.Cancelled())
	require.Contains(t, viewText(final), "DETAIL CONTENT")
}

// View renders all choice labels and hotkeys.
func TestChoicePromptViewRendersChoices(t *testing.T) {
	t.Parallel()
	choices := []Choice{
		{Label: "Run", Value: "run", Hotkey: "r", Hint: "Recommended"},
		{Label: "Edit", Value: "edit", Hotkey: "e"},
	}
	v := viewText(NewChoiceModel("HDR", "Run this command?", choices))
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
	require.Contains(t, viewText(model), "❯ [s] Safer")

	updated, _ := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	final := updated.(ChoiceModel)
	require.Equal(t, 2, final.SelectedIndex())
}

func TestChoicePromptMouseClickSelectsRow(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run"},
		{Label: "Edit", Value: "edit"},
		{Label: "Cancel", Value: "cancel"},
	}).WithMouse(true)
	updated, cmd := model.Update(tea.MouseClickMsg{X: 4, Y: 2, Button: tea.MouseLeft})
	final := updated.(ChoiceModel)

	require.Equal(t, 1, final.SelectedIndex())
	require.NotNil(t, cmd)
}

func TestChoicePromptMouseHoverMovesCursor(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run"},
		{Label: "Edit", Value: "edit"},
	}).WithMouse(true)
	updated, cmd := model.Update(tea.MouseMotionMsg{X: 4, Y: 2})
	final := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.Contains(t, viewText(final), "❯ Edit")
}

func TestChoicePromptRiskyMouseClickRequiresSecondClick(t *testing.T) {
	model := NewChoiceModel("", "Next action", []Choice{
		{Label: "Run", Value: "run", ConfirmClick: true},
		{Label: "Cancel", Value: "cancel"},
	}).WithMouse(true)
	updated, cmd := model.Update(tea.MouseClickMsg{X: 4, Y: 1, Button: tea.MouseLeft})
	armed := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.Contains(t, viewText(armed), "click again to continue")

	updated, cmd = armed.Update(tea.MouseClickMsg{X: 4, Y: 1, Button: tea.MouseLeft})
	final := updated.(ChoiceModel)
	require.Equal(t, 0, final.SelectedIndex())
	require.NotNil(t, cmd)
}

func TestChoicePromptMouseClickTogglesDetails(t *testing.T) {
	model := NewChoiceModel("[d] Details", "Next action", []Choice{{Label: "Run", Value: "run"}}).WithMouse(true).
		WithDetails("DETAIL CONTENT")
	updated, cmd := model.Update(tea.MouseClickMsg{X: 2, Y: 0, Button: tea.MouseLeft})
	final := updated.(ChoiceModel)

	require.Nil(t, cmd)
	require.True(t, final.DetailsVisible())
	require.Contains(t, viewText(final), "DETAIL CONTENT")
}

func TestChoicePromptWheelScrollsLongContent(t *testing.T) {
	model := NewChoiceModel(strings.Join([]string{
		"line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7",
	}, "\n"), "Next action", []Choice{{Label: "Run", Value: "run"}}).WithMouse(true)
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	updated, _ = updated.(ChoiceModel).Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	final := updated.(ChoiceModel)

	require.Greater(t, final.ScrollOffset(), 0)
	require.Contains(t, viewText(final), "wheel to scroll")
}

func TestChoicePromptKeyboardScrollsLongContent(t *testing.T) {
	model := NewChoiceModel(strings.Join([]string{
		"line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7",
	}, "\n"), "Next action", []Choice{{Label: "Run", Value: "run"}})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	updated, _ = updated.(ChoiceModel).Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	final := updated.(ChoiceModel)

	require.Greater(t, final.ScrollOffset(), 0)
	require.Contains(t, viewText(final), "PgUp/PgDn")
}

func TestMouseOnlyTargetsVisibleLabelAndHotkey(t *testing.T) {
	model := NewChoiceModel("", "Next", []Choice{{Label: "실행", Hotkey: "r", Hint: "권장"}, {Label: "Edit"}}).WithMouse(true).WithCursor(1)
	for _, x := range []int{0, 1, 5, 10, 12, 74} {
		for _, msg := range []tea.Msg{tea.MouseMotionMsg{X: x, Y: 1}, tea.MouseClickMsg{X: x, Y: 1, Button: tea.MouseLeft}} {
			got, cmd := model.Update(msg)
			require.Nil(t, cmd)
			require.Equal(t, 1, got.(ChoiceModel).cursor)
		}
	}
	for _, x := range []int{2, 6, 9} {
		_, cmd := model.Update(tea.MouseClickMsg{X: x, Y: 1, Button: tea.MouseLeft})
		require.NotNil(t, cmd)
	}
}

func TestHangulHotkeyMovesTheCursor(t *testing.T) {
	model := NewChoiceModel("", "Next", []Choice{{Label: "Run", Hotkey: "r"}, {Label: "Edit", Hotkey: "e"}, {Label: "Cancel", Hotkey: "q"}})
	for typed, want := range map[string]int{"ㅂ": 2, "ㅃ": 2, "ㄷ": 1, "ㄱ": 0, "ｑ": 2, "Q": 2, "ㅓ": 1, "ㅏ": 2} {
		moved, cmd := model.Update(tea.KeyPressMsg{Text: typed})
		require.Nil(t, cmd)
		chosen, cmd := moved.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		require.NotNil(t, cmd, typed)
		require.Equal(t, want, chosen.(ChoiceModel).SelectedIndex(), typed)
	}
}

func TestEnterAfterUnknownKeyDoesNotRun(t *testing.T) {
	model := NewChoiceModel("", "Next", []Choice{{Label: "Run", Hotkey: "r"}, {Label: "Cancel", Hotkey: "q"}})
	typed, _ := model.Update(tea.KeyPressMsg{Text: "바"})
	require.Contains(t, viewText(typed), "“바”")

	ignored, cmd := typed.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.Nil(t, cmd)
	require.NotContains(t, viewText(ignored), "“바”")
	_, cmd = ignored.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd, "a second Enter is deliberate")

	moved, _ := typed.Update(tea.KeyPressMsg{Text: "q"})
	chosen, cmd := moved.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	require.Equal(t, 1, chosen.(ChoiceModel).SelectedIndex())
}

func TestChoicePromptWrapsLongTextAndTracksClicks(t *testing.T) {
	model := NewChoiceModel("", "어느 폴더에서 큰 파일을 찾아볼지 선택해 주세요", []Choice{
		{Label: "1. 다운로드 폴더 전체를 하위 폴더까지 포함", Hotkey: "1", Hint: "권장하는 선택지입니다"},
		{Label: "2. 홈", Hotkey: "2"},
	}).WithMouse(true)
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 26, Height: 20})
	lines := strings.Split(viewText(sized), "\n")
	row := -1
	for i, line := range lines {
		require.LessOrEqual(t, ansi.StringWidth(line), 26, line)
		if strings.Contains(line, "2. 홈") {
			row = i
		}
	}
	require.Greater(t, row, 3)
	clicked, cmd := sized.Update(tea.MouseClickMsg{X: 7, Y: row, Button: tea.MouseLeft})
	require.NotNil(t, cmd)
	require.Equal(t, 1, clicked.(ChoiceModel).SelectedIndex())
	clicked, cmd = sized.Update(tea.MouseClickMsg{X: 7, Y: row - 1, Button: tea.MouseLeft})
	require.NotNil(t, cmd, "a wrapped row belongs to its choice")
	require.Equal(t, 0, clicked.(ChoiceModel).SelectedIndex())
}
