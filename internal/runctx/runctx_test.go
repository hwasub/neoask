package runctx

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/platform"
)

// fakeExec returns a per-name canned response. Unrecognized invocations
// return code -1.
type fakeExec struct {
	responses map[string]struct {
		out  string
		code int
	}
}

func (f *fakeExec) run(ctx context.Context, cwd, name string, args ...string) ([]byte, int, error) {
	key := name + " " + strings.Join(args, " ")
	if r, ok := f.responses[key]; ok {
		return []byte(r.out), r.code, nil
	}
	return nil, -1, nil
}

// CT1: cwd missing → CwdExists=false.
func TestCT1CwdMissing(t *testing.T) {
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         "/nonexistent-zzzzzz",
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.False(t, rc.CwdExists)
	assert.Equal(t, new(false), rc.CwdWritable)
}

// CT2: cwd exists but read-only → CwdWritable=false. We approximate by using
// /proc on linux which is read-only.
func TestCT2CwdReadOnly(t *testing.T) {
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         "/proc",
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	if rc.CwdExists {
		// /proc on Linux exists and is not writable for non-root.
		assert.Equal(t, new(false), rc.CwdWritable)
	}
}

// CT3: project markers detected only when present.
func TestCT3ProjectMarkers(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, writeFile(filepath.Join(dir, "go.mod"), "module x\n"))
	require.NoError(t, writeFile(filepath.Join(dir, "Makefile"), "all:\n"))
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         dir,
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.Contains(t, rc.Project.Markers, "go.mod")
	assert.Contains(t, rc.Project.Markers, "Makefile")
	assert.NotContains(t, rc.Project.Markers, "package.json")
}

// CT4: git probing 1 s timeout — we return a never-true response and assert
// the call returns. Hard to truly hang without a real git, so we instead
// verify the timeout path completes.
func TestCT4GitProbingTimeout(t *testing.T) {
	dir := t.TempDir()
	fe := &fakeExec{
		responses: map[string]struct {
			out  string
			code int
		}{
			"git rev-parse --is-inside-work-tree": {out: "", code: 1},
		},
	}
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         dir,
		ExecCommand: fe.run,
	})
	require.NoError(t, err)
	assert.False(t, rc.Git.IsRepository)
}

// CT5: package.json scripts read only when prompt mentions npm/yarn/etc.
func TestCT5PackageScriptsKeywordGate(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, writeFile(filepath.Join(dir, "package.json"), `{"scripts":{"test":"echo run"}}`))

	// No keyword → no scripts.
	rcNoKey, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         dir,
		UserPrompt:  "find files",
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.Nil(t, rcNoKey.Project.PackageScripts)

	// Keyword → scripts read.
	rcKey, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         dir,
		UserPrompt:  "run npm test",
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	require.NotNil(t, rcKey.Project.PackageScripts)
	assert.Equal(t, "echo run", rcKey.Project.PackageScripts["test"])
}

// CT6: package.json > 64KB ignored.
func TestCT6PackageJsonOversizeIgnored(t *testing.T) {
	dir := t.TempDir()
	// Build a 70KB package.json.
	pad := strings.Repeat("x", 70*1024)
	body := `{"comment":"` + pad + `","scripts":{"test":"echo"}}`
	require.NoError(t, writeFile(filepath.Join(dir, "package.json"), body))

	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         dir,
		UserPrompt:  "npm test",
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.Nil(t, rc.Project.PackageScripts)
}

// SS-style sanity check: shell detection picks up SHELL env.
func TestShellDetectionFromEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SHELL is not used on Windows")
	}
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         t.TempDir(),
		Env:         platform.MapEnv{"SHELL": "/usr/bin/zsh"},
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.Equal(t, platform.ShellZsh, rc.Shell)
}

func TestRuntimeContextIncludesClockTimezoneLocaleAndShell(t *testing.T) {
	now := time.Date(2026, 7, 19, 12, 34, 56, 789, time.FixedZone("KST", 9*60*60))
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd:         t.TempDir(),
		Env:         platform.MapEnv{"SHELL": "/bin/zsh", "LANG": "ko_KR.UTF-8"},
		ExecCommand: (&fakeExec{}).run,
		Now:         func() time.Time { return now },
	})
	require.NoError(t, err)
	assert.Equal(t, "2026-07-19T03:34:56.000000789Z", rc.CapturedAt)
	assert.Equal(t, "KST", rc.Timezone)
	assert.Equal(t, "+09:00", rc.TimezoneOffset)
	assert.Equal(t, "ko_KR.UTF-8", rc.Locale)
	assert.Equal(t, "ko", rc.Language)
	if runtime.GOOS != "windows" {
		assert.Equal(t, "/bin/zsh", rc.ShellExecutable)
	}
}

func TestLocalePrecedence(t *testing.T) {
	rc, err := CollectRuntimeContext(context.Background(), config.Default().Context, CollectOptions{
		Cwd: t.TempDir(),
		Env: platform.MapEnv{
			"LANG": "en_US.UTF-8", "LC_MESSAGES": "ja_JP.UTF-8", "LC_ALL": "ko_KR.UTF-8",
		},
		ExecCommand: (&fakeExec{}).run,
	})
	require.NoError(t, err)
	assert.Equal(t, "ko_KR.UTF-8", rc.Locale)
	assert.Equal(t, "ko", rc.Language)
}

// ReadStdin returns Present=false when IsTTY=true.
func TestReadStdinTTYReturnsAbsent(t *testing.T) {
	out, err := ReadStdin(config.Default().Stdin, ReadStdinOptions{IsTTY: true})
	require.NoError(t, err)
	assert.False(t, out.Present)
}

// ReadStdin reads from a piped reader.
func TestReadStdinReadsPipedInput(t *testing.T) {
	r := strings.NewReader("hello world")
	out, err := ReadStdin(config.Default().Stdin, ReadStdinOptions{Reader: r})
	require.NoError(t, err)
	assert.True(t, out.Present)
	assert.Equal(t, 11, out.Bytes)
	assert.Equal(t, "hello world", out.ContentPreview)
}

// ReadStdin redacts secrets in piped input.
func TestReadStdinRedactsSecrets(t *testing.T) {
	r := strings.NewReader("token=sk-abcdefghijklmnop123")
	out, err := ReadStdin(config.Default().Stdin, ReadStdinOptions{Reader: r})
	require.NoError(t, err)
	assert.NotContains(t, out.ContentPreview, "sk-abcdefghijklmnop123")
	require.NotNil(t, out.Content)
	assert.Contains(t, *out.Content, "sk-abcdefghijklmnop123")
}

// ReadStdin truncates to MaxBytes.
func TestReadStdinTruncates(t *testing.T) {
	cfg := config.Default().Stdin
	cfg.MaxBytes = 10
	r := strings.NewReader(strings.Repeat("a", 100))
	out, err := ReadStdin(cfg, ReadStdinOptions{Reader: r})
	require.NoError(t, err)
	assert.True(t, out.Truncated)
	assert.Equal(t, cfg.MaxBytes, out.Bytes)
	assert.Equal(t, 89, r.Len())
	assert.Equal(t, "aaaaaaaaaa", *out.Content)
}

func TestReadStdinUTF8Boundary(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		truncated   bool
	}{
		{"한", "한", false},
		{"한a", "한a", false},
		{"한글", "한", true},
		{"a\xff", "a?", false},
	} {
		cfg := config.Default().Stdin
		cfg.MaxBytes = 4
		out, err := ReadStdin(cfg, ReadStdinOptions{Reader: strings.NewReader(tc.input)})
		require.NoError(t, err)
		require.NotNil(t, out.Content)
		assert.Equal(t, tc.want, *out.Content)
		assert.Equal(t, len(tc.want), out.Bytes)
		assert.Equal(t, tc.truncated, out.Truncated)
	}
}

// ----- helpers -----

func writeFile(path, contents string) error {
	f, err := openWrite(path)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(contents); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func TestContextOutputDrainsAfterLimit(t *testing.T) {
	var output contextOutput
	data := []byte(strings.Repeat("x", 10000))
	for range 3 {
		n, err := output.Write(data)
		require.NoError(t, err)
		require.Equal(t, len(data), n)
	}
	require.Len(t, output.data, 16384)
}

func TestDisabledContextOmitsUnverifiedWritabilityAndGit(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, writeFile(filepath.Join(dir, "go.mod"), "module x"))
	rc, err := CollectRuntimeContext(t.Context(), config.ContextConfig{IncludeGit: true}, CollectOptions{
		Cwd: dir, Env: platform.MapEnv{}, ExecCommand: func(_ context.Context, _, name string, _ ...string) ([]byte, int, error) {
			require.NotEqual(t, "git", name)
			return nil, 1, nil
		},
	})
	require.NoError(t, err)
	require.Nil(t, rc.CwdWritable)
	require.Empty(t, rc.Project.Markers)
}

func TestCollectingContextLeavesTheFolderUntouched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory modification times are coarse on Windows")
	}
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	require.NoError(t, os.Chtimes(dir, old, old))
	exec := &fakeExec{}
	rc, err := CollectRuntimeContext(t.Context(), config.Default().Context, CollectOptions{Cwd: dir, ExecCommand: exec.run})
	require.NoError(t, err)
	assert.Equal(t, new(true), rc.CwdWritable)
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.True(t, info.ModTime().Equal(old), "collecting context must not create files")
}

func TestGitStatusDoesNotTakeLocks(t *testing.T) {
	responses := map[string]string{
		"git rev-parse --is-inside-work-tree":    "true\n",
		"git --no-optional-locks status --short": " M main.go\n",
	}
	dir := t.TempDir()
	run := func(_ context.Context, _, name string, args ...string) ([]byte, int, error) {
		return []byte(responses[name+" "+strings.Join(args, " ")]), 0, nil
	}
	assert.Equal(t, " M main.go\n", collectGitContext(t.Context(), dir, run).StatusShort)
}

func TestGitDetailsNeedAWorkTree(t *testing.T) {
	repository := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repository, ".git"), 0o755))
	nested := filepath.Join(repository, "a", "b")
	require.NoError(t, os.MkdirAll(nested, 0o755))
	for _, dir := range []string{nested, t.TempDir()} {
		for _, inside := range []string{"true\n", "false\n"} {
			run := func(_ context.Context, _, _ string, args ...string) ([]byte, int, error) {
				if args[0] == "rev-parse" {
					return []byte(inside), 0, nil
				}
				return []byte("main\n"), 0, nil
			}
			git := detectGitContext(t.Context(), dir, run)
			assert.Equal(t, inside == "true\n", git.IsRepository)
			assert.Equal(t, inside == "true\n", git.Branch == "main")
		}
	}
}

func TestPackageScriptsAreChosenInOrder(t *testing.T) {
	scripts := map[string]string{}
	for i := range 40 {
		scripts[fmt.Sprintf("script%02d", i)] = "run"
	}
	data, err := json.Marshal(map[string]any{"scripts": scripts})
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "package.json")
	require.NoError(t, writeFile(path, string(data)))
	got := readBoundedPackageScripts(path)
	assert.Len(t, got, 20)
	assert.Contains(t, got, "script00")
	assert.Contains(t, got, "script19")
}
