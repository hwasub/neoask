package i18n

import (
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
