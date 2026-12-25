//go:build !windows

package executor

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openTestTerminal returns the user's side of a terminal and a function that
// closes it and returns everything it showed.
func openTestTerminal(t *testing.T) (terminal *os.File, shown func() string) {
	t.Helper()
	screen, terminal, err := pty.Open()
	require.NoError(t, err)
	require.NoError(t, pty.Setsize(terminal, &pty.Winsize{Rows: 33, Cols: 77}))
	var output bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&output, screen)
	}()
	return terminal, func() string {
		_ = terminal.Close()
		<-done
		_ = screen.Close()
		return output.String()
	}
}

const describeOutput = `[ -t 1 ] && echo "out is a terminal"; [ -t 2 ] && echo "err is a terminal" >&2; stty size <&1 2>/dev/null
printf '\033[31mred\033[0m\n'; echo "$PAGER $GIT_PAGER $TEST_PAGER"`

func TestCommandKeepsItsTerminalOutputWhileCaptured(t *testing.T) {
	t.Setenv("TEST_PAGER", "less -R")
	terminal, shown := openTestTerminal(t)
	result, err := ExecuteCommand(t.Context(), shellCommand(describeOutput), Options{
		Stdin: &bytes.Buffer{}, Stdout: terminal, Stderr: terminal, Shell: "/bin/sh", KeepColor: true,
	})
	require.NoError(t, err)
	assert.Equal(t, "out is a terminal\n33 77\nred\ncat cat cat\n", result.StdoutPreview)
	assert.Equal(t, "err is a terminal\n", result.StderrPreview)
	screen := shown()
	assert.Contains(t, screen, "\x1b[31mred\x1b[0m\r\n")
	assert.NotContains(t, screen, "\r\r\n")
}

func TestCommandGetsAPipeWithoutColorOrTerminal(t *testing.T) {
	terminal, shown := openTestTerminal(t)
	var redirected bytes.Buffer
	for _, options := range []Options{
		{Stdout: terminal, Stderr: terminal},
		{Stdout: &redirected, Stderr: &redirected, KeepColor: true},
	} {
		options.Shell, options.Stdin = "/bin/sh", &bytes.Buffer{}
		result, err := ExecuteCommand(t.Context(), shellCommand(describeOutput), options)
		require.NoError(t, err)
		assert.NotContains(t, result.StdoutPreview+result.StderrPreview, "is a terminal")
	}
	assert.NotContains(t, shown(), "is a terminal")
}

func TestPseudoTerminalDeliversAllOutput(t *testing.T) {
	terminal, shown := openTestTerminal(t)
	result, err := ExecuteCommand(t.Context(), shellCommand("head -c 300000 /dev/zero | tr '\\0' x; printf END"), Options{
		Stdin: &bytes.Buffer{}, Stdout: terminal, Stderr: terminal, Shell: "/bin/sh", KeepColor: true,
	})
	require.NoError(t, err)
	assert.True(t, result.StdoutTruncated)
	screen := shown()
	assert.Len(t, screen, 300003)
	assert.Equal(t, "END", screen[300000:])
}

func TestBackgroundProcessDoesNotHoldPseudoTerminal(t *testing.T) {
	terminal, shown := openTestTerminal(t)
	start := time.Now()
	// The nested shell hides the background job from NeedsTerminal.
	result, err := ExecuteCommand(t.Context(), shellCommand(`echo ready; sh -c 'sleep 20 &'`), Options{
		Stdin: &bytes.Buffer{}, Stdout: terminal, Stderr: terminal, Shell: "/bin/sh", KeepColor: true,
	})
	require.NoError(t, err)
	assert.Equal(t, "ready\n", result.StdoutPreview)
	assert.Less(t, time.Since(start), 5*time.Second)
	assert.Equal(t, "ready\r\n", shown())
}

func TestPreviewSpendsNoSpaceOnRedrawnLines(t *testing.T) {
	var screen bytes.Buffer
	capture := newCapturingWriter(&screen, 200)
	write := func(text string) {
		n, err := capture.Write([]byte(text))
		require.NoError(t, err)
		require.Equal(t, len(text), n)
	}
	write("start\r\n")
	for range 500 {
		write("\r\x1b[2K\x1b[32m⠋\x1b[0m downloading")
	}
	write("\r\x1b[2Kfailed: no such package\r\n")
	assert.Equal(t, "start\nfailed: no such package\n", plainPreview(string(capture.captured())))
	assert.False(t, capture.truncated())
	assert.Greater(t, screen.Len(), 10000)
}
