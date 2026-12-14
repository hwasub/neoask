package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/paths"
	"github.com/hwasub/neoask/internal/platform"
)

const (
	fakeKey      = "dummy-local-key"
	privateInput = "sk-synthetic-test-input-123456"
)

// Run both sides of the process boundary using this test binary. No system
// commands, network connections or inherited provider settings are needed.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "fixture-failure":
			os.Exit(7)
		case "fixture-cli":
			http.DefaultTransport = fixtureTransport(os.Args[2])
			os.Args = append([]string{"neoask"}, os.Args[3:]...)
			main()
			return
		}
	}
	os.Exit(m.Run())
}

type fixtureTransport string

func (mode fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var payload struct {
		Model    string
		Messages json.RawMessage
	}
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		return nil, err
	}
	f, err := os.OpenFile("calls", os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if bytes.Contains(payload.Messages, []byte(privateInput)) {
		return nil, fmt.Errorf("fixture secret reached provider")
	}
	if (mode == "preview" || mode == "answer") && payload.Model == "generator" && !bytes.Contains(payload.Messages, []byte("private log [REDACTED_SECRET:")) {
		return nil, fmt.Errorf("expected masked stdin context")
	}
	if _, err := fmt.Fprintln(f, payload.Model); err != nil {
		return nil, err
	}
	var content string
	switch {
	case payload.Model == "reviewer":
		content = `{"riskLevel":"low","userAuthorization":"high","outcome":"allow","rationale":"Fixture review"}`
		if mode == "invalid" {
			content = "{}"
		}
	case mode == "answer":
		content = `{"intent":"describe","answer":"Fixture answer","inputSummary":null,"requiresClarification":false,"clarificationQuestion":null}`
	default:
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		content = fmt.Sprintf(`{"intent":"test","command":"%[1]s fixture-failure","argv":{"program":"%[1]s","args":["fixture-failure"]},"executionMode":"argv","cwdRequired":false,"explanation":"Fixture proposal","requiresClarification":false,"clarificationQuestion":null}`, filepath.Base(exe))
	}
	body := fmt.Sprintf(`{"choices":[{"message":{"content":%q}}],"usage":{"total_tokens":317}}`, content)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestCLI(t *testing.T) {
	exe, err := os.Executable()
	require.NoError(t, err)
	cases := []struct {
		mode   string
		flags  []string
		input  string
		code   int
		calls  string
		stdout string
		stderr string
	}{
		{"no-terminal", nil, "1\n", 1, "", "", "--dry-run"},
		{"preview", []string{"--dry-run", "--verbose"}, "private log " + privateInput, 0, "generator reviewer", "safety: allow", "#2 review"},
		{"answer", []string{"--answer"}, "private log " + privateInput, 0, "generator", "Fixture answer", ""},
		{"invalid", []string{"--dry-run"}, "private log", 1, "generator reviewer reviewer", "safety: error", ""},
		{"close", []string{"--no-stdin"}, "\n1\n3\n", 7, "generator reviewer", "exit code 7", "Close"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			home := t.TempDir()
			p := paths.Get(paths.Options{HomeDir: home, Env: platform.MapEnv{}})
			require.NoError(t, os.MkdirAll(p.ConfigDir, 0o700))
			cfg := `{"llm":{"model":"generator","apiKeyEnv":"FIXTURE_API_KEY","baseUrl":"http://127.0.0.1:1/v1"},"classifier":{"model":"reviewer"},"context":{"enabled":false},"history":{"enabled":false}}`
			require.NoError(t, os.WriteFile(p.ConfigFile, []byte(cfg), 0o600))
			calls := filepath.Join(home, "calls")
			require.NoError(t, os.WriteFile(calls, nil, 0o600))

			prompt := "Check the fixture"
			if tc.mode == "close" {
				// Enter keeps the secret masked, 1 selects Run, 3 selects Close.
				prompt += " " + privateInput
			}
			args := append([]string{"fixture-cli", tc.mode, prompt}, tc.flags...)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, args...)
			cmd.Dir = home
			cmd.Env = []string{"HOME=" + home, "PATH=" + filepath.Dir(exe), "CI=true", "FIXTURE_API_KEY=" + fakeKey, "GORACE=atexit_sleep_ms=0"}
			cmd.Stdin = strings.NewReader(tc.input)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			require.NoError(t, ctx.Err())
			require.NotNil(t, cmd.ProcessState, "%v", err)
			require.Equal(t, tc.code, cmd.ProcessState.ExitCode(), "%s\n%s", stdout.String(), stderr.String())
			data, err := os.ReadFile(calls)
			require.NoError(t, err)
			require.Equal(t, tc.calls, strings.Join(strings.Fields(string(data)), " "))
			if tc.stdout == "" {
				require.Empty(t, stdout.String())
			} else {
				require.Contains(t, stdout.String(), tc.stdout)
			}
			if tc.stderr != "" {
				require.Contains(t, stderr.String(), tc.stderr)
			}
			for _, raw := range []string{privateInput, fakeKey, "private log", prompt, "Fixture review", "Fixture proposal"} {
				require.NotContains(t, stderr.String(), raw)
			}
			if tc.mode == "preview" {
				require.Contains(t, stderr.String(), "#1 proposal")
				require.Contains(t, stderr.String(), "317 tokens")
				require.Equal(t, 2, strings.Count(stderr.String(), "[neoask:llm]"))
			}
		})
	}
}
