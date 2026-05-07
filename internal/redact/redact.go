package redact

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`\b(opai|or|oaik)-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{12,}\b`),
	regexp.MustCompile(`\b(?:OPENAI_API_KEY|ANTHROPIC_API_KEY|OPENROUTER_API_KEY|[A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|API_KEY))\s*=\s*["']?[^"'\s]+["']?`),
	regexp.MustCompile(`(?i)\b(?:api[_-]?key|token|secret|password)\s*[:=]\s*["']?[^"',\s}]+["']?`),
}

var envSensitiveKey = regexp.MustCompile(`(?i)(?:API_KEY|TOKEN|SECRET|PASSWORD)`)

type Env interface {
	Lookup(key string) (string, bool)
	Each(func(key, value string))
}

type osEnv struct{}

func (osEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
func (osEnv) Each(fn func(key, value string)) {
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		fn(kv[:eq], kv[eq+1:])
	}
}

func OSEnv() Env { return osEnv{} }

type MapEnv map[string]string

func (m MapEnv) Lookup(key string) (string, bool) { v, ok := m[key]; return v, ok }
func (m MapEnv) Each(fn func(key, value string)) {
	for k, v := range m {
		fn(k, v)
	}
}

func Text(input string) string {
	return TextWithEnv(input, OSEnv())
}

func TextWithEnv(input string, env Env) string {
	out := input
	for _, pattern := range secretPatterns {
		out = pattern.ReplaceAllStringFunc(out, func(match string) string {
			if i := strings.IndexByte(match, '='); i >= 0 {
				return match[:i] + "=[REDACTED]"
			}
			if i := strings.IndexByte(match, ':'); i >= 0 {
				return match[:i] + ":[REDACTED]"
			}
			return "[REDACTED]"
		})
	}
	if env != nil {
		env.Each(func(key, value string) {
			if len(value) < 8 {
				return
			}
			if !envSensitiveKey.MatchString(key) {
				return
			}
			out = strings.ReplaceAll(out, value, "[REDACTED]")
		})
	}
	return out
}

func TruncateUTF8(input string, maxBytes int) string {
	if maxBytes < 0 {
		return ""
	}
	if len(input) <= maxBytes {
		return input
	}
	cut := maxBytes
	for cut > 0 {
		r, size := utf8.DecodeLastRuneInString(input[:cut])
		if r != utf8.RuneError || size > 1 {
			break
		}
		cut--
	}
	return input[:cut]
}

func Unknown(value any) any {
	return UnknownWithEnv(value, OSEnv())
}

func UnknownWithEnv(value any, env Env) any {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return TextWithEnv(v, env)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = UnknownWithEnv(item, env)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = UnknownWithEnv(item, env)
		}
		return out
	case json.RawMessage:
		var any_ any
		if err := json.Unmarshal(v, &any_); err != nil {
			return v
		}
		redacted := UnknownWithEnv(any_, env)
		bytes, err := json.Marshal(redacted)
		if err != nil {
			return v
		}
		return json.RawMessage(bytes)
	default:
		return v
	}
}
