package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrors "github.com/hwasub/neoask/internal/errors"
)

func TestDefaultIsValid(t *testing.T) {
	cfg := Default()
	assert.Equal(t, DefaultProvider, cfg.LLM.Provider)
	assert.Equal(t, "auto", cfg.UI.Mode)
	assert.Equal(t, "auto", cfg.UI.Language)
	assert.Equal(t, "auto", cfg.UI.Mouse)
	assert.True(t, cfg.History.Enabled)
	assert.NotEmpty(t, cfg.History.Path)
	assert.Equal(t, cfg.LLM, ClassifierModel(cfg))
}

func TestParseRejectsEmptyData(t *testing.T) {
	_, err := parse([]byte{})
	require.Error(t, err)
}

func TestParseMinimalLLMOverrides(t *testing.T) {
	in := []byte(`{"llm":{"provider":"openai","model":"gpt-5o"}}`)
	cfg, err := parse(in)
	require.NoError(t, err)
	assert.Equal(t, ProviderOpenAI, cfg.LLM.Provider)
	assert.Equal(t, "gpt-5o", cfg.LLM.Model)
}

func TestParseRejectsUnknownTopLevelKey(t *testing.T) {
	_, err := parse([]byte(`{"unknown": 1}`))
	require.Error(t, err)
}

func TestParseRejectsUnknownNestedKey(t *testing.T) {
	_, err := parse([]byte(`{"safety":{"madeUpField":1}}`))
	require.Error(t, err)
}

func TestParseRejectsExecutionConfig(t *testing.T) {
	_, err := parse([]byte(`{"execution":{"confirmBeforeExecute":false}}`))
	require.Error(t, err)
}

func TestParseRejectsBadJSON(t *testing.T) {
	_, err := parse([]byte(`{"safety":}`))
	require.Error(t, err)
}

func TestParseToleratesLegacyUICompact(t *testing.T) {
	cfg, err := parse([]byte(`{"ui":{"mode":"plain","color":"never","compact":true}}`))
	require.NoError(t, err)
	assert.Equal(t, "plain", cfg.UI.Mode)
	assert.Equal(t, "never", cfg.UI.Color)
}

func TestParseRejectsUnknownUIKey(t *testing.T) {
	_, err := parse([]byte(`{"ui":{"dense":true}}`))
	require.Error(t, err)
}

func TestParseValidatesUIColor(t *testing.T) {
	_, err := parse([]byte(`{"ui":{"color":"sometimes"}}`))
	require.Error(t, err)
}

func TestParseValidatesUIMode(t *testing.T) {
	_, err := parse([]byte(`{"ui":{"mode":"weird"}}`))
	require.Error(t, err)
}

func TestParseValidatesUILanguageAndMouse(t *testing.T) {
	cfg, err := parse([]byte(`{"ui":{"language":"ko","mouse":"off"}}`))
	require.NoError(t, err)
	assert.Equal(t, "ko", cfg.UI.Language)
	assert.Equal(t, "off", cfg.UI.Mouse)

	_, err = parse([]byte(`{"ui":{"language":"fr"}}`))
	require.Error(t, err)
	_, err = parse([]byte(`{"ui":{"mouse":"sometimes"}}`))
	require.Error(t, err)
}

func TestParseValidatesTimeoutBounds(t *testing.T) {
	_, err := parse([]byte(`{"llm":{"timeoutMs":50}}`))
	require.Error(t, err)
}

func TestClassifierOverridesModelAndTimeoutOnly(t *testing.T) {
	cfg, err := parse([]byte(`{
		"llm":{"provider":"openai-compatible","model":"generator","baseUrl":"https://example.test/v1","apiKeyEnv":"TEST_KEY"},
		"classifier":{"model":"reviewer","timeoutMs":45000}
	}`))
	require.NoError(t, err)
	model := ClassifierModel(cfg)
	assert.Equal(t, "reviewer", model.Model)
	assert.Equal(t, 45000, model.TimeoutMs)
	assert.Equal(t, cfg.LLM.Provider, model.Provider)
	assert.Equal(t, cfg.LLM.BaseURL, model.BaseURL)
	assert.Equal(t, cfg.LLM.APIKeyEnv, model.APIKeyEnv)
}

func TestClassifierCannotBeDisabledOrUseInvalidTimeout(t *testing.T) {
	_, err := parse([]byte(`{"classifier":{"enabled":false}}`))
	require.Error(t, err)
	_, err = parse([]byte(`{"classifier":{"timeoutMs":50}}`))
	require.Error(t, err)
	_, err = parse([]byte(`{"classifier":{"model":"   "}}`))
	require.Error(t, err)
}

func TestSaveLoadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := Default()
	cfg.UI.Mode = "rich"
	require.NoError(t, Save(path, cfg))
	loaded, err := Load(path)
	require.NoError(t, err)
	assert.Equal(t, "rich", loaded.UI.Mode)
}

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	require.NoError(t, err)
	assert.Equal(t, Default().UI, cfg.UI)
}

func TestLoadInvalidJSONReturnsConfigError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, writeFile(path, []byte("not json")))
	_, err := Load(path)
	require.Error(t, err)
	var appErr *apperrors.Error
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, apperrors.KindConfig, appErr.Kind())
}

func TestLoadInvalidSchemaReturnsConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	require.NoError(t, writeFile(path, []byte(`{"execution":{"confirmBeforeExecute":true}}`)))
	_, err := Load(path)
	require.Error(t, err)
	var appErr *apperrors.Error
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, apperrors.KindConfig, appErr.Kind())
	assert.Contains(t, apperrors.FormatUserFacing(err), "neoask onboard")
}

func TestProviderWithoutModelUsesItsOwnDefaults(t *testing.T) {
	for provider, model := range map[LLMProvider]string{
		ProviderOpenAI: "gpt-5.2", ProviderAnthropic: "claude-opus-4-7", ProviderOpenAICompatible: "openrouter/auto",
	} {
		cfg, err := parse([]byte(`{"llm":{"provider":"` + string(provider) + `"}}`))
		require.NoError(t, err)
		assert.Equal(t, DefaultModel(provider), cfg.LLM)
		assert.Equal(t, model, cfg.LLM.Model)
	}
}

func TestParseValidatesHistoryMaxBytes(t *testing.T) {
	cfg, err := parse([]byte(`{"history":{"maxBytes":65536}}`))
	require.NoError(t, err)
	assert.Equal(t, 65536, cfg.History.MaxBytes)

	cfg, err = parse([]byte(`{"history":{"enabled":true}}`))
	require.NoError(t, err)
	assert.Equal(t, 10<<20, cfg.History.MaxBytes)

	for _, value := range []string{"0", "65535", "1073741825"} {
		_, err = parse([]byte(`{"history":{"maxBytes":` + value + `}}`))
		require.Error(t, err, value)
	}
}

func TestMergeModelKeepsClassifierModelOnlyForSameProvider(t *testing.T) {
	cfg := Default()
	cfg.Classifier = ClassifierConfig{Model: "reviewer", TimeoutMs: 45000}

	same := MergeModel(cfg, ModelConfig{Provider: cfg.LLM.Provider, Model: "other"})
	assert.Equal(t, "reviewer", same.Classifier.Model)

	changed := MergeModel(cfg, ModelConfig{Provider: ProviderAnthropic, Model: "claude-x"})
	assert.Equal(t, ClassifierConfig{TimeoutMs: 45000}, changed.Classifier)
	assert.Equal(t, "claude-x", ClassifierModel(changed).Model)
}

func TestMergeModelReplaces(t *testing.T) {
	cfg := Default()
	model := ModelConfig{Provider: ProviderAnthropic, Model: "claude-x", TimeoutMs: 10000}
	updated := MergeModel(cfg, model)
	assert.Equal(t, "claude-x", updated.LLM.Model)
}

func writeFile(path string, data []byte) error {
	if err := mkdirAll(filepath.Dir(path)); err != nil {
		return err
	}
	return writeAll(path, data)
}
