package ask

import (
	"context"

	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/redact"
)

type SecretDisclosureRequest struct {
	Provider string
	Model    string
	Findings []redact.Finding
}

type SecretDisclosureSelection struct {
	ApprovedFingerprints []string
	Aborted              bool
}

type SecretDisclosureGate struct {
	promptIO                 PromptIO
	provider                 string
	model                    string
	redactedForSession       map[string]struct{}
	newConfirmationChallenge func() (ConfirmationChallenge, error)
}

func NewSecretDisclosureGate(promptIO PromptIO, provider, model string) *SecretDisclosureGate {
	return &SecretDisclosureGate{
		promptIO: promptIO, provider: provider, model: model,
		redactedForSession: map[string]struct{}{},
	}
}

func (g *SecretDisclosureGate) PrepareCommandGeneration(ctx context.Context, input llm.CommandGenerationInput) (llm.CommandGenerationInput, error) {
	approved, err := g.authorize(ctx, llm.FindCommandGenerationSecrets(input))
	if err != nil {
		return llm.CommandGenerationInput{}, err
	}
	input.ApprovedSecretFingerprints = approved
	return input, nil
}

func (g *SecretDisclosureGate) PrepareConversation(ctx context.Context, input llm.ConversationInput) (llm.ConversationInput, error) {
	approved, err := g.authorize(ctx, llm.FindConversationSecrets(input))
	if err != nil {
		return llm.ConversationInput{}, err
	}
	input.ApprovedSecretFingerprints = approved
	return input, nil
}

func (g *SecretDisclosureGate) authorize(ctx context.Context, findings []redact.Finding) ([]string, error) {
	if g == nil || g.promptIO == nil {
		return nil, nil
	}
	pending := g.pending(findings)
	if len(pending) == 0 {
		return nil, nil
	}
	request := SecretDisclosureRequest{Provider: g.provider, Model: g.model, Findings: pending}
	selection, err := g.promptIO.SelectSecretDisclosure(ctx, request)
	if err != nil {
		return nil, err
	}
	if selection.Aborted {
		return nil, apperrors.UserCancelled("error.user_cancelled.default")
	}
	selected := selectFindings(pending, selection.ApprovedFingerprints)
	if len(selected) == 0 {
		g.rememberRedacted(pending)
		return nil, nil
	}
	challenge, err := g.confirmationChallenge()
	if err != nil {
		return nil, apperrors.LLM("error.ask.confirmation_failed", err.Error()).WithCause(err)
	}
	confirmation, err := g.promptIO.ConfirmSecretDisclosure(ctx, request, selected, challenge)
	if err != nil {
		return nil, err
	}
	if !confirmation.Confirmed {
		g.rememberRedacted(pending)
		return nil, nil
	}
	approved := make([]string, len(selected))
	selectedSet := make(map[string]struct{}, len(selected))
	for index, finding := range selected {
		approved[index] = finding.Fingerprint
		selectedSet[finding.Fingerprint] = struct{}{}
	}
	for _, finding := range pending {
		if _, ok := selectedSet[finding.Fingerprint]; !ok {
			g.redactedForSession[finding.Fingerprint] = struct{}{}
		}
	}
	return approved, nil
}

func (g *SecretDisclosureGate) confirmationChallenge() (ConfirmationChallenge, error) {
	if g.newConfirmationChallenge != nil {
		return g.newConfirmationChallenge()
	}
	return NewNumericConfirmationChallenge(nil)
}

func (g *SecretDisclosureGate) pending(findings []redact.Finding) []redact.Finding {
	out := make([]redact.Finding, 0, len(findings))
	for _, finding := range findings {
		if _, redacted := g.redactedForSession[finding.Fingerprint]; !redacted {
			out = append(out, finding)
		}
	}
	return out
}

func (g *SecretDisclosureGate) rememberRedacted(findings []redact.Finding) {
	for _, finding := range findings {
		g.redactedForSession[finding.Fingerprint] = struct{}{}
	}
}

func selectFindings(findings []redact.Finding, fingerprints []string) []redact.Finding {
	wanted := make(map[string]struct{}, len(fingerprints))
	for _, fingerprint := range fingerprints {
		wanted[fingerprint] = struct{}{}
	}
	out := make([]redact.Finding, 0, len(wanted))
	for _, finding := range findings {
		if _, ok := wanted[finding.Fingerprint]; ok {
			out = append(out, finding)
		}
	}
	return out
}
