package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
)

//go:embed bundles/*/*.json
var bundlesFS embed.FS

const DefaultLocale = "en"

type bundle map[string]string

// Translator looks keys up in the chosen locale and then in the default one,
// which is read only when it is needed.
type Translator struct {
	mu      sync.RWMutex
	locale  string
	primary bundle
}

var global = &Translator{locale: DefaultLocale}

var defaultBundle = sync.OnceValues(func() (bundle, error) { return loadBundle(DefaultLocale) })

func (t *Translator) Load(locale string) error {
	load := defaultBundle
	if locale != DefaultLocale {
		load = func() (bundle, error) { return loadBundle(locale) }
	}
	primary, err := load()
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.locale = locale
	t.primary = primary
	return nil
}

func (t *Translator) Locale() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.locale
}

func (t *Translator) lookup(key string) (string, bool) {
	t.mu.RLock()
	pattern, ok := t.primary[key]
	t.mu.RUnlock()
	if ok {
		return pattern, true
	}
	fallback, err := defaultBundle()
	if err != nil {
		panic(fmt.Sprintf("i18n: failed to load default locale %q: %v", DefaultLocale, err))
	}
	pattern, ok = fallback[key]
	return pattern, ok
}

func (t *Translator) T(key string, args ...any) string {
	pattern, ok := t.lookup(key)
	if !ok {
		return key
	}
	if len(args) == 0 {
		return pattern
	}
	return fmt.Sprintf(pattern, args...)
}

func (t *Translator) Has(key string) bool {
	_, ok := t.lookup(key)
	return ok
}

func Load(locale string) error         { return global.Load(locale) }
func Locale() string                   { return global.Locale() }
func T(key string, args ...any) string { return global.T(key, args...) }
func Has(key string) bool              { return global.Has(key) }

func ResolveLocale(setting, detected string) string {
	if setting != "" && setting != "auto" {
		return normalizeLocale(setting)
	}
	return normalizeLocale(detected)
}

func normalizeLocale(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if cut := strings.IndexAny(value, ".@"); cut >= 0 {
		value = value[:cut]
	}
	if cut := strings.IndexAny(value, "_-"); cut >= 0 {
		value = value[:cut]
	}
	switch value {
	case "ko", "ja", "en":
		return value
	default:
		return DefaultLocale
	}
}

// loadBundle reads every `bundles/<locale>/*.json` file and merges them into
// one map. Duplicate keys across files trigger an error naming both files —
// silent overrides would make translation drift hard to spot.
func loadBundle(locale string) (bundle, error) {
	return loadBundleFromFS(bundlesFS, locale)
}

// loadBundleFromFS is the testable seam: the production path passes the
// embed.FS, tests pass an fstest.MapFS to exercise duplicate-key detection
// and other edge cases without writing real files.
func loadBundleFromFS(srcFS fs.FS, locale string) (bundle, error) {
	dir := "bundles/" + locale
	entries, err := fs.ReadDir(srcFS, dir)
	if err != nil {
		return nil, fmt.Errorf("i18n: read bundle dir %s: %w", locale, err)
	}

	// Sort for deterministic load order; matters only for error messages
	// when two files collide on the same key.
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	merged := bundle{}
	keyOrigin := make(map[string]string, 256)
	for _, name := range names {
		full := path.Join(dir, name)
		data, err := fs.ReadFile(srcFS, full)
		if err != nil {
			return nil, fmt.Errorf("i18n: read bundle file %s: %w", full, err)
		}
		var b bundle
		if err := json.Unmarshal(data, &b); err != nil {
			return nil, fmt.Errorf("i18n: parse bundle %s: %w", full, err)
		}
		for k, v := range b {
			if prior, dup := keyOrigin[k]; dup {
				return nil, fmt.Errorf("i18n: duplicate key %q in %s (also defined in %s)", k, full, prior)
			}
			merged[k] = v
			keyOrigin[k] = full
		}
	}

	if len(merged) == 0 {
		return nil, fmt.Errorf("i18n: no keys loaded from bundles/%s", locale)
	}
	return merged, nil
}
