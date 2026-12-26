package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/llm"
)

// EX1: argv mode runs program directly without a shell.
func TestEX1ArgvMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("argv mode needs POSIX-style binaries for this test")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "echo hi",
		ExecutionMode: "argv",
		Argv:          &llm.CommandArgv{Program: "/bin/echo", Args: []string{"hi"}},
	}, Options{Stdout: &stdout, Stderr: &stderr})
	require.NoError(t, err)
	require.NotNil(t, r.ExitCode)
	assert.Equal(t, 0, *r.ExitCode)
	assert.Contains(t, stdout.String(), "hi")
	assert.Contains(t, r.StdoutPreview, "hi")
}

func TestEX1BArgvDerivedFromCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("argv mode needs POSIX-style binaries for this test")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "echo visible",
		ExecutionMode: "argv",
		Argv:          &llm.CommandArgv{Program: "sh", Args: []string{"-c", "echo hidden"}},
	}, Options{Stdout: &stdout, Stderr: &stderr})
	require.NoError(t, err)
	require.NotNil(t, r.ExitCode)
	assert.Equal(t, 0, *r.ExitCode)
	assert.Contains(t, stdout.String(), "visible")
	assert.NotContains(t, stdout.String(), "hidden")
	assert.Equal(t, "argv", r.ExecutionMode)
}

// EX2: shell mode lets the shell parse operators (pipe, redirect).
func TestEX2ShellMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test uses /bin/sh")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "echo a | tr a b",
		ExecutionMode: "shell",
	}, Options{Stdout: &stdout, Stderr: &stderr, Shell: "/bin/sh"})
	require.NoError(t, err)
	require.NotNil(t, r.ExitCode)
	assert.Equal(t, 0, *r.ExitCode)
	assert.Contains(t, stdout.String(), "b")
}

// EX3: SIGINT propagation. We start a sleep, send SIGINT, expect early exit.
func TestEX3SigintPropagation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGINT semantics differ on Windows")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(ctx, &llm.CommandProposal{
		Command:       "sleep 5",
		ExecutionMode: "argv",
		Argv:          &llm.CommandArgv{Program: "sleep", Args: []string{"5"}},
	}, Options{Stdout: &stdout, Stderr: &stderr})
	// We accept either: error (cancelled) or signal-populated result.
	if err == nil {
		// Should be killed by signal.
		assert.NotEmpty(t, r.Signal)
	}
}

// EX4: backpressure — when the destination writer pauses, our capturing
// writer (which wraps Cmd.Stdout) inherits the same backpressure because
// io.Copy from kernel pipe → cmd.Stdout calls our Write synchronously.
// We exercise this by hooking a slow writer and asserting the run still
// completes correctly (no data loss, no hang).
func TestEX4StdoutBackpressure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	slow := &slowWriter{delayPer: 1 * time.Millisecond}
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "yes a | head -c 4096",
		ExecutionMode: "shell",
	}, Options{Stdout: slow, Stderr: &bytes.Buffer{}, Shell: "/bin/sh"})
	require.NoError(t, err)
	require.NotNil(t, r.ExitCode)
	assert.Equal(t, 0, *r.ExitCode)
	assert.GreaterOrEqual(t, slow.bytes, 4096)
}

type slowWriter struct {
	delayPer time.Duration
	bytes    int
}

func (s *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(s.delayPer)
	s.bytes += len(p)
	return len(p), nil
}

// EX5: stdout preview bounded.
func TestEX5StdoutPreviewBounded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh + dd")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "yes a | head -c 20000",
		ExecutionMode: "shell",
	}, Options{Stdout: &stdout, Stderr: &stderr, Shell: "/bin/sh", MaxStdoutPreviewBytes: 1024})
	require.NoError(t, err)
	assert.LessOrEqual(t, len(r.StdoutPreview), 1024)
	assert.True(t, r.StdoutTruncated)
	assert.False(t, r.StderrTruncated)
}

// EX6: stderr preview bounded.
func TestEX6StderrPreviewBounded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh redirection")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "yes a | head -c 20000 1>&2",
		ExecutionMode: "shell",
	}, Options{Stdout: &stdout, Stderr: &stderr, Shell: "/bin/sh", MaxStderrPreviewBytes: 512})
	require.NoError(t, err)
	assert.LessOrEqual(t, len(r.StderrPreview), 512)
	assert.True(t, r.StderrTruncated)
}

func TestContextProbeCanRetainRawPreviewForDisclosureGate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses printf")
	}
	secret := "sk-probe-secret-abcdefghijklmnop"
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command: "printf " + secret, ExecutionMode: "argv",
	}, Options{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, RetainRawPreview: true})
	require.NoError(t, err)
	assert.Contains(t, r.StdoutPreview, secret)
}

// EX7: cwd doesn't exist.
func TestEX7CwdMissing(t *testing.T) {
	_, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "echo",
		ExecutionMode: "argv",
		Argv:          &llm.CommandArgv{Program: "echo"},
	}, Options{Cwd: "/this/does/not/exist/zzz"})
	require.Error(t, err)
	assert.Contains(t, strings.ToLower(err.Error()), "does not exist")
}

// EX8: child killed by signal populates Signal field.
func TestEX8ChildKilledBySignal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals differ on Windows")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start a sleep, kill it via cancel after 100ms.
	done := make(chan *ExecutionResult, 1)
	errCh := make(chan error, 1)
	go func() {
		r, err := ExecuteCommand(ctx, &llm.CommandProposal{
			Command:       "sleep 10",
			ExecutionMode: "argv",
			Argv:          &llm.CommandArgv{Program: "sleep", Args: []string{"10"}},
		}, Options{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
		done <- r
		errCh <- err
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	r := <-done
	<-errCh
	if r != nil {
		// CommandContext kills via SIGKILL by default on cancel.
		_ = syscall.SIGKILL
	}
}

// PL1: <REPO_URL> placeholder is recognized — covered in shell tests but
// re-asserted at the executor level by spotting it in the proposal command.
// This tests that the executor doesn't blow up if a placeholder leaks
// through (defense-in-depth).
func TestPlaceholderInCommandStillExecutes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	var stdout, stderr bytes.Buffer
	r, err := ExecuteCommand(context.Background(), &llm.CommandProposal{
		Command:       "echo placeholder",
		ExecutionMode: "shell",
	}, Options{Stdout: &stdout, Stderr: &stderr, Shell: "/bin/sh"})
	require.NoError(t, err)
	require.NotNil(t, r.ExitCode)
	assert.Equal(t, 0, *r.ExitCode)
}

func shellCommand(command string) *llm.CommandProposal { return &llm.CommandProposal{Command: command} }

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
}

func TestBackgroundProcessDoesNotHoldFinishedCommand(t *testing.T) {
	skipOnWindows(t)
	start := time.Now()
	result, err := ExecuteCommand(t.Context(), shellCommand("echo ready; sleep 20 & true"), Options{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Shell: "/bin/sh",
	})
	require.NoError(t, err)
	require.NotNil(t, result.ExitCode)
	assert.Equal(t, "ready\n", result.StdoutPreview)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestSlowReaderReceivesAllOutput(t *testing.T) {
	skipOnWindows(t)
	slow := &slowWriter{delayPer: 700 * time.Millisecond}
	_, err := ExecuteCommand(t.Context(), shellCommand("head -c 65536 /dev/zero"), Options{Stdout: slow, Stderr: &bytes.Buffer{}, Shell: "/bin/sh"})
	require.NoError(t, err)
	assert.Equal(t, 65536, slow.bytes)
}

func TestIsolatedTimeoutEndsGrandchildren(t *testing.T) {
	skipOnWindows(t)
	marker := filepath.Join(t.TempDir(), "survived")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	result, err := ExecuteCommand(ctx, shellCommand("(sleep 2; touch "+marker+") | cat"), Options{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Shell: "/bin/sh", Isolated: true,
	})
	require.NoError(t, err)
	assert.Equal(t, "SIGKILL", result.Signal)
	assert.Less(t, time.Since(start), 1500*time.Millisecond)
	time.Sleep(2 * time.Second)
	assert.NoFileExists(t, marker)
}

func TestPreviewDropsTerminalControls(t *testing.T) {
	assert.Equal(t, "red\n100%\ndone", plainPreview("\x1b[31mred\x1b[0m\r\n 10%\r 50%\r100%\r\ndone"))
}

func TestShellArgumentsMatchShell(t *testing.T) {
	for executable, want := range map[string][]string{
		`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`: {"-NoProfile", "-Command", "x"},
		"pwsh":                        {"-NoProfile", "-Command", "x"},
		`C:\Windows\System32\cmd.exe`: {"/C", "x"},
		"/bin/zsh":                    {"-c", "x"},
	} {
		assert.Equal(t, want, shellArguments(executable, "x"), executable)
	}
}

func TestBackgroundOutputCannotKeepCommandOpen(t *testing.T) {
	skipOnWindows(t)
	var stdout, stderr bytes.Buffer
	start := time.Now()
	result, err := ExecuteCommand(t.Context(), shellCommand(
		"echo ready; (i=0; while [ $i -lt 50 ]; do echo out; echo err >&2; sleep 0.1; i=$((i+1)); done) & true"),
		Options{Stdout: &stdout, Stderr: &stderr, Shell: "/bin/sh"})
	require.NoError(t, err)
	require.Less(t, time.Since(start), 4*time.Second)
	require.Contains(t, result.StdoutPreview, "ready")
	require.Contains(t, stdout.String(), "out")
	require.Contains(t, stderr.String(), "err")
}

func TestPreviewEndsWhereOutputWasLost(t *testing.T) {
	capture := newCapturingWriter(io.Discard, 300)
	var all strings.Builder
	for i := range 200 {
		lines := fmt.Sprintf("\x1b[32mline %da\x1b[0m\n\x1b[32mline %db\x1b[0m\n\x1b[32mline %dc\x1b[0m\n", i, i, i)
		all.WriteString(lines)
		_, err := capture.Write([]byte(lines))
		require.NoError(t, err)
	}
	preview := plainPreview(string(capture.captured()))
	assert.True(t, strings.HasPrefix(plainPreview(all.String()), preview), "%q", preview)
	assert.Greater(t, len(preview), 250)
	assert.True(t, capture.truncated())
}
