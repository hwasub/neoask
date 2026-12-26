// Package runctx collects the runtime context (project markers, git state,
// stdin) that the LLM prompt builder embeds in its system prompt.
//
// The package name avoids collision with the stdlib `context` package.
package runctx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/redact"
)

// projectMarkers names the files we look for to identify a project root.
var projectMarkers = []string{
	"package.json",
	"bun.lock",
	"pnpm-lock.yaml",
	"package-lock.json",
	"yarn.lock",
	"Dockerfile",
	"docker-compose.yml",
	"compose.yml",
	"pyproject.toml",
	"requirements.txt",
	"Cargo.toml",
	"go.mod",
	"Makefile",
}

// ExecFunc is the injection point for tests that don't want to actually run
// `git` or `sw_vers`. The function is invoked with `cwd` already set; tests
// usually ignore cwd.
type ExecFunc func(ctx context.Context, cwd, name string, args ...string) ([]byte, int, error)

// CollectOptions configures CollectRuntimeContext. Tests pass ExecCommand to
// keep the call hermetic.
type CollectOptions struct {
	Cwd         string
	Env         platform.Env
	UserPrompt  string
	ExecCommand ExecFunc
	Now         func() time.Time
}

// ReadStdinOptions configures ReadStdin.
type ReadStdinOptions struct {
	Reader io.Reader
	IsTTY  bool
}

func CollectRuntimeContext(ctx context.Context, cfg config.ContextConfig, opts CollectOptions) (llm.RuntimeContext, error) {
	cwd := opts.Cwd
	if cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			return llm.RuntimeContext{}, err
		}
		cwd = wd
	}
	cwdExists := dirExists(cwd)
	var cwdWritable *bool
	var markers []string
	if cfg.Enabled {
		writable := cwdExists && dirWritable(cwd)
		cwdWritable = &writable
		markers = detectProjectMarkers(cwd)
	}

	ex := opts.ExecCommand
	if ex == nil {
		ex = realExec
	}

	osVersion := make(chan string, 1)
	go func() { osVersion <- collectOSVersion(ctx, ex) }()

	var gitCtx llm.GitContext
	if cfg.Enabled && cfg.IncludeGit && cwdExists {
		gitCtx = detectGitContext(ctx, cwd, ex)
	}

	var packageScripts map[string]string
	if shouldReadPackageScripts(cfg, opts.UserPrompt, markers) {
		packageScripts = readBoundedPackageScripts(filepath.Join(cwd, "package.json"))
	}

	env := opts.Env
	if env == nil {
		env = platform.OSEnv()
	}
	now := time.Now()
	if opts.Now != nil {
		now = opts.Now()
	}
	zoneName, zoneOffset := now.Zone()
	if zoneName == "" {
		zoneName = now.Location().String()
	}
	osName := platform.DetectOS()
	shellExecutable, _ := platform.DetectShellExecutable(env, osName)
	locale := redact.TruncateUTF8(platform.DetectLocale(env), 100)

	return llm.RuntimeContext{
		CapturedAt:      now.UTC().Format(time.RFC3339Nano),
		Timezone:        zoneName,
		TimezoneOffset:  formatTimezoneOffset(zoneOffset),
		Locale:          locale,
		Language:        languageFromLocale(locale),
		Cwd:             cwd,
		OS:              osName,
		OSVersion:       <-osVersion,
		Arch:            platform.DetectArch(),
		Shell:           platform.DetectShell(env, osName),
		ShellExecutable: shellExecutable,
		CwdExists:       cwdExists,
		CwdWritable:     cwdWritable,
		Git:             gitCtx,
		Project: llm.ProjectContext{
			Markers:        markers,
			PackageScripts: packageScripts,
		},
	}, nil
}

func languageFromLocale(locale string) string {
	if locale == "" {
		return ""
	}
	end := len(locale)
	for _, separator := range []string{"_", "-", ".", "@"} {
		if index := strings.Index(locale, separator); index >= 0 && index < end {
			end = index
		}
	}
	return strings.ToLower(locale[:end])
}

func formatTimezoneOffset(seconds int) string {
	sign := "+"
	if seconds < 0 {
		sign = "-"
		seconds = -seconds
	}
	hours := seconds / 3600
	minutes := (seconds % 3600) / 60
	return sign + twoDigits(hours) + ":" + twoDigits(minutes)
}

func twoDigits(value int) string {
	if value < 10 {
		return "0" + strconv.Itoa(value)
	}
	return strconv.Itoa(value)
}

// ReadStdin returns an empty (Present false) StdinContext when the stream
// is a TTY or stdin is disabled.
func ReadStdin(cfg config.StdinConfig, opts ReadStdinOptions) (llm.StdinContext, error) {
	if !cfg.Enabled || opts.IsTTY {
		return llm.StdinContext{Present: false}, nil
	}
	r := opts.Reader
	if r == nil {
		// Interactive terminal -> nothing piped on stdin; skip the read.
		if term.IsTerminal(os.Stdin.Fd()) {
			return llm.StdinContext{Present: false}, nil
		}
		r = os.Stdin
	}
	// One extra byte distinguishes a full buffer from a truncated stream without waiting for EOF.
	data, err := io.ReadAll(io.LimitReader(r, int64(cfg.MaxBytes)+1))
	if err != nil || len(data) == 0 {
		return llm.StdinContext{}, err
	}
	content := strings.ToValidUTF8(redact.TruncateUTF8(string(data), cfg.MaxBytes), "?")
	return llm.StdinContext{
		Present:        true,
		Bytes:          len(content),
		Truncated:      len(data) > cfg.MaxBytes,
		ContentPreview: redact.TruncateUTF8(redact.Text(content), cfg.HistoryPreviewBytes),
		Content:        &content,
	}, nil
}

func detectProjectMarkers(cwd string) []string {
	out := make([]string, 0, len(projectMarkers))
	for _, marker := range projectMarkers {
		if _, err := os.Lstat(filepath.Join(cwd, marker)); err == nil {
			out = append(out, marker)
		}
	}
	return out
}

// detectGitContext asks git whether cwd is in a work tree. When a parent folder
// has a .git entry the answer is almost certainly yes, so the details are
// collected at the same time.
func detectGitContext(ctx context.Context, cwd string, ex ExecFunc) llm.GitContext {
	if !hasGitEntry(cwd) {
		if !isGitRepository(ctx, cwd, ex) {
			return llm.GitContext{}
		}
		return collectGitContext(ctx, cwd, ex)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	details := make(chan llm.GitContext, 1)
	go func() { details <- collectGitContext(ctx, cwd, ex) }()
	if !isGitRepository(ctx, cwd, ex) {
		return llm.GitContext{}
	}
	return <-details
}

func hasGitEntry(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func isGitRepository(ctx context.Context, cwd string, ex ExecFunc) bool {
	timeoutCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	out, code, err := ex(timeoutCtx, cwd, "git", "rev-parse", "--is-inside-work-tree")
	if err != nil || code != 0 {
		return false
	}
	return strings.TrimSpace(string(out)) == "true"
}

func collectGitContext(ctx context.Context, cwd string, ex ExecFunc) llm.GitContext {
	type r struct {
		out  []byte
		code int
		err  error
	}
	branchCh := make(chan r, 1)
	statusCh := make(chan r, 1)
	remotesCh := make(chan r, 1)
	branchVerboseCh := make(chan r, 1)

	run := func(name string, args ...string) r {
		c, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		out, code, err := ex(c, cwd, name, args...)
		return r{out, code, err}
	}

	go func() { branchCh <- run("git", "branch", "--show-current") }()
	// Collecting context must not refresh .git/index behind the user's back.
	go func() { statusCh <- run("git", "--no-optional-locks", "status", "--short") }()
	go func() { remotesCh <- run("git", "remote", "-v") }()
	go func() { branchVerboseCh <- run("git", "branch", "-vv") }()

	branch := <-branchCh
	status := <-statusCh
	remotes := <-remotesCh
	branchVerbose := <-branchVerboseCh

	out := llm.GitContext{IsRepository: true}
	if branch.err == nil && branch.code == 0 {
		if v := strings.TrimSpace(string(branch.out)); v != "" {
			out.Branch = v
		}
	}
	if status.err == nil && status.code == 0 {
		out.StatusShort = redact.TruncateUTF8(string(status.out), 4096)
	}
	if remotes.err == nil && remotes.code == 0 {
		lines := strings.Split(string(remotes.out), "\n")
		filtered := make([]string, 0, len(lines))
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				filtered = append(filtered, l)
			}
		}
		if len(filtered) > 20 {
			filtered = filtered[:20]
		}
		out.Remotes = filtered
	}
	if branchVerbose.err == nil && branchVerbose.code == 0 {
		out.BranchVerbose = redact.TruncateUTF8(string(branchVerbose.out), 4096)
	}
	return out
}

func collectOSVersion(ctx context.Context, ex ExecFunc) string {
	if runtime.GOOS == "darwin" {
		c, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		out, code, err := ex(c, "", "sw_vers", "-productVersion")
		if err == nil && code == 0 {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return ""
}

var npmPattern = regexp.MustCompile(`(?i)\b(?:npm|pnpm|yarn|bun|package|script|test|build|lint)\b`)

func shouldReadPackageScripts(cfg config.ContextConfig, userPrompt string, markers []string) bool {
	if !cfg.Enabled || !cfg.IncludePackageScripts {
		return false
	}
	if !slices.Contains(markers, "package.json") {
		return false
	}
	if userPrompt == "" {
		return false
	}
	return npmPattern.MatchString(userPrompt)
}

func readBoundedPackageScripts(path string) map[string]string {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if info.Size() > 64*1024 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	scriptsRaw, ok := parsed["scripts"]
	if !ok {
		return nil
	}
	var scripts map[string]string
	if err := json.Unmarshal(scriptsRaw, &scripts); err != nil {
		return nil
	}
	// The same project must give the same prompt every time.
	names := slices.Sorted(maps.Keys(scripts))
	names = names[:min(len(names), 20)]
	out := make(map[string]string, len(names))
	for _, name := range names {
		out[name] = redact.TruncateUTF8(scripts[name], 200)
	}
	return out
}

type contextOutput struct{ data []byte }

func (w *contextOutput) Write(p []byte) (int, error) {
	const limit = 16 * 1024
	w.data = append(w.data, p[:min(len(p), limit-len(w.data))]...)
	return len(p), nil
}

// realExec is the default ExecFunc — runs the child via os/exec.
func realExec(ctx context.Context, cwd, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	var capture contextOutput
	cmd.Stdout = &capture
	err := cmd.Run()
	out := capture.data
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return out, exitErr.ExitCode(), nil
		}
		return out, -1, err
	}
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return out, code, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}
