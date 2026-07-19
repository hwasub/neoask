package i18n

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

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

func TestResolveLocaleUsesConfiguredLanguage(t *testing.T) {
	assert.Equal(t, "ja", ResolveLocale("ja", map[string]string{"LANG": "ko_KR.UTF-8"}))
}

func TestResolveLocaleUsesEnvironmentPrecedence(t *testing.T) {
	env := map[string]string{
		"LC_ALL":      "ko_KR.UTF-8",
		"LC_MESSAGES": "ja_JP.UTF-8",
		"LANG":        "en_US.UTF-8",
	}
	assert.Equal(t, "ko", ResolveLocale("auto", env))
	delete(env, "LC_ALL")
	assert.Equal(t, "ja", ResolveLocale("auto", env))
}

func TestResolveLocaleFallsBackToEnglish(t *testing.T) {
	assert.Equal(t, "en", ResolveLocale("auto", map[string]string{"LANG": "fr_FR.UTF-8"}))
	assert.Equal(t, "en", ResolveLocale("auto", nil))
}

func TestLoadBundleDetectsDuplicateKeyAcrossFiles(t *testing.T) {
	mfs := fstest.MapFS{
		"bundles/test/a.json": &fstest.MapFile{Data: []byte(`{"shared.key":"first"}`)},
		"bundles/test/b.json": &fstest.MapFile{Data: []byte(`{"shared.key":"second"}`)},
	}
	_, err := loadBundleFromFS(mfs, "test")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate key")
	assert.Contains(t, err.Error(), "shared.key")
}

func TestLoadBundleMergesAcrossFiles(t *testing.T) {
	mfs := fstest.MapFS{
		"bundles/test/a.json": &fstest.MapFile{Data: []byte(`{"a.key":"alpha"}`)},
		"bundles/test/b.json": &fstest.MapFile{Data: []byte(`{"b.key":"beta"}`)},
	}
	got, err := loadBundleFromFS(mfs, "test")
	require.NoError(t, err)
	assert.Equal(t, "alpha", got["a.key"])
	assert.Equal(t, "beta", got["b.key"])
	assert.Len(t, got, 2)
}

func TestLoadBundleEmptyDirErrors(t *testing.T) {
	mfs := fstest.MapFS{
		"bundles/test/.gitkeep": &fstest.MapFile{Data: []byte("")},
	}
	_, err := loadBundleFromFS(mfs, "test")
	require.Error(t, err)
}

func TestLoadBundleRejectsInvalidJSON(t *testing.T) {
	mfs := fstest.MapFS{
		"bundles/test/bad.json": &fstest.MapFile{Data: []byte(`{not json`)},
	}
	_, err := loadBundleFromFS(mfs, "test")
	require.Error(t, err)
}

func TestLocalesCoverEveryUserFacingKey(t *testing.T) {
	english, err := loadBundle("en")
	require.NoError(t, err)
	for _, locale := range []string{"ko", "ja"} {
		t.Run(locale, func(t *testing.T) {
			translated, err := loadBundle(locale)
			require.NoError(t, err)
			for key, pattern := range english {
				if strings.HasPrefix(key, "llm.prompt.") {
					continue
				}
				localized, ok := translated[key]
				require.Truef(t, ok, "missing translated key %s", key)
				assert.Equalf(t, formatSignature(pattern), formatSignature(localized), "format arguments changed for %s", key)
			}
		})
	}
}

var formatDirectiveRE = regexp.MustCompile(`%(?:\[[0-9]+\])?[-+# 0-9.]*([a-zA-Z])`)

func formatSignature(pattern string) []string {
	matches := formatDirectiveRE.FindAllStringSubmatch(pattern, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	sort.Strings(out)
	return out
}
