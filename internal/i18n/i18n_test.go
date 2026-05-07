package i18n

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultLocaleLoaded(t *testing.T) {
	assert.Equal(t, DefaultLocale, Locale())
}

func TestKnownKeyLookup(t *testing.T) {
	assert.True(t, Has("cli.root.short"))
	assert.NotEqual(t, "cli.root.short", T("cli.root.short"))
}

func TestUnknownKeyReturnsKey(t *testing.T) {
	assert.False(t, Has("nonexistent.key"))
	assert.Equal(t, "nonexistent.key", T("nonexistent.key"))
}

func TestFormatArgs(t *testing.T) {
	got := T("error.config.invalid_json", "/tmp/foo.json")
	assert.Contains(t, got, "/tmp/foo.json")
}

func TestLoadKnownLocale(t *testing.T) {
	tr := &Translator{}
	require.NoError(t, tr.Load("en"))
	assert.Equal(t, "en", tr.Locale())
	assert.True(t, tr.Has("cli.root.short"))
}

func TestLoadUnknownLocaleErrors(t *testing.T) {
	tr := &Translator{}
	err := tr.Load("xx-zz")
	require.Error(t, err)
}
