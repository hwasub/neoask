package screens

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/stretchr/testify/require"
)

// TUI6: text input accepts multi-char input.
func TestTextInputAcceptsMultiCharInput(t *testing.T) {
	t.Parallel()
	model := NewTextInputModel("", "Edit", "", "", "Submit", false)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))

	tm.Type("ls -la /tmp")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(2*time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(TextInputModel)
	require.False(t, final.Cancelled())
	require.Equal(t, "ls -la /tmp", final.Value())
}

// TUI7: SIGINT (Ctrl+C) cancels.
func TestTextInputCtrlCCancels(t *testing.T) {
	t.Parallel()
	model := NewTextInputModel("", "Edit", "", "ls", "Submit", false)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))

	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(TextInputModel)
	require.True(t, final.Cancelled())
}

// Empty value with allowEmpty=false re-prompts.
func TestTextInputEmptyDisallowed(t *testing.T) {
	t.Parallel()
	model := NewTextInputModel("", "Edit", "", "", "Submit", false)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))

	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// Should still be running. Type something then submit.
	tm.Type("ok")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(TextInputModel)
	require.Equal(t, "ok", final.Value())
}

func TestEscapeGoesBackAndCtrlCAborts(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, {Code: 'c', Mod: tea.ModCtrl}} {
		entry, _ := NewTextInputModel("", "Question", "", "", "Ask", false).WithBack().Update(key)
		require.True(t, entry.(TextInputModel).Cancelled())
		require.Equal(t, key.Code == tea.KeyEsc, entry.(TextInputModel).Back())
		form, _ := NewPlaceholderFormModel("", []PlaceholderField{{Name: "DIR"}}).Update(key)
		require.True(t, form.(PlaceholderFormModel).Cancelled())
		require.Equal(t, key.Code == tea.KeyEsc, form.(PlaceholderFormModel).Back())
	}
}
