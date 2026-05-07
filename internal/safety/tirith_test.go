package safety

import (
	"context"
	"sync"
	"testing"

	"github.com/sheeki03/neoask/internal/paths"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/stretchr/testify/require"
)

// fakeExec is a deterministic Exec stub keyed on argv. The first matching
// canned response wins; calls are recorded for assertions.
type fakeExec struct {
	mu        sync.Mutex
	responses []fakeResponse
	calls     [][]string
}

type fakeResponse struct {
	args   []string
	result TirithProcessResult
	err    error
}

func (f *fakeExec) on(args []string, result TirithProcessResult) *fakeExec {
	f.responses = append(f.responses, fakeResponse{args: args, result: result})
	return f
}

func (f *fakeExec) Run(_ context.Context, _ string, args []string) (TirithProcessResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	captured := append([]string{}, args...)
	f.calls = append(f.calls, captured)
	for _, r := range f.responses {
		if argsEqual(r.args, args) {
			return r.result, r.err
		}
	}
	return TirithProcessResult{ExitCode: intPtr(127)}, nil
}

func argsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// stubFS makes a single path appear executable.
type stubFS struct{ executable map[string]bool }

func (s stubFS) IsExecutable(path string) bool { return s.executable[path] }

func newTirithEngine(t *testing.T, ex Exec, fs FSAccess) *TirithSafetyEngine {
	t.Helper()
	p := paths.Default()
	return NewTirithSafetyEngine(TirithSafetyEngineOptions{
		TirithPath: "/fake/tirith",
		TimeoutMs:  500,
		Env:        platform.MapEnv{},
		Paths:      &p,
		Exec:       ex,
		FS:         fs,
	})
}

func TestTirithEngine_AllowFromJSON(t *testing.T) {
	ex := &fakeExec{}
	ex.on([]string{"check", "--format", "json", "--", "ls"}, TirithProcessResult{
		Stdout:   `{"verdict":"allow","findings":[]}`,
		ExitCode: intPtr(0),
	})
	fs := stubFS{executable: map[string]bool{"/fake/tirith": true}}
	engine := newTirithEngine(t, ex, fs)
	res, err := engine.CheckCommand(context.Background(), "ls")
	require.NoError(t, err)
	require.Equal(t, VerdictAllow, res.Verdict)
	require.Len(t, ex.calls, 1)
}

func TestTirithEngine_FallsBackToTextOnUnsupported(t *testing.T) {
	ex := &fakeExec{}
	ex.on([]string{"check", "--format", "json", "--", "ls"}, TirithProcessResult{
		Stderr:   "unknown option --format",
		ExitCode: intPtr(2),
	})
	ex.on([]string{"check", "--", "ls"}, TirithProcessResult{
		Stdout:   "",
		ExitCode: intPtr(0),
	})
	fs := stubFS{executable: map[string]bool{"/fake/tirith": true}}
	engine := newTirithEngine(t, ex, fs)
	res, err := engine.CheckCommand(context.Background(), "ls")
	require.NoError(t, err)
	require.Equal(t, VerdictAllow, res.Verdict)
	require.Len(t, ex.calls, 2, "JSON attempt + text fallback")
}

func TestTirithEngine_DoesNotRetryOnTimeout(t *testing.T) {
	ex := &fakeExec{}
	ex.on([]string{"check", "--format", "json", "--", "ls"}, TirithProcessResult{TimedOut: true})
	fs := stubFS{executable: map[string]bool{"/fake/tirith": true}}
	engine := newTirithEngine(t, ex, fs)
	res, err := engine.CheckCommand(context.Background(), "ls")
	require.NoError(t, err)
	require.Equal(t, VerdictError, res.Verdict)
	require.Equal(t, "tirith_timeout", res.Findings[0].RuleID)
	require.Len(t, ex.calls, 1, "no text fallback after timeout")
}

func TestTirithEngine_UnavailableWhenBinaryMissing(t *testing.T) {
	ex := &fakeExec{}
	fs := stubFS{executable: map[string]bool{}}
	engine := newTirithEngine(t, ex, fs)
	res, err := engine.CheckCommand(context.Background(), "ls")
	require.NoError(t, err)
	require.Equal(t, VerdictError, res.Verdict)
	require.Equal(t, "tirith_unavailable", res.Findings[0].RuleID)
	require.Empty(t, ex.calls)
}

func TestTirithEngine_IsAvailable(t *testing.T) {
	fs := stubFS{executable: map[string]bool{"/fake/tirith": true}}
	engine := newTirithEngine(t, &fakeExec{}, fs)
	ok, err := engine.IsAvailable(context.Background())
	require.NoError(t, err)
	require.True(t, ok)
}

func TestTirithEngine_AutoFindsLocalBinary(t *testing.T) {
	p := paths.Default()
	fs := stubFS{executable: map[string]bool{p.TirithPath: true}}
	engine := NewTirithSafetyEngine(TirithSafetyEngineOptions{
		TirithPath: "auto",
		TimeoutMs:  500,
		Env:        platform.MapEnv{},
		Paths:      &p,
		Exec:       &fakeExec{},
		FS:         fs,
	})
	require.Equal(t, p.TirithPath, engine.findExecutable())
}

func TestProbeTirithVersion_ParsesSemver(t *testing.T) {
	ex := &fakeExec{}
	ex.on([]string{"--version"}, TirithProcessResult{
		Stdout:   "tirith 1.2.3",
		ExitCode: intPtr(0),
	})
	v := ProbeTirithVersion(context.Background(), "/fake/tirith", ex, 100)
	require.Equal(t, "1.2.3", v)
}

func TestProbeTirithVersion_TimedOut(t *testing.T) {
	ex := &fakeExec{}
	ex.on([]string{"--version"}, TirithProcessResult{TimedOut: true})
	require.Equal(t, "unknown", ProbeTirithVersion(context.Background(), "/fake/tirith", ex, 100))
}
