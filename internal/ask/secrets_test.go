package ask

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/llm"
)

func TestSecretDisclosureGateDefaultsToRedactionAndRemembersChoice(t *testing.T) {
	prompt := &stubPromptIO{secretSelections: []SecretDisclosureSelection{{}}}
	gate := NewSecretDisclosureGate(prompt, "openai-compatible", "test-model")
	input := llm.CommandGenerationInput{UserPrompt: "use sk-redact-secret-abcdefghijklm", ResponseMode: llm.ModeCommand}

	first, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.NoError(t, err)
	assert.Empty(t, first.ApprovedSecretFingerprints)
	assert.NotContains(t, llm.BuildPromptMessages(first)[1].Content, "sk-redact-secret-abcdefghijklm")

	second, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.NoError(t, err)
	assert.Empty(t, second.ApprovedSecretFingerprints)
	assert.Empty(t, prompt.secretSelections)
}

func TestSecretDisclosureGateRevealsSelectedValueForOneRequest(t *testing.T) {
	secret := "sk-send-once-secret-abcdefghijklm"
	input := llm.CommandGenerationInput{UserPrompt: "use " + secret, ResponseMode: llm.ModeCommand}
	findings := llm.FindCommandGenerationSecrets(input)
	require.Len(t, findings, 1)
	prompt := &stubPromptIO{
		secretSelections: []SecretDisclosureSelection{
			{ApprovedFingerprints: []string{findings[0].Fingerprint}},
			{},
		},
		secretConfirmations: []ConfirmationResult{{Confirmed: true, Method: ConfirmationTyped}},
	}
	gate := NewSecretDisclosureGate(prompt, "openai-compatible", "test-model")
	gate.newConfirmationChallenge = func() (ConfirmationChallenge, error) {
		return ConfirmationChallenge{Expected: "41", Choices: []string{"18", "41", "76"}}, nil
	}

	approved, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.NoError(t, err)
	assert.Contains(t, llm.BuildPromptMessages(approved)[1].Content, secret)

	second, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.NoError(t, err)
	assert.NotContains(t, llm.BuildPromptMessages(second)[1].Content, secret)
}

func TestSecretDisclosureGateFailedConfirmationFallsBackToRedaction(t *testing.T) {
	secret := "sk-not-confirmed-secret-abcdefghijklm"
	input := llm.CommandGenerationInput{UserPrompt: secret, ResponseMode: llm.ModeCommand}
	findings := llm.FindCommandGenerationSecrets(input)
	prompt := &stubPromptIO{
		secretSelections:    []SecretDisclosureSelection{{ApprovedFingerprints: []string{findings[0].Fingerprint}}},
		secretConfirmations: []ConfirmationResult{{}},
	}
	gate := NewSecretDisclosureGate(prompt, "openai-compatible", "test-model")
	gate.newConfirmationChallenge = func() (ConfirmationChallenge, error) {
		return ConfirmationChallenge{Expected: "41", Choices: []string{"18", "41", "76"}}, nil
	}

	prepared, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.NoError(t, err)
	assert.NotContains(t, llm.BuildPromptMessages(prepared)[1].Content, secret)
}

func TestSecretDisclosureGateCancellationStopsRequest(t *testing.T) {
	prompt := &stubPromptIO{secretSelections: []SecretDisclosureSelection{{Aborted: true}}}
	gate := NewSecretDisclosureGate(prompt, "openai-compatible", "test-model")
	input := llm.CommandGenerationInput{UserPrompt: "sk-cancel-secret-abcdefghijklm", ResponseMode: llm.ModeCommand}

	_, err := gate.PrepareCommandGeneration(context.Background(), input)
	require.Error(t, err)
	assert.True(t, apperrors.IsUserCancelled(err))
}
