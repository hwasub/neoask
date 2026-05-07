package screens

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"
	"github.com/stretchr/testify/require"
)

// TUI6: text input accepts multi-char input.
func TestTextInputAcceptsMultiCharInput(t *testing.T) {
	t.Parallel()
	model := NewTextInputModel("", "Edit", "", "", "Submit", false)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))

	tm.Type("ls -la /tmp")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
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

	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(TextInputModel)
	require.True(t, final.Cancelled())
}

// Empty value with allowEmpty=false re-prompts.
func TestTextInputEmptyDisallowed(t *testing.T) {
	t.Parallel()
	model := NewTextInputModel("", "Edit", "", "", "Submit", false)
	tm := teatest.NewTestModel(t, model, teatest.WithInitialTermSize(80, 24))

	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	// Should still be running. Type something then submit.
	tm.Type("ok")
	tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))

	final := tm.FinalModel(t, teatest.WithFinalTimeout(time.Second)).(TextInputModel)
	require.Equal(t, "ok", final.Value())
}
