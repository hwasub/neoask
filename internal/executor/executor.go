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
	"syscall"
	"time"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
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
	// KeepColor lets the command see a terminal when its output goes to one, so
	// it keeps its colors and layout. The output is still captured.
	KeepColor bool
	// Isolated runs the command in its own process group, so that a timeout or
	// cancellation also ends the processes it started.
	Isolated bool
}

const (
	defaultPreviewBytes = 8192
	// lingeringOutputWait bounds how long a finished command's output stays
	// open when a process it left behind still holds the pipe.
	lingeringOutputWait = 500 * time.Millisecond
)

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

	if opts.Isolated {
		isolateProcess(cmd)
	}

	needsTerminal := shell.NeedsTerminal(proposal.Command)
	stdout, err := openOutput(opts.Stdout, opts.MaxStdoutPreviewBytes, needsTerminal, opts.KeepColor)
	if err != nil {
		return nil, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
	}
	stderr, err := openOutput(opts.Stderr, opts.MaxStderrPreviewBytes, needsTerminal, opts.KeepColor)
	if err != nil {
		stdout.abandon()
		return nil, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
	}
	cmd.Stdout, cmd.Stderr = stdout.child, stderr.child
	if stdout.terminal != nil {
		cmd.Env = withoutPager(cmd.Environ())
	}

	if err := cmd.Start(); err != nil {
		stdout.abandon()
		stderr.abandon()
		return nil, apperrors.Execution("error.ask.execution_failed", err.Error()).WithCause(err)
	}
	stdout.start()
	stderr.start()

	var sigCh chan os.Signal
	doneCh := make(chan struct{})
	if opts.InstallSigintHandler {
		sigCh = make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt)
		go func() {
			for {
				select {
				case <-sigCh:
					// The terminal already sent Ctrl+C to the child as well.
					if !terminalInterruptsChildren() {
						_ = cmd.Process.Signal(syscall.SIGINT)
					}
				case <-doneCh:
					return
				}
			}
		}()
	}

	waitErr := cmd.Wait()
	stdout.finish()
	stderr.finish()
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

	stdoutPreview := plainPreview(redact.TruncateUTF8(string(stdout.capture.captured()), opts.MaxStdoutPreviewBytes))
	stderrPreview := plainPreview(redact.TruncateUTF8(string(stderr.capture.captured()), opts.MaxStderrPreviewBytes))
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
		StdoutTruncated: stdout.capture.truncated(),
		StderrTruncated: stderr.capture.truncated(),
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

// withoutPager keeps programs that page their output for a terminal from
// waiting for a key press in the middle of a command.
func withoutPager(env []string) []string {
	out := make([]string, 0, len(env)+2)
	for _, entry := range env {
		if name, _, _ := strings.Cut(entry, "="); strings.HasSuffix(name, "PAGER") {
			entry = name + "=cat"
		}
		out = append(out, entry)
	}
	return append(out, "PAGER=cat", "GIT_PAGER=cat")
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
	executable := opts.Shell
	if executable == "" {
		var ok bool
		if executable, ok = platform.DetectShellExecutable(platform.OSEnv(), platform.DetectOS()); !ok {
			executable = "/bin/sh"
		}
	}
	c := exec.CommandContext(ctx, executable, shellArguments(executable, proposal.Command)...)
	if isCmdShell(executable) {
		passCmdLine(c, proposal.Command)
	}
	c.Dir = opts.Cwd
	return c, nil
}

func shellArguments(executable, command string) []string {
	switch shellName(executable) {
	case "powershell", "pwsh":
		return []string{"-NoProfile", "-Command", command}
	case "cmd":
		return []string{"/C", command}
	default:
		return []string{"-c", command}
	}
}

func isCmdShell(executable string) bool { return shellName(executable) == "cmd" }

func shellName(executable string) string {
	name := executable[strings.LastIndexAny(executable, `/\`)+1:]
	return strings.TrimSuffix(strings.ToLower(name), ".exe")
}

func executionModeFor(command string) string {
	mode, _, _ := shell.PlanExecution(command)
	return string(mode)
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
