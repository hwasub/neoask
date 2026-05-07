package safety

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/platform"
)

// Exec abstracts subprocess execution so tests can inject a fake. The tirith
// engine never calls `os/exec` directly; everything goes through this hook.
type Exec interface {
	// Run invokes `executable` with `args` under `ctx`. Implementations must
	// honor ctx.Done() (kill the process and surface `TimedOut=true` when the
	// deadline elapses). The returned error is non-nil only for systemic
	// failures (e.g. binary not found); nonzero exit codes are reported via
	// `TirithProcessResult.ExitCode`.
	Run(ctx context.Context, executable string, args []string) (TirithProcessResult, error)
}

// FSAccess abstracts the filesystem checks `tirith.go` performs (existence /
// executable-bit). Tests can stub it to avoid touching real disk.
type FSAccess interface {
	IsExecutable(path string) bool
}

// realExec is the default `Exec` impl backed by `os/exec`.
type realExec struct{}

func (realExec) Run(ctx context.Context, executable string, args []string) (TirithProcessResult, error) {
	cmd := exec.CommandContext(ctx, executable, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	res := TirithProcessResult{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}

	if cmd.ProcessState != nil {
		ec := cmd.ProcessState.ExitCode()
		res.ExitCode = &ec
	}

	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.TimedOut = true
		res.ExitCode = nil
		return res, nil
	}

	if err != nil {
		var execErr *exec.Error
		if errors.As(err, &execErr) {
			return res, err
		}
	}

	return res, nil
}

// realFS is the default `FSAccess` impl.
type realFS struct{}

func (realFS) IsExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if info.IsDir() {
		return false
	}
	if platform.DetectOS() == platform.OSWindows {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

// TirithSafetyEngine is the primary safety engine. It locates the tirith
// binary lazily (so reconfigured paths are honored) and invokes it under a
// per-call timeout.
type TirithSafetyEngine struct {
	TirithPath string
	TimeoutMs  int
	Env        platform.Env
	Paths      paths.Paths
	Exec       Exec
	FS         FSAccess
}

// TirithSafetyEngineOptions matches the TS constructor surface.
type TirithSafetyEngineOptions struct {
	TirithPath string
	TimeoutMs  int
	Env        platform.Env
	Paths      *paths.Paths
	Exec       Exec
	FS         FSAccess
}

// NewTirithSafetyEngine returns an engine with optional overrides. Defaults
// match the TS implementation: `tirithPath="auto"`, `timeoutMs=3000`.
func NewTirithSafetyEngine(opts TirithSafetyEngineOptions) *TirithSafetyEngine {
	tp := opts.TirithPath
	if tp == "" {
		tp = "auto"
	}
	timeout := opts.TimeoutMs
	if timeout <= 0 {
		timeout = 3000
	}
	env := opts.Env
	if env == nil {
		env = osEnvAdapter{}
	}
	var p paths.Paths
	if opts.Paths != nil {
		p = *opts.Paths
	} else {
		p = paths.Default()
	}
	exe := opts.Exec
	if exe == nil {
		exe = realExec{}
	}
	fs := opts.FS
	if fs == nil {
		fs = realFS{}
	}
	return &TirithSafetyEngine{
		TirithPath: tp,
		TimeoutMs:  timeout,
		Env:        env,
		Paths:      p,
		Exec:       exe,
		FS:         fs,
	}
}

// Name returns the engine identifier.
func (e *TirithSafetyEngine) Name() string { return "tirith" }

// IsAvailable returns true when a tirith binary can be located.
func (e *TirithSafetyEngine) IsAvailable(ctx context.Context) (bool, error) {
	exe := e.findExecutable()
	return exe != "", nil
}

// CheckCommand invokes tirith twice if necessary: once with `--format json`,
// then a fallback to text mode if the binary refuses the JSON flag. A timeout
// on the JSON attempt is NOT retried in text mode (matches TS behavior).
func (e *TirithSafetyEngine) CheckCommand(ctx context.Context, command string) (SafetyCheckResult, error) {
	exe := e.findExecutable()
	if exe == "" {
		return SafetyCheckResult{
			Verdict: VerdictError,
			Source:  "tirith",
			Findings: []SafetyFinding{
				{
					RuleID:   "tirith_unavailable",
					Severity: SeverityLow,
					Title:    i18n.T("safety.tirith.unavailable.title"),
					Message:  i18n.T("safety.tirith.unavailable.message"),
				},
			},
		}, nil
	}

	jsonResult, err := e.invoke(ctx, exe, []string{"check", "--format", "json", "--", command})
	if err != nil {
		return errorResult(err), nil
	}
	parsedJSON := ParseTirithResult(jsonResult)

	jsonUnsupported := parsedJSON.Verdict == VerdictError &&
		len(parsedJSON.Findings) > 0 &&
		parsedJSON.Findings[0].RuleID == "tirith_json_unsupported"

	if parsedJSON.Verdict != VerdictError || !jsonUnsupported {
		return parsedJSON, nil
	}

	textResult, err := e.invoke(ctx, exe, []string{"check", "--", command})
	if err != nil {
		return errorResult(err), nil
	}
	return ParseTirithResult(textResult), nil
}

func (e *TirithSafetyEngine) invoke(ctx context.Context, executable string, args []string) (TirithProcessResult, error) {
	timeout := time.Duration(e.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	subCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return e.Exec.Run(subCtx, executable, args)
}

func (e *TirithSafetyEngine) findExecutable() string {
	return findTirithExecutable(e.TirithPath, e.Env, e.Paths, e.FS)
}

// FindTirithExecutable resolves the tirith binary path. When `tirithPath` is
// "auto", the local data dir is checked first, then `$PATH`. Otherwise the
// explicit path is returned only if it is executable.
func FindTirithExecutable(tirithPath string, env platform.Env) (string, error) {
	if env == nil {
		env = osEnvAdapter{}
	}
	resolved := findTirithExecutable(tirithPath, env, paths.Default(), realFS{})
	if resolved == "" {
		return "", errors.New("tirith binary not found")
	}
	return resolved, nil
}

func findTirithExecutable(tirithPath string, env platform.Env, p paths.Paths, fs FSAccess) string {
	if tirithPath != "auto" && tirithPath != "" {
		if fs.IsExecutable(tirithPath) {
			return tirithPath
		}
		return ""
	}
	if fs.IsExecutable(p.TirithPath) {
		return p.TirithPath
	}
	executableName := "tirith"
	if platform.DetectOS() == platform.OSWindows {
		executableName = "tirith.exe"
	}
	pathEnv, _ := env.Lookup("PATH")
	for _, dir := range strings.Split(pathEnv, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, executableName)
		if fs.IsExecutable(candidate) {
			return candidate
		}
	}
	return ""
}

func errorResult(err error) SafetyCheckResult {
	return SafetyCheckResult{
		Verdict: VerdictError,
		Source:  "tirith",
		Findings: []SafetyFinding{
			{
				RuleID:   "tirith_error",
				Severity: SeverityMedium,
				Title:    i18n.T("safety.tirith.error.title"),
				Message:  err.Error(),
			},
		},
	}
}

// ProbeTirithVersion runs `<exe> --version` with a 1s timeout (override via
// `timeoutMs`) and extracts a semver-ish version string.
func ProbeTirithVersion(ctx context.Context, executable string, ex Exec, timeoutMs int) string {
	if ex == nil {
		ex = realExec{}
	}
	if timeoutMs <= 0 {
		timeoutMs = 1000
	}
	subCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	res, err := ex.Run(subCtx, executable, []string{"--version"})
	if err != nil || res.TimedOut {
		return "unknown"
	}
	if v := parseVersionText(res.Stdout); v != "" {
		return v
	}
	if v := parseVersionText(res.Stderr); v != "" {
		return v
	}
	return "unknown"
}

var versionRE = regexp.MustCompile(`\b\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?\b`)

func parseVersionText(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if m := versionRE.FindString(trimmed); m != "" {
		return m
	}
	if idx := strings.IndexAny(trimmed, "\r\n"); idx >= 0 {
		return trimmed[:idx]
	}
	return trimmed
}

// osEnvAdapter is the default `platform.Env` implementation backed by `os.Getenv`.
type osEnvAdapter struct{}

func (osEnvAdapter) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
