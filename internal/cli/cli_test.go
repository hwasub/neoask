package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/sheeki03/neoask/internal/version"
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
	subs := [][]string{
		{"ask", "do", "something"},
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
