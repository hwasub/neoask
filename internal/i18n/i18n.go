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

type Translator struct {
	mu       sync.RWMutex
	locale   string
	primary  bundle
	fallback bundle
}

var global = &Translator{}

func init() {
	if err := global.Load(DefaultLocale); err != nil {
		panic(fmt.Sprintf("i18n: failed to load default locale %q: %v", DefaultLocale, err))
	}
}

func (t *Translator) Load(locale string) error {
	primary, err := loadBundle(locale)
	if err != nil {
		return err
	}
	fb, err := loadBundle(DefaultLocale)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.locale = locale
	t.primary = primary
	t.fallback = fb
	return nil
}

func (t *Translator) Locale() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.locale
}

func (t *Translator) T(key string, args ...any) string {
	t.mu.RLock()
	pattern, ok := t.primary[key]
	if !ok {
		pattern, ok = t.fallback[key]
	}
	t.mu.RUnlock()
	if !ok {
		return key
	}
	if len(args) == 0 {
		return pattern
	}
	return fmt.Sprintf(pattern, args...)
}

func (t *Translator) Has(key string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if _, ok := t.primary[key]; ok {
		return true
	}
	_, ok := t.fallback[key]
	return ok
}

func Load(locale string) error         { return global.Load(locale) }
func Locale() string                   { return global.Locale() }
func T(key string, args ...any) string { return global.T(key, args...) }
func Has(key string) bool              { return global.Has(key) }

func ResolveLocale(setting string, env map[string]string) string {
	if setting != "" && setting != "auto" {
		return normalizeLocale(setting)
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		value := env[key]
		if strings.TrimSpace(value) == "" {
			continue
		}
		return normalizeLocale(value)
	}
	return DefaultLocale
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
