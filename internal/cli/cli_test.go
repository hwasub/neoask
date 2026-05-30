package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"version"})
	require.NoError(t, root.Execute())
	assert.Equal(t, version.Version+"\n", stdout.String())
}

func TestRootHelpRunsWithoutArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{})
	require.NoError(t, root.Execute())
	combined := stdout.String() + stderr.String()
	assert.True(t, strings.Contains(combined, "neoask"))
}

func TestSubcommandStubsExecuteWithoutError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// `ask` is no longer a stub in S4 — it requires a real LLM and is
	// covered by internal/ask tests. The other subcommands remain stubs
	// until S6.
	subs := [][]string{
		{"model"},
		{"config"},
		{"config", "show"},
		{"history"},
		{"history", "list"},
		{"safety"},
		{"safety", "status"},
		{"doctor"},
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

func TestHelpFlagOnSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := buildRoot(&stdout, &stderr)
	root.SetArgs([]string{"safety", "--help"})
	require.NoError(t, root.Execute())
	combined := stdout.String() + stderr.String()
	assert.Contains(t, combined, "safety")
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
