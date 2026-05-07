package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed bundles/*.json
var bundlesFS embed.FS

const DefaultLocale = "en"

type bundle map[string]string

type Translator struct {
	mu      sync.RWMutex
	locale  string
	primary bundle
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

func Load(locale string) error          { return global.Load(locale) }
func Locale() string                    { return global.Locale() }
func T(key string, args ...any) string  { return global.T(key, args...) }
func Has(key string) bool               { return global.Has(key) }

func loadBundle(locale string) (bundle, error) {
	data, err := bundlesFS.ReadFile("bundles/" + locale + ".json")
	if err != nil {
		return nil, fmt.Errorf("i18n: read bundle %s: %w", locale, err)
	}
	var b bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("i18n: parse bundle %s: %w", locale, err)
	}
	return b, nil
}
