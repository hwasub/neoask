// Package runctx collects the runtime context (project markers, git state,
// stdin) that the LLM prompt builder embeds in its system prompt.
//
// The package name avoids collision with the stdlib `context` package.
package runctx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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
	cwdWritable := cwdExists && dirWritable(cwd)

	var markers []string
	if cfg.Enabled {
		markers = detectProjectMarkers(cwd)
	}

	ex := opts.ExecCommand
	if ex == nil {
		ex = realExec
	}

	isRepo := false
	var gitCtx llm.GitContext
	if cfg.Enabled && cfg.IncludeGit && cwdExists {
		isRepo = isGitRepository(ctx, cwd, ex)
		if isRepo {
			gitCtx = collectGitContext(ctx, cwd, ex)
		}
	}
	gitCtx.IsRepository = isRepo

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
	locale := detectLocale(env)

	return llm.RuntimeContext{
		CapturedAt:      now.UTC().Format(time.RFC3339Nano),
		Timezone:        zoneName,
		TimezoneOffset:  formatTimezoneOffset(zoneOffset),
		Locale:          locale,
		Language:        languageFromLocale(locale),
		Cwd:             cwd,
		OS:              osName,
		OSVersion:       collectOSVersion(ctx, ex),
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

func detectLocale(env platform.Env) string {
	if env == nil {
		return ""
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value, ok := env.Lookup(key); ok && strings.TrimSpace(value) != "" {
			return redact.TruncateUTF8(strings.TrimSpace(value), 100)
		}
	}
	return ""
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
	var buf bytes.Buffer
	bytesRead := 0
	truncated := false
	tmp := make([]byte, 4096)
	for {
		n, err := r.Read(tmp)
		if n > 0 {
			bytesRead += n
			remaining := cfg.MaxBytes - buf.Len()
			if remaining > 0 {
				if n <= remaining {
					buf.Write(tmp[:n])
				} else {
					buf.Write(tmp[:remaining])
					truncated = true
				}
			} else {
				truncated = true
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return llm.StdinContext{}, err
		}
	}
	decoded := redact.Text(buf.String())
	preview := redact.TruncateUTF8(decoded, cfg.HistoryPreviewBytes)
	out := llm.StdinContext{
		Present:        bytesRead > 0,
		Bytes:          bytesRead,
		Truncated:      truncated,
		ContentPreview: preview,
	}
	if bytesRead > 0 {
		c := decoded
		out.Content = &c
	}
	if truncated {
		notice := "stdin exceeded " + strconv.Itoa(cfg.MaxBytes) + " bytes and was truncated."
		out.Notice = &notice
	}
	return out, nil
}

func detectProjectMarkers(cwd string) []string {
	entries, err := os.ReadDir(cwd)
	if err != nil {
		return nil
	}
	have := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		have[e.Name()] = struct{}{}
	}
	out := make([]string, 0, len(projectMarkers))
	for _, m := range projectMarkers {
		if _, ok := have[m]; ok {
			out = append(out, m)
		}
	}
	return out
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
	go func() { statusCh <- run("git", "status", "--short") }()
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
	if !sliceContains(markers, "package.json") {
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
	out := make(map[string]string, len(scripts))
	count := 0
	for k, v := range scripts {
		if count >= 20 {
			break
		}
		out[k] = redact.TruncateUTF8(v, 200)
		count++
	}
	return out
}

// realExec is the default ExecFunc — runs the child via os/exec.
func realExec(ctx context.Context, cwd, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	out, err := cmd.Output()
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

// dirWritable probes by trying to create+remove a temp file under path.
func dirWritable(path string) bool {
	f, err := os.CreateTemp(path, ".neoask-write-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func sliceContains(xs []string, target string) bool {
	for _, x := range xs {
		if x == target {
			return true
		}
	}
	return false
}
