package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultIsValid(t *testing.T) {
	cfg := Default()
	assert.Equal(t, DefaultProvider, cfg.LLM.Provider)
	assert.Equal(t, "auto", cfg.UI.Mode)
	assert.True(t, cfg.History.Enabled)
	assert.NotEmpty(t, cfg.History.Path)
}

func TestParseEmptyDataReturnsDefault(t *testing.T) {
	cfg, err := parse([]byte{})
	require.NoError(t, err)
	assert.Equal(t, Default().UI, cfg.UI)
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

func TestParseValidatesUIMode(t *testing.T) {
	_, err := parse([]byte(`{"ui":{"mode":"weird"}}`))
	require.Error(t, err)
}

func TestParseValidatesTimeoutBounds(t *testing.T) {
	_, err := parse([]byte(`{"llm":{"timeoutMs":50}}`))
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
