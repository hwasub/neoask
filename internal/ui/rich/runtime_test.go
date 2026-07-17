package rich

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildRichPromptIORendererReturnsStaticProposal(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	built := BuildRichPromptIO(BuildOptions{
		Stdin:       bytes.NewBuffer(nil),
		Stdout:      &stdout,
		Stderr:      &stderr,
		StdinIsTTY:  true,
		StdoutIsTTY: true,
		StderrIsTTY: true,
		Width:       120,
		Request:     "list files",
	})

	require.Equal(t, "rich", built.Mode)
	banner := built.Renderer(sampleProposal(), nil, nil)
	require.Contains(t, banner, "neoask")
	require.Contains(t, banner, `ask "list files"`)
	require.Contains(t, banner, "ls -la")
}
