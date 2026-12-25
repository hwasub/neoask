package commands

import (
	"bytes"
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

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/safety"
)

// fakeBackend is a minimal LLMBackend for the doctor / model tests. It never
// touches the network.
type fakeBackend struct {
	ok      bool
	message string
	err     error
}

func (f *fakeBackend) Provider() llm.Provider { return llm.ProviderOpenAICompatible }
func (f *fakeBackend) Model() string          { return "fake-model" }
func (f *fakeBackend) GenerateCommandProposal(_ context.Context, _ llm.CommandGenerationInput) (llm.CommandProposal, error) {
	return llm.CommandProposal{}, nil
}
func (f *fakeBackend) GenerateAnswer(_ context.Context, _ llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	return llm.AnswerResponse{}, nil
}
func (f *fakeBackend) ContinueConversation(_ context.Context, _ llm.ConversationInput) (llm.LLMResponse, error) {
	return llm.LLMResponse{}, nil
}
func (f *fakeBackend) ReviewCommand(_ context.Context, _ classifier.ReviewInput) (classifier.Assessment, error) {
	return classifier.Assessment{}, nil
}
func (f *fakeBackend) ValidateConfig(_ context.Context, _ config.ModelConfig) (llm.ModelValidationResult, error) {
	if f.err != nil {
		return llm.ModelValidationResult{}, f.err
	}
	return llm.ModelValidationResult{OK: f.ok, Message: f.message}, nil
}
func (f *fakeBackend) ListModels(_ context.Context) ([]llm.ModelInfo, error) {
	return nil, nil
}

// --- Doctor (DC1-DC4) ---

func TestDoctor_DC1_OfflineNoConfig(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	var stdout, stderr bytes.Buffer

	outcome, err := RunDoctor(context.Background(), DoctorOptions{
		Offline:     true,
		ConfigPath:  cfgPath,
		HistoryPath: filepath.Join(tmp, "history.jsonl"),
		LookupEnv:   func(string) (string, bool) { return "", false },
	}, &stdout, &stderr)
	require.NoError(t, err)
	out := stdout.String()
	assert.Contains(t, out, "Environment")
	assert.Contains(t, out, "defaults (no config file at")
	assert.Contains(t, out, "[SKIP]")
	assert.Contains(t, out, "--offline")
	assert.Contains(t, out, "enabled (mandatory)")
	assert.True(t, outcome.Failed, "missing API key is a hard failure")
}

func TestDoctor_DC2_OfflineWithValidConfigAndKey(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	outcome, err := RunDoctor(context.Background(), DoctorOptions{
		Offline:     true,
		ConfigPath:  cfgPath,
		HistoryPath: filepath.Join(tmp, "history.jsonl"),
		LookupEnv:   func(string) (string, bool) { return "sk-test", true },
	}, &stdout, &stderr)
	require.NoError(t, err)
	out := stdout.String()
	assert.Contains(t, out, cfgPath)
	assert.Contains(t, out, "is set")
	assert.False(t, outcome.Failed)
	assert.NotContains(t, out, "\x1b[", "unstyled report must not emit ANSI")
}

func TestDoctor_DC3_OnlineBadAPIKey(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	var stdout, stderr bytes.Buffer
	outcome, err := RunDoctor(context.Background(), DoctorOptions{
		Offline:     false,
		ConfigPath:  cfgPath,
		HistoryPath: filepath.Join(tmp, "history.jsonl"),
		LookupEnv:   func(string) (string, bool) { return "", false },
		LLMBuilder: func(_ config.ModelConfig) (llm.LLMBackend, error) {
			return &fakeBackend{ok: false, message: "OPENROUTER_API_KEY is not set"}, nil
		},
	}, &stdout, &stderr)
	require.NoError(t, err)
	out := stdout.String()
	assert.Contains(t, out, "[FAIL]")
	assert.Contains(t, out, "failed — ")
	assert.Contains(t, out, "OPENROUTER_API_KEY")
	assert.Contains(t, out, "Next: run `neoask model` to reconfigure the provider.")
	assert.True(t, outcome.Failed)
}

func TestDoctor_DC4_OnlineNetworkDownDoesNotHang(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	var stdout, stderr bytes.Buffer
	start := time.Now()
	outcome, err := RunDoctor(context.Background(), DoctorOptions{
		Offline:     false,
		ConfigPath:  cfgPath,
		HistoryPath: filepath.Join(tmp, "history.jsonl"),
		LookupEnv:   func(string) (string, bool) { return "", false },
		LLMBuilder: func(_ config.ModelConfig) (llm.LLMBackend, error) {
			return &fakeBackend{err: fmt.Errorf("network down")}, nil
		},
	}, &stdout, &stderr)
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 6*time.Second)
	assert.Contains(t, stdout.String(), "network down")
	assert.True(t, outcome.Failed)
}

func TestDoctor_SummaryCountsAndStyledGlyphs(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	outcome, err := RunDoctor(context.Background(), DoctorOptions{
		Offline:     true,
		Styled:      true,
		ConfigPath:  cfgPath,
		HistoryPath: filepath.Join(tmp, "history.jsonl"),
		LookupEnv:   func(string) (string, bool) { return "sk-test", true },
	}, &stdout, &stderr)
	require.NoError(t, err)
	out := stdout.String()
	assert.False(t, outcome.Failed)
	assert.Contains(t, out, "0 failed")
	assert.Contains(t, out, "2 skipped")
	assert.Contains(t, out, "●")
	assert.Contains(t, out, "○")
	assert.NotContains(t, out, "[OK]")
}

// --- Config (CFG1-CFG6) ---

func TestConfig_CFG1_GetValidKey(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigGet(ConfigOptions{ConfigPath: cfgPath}, "llm.provider", &stdout, &stderr))
	assert.Equal(t, `"openai-compatible"`+"\n", stdout.String())
}

func TestConfig_CFG2_GetUnknownKey(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	err := RunConfigGet(ConfigOptions{ConfigPath: cfgPath}, "nonsense.key", &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String())
	assert.Contains(t, apperrors.FormatUserFacing(err), "Unknown config key")
}

func TestConfig_CFG3_SetValidValuePersisted(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "ui.mode", "plain", &stdout, &stderr))

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, "plain", loaded.UI.Mode)
}

func TestConfigSetLanguageAndMousePersisted(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "ui.language", "ja", &stdout, &stderr))
	require.NoError(t, RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "ui.mouse", "off", &stdout, &stderr))

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, "ja", loaded.UI.Language)
	assert.Equal(t, "off", loaded.UI.Mouse)
}

func TestConfig_CFG4_SetInvalidValueFileUnchanged(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))
	originalBytes, _ := os.ReadFile(cfgPath)

	var stdout, stderr bytes.Buffer
	err := RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "ui.mode", "neon", &stdout, &stderr)
	require.Error(t, err)

	currentBytes, _ := os.ReadFile(cfgPath)
	assert.Equal(t, string(originalBytes), string(currentBytes))
}

func TestConfig_CFG5_PathPrintsAbsolute(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	var stdout bytes.Buffer
	require.NoError(t, RunConfigPath(ConfigOptions{ConfigPath: cfgPath}, &stdout))
	assert.Equal(t, cfgPath+"\n", stdout.String())
}

func TestConfig_CFG6_ResetRemovesFile(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	require.NoError(t, config.Save(cfgPath, cfg))
	require.FileExists(t, cfgPath)

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigReset(ConfigOptions{ConfigPath: cfgPath}, &stdout, &stderr))

	_, err := os.Stat(cfgPath)
	require.True(t, os.IsNotExist(err))
}

func TestConfigSetHelpListsEveryKey(t *testing.T) {
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	for _, locale := range []string{"en", "ko", "ja"} {
		require.NoError(t, i18n.Load(locale))
		help := i18n.T("cli.cmd.config.set.long")
		for _, key := range KnownConfigKeys() {
			assert.Contains(t, help, key, locale)
		}
	}
}

func TestConfigSetProviderLoadsItsDefaults(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	cfg.Classifier.Model = "openai/reviewer"
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "llm.provider", "anthropic", &stdout, &stderr))
	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, config.DefaultModel(config.ProviderAnthropic), loaded.LLM)
	assert.Empty(t, loaded.Classifier.Model)
	assert.Contains(t, stdout.String(), "claude-opus-4-7")
	assert.Contains(t, stdout.String(), "ANTHROPIC_API_KEY")
	assert.Contains(t, stdout.String(), "openai/reviewer")
}

func TestConfigSetOutOfRangeExplainsTheLimit(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	var stdout, stderr bytes.Buffer
	err := RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "history.maxBytes", "5", &stdout, &stderr)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "between 65536 and 1073741824")
	assert.NoFileExists(t, cfgPath)
}

func TestConfigSetSameProviderKeepsSettings(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	baseURL, key := "http://localhost:11434/v1", "stored-key"
	cfg.LLM.Model, cfg.LLM.BaseURL, cfg.LLM.APIKey = "llama", &baseURL, &key
	cfg.Classifier.Model = "reviewer"
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "llm.provider", "openai-compatible", &stdout, &stderr))
	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, cfg, loaded)
}

func TestConfigSetProviderRefusesToReuseStoredKey(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Default()
	key := "stored-key"
	cfg.LLM.APIKey = &key
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	err := RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "llm.provider", "openai", &stdout, &stderr)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "neoask model")
	assert.NotContains(t, err.Error(), key)
	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, cfg, loaded)
}

func TestConfig_APIKeySetIsForbidden(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	var stdout, stderr bytes.Buffer
	err := RunConfigSet(ConfigOptions{ConfigPath: cfgPath}, "llm.apiKey", "sk-secret", &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String())
	assert.Contains(t, apperrors.FormatUserFacing(err), "shell history")
}

// --- History (HS1-HS4) ---

func TestHistory_HS1_EmptyShowsNoEntries(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunHistoryList(HistoryOptions{ConfigPath: cfgPath}, &stdout, &stderr))
	assert.Contains(t, stdout.String(), "No history entries")
}

func TestHistory_HS2_LastNEntriesWithRelativeTime(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))

	now := time.Now()
	for i := 0; i < 25; i++ {
		entry := history.Entry{
			ID:           fmt.Sprintf("00000000-%04d-0000-0000-000000000000", i),
			Timestamp:    now.Add(-time.Duration((25-i)*5) * time.Minute).UTC().Format(time.RFC3339Nano),
			UserPrompt:   fmt.Sprintf("entry %d", i),
			ResponseMode: "command",
			Decision:     history.DecisionRan,
		}
		require.NoError(t, history.Append(cfg.History.Path, entry, cfg.History.MaxBytes))
	}

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunHistoryList(HistoryOptions{
		ConfigPath: cfgPath,
		Now:        func() time.Time { return now },
	}, &stdout, &stderr))
	out := stdout.String()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.GreaterOrEqual(t, len(lines), 21)
	assert.Contains(t, lines[0], "WHEN")
	assert.Contains(t, lines[0], "DECISION")
	// Newest first after the header, so first data line is "entry 24" (5 minutes ago)
	assert.Contains(t, lines[1], "entry 24")
	assert.Contains(t, lines[1], "minutes ago")
	assert.Equal(t, 21, len(lines))
}

func TestHistory_HS3_FilterSinceAndGrep(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))

	now := time.Now()
	// 5 entries, oldest 5 days ago, mix of "git" and "ls"
	prompts := []string{"git status", "ls -la", "git push", "ls /tmp", "git log"}
	for i, p := range prompts {
		entry := history.Entry{
			ID:           fmt.Sprintf("11111111-%04d-0000-0000-000000000000", i),
			Timestamp:    now.Add(-time.Duration(5-i) * 24 * time.Hour).UTC().Format(time.RFC3339Nano),
			UserPrompt:   p,
			ResponseMode: "command",
			Decision:     history.DecisionRan,
		}
		require.NoError(t, history.Append(cfg.History.Path, entry, cfg.History.MaxBytes))
	}

	// Grep only
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunHistoryList(HistoryOptions{
		ConfigPath: cfgPath,
		Grep:       "GIT",
		Now:        func() time.Time { return now },
	}, &stdout, &stderr))
	out := stdout.String()
	assert.Contains(t, out, "git status")
	assert.Contains(t, out, "git push")
	assert.Contains(t, out, "git log")
	assert.NotContains(t, out, "ls -la")

	// Since: only most-recent two days
	stdout.Reset()
	stderr.Reset()
	since := now.Add(-2 * 24 * time.Hour).UTC().Format(time.RFC3339)
	require.NoError(t, RunHistoryList(HistoryOptions{
		ConfigPath: cfgPath,
		Since:      since,
		Now:        func() time.Time { return now },
	}, &stdout, &stderr))
	out = stdout.String()
	assert.Contains(t, out, "git log")
	// "ls /tmp" was 1 day ago, after since
	assert.Contains(t, out, "ls /tmp")
	assert.NotContains(t, out, "git status")
}

func TestHistory_HS4_ApiKeysAreRedacted(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))

	entry := history.Entry{
		ID:           "abcdefab-1234-5678-9abc-def012345678",
		Timestamp:    time.Now().UTC().Format(time.RFC3339Nano),
		UserPrompt:   "leak my OPENROUTER_API_KEY=sk-or-v1-1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef",
		ResponseMode: "command",
		Decision:     history.DecisionRan,
	}
	require.NoError(t, history.Append(cfg.History.Path, entry, cfg.History.MaxBytes))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunHistoryList(HistoryOptions{ConfigPath: cfgPath}, &stdout, &stderr))
	// History.Append redacts before writing, so the listing also won't show it.
	out := stdout.String()
	assert.NotContains(t, out, "sk-or-v1-1234567890abcdef")
}

func TestHistory_InvalidSinceReturnsError(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))
	// Need at least one entry so the empty short-circuit doesn't return early.
	require.NoError(t, history.Append(cfg.History.Path, history.Entry{
		ID: "x", Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		UserPrompt: "x", ResponseMode: "command", Decision: history.DecisionRan,
	}, cfg.History.MaxBytes))

	var stdout, stderr bytes.Buffer
	err := RunHistoryList(HistoryOptions{
		ConfigPath: cfgPath,
		Since:      "not-a-date",
	}, &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String(), "errors must be printed once, by main")
}

func TestHistory_ShowNotFoundReturnsError(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))
	require.NoError(t, history.Append(cfg.History.Path, history.Entry{
		ID: "aaaaaaaa-1111-2222-3333-444444444444", Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		UserPrompt: "x", ResponseMode: "command", Decision: history.DecisionRan,
	}, cfg.History.MaxBytes))

	var stdout, stderr bytes.Buffer
	err := RunHistoryShow(HistoryOptions{ConfigPath: cfgPath}, "ffffffff", &stdout, &stderr)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ffffffff")
	assert.Empty(t, stdout.String())
	assert.Empty(t, stderr.String(), "errors must be printed once, by main")
}

func TestHistory_ShowAmbiguousPrefixReturnsSingleError(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(tmp, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))
	for _, id := range []string{
		"aaaaaaaa-1111-2222-3333-444444444444",
		"aaaaaaaa-1111-2222-3333-555555555555",
	} {
		require.NoError(t, history.Append(cfg.History.Path, history.Entry{
			ID: id, Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
			UserPrompt: "x", ResponseMode: "command", Decision: history.DecisionRan,
		}, cfg.History.MaxBytes))
	}

	var stdout, stderr bytes.Buffer
	err := RunHistoryShow(HistoryOptions{ConfigPath: cfgPath}, "aaaaaaaa", &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String(), "errors must be printed once, by main")
}

func TestFormatRelativeTime(t *testing.T) {
	now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		offset time.Duration
		want   string
	}{
		{0, "just now"},
		{-30 * time.Second, "30 seconds ago"},
		{-90 * time.Second, "1 minute ago"},
		{-25 * time.Minute, "25 minutes ago"},
		{-90 * time.Minute, "1 hour ago"},
		{-5 * time.Hour, "5 hours ago"},
		{-25 * time.Hour, "yesterday"},
		{-3 * 24 * time.Hour, "3 days ago"},
		{-10 * 24 * time.Hour, "1 weeks ago"},
		{-60 * 24 * time.Hour, "2 months ago"},
		{-400 * 24 * time.Hour, "1 years ago"},
	}
	for _, c := range cases {
		ts := now.Add(c.offset).Format(time.RFC3339Nano)
		got := FormatRelativeTime(ts, now)
		assert.Equal(t, c.want, got, "offset=%v", c.offset)
	}
	assert.Equal(t, "unknown", FormatRelativeTime("not-a-time", now))
}

// --- Model (MD1-MD3) ---

func TestModel_MD1_Interactive_WritesConfig(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	// Feed: provider=2 (anthropic), model, API key, skip validation.
	stdin := strings.NewReader("2\nclaude-test\nsk-ant-direct\nn\n")
	var stdout, stderr bytes.Buffer
	err := RunModel(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
	}, &stdout, &stderr)
	require.NoError(t, err)

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, config.ProviderAnthropic, loaded.LLM.Provider)
	assert.Equal(t, "claude-test", loaded.LLM.Model)
	require.NotNil(t, loaded.LLM.APIKey)
	assert.Equal(t, "sk-ant-direct", *loaded.LLM.APIKey)
	require.NotNil(t, loaded.LLM.APIKeyEnv)
	assert.Empty(t, *loaded.LLM.APIKeyEnv)
	assert.NotContains(t, stdout.String(), "sk-ant-direct")
	if runtime.GOOS != "windows" {
		info, err := os.Stat(cfgPath)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}

func TestModel_MD2_NonInteractiveUsesDefaults(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	var stdout, stderr bytes.Buffer
	err := RunModel(context.Background(), ModelOptions{
		ConfigPath:     cfgPath,
		NonInteractive: true,
		Provider:       "openai",
	}, &stdout, &stderr)
	require.NoError(t, err)

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, config.ProviderOpenAI, loaded.LLM.Provider)
}

func TestModel_MD3_InvalidProvider(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	var stdout, stderr bytes.Buffer
	err := RunModel(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Provider:   "myllm",
	}, &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String())
	assert.Contains(t, apperrors.FormatUserFacing(err), "Unknown provider")
}

func TestModelRecoversInvalidConfigWithBackup(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	legacy := []byte(`{"llm":{"provider":"openai-compatible","model":"old"},"execution":{"confirmBeforeExecute":true}}`)
	require.NoError(t, os.WriteFile(cfgPath, legacy, 0o600))

	stdin := strings.NewReader("\nreviewer-model\ndirect-secret\nhttps://litellm.example/v1\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunModel(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
	}, &stdout, &stderr))

	backup, err := os.ReadFile(cfgPath + ".bak")
	require.NoError(t, err)
	assert.Equal(t, legacy, backup)
	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, "reviewer-model", loaded.LLM.Model)
	require.NotNil(t, loaded.LLM.APIKey)
	assert.Equal(t, "direct-secret", *loaded.LLM.APIKey)
	require.NotNil(t, loaded.LLM.APIKeyEnv)
	assert.Empty(t, *loaded.LLM.APIKeyEnv)
	assert.Contains(t, stdout.String(), cfgPath+".bak")
	assert.NotContains(t, stdout.String(), "direct-secret")
	assert.Empty(t, stderr.String())
}

func TestOnboardUsesHiddenSecretReader(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	stdin := strings.NewReader("1\n1\ngpt-test\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunOnboard(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
		ReadSecret: func() (string, error) {
			return "hidden-direct-key", nil
		},
	}, &stdout, &stderr))

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	require.NotNil(t, loaded.LLM.APIKey)
	assert.Equal(t, "hidden-direct-key", *loaded.LLM.APIKey)
	assert.NotContains(t, stdout.String(), "hidden-direct-key")
	assert.Contains(t, stdout.String(), "Onboarding complete")
	assert.Empty(t, stderr.String())
}

func TestOnboardPrintsNextStepsAfterSuccess(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	stdin := strings.NewReader("1\n1\ngpt-test\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunOnboard(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
		ReadSecret: func() (string, error) { return "hidden-key", nil },
	}, &stdout, &stderr))

	out := stdout.String()
	assert.Contains(t, out, "What happens next")
	assert.Contains(t, out, "propose → check safety → confirm → run → record")
	assert.Contains(t, out, "neoask doctor")
	assert.Contains(t, out, "history.jsonl")
}

func TestOnboardSwitchesLanguageAndPersistsSelection(t *testing.T) {
	t.Cleanup(func() { require.NoError(t, i18n.Load("en")) })
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	stdin := strings.NewReader("2\n1\ngpt-test\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunOnboard(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
		ReadSecret: func() (string, error) { return "hidden-key", nil },
	}, &stdout, &stderr))

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, "ko", loaded.UI.Language)
	assert.Contains(t, stdout.String(), "neoask에 오신 것을 환영합니다")
	assert.Contains(t, stdout.String(), "설정을 마쳤습니다")
}

func TestModelProviderPromptShowsDisplayNameDefault(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	stdin := strings.NewReader("\nmy-model\nsk-key\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunModel(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
	}, &stdout, &stderr))
	out := stdout.String()
	assert.Contains(t, out, "[1-3, default = OpenAI-compatible]:")
	assert.NotContains(t, out, "[openai-compatible]:")
}

func TestModelProviderPromptRepromptsOnTypo(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	require.NoError(t, config.Save(cfgPath, config.Default()))

	stdin := strings.NewReader("openai\n1\nmy-model\nsk-key\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunModel(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
	}, &stdout, &stderr))
	assert.Contains(t, stdout.String(), "Invalid selection.")
	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Equal(t, config.ProviderOpenAI, loaded.LLM.Provider)
}

func TestOnboardRequiresAPIKeyOnInteractiveInput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := RunOnboard(context.Background(), ModelOptions{
		ConfigPath: filepath.Join(t.TempDir(), "config.json"),
		Stdin:      strings.NewReader("1\n1\ngpt-test\n"),
		ReadSecret: func() (string, error) {
			return "", nil
		},
		LookupEnv: func(string) (string, bool) { return "", false },
	}, &stdout, &stderr)
	require.Error(t, err)
	assert.Contains(t, apperrors.FormatUserFacing(err), "API key is required")
	assert.Empty(t, stderr.String())
}

func TestOnboardAcceptsAPIKeyFromEnvironment(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	stdin := strings.NewReader("1\n1\ngpt-test\nn\n")
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunOnboard(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      stdin,
		ReadSecret: func() (string, error) {
			return "", nil
		},
		LookupEnv: func(key string) (string, bool) {
			if key == "OPENAI_API_KEY" {
				return "sk-env-from-shell", true
			}
			return "", false
		},
	}, &stdout, &stderr))

	loaded, err := config.Load(cfgPath)
	require.NoError(t, err)
	assert.Nil(t, loaded.LLM.APIKey)
	require.NotNil(t, loaded.LLM.APIKeyEnv)
	assert.Equal(t, "OPENAI_API_KEY", *loaded.LLM.APIKeyEnv)
	assert.Contains(t, stdout.String(), "OPENAI_API_KEY")
	assert.Contains(t, stdout.String(), "Onboarding complete")
	assert.NotContains(t, stdout.String(), "sk-env-from-shell")
	assert.Empty(t, stderr.String())
}

func TestOnboardLeavesInvalidConfigUntouchedWhenSetupFails(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	legacy := []byte(`{"execution":{"confirmBeforeExecute":true}}`)
	require.NoError(t, os.WriteFile(cfgPath, legacy, 0o600))
	var stdout, stderr bytes.Buffer
	err := RunOnboard(context.Background(), ModelOptions{
		ConfigPath: cfgPath,
		Stdin:      strings.NewReader("1\n1\ngpt-test\n"),
		ReadSecret: func() (string, error) {
			return "", nil
		},
		LookupEnv: func(string) (string, bool) { return "", false },
	}, &stdout, &stderr)
	require.Error(t, err)
	current, readErr := os.ReadFile(cfgPath)
	require.NoError(t, readErr)
	assert.Equal(t, legacy, current)
	_, backupErr := os.Stat(cfgPath + ".bak")
	assert.True(t, os.IsNotExist(backupErr))
}

// --- Safety ---

type stubEngine struct {
	verdict safety.SafetyVerdict
}

func (s *stubEngine) Name() string { return "stub" }
func (s *stubEngine) IsAvailable(_ context.Context) (bool, error) {
	return true, nil
}
func (s *stubEngine) CheckCommand(_ context.Context, _ string) (safety.SafetyCheckResult, error) {
	return safety.SafetyCheckResult{Verdict: s.verdict, Source: "stub"}, nil
}

func TestSafety_SF1_StatusNative(t *testing.T) {
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunSafetyStatus(context.Background(), SafetyOptions{}, &stdout, &stderr))
	out := stdout.String()
	assert.Contains(t, out, "Engine: native")
	assert.Contains(t, out, "Native rules:")
}

func TestSafety_SF2_StatusIgnoresRemovedConfigSurface(t *testing.T) {
	var stdout, stderr bytes.Buffer
	require.NoError(t, RunSafetyStatus(context.Background(), SafetyOptions{}, &stdout, &stderr))
	out := stdout.String()
	assert.Contains(t, out, "Engine: native")
	assert.NotContains(t, out, "Path:")
}

func TestSafety_SF3_CheckAllow(t *testing.T) {
	var stdout, stderr bytes.Buffer
	outcome, err := RunSafetyCheck(context.Background(), SafetyOptions{
		EngineFactory: func() safety.SafetyEngine {
			return &stubEngine{verdict: safety.VerdictAllow}
		},
	}, "ls -la", &stdout, &stderr)
	require.NoError(t, err)
	assert.Equal(t, safety.VerdictAllow, outcome.Verdict)
	assert.Contains(t, stdout.String(), "[ALLOW]")
}

func TestSafety_SF4_CheckBlock(t *testing.T) {
	var stdout, stderr bytes.Buffer
	outcome, err := RunSafetyCheck(context.Background(), SafetyOptions{
		EngineFactory: func() safety.SafetyEngine {
			return &stubEngine{verdict: safety.VerdictBlock}
		},
	}, "rm -rf /", &stdout, &stderr)
	require.NoError(t, err)
	assert.Equal(t, safety.VerdictBlock, outcome.Verdict)
	assert.Contains(t, stdout.String(), "[BLOCK]")
}

func TestSafety_CheckEmptyCommandErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	_, err := RunSafetyCheck(context.Background(), SafetyOptions{}, "  ", &stdout, &stderr)
	require.Error(t, err)
	assert.Empty(t, stderr.String(), "errors must be printed once, by main")
}

// --- Install URL parity (INST1-INST2) ---

func TestInstall_INST1_InstallShReferencesArtifactNames(t *testing.T) {
	bytes, err := os.ReadFile(repoFile("install.sh"))
	require.NoError(t, err)
	body := string(bytes)
	// install.sh constructs the artifact name from neoask-$platform-$cpu, and
	// our Makefile produces neoask-{linux,darwin}-{x64,arm64}. Check that the
	// pattern is preserved.
	assert.Contains(t, body, "neoask-$platform-$cpu")
	assert.Contains(t, body, "platform=\"linux\"")
	assert.Contains(t, body, "platform=\"darwin\"")
	assert.Contains(t, body, "cpu=\"arm64\"")
	assert.Contains(t, body, "cpu=\"x64\"")
}

func TestInstall_INST2_InstallPs1ReferencesArtifactName(t *testing.T) {
	bytes, err := os.ReadFile(repoFile("install.ps1"))
	require.NoError(t, err)
	body := string(bytes)
	assert.Contains(t, body, "neoask-windows-x64.exe")
}

// repoFile resolves a path relative to the repo root from any package.
func repoFile(name string) string {
	wd, _ := os.Getwd()
	for {
		candidate := filepath.Join(wd, name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			return name
		}
		wd = parent
	}
}

// --- Cutover (CUT1-CUT4 covered by build / git checks) ---

func TestVersion_PrintsValue(t *testing.T) {
	var stdout bytes.Buffer
	require.NoError(t, RunVersion(&stdout))
	out := strings.TrimSpace(stdout.String())
	assert.NotEmpty(t, out)
	assert.True(t, strings.HasPrefix(out, "neoask "))
}

func TestConfig_GetAPIKeyIsAlwaysRedacted(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := config.Default()
	v := "leak-me"
	cfg.LLM.APIKey = &v
	// We bypass save/validate by writing JSON directly so the inline key sticks.
	body, _ := json.Marshal(cfg)
	require.NoError(t, os.WriteFile(cfgPath, body, 0o600))

	var stdout, stderr bytes.Buffer
	require.NoError(t, RunConfigGet(ConfigOptions{ConfigPath: cfgPath}, "llm.apiKey", &stdout, &stderr))
	out := stdout.String()
	assert.Contains(t, out, "[REDACTED]")
	assert.NotContains(t, out, "leak-me")
}

func TestOnboardEOFBeforeAPIKeyDoesNotSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	var out bytes.Buffer
	err := RunOnboard(t.Context(), ModelOptions{
		ConfigPath: path,
		Stdin:      strings.NewReader(""),
		LookupEnv:  func(string) (string, bool) { return "", false },
	}, &out, &out)
	require.Error(t, err)
	require.NotContains(t, out.String(), "Onboarding complete")
	require.NoFileExists(t, path)
}

func TestClassifierOverridesAndInheritance(t *testing.T) {
	opts := ConfigOptions{ConfigPath: filepath.Join(t.TempDir(), "config.json")}
	var out bytes.Buffer
	for _, tc := range []struct {
		key, value string
		want       any
	}{
		{"classifier.model", "reviewer", "reviewer"}, {"classifier.timeoutMs", "5000", 5000},
		{"classifier.model", "", config.Default().LLM.Model}, {"classifier.timeoutMs", "0", config.Default().LLM.TimeoutMs},
	} {
		require.NoError(t, RunConfigSet(opts, tc.key, tc.value, &out, &out))
		cfg, err := config.Load(opts.ConfigPath)
		require.NoError(t, err)
		got, ok := lookupConfigKey(cfg, tc.key)
		require.True(t, ok)
		require.Equal(t, tc.want, got)
		require.Equal(t, config.Default().LLM.Model, cfg.LLM.Model)
	}
	require.Error(t, RunConfigSet(opts, "classifier.timeoutMs", "5", &out, &out))
}
