// Package executor runs a CommandProposal as a real subprocess and captures
// bounded previews of stdout/stderr along with timing and exit metadata.
//
// The executor is pure side-effect machinery: it imports nothing from
// internal/ask, internal/ui, or internal/cli. Callers wire it as the
// `Execute` field on the ask runtime.
package executor

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/shell"
)

// ExecutionResult is the persisted outcome of running a CommandProposal.
// ExitCode is *int so the absent value (process killed by signal before exit)
// is distinguishable from exit code 0.
type ExecutionResult struct {
	Command         string `json:"command"`
	ExecutionMode   string `json:"executionMode"`
	Cwd             string `json:"cwd"`
	StartedAt       string `json:"startedAt"`
	EndedAt         string `json:"endedAt"`
	ExitCode        *int   `json:"exitCode"`
	Signal          string `json:"signal,omitempty"`
	StdoutPreview   string `json:"stdoutPreview,omitempty"`
	StderrPreview   string `json:"stderrPreview,omitempty"`
	StdoutTruncated bool   `json:"stdoutTruncated,omitempty"`
	StderrTruncated bool   `json:"stderrTruncated,omitempty"`
}

// Options configures a single ExecuteCommand call.
type Options struct {
	Cwd                   string
	Shell                 string
	Stdout                io.Writer
	Stderr                io.Writer
	Stdin                 io.Reader
	MaxStdoutPreviewBytes int
	MaxStderrPreviewBytes int
	InstallSigintHandler  bool
	RetainRawPreview      bool
}

const defaultPreviewBytes = 8192

// ExecuteCommand runs `proposal` as a subprocess and returns its result.
func ExecuteCommand(ctx context.Context, proposal *llm.CommandProposal, opts Options) (*ExecutionResult, error) {
	if proposal == nil {
		return nil, apperrors.Execution("error.ask.execution_failed", "nil proposal")
	}
	if opts.Cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
		}
		opts.Cwd = wd
	}
	if _, err := os.Stat(opts.Cwd); err != nil {
		return nil, apperrors.Execution("error.ask.cwd_missing", opts.Cwd).WithCause(err)
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.MaxStdoutPreviewBytes <= 0 {
		opts.MaxStdoutPreviewBytes = defaultPreviewBytes
	}
	if opts.MaxStderrPreviewBytes <= 0 {
		opts.MaxStderrPreviewBytes = defaultPreviewBytes
	}

	startedAt := time.Now().UTC().Format(time.RFC3339Nano)

	cmd, err := buildCommand(ctx, proposal, opts)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = opts.Stdin

	stdoutCap := newCapturingWriter(opts.Stdout, opts.MaxStdoutPreviewBytes)
	stderrCap := newCapturingWriter(opts.Stderr, opts.MaxStderrPreviewBytes)
	cmd.Stdout = stdoutCap
	cmd.Stderr = stderrCap

	if err := cmd.Start(); err != nil {
		return nil, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
	}

	var sigCh chan os.Signal
	doneCh := make(chan struct{})
	if opts.InstallSigintHandler {
		sigCh = make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt)
		go func() {
			for {
				select {
				case <-sigCh:
					if cmd.Process != nil {
						_ = cmd.Process.Signal(syscall.SIGINT)
					}
				case <-doneCh:
					return
				}
			}
		}()
	}

	waitErr := cmd.Wait()
	close(doneCh)
	if sigCh != nil {
		signal.Stop(sigCh)
		// Drain any pending signal so the goroutine exits cleanly.
		select {
		case <-sigCh:
		default:
		}
	}

	endedAt := time.Now().UTC().Format(time.RFC3339Nano)

	stdoutPreview := redact.TruncateUTF8(string(stdoutCap.captured()), opts.MaxStdoutPreviewBytes)
	stderrPreview := redact.TruncateUTF8(string(stderrCap.captured()), opts.MaxStderrPreviewBytes)
	if !opts.RetainRawPreview {
		stdoutPreview = redact.Text(stdoutPreview)
		stderrPreview = redact.Text(stderrPreview)
	}
	result := &ExecutionResult{
		Command:         proposal.Command,
		ExecutionMode:   executionModeFor(proposal.Command),
		Cwd:             opts.Cwd,
		StartedAt:       startedAt,
		EndedAt:         endedAt,
		StdoutPreview:   stdoutPreview,
		StderrPreview:   stderrPreview,
		StdoutTruncated: stdoutCap.truncated(),
		StderrTruncated: stderrCap.truncated(),
	}

	state := cmd.ProcessState
	if state != nil {
		exitCode := state.ExitCode()
		if exitCode >= 0 {
			ec := exitCode
			result.ExitCode = &ec
		}
		if ws, ok := state.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				result.Signal = signalName(ws.Signal())
				result.ExitCode = nil
			}
		}
	}

	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			return result, apperrors.Execution("error.ask.execution_failed", waitErr.Error()).WithCause(waitErr)
		}
	}
	return result, nil
}

func buildCommand(ctx context.Context, proposal *llm.CommandProposal, opts Options) (*exec.Cmd, error) {
	mode, argv, ok := shell.PlanExecution(proposal.Command)
	if mode == shell.ExecutionArgv {
		if !ok {
			return nil, apperrors.Execution("error.ask.execution_failed", "empty command")
		}
		c := exec.CommandContext(ctx, argv.Program, argv.Args...)
		c.Dir = opts.Cwd
		return c, nil
	}
	shell := opts.Shell
	if shell == "" {
		shell = defaultShell()
	}
	flag := "-c"
	if isWindowsShell(shell) {
		flag = "/C"
	}
	c := exec.CommandContext(ctx, shell, flag, proposal.Command)
	c.Dir = opts.Cwd
	return c, nil
}

func executionModeFor(command string) string {
	mode, _, _ := shell.PlanExecution(command)
	return string(mode)
}

// capturingWriter is an io.Writer that fans out to a destination and stores
// up to maxBytes of output for later access.
type capturingWriter struct {
	mu      sync.Mutex
	dst     io.Writer
	max     int
	cap     []byte
	overage int
}

func newCapturingWriter(dst io.Writer, max int) *capturingWriter {
	if max < 0 {
		max = 0
	}
	return &capturingWriter{dst: dst, max: max, cap: make([]byte, 0, max)}
}

// Write fans out to the destination and captures up to max bytes.
func (w *capturingWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.mu.Lock()
	remaining := w.max - len(w.cap)
	if remaining > 0 {
		if n <= remaining {
			w.cap = append(w.cap, p[:n]...)
		} else {
			w.cap = append(w.cap, p[:remaining]...)
			w.overage += n - remaining
		}
	} else {
		w.overage += n
	}
	w.mu.Unlock()
	return n, err
}

func (w *capturingWriter) captured() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]byte, len(w.cap))
	copy(out, w.cap)
	return out
}

func (w *capturingWriter) truncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.overage > 0
}

func defaultShell() string {
	if isWindows() {
		if v := os.Getenv("ComSpec"); v != "" {
			return v
		}
		return "cmd.exe"
	}
	if v := os.Getenv("SHELL"); v != "" {
		return v
	}
	return "/bin/sh"
}

func isWindows() bool { return os.PathSeparator == '\\' }

func isWindowsShell(shell string) bool {
	low := strings.ToLower(shell)
	return strings.HasSuffix(low, "cmd.exe") || strings.HasSuffix(low, "cmd") || strings.HasSuffix(low, "powershell.exe") || strings.HasSuffix(low, "powershell")
}

func signalName(sig os.Signal) string {
	if sig == nil {
		return ""
	}
	switch sig {
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	}
	return sig.String()
}
