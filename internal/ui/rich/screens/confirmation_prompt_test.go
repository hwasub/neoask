package screens

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/require"
)

func TestConfirmationPromptRequiresExactNumber(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Type("wrong")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.Type("41")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.True(t, final.Confirmed())
	require.False(t, final.Cancelled())
	require.False(t, final.Clicked())
}

func TestConfirmationPromptEscReturnsWithoutConfirmation(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(ConfirmationModel)
	require.False(t, final.Confirmed())
	require.True(t, final.Cancelled())
}

func TestConfirmationPromptCorrectMouseClickConfirms(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	updated, cmd := model.Update(tea.MouseMsg{X: 10, Y: 4, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	final := updated.(ConfirmationModel)

	require.True(t, final.Confirmed())
	require.True(t, final.Clicked())
	require.NotNil(t, cmd)
}

func TestConfirmationPromptWrongMouseClickStaysOpen(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"})
	updated, cmd := model.Update(tea.MouseMsg{X: 3, Y: 4, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	final := updated.(ConfirmationModel)

	require.False(t, final.Confirmed())
	require.False(t, final.Clicked())
	require.Nil(t, cmd)
	require.Contains(t, final.View(), "did not match")
}

func TestConfirmationPromptHidesMouseHelpWhenDisabled(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "rm -rf /tmp/example", "41", []string{"18", "41", "76"}).
		WithMouse(false)
	require.Contains(t, model.View(), "Type + Enter · Esc Go back")
	require.NotContains(t, model.View(), "click")
}

func TestConfirmationClicksTrackWrappedCommand(t *testing.T) {
	model := NewConfirmationModel("Confirm", "Warning", "ls -d ./ ./ ./ ./ ./ ./ ./ END", "41", []string{"18", "41", "76"})
	sized, _ := model.Update(tea.WindowSizeMsg{Width: 24, Height: 16})
	require.Contains(t, sized.View(), "END")
	wrong, cmd := sized.Update(tea.MouseMsg{X: 10, Y: 4, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	require.Nil(t, cmd)
	require.False(t, wrong.(ConfirmationModel).Confirmed())
	right, cmd := sized.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	require.NotNil(t, cmd)
	require.True(t, right.(ConfirmationModel).Confirmed())
	off := sized.(ConfirmationModel).WithMouse(false)
	_, cmd = off.Update(tea.MouseMsg{X: 10, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	require.Nil(t, cmd)
}
