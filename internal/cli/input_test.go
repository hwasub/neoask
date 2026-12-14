package cli

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/ask"
	"github.com/hwasub/neoask/internal/config"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/ui/plain"
)

func TestPipeApprovalRequiresControlTerminal(t *testing.T) {
	for _, canPrompt := range []bool{true, false} {
		attempted := false
		_, err := selectAskInput(ask.AskCliOptions{}, true, canPrompt, func() (*os.File, error) {
			attempted = true
			return nil, os.ErrNotExist
		})
		assert.Equal(t, canPrompt, attempted)
		require.ErrorContains(t, err, "--dry-run")
		assert.ErrorContains(t, err, "--answer")
	}
}

func TestPipeApprovalUsesSeparateInput(t *testing.T) {
	terminal, writer, err := os.Pipe()
	require.NoError(t, err)
	defer terminal.Close()
	defer writer.Close()
	in, err := selectAskInput(ask.AskCliOptions{}, true, true, func() (*os.File, error) {
		return terminal, nil
	})
	require.NoError(t, err)
	require.Same(t, terminal, in.reader)
	prompt := plain.New(in.reader, io.Discard)
	require.Same(t, prompt, in.disclosurePrompt(prompt))
	_, err = writer.WriteString("no\n")
	require.NoError(t, err)
	result, err := prompt.Clarification(t.Context(), "question", nil)
	require.NoError(t, err)
	assert.Equal(t, "no", result)
}

func TestDisabledContextLeavesApprovalOnStdin(t *testing.T) {
	opts := ask.AskCliOptions{NoStdin: true}
	cfg := effectiveStdinConfig(config.Default().Stdin, opts)
	in, err := selectAskInput(opts, cfg.Enabled, false, nil)
	require.NoError(t, err)
	assert.Same(t, os.Stdin, in.reader)
	assert.Nil(t, in.terminal)
}

func TestPipedPreviewRedactsWithoutAskingForDisclosure(t *testing.T) {
	content := "sk-abcdefghijklmnopqrst"
	stdin := &llm.StdinContext{Present: true, Bytes: len(content), Content: &content}
	for _, opts := range []ask.AskCliOptions{{DryRun: true}, {Answer: true}} {
		in, err := selectAskInput(opts, true, true, nil)
		require.NoError(t, err)
		plainIO := plain.New(in.reader, io.Discard)
		gate := ask.NewSecretDisclosureGate(in.disclosurePrompt(plainIO), "provider", "model")
		var messages []llm.PromptMessage
		if opts.Answer {
			input, err := gate.PrepareCommandGeneration(t.Context(), llm.CommandGenerationInput{Stdin: stdin, ResponseMode: llm.ModeAnswer})
			require.NoError(t, err)
			messages = llm.BuildPromptMessages(input)
		} else {
			input, err := gate.PrepareConversation(t.Context(), llm.ConversationInput{Stdin: stdin})
			require.NoError(t, err)
			messages = llm.BuildConversationMessages(input)
			_, err = plainIO.Clarification(t.Context(), "question", nil)
			require.ErrorContains(t, err, "clarification")
		}
		require.NotContains(t, messages[1].Content, content)
		assert.Contains(t, messages[1].Content, "REDACTED")
	}
}
