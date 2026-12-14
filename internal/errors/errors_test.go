package errors

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/i18n"
)

func TestKindsExposeKind(t *testing.T) {
	e := Config("error.config.invalid_json", "/tmp/foo.json")
	assert.Equal(t, KindConfig, e.Kind())
}

func TestErrorMessageGoesThroughI18n(t *testing.T) {
	e := Config("error.config.invalid_json", "/tmp/foo.json")
	assert.Contains(t, e.Error(), "/tmp/foo.json")
}

func TestUnwrapReturnsCause(t *testing.T) {
	cause := errors.New("underlying")
	e := Config("error.config.read_failed", "/p").WithCause(cause)
	assert.Same(t, cause, errors.Unwrap(e))
}

func TestFormatUserFacingAddsNextStepWhenMissing(t *testing.T) {
	e := Safety("error.config.read_failed", "/p")
	out := FormatUserFacing(e)
	assert.Contains(t, out, "neoask safety status")
}

func TestFormatUserFacingSkipsNextStepWhenAlreadyActionable(t *testing.T) {
	e := Execution("error.next_step.execution")
	out := FormatUserFacing(e)
	assert.Equal(t, i18n.T("error.next_step.execution"), out)
}

func TestFormatUserFacingLocalizesNextStepsOnce(t *testing.T) {
	locale := i18n.Locale()
	t.Cleanup(func() { require.NoError(t, i18n.Load(locale)) })
	for _, lang := range []string{"en", "ko", "ja"} {
		t.Run(lang, func(t *testing.T) {
			require.NoError(t, i18n.Load(lang))
			for _, tc := range []struct {
				err  error
				want string
			}{
				{LLM("llm.error.api_key_missing", "OPENROUTER_API_KEY"), "neoask onboard"},
				{LLM("llm.error.validation_failed", "timeout"), "neoask model"},
				{LLM("llm.error.request_failed", "timeout"), "neoask doctor"},
				{Config("history.error.read_failed", "EOF"), "neoask doctor"},
				{Schema("error.config.ui_mode_invalid"), "neoask onboard"},
				{Config("config.error.unknown_key", "oops", "ui.mode"), ""},
				{LLM("error.ask.context_probe_limit", 3), ""},
			} {
				out := FormatUserFacing(tc.err)
				if tc.want != "" {
					assert.Equal(t, 1, strings.Count(out, tc.want), out)
				}
				if tc.want != "neoask onboard" {
					assert.NotContains(t, out, "neoask onboard")
				}
			}
		})
	}
}

func TestUsageErrorsHaveNoNextStep(t *testing.T) {
	e := Usage("history.error.ambiguous_id", "abc")
	out := FormatUserFacing(e)
	assert.NotContains(t, out, "Run `neoask")
}

func TestFormatUserFacingHandlesProviderAndModel(t *testing.T) {
	e := LLM("error.config.invalid_json", "/p").WithProvider("openai").WithModel("gpt-4o")
	out := FormatUserFacing(e)
	assert.Contains(t, out, "openai")
	assert.Contains(t, out, "gpt-4o")
}

func TestUserCancelledHasNoNextStep(t *testing.T) {
	e := UserCancelled("")
	out := FormatUserFacing(e)
	assert.NotContains(t, out, "Run `neoask")
}

func TestIsUserCancelled(t *testing.T) {
	assert.True(t, IsUserCancelled(UserCancelled("")))
	assert.False(t, IsUserCancelled(Config("error.config.read_failed", "/p")))
	assert.False(t, IsUserCancelled(errors.New("nope")))
}

func TestBriefUsesFirstLine(t *testing.T) {
	e := LLM("error.ask.proposal_failed", "inner detail\n\nReason: nested")
	assert.Equal(t, "Failed to generate command proposal.", Brief(e))
	assert.Equal(t, "plain message", Brief(errors.New("plain message\nmore")))
}

func TestPlainErrorPassthrough(t *testing.T) {
	plain := errors.New("plain message")
	assert.Equal(t, "plain message", FormatUserFacing(plain))
}

func TestNilFormatsAsEmpty(t *testing.T) {
	assert.Equal(t, "", FormatUserFacing(nil))
}
