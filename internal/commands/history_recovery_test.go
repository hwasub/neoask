package commands

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
)

func TestHistoryRecoversRowsAndDoctorWarnsWithoutChangingFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.Default()
	cfg.History.Path = filepath.Join(dir, "history.jsonl")
	require.NoError(t, config.Save(cfgPath, cfg))
	const data = `{"id":"old","userPrompt":"git status"}
{"id":"match","userPrompt":"git log"}
{"id":"ignored","userPrompt":"ls"}
{"id":"sensitive"
`
	require.NoError(t, os.WriteFile(cfg.History.Path, []byte(data), 0o600))
	opts := HistoryOptions{ConfigPath: cfgPath, Limit: 1, Grep: "Git"}
	var out, warn bytes.Buffer
	require.NoError(t, RunHistoryList(opts, &out, &warn))
	assert.Contains(t, out.String(), "git log")
	assert.NotContains(t, out.String(), "status")
	assert.NotContains(t, out.String(), "Warning")
	assert.Contains(t, warn.String(), "line 4")
	assert.NotContains(t, warn.String(), "sensitive")

	out.Reset()
	warn.Reset()
	require.NoError(t, RunHistoryShow(opts, "old", &out, &warn))
	assert.Contains(t, out.String(), "git status")
	assert.Contains(t, warn.String(), "line 4")

	out.Reset()
	env := llm.MapEnv{"OPENROUTER_API_KEY": "dummy"}
	result, err := RunDoctor(context.Background(), DoctorOptions{Offline: true, ConfigPath: cfgPath, LookupEnv: env.Lookup}, &out, io.Discard)
	require.NoError(t, err)
	assert.False(t, result.Failed)
	assert.Contains(t, out.String(), "line 4")
	assert.NotContains(t, out.String(), "sensitive")
	saved, err := os.ReadFile(cfg.History.Path)
	require.NoError(t, err)
	assert.Equal(t, data, string(saved))
}

func TestDoctorRejectsUnreadableHistory(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.Default()
	cfg.History.Path = dir
	require.NoError(t, config.Save(cfgPath, cfg))
	var out bytes.Buffer
	env := llm.MapEnv{"OPENROUTER_API_KEY": "dummy"}
	result, err := RunDoctor(context.Background(), DoctorOptions{Offline: true, ConfigPath: cfgPath, LookupEnv: env.Lookup}, &out, io.Discard)
	require.NoError(t, err)
	assert.True(t, result.Failed)
	assert.Contains(t, out.String(), "Could not read history")
}
