package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hwasub/neoask/internal/ask"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/paths"
	"github.com/hwasub/neoask/internal/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useTemporaryHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")
}

func TestVersionSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"version"})
	require.NoError(t, root.Execute())
	assert.Equal(t, "neoask "+version.Version+"\n", stdout.String())
}

func TestVersionFlagMatchesVersionSubcommand(t *testing.T) {
	var subOut, subErr bytes.Buffer
	sub := buildRoot(&subOut, &subErr)
	sub.SetArgs([]string{"version"})
	require.NoError(t, sub.Execute())

	var flagOut, flagErr bytes.Buffer
	flag := buildRoot(&flagOut, &flagErr)
	flag.SetArgs([]string{"--version"})
	require.NoError(t, flag.Execute())

	assert.Equal(t, subOut.String(), flagOut.String())
}

func TestRootHelpRunsWithoutArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{})
	require.NoError(t, root.Execute())
	combined := stdout.String() + stderr.String()
	assert.True(t, strings.Contains(combined, "neoask"))
}

func TestNonInteractiveSubcommandsExecuteWithoutError(t *testing.T) {
	useTemporaryHome(t)
	subs := [][]string{
		{"model", "--non-interactive"},
		{"onboard", "--non-interactive"},
		{"config"},
		{"config", "show"},
		{"history"},
		{"history", "list"},
		{"safety"},
		{"safety", "status"},
	}
	for _, args := range subs {
		args := args
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			root := buildRoot(&stdout, &stderr)
			root.SetArgs(args)
			require.NoError(t, root.Execute())
		})
	}
}

// An unconfigured environment has no API key, which is a hard doctor failure:
// the report renders to stdout and the run exits non-zero via the silent
// sentinel.
func TestDoctorFailsWithoutSetupViaSentinel(t *testing.T) {
	useTemporaryHome(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"doctor", "--offline"})
	err := root.Execute()
	require.Error(t, err)
	assert.True(t, IsDoctorFailure(err))
	assert.Contains(t, stdout.String(), "failed")
	assert.Empty(t, stderr.String())
}

func TestInvalidConfigErrorIsReturnedWithoutDuplicateRendering(t *testing.T) {
	useTemporaryHome(t)
	configPath := paths.Default().ConfigFile
	require.NoError(t, os.MkdirAll(filepath.Dir(configPath), 0o700))
	require.NoError(t, os.WriteFile(configPath, []byte(`{"execution":{"confirmBeforeExecute":true}}`), 0o600))

	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"config"})
	err := root.Execute()
	require.Error(t, err)
	assert.Empty(t, stderr.String())
	formatted := apperrors.FormatUserFacing(err)
	assert.Equal(t, 1, strings.Count(formatted, "Config file failed validation"))
	assert.Contains(t, formatted, "neoask onboard")
}

func TestHelpFlagOnSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"safety", "--help"})
	require.NoError(t, root.Execute())
	combined := stdout.String() + stderr.String()
	assert.Contains(t, combined, "safety")
}

func TestGeneratedHelpUsesActiveLocale(t *testing.T) {
	require.NoError(t, i18n.Load("ja"))
	t.Cleanup(func() { require.NoError(t, i18n.Load(i18n.DefaultLocale)) })

	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"--help"})
	require.NoError(t, root.Execute())
	combined := stdout.String() + stderr.String()

	assert.Contains(t, combined, "使用方法")
	assert.Contains(t, combined, "利用可能なコマンド")
	assert.Contains(t, combined, "フラグ")
	assert.NotContains(t, combined, "Usage:")
	assert.NotContains(t, combined, "Available Commands:")
	assert.NotContains(t, combined, "Generate an autocompletion")
	assert.NotContains(t, combined, "Help about any command")
}

func TestValidateAskFlagsRejectsConflicts(t *testing.T) {
	cases := []ask.AskCliOptions{
		{Command: true, Answer: true},
		{Stdin: true, NoStdin: true},
		{Plain: true, Rich: true},
	}
	for _, tc := range cases {
		require.Error(t, validateAskFlags(tc))
	}
	require.NoError(t, validateAskFlags(ask.AskCliOptions{Command: true, Plain: true}))
}
