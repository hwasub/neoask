package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type FindingKind string

const (
	FindingKnownPattern FindingKind = "known_pattern"
	FindingEnvironment  FindingKind = "environment_value"
	FindingHighEntropy  FindingKind = "high_entropy"
)

type Finding struct {
	Kind        FindingKind `json:"kind"`
	Confidence  string      `json:"confidence"`
	Start       int         `json:"start"`
	End         int         `json:"end"`
	Length      int         `json:"length"`
	Fingerprint string      `json:"fingerprint"`
	Masked      string      `json:"masked"`
	replacement string
}

type ScanResult struct {
	Redacted string    `json:"redacted"`
	Findings []Finding `json:"findings"`
}

const markerPrefix = "[REDACTED_SECRET:"

var markerPattern = regexp.MustCompile(`\[REDACTED_SECRET:fp_[0-9a-f]{8}\]`)

// secretRules match a secret in its first participating group, or as a whole
// when the pattern has no group. The text around the group stays readable.
var secretRules = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`),
	regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`\b(?:opai|or|oaik)-[A-Za-z0-9_-]{12,}\b`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`),
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{30,}|hf_[A-Za-z0-9]{30,})`),
	regexp.MustCompile(`\b(?:xox[abeoprs]-[A-Za-z0-9-]{10,}|AIza[A-Za-z0-9_-]{35}|[rs]k_(?:live|test)_[A-Za-z0-9]{16,})`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`),
	regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{12,})`),
	regexp.MustCompile(`(?i)\bauthorization\\?["']?\s*[:=]\s*\\?["']?basic\s+([A-Za-z0-9+/=]{4,})`),
	regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s/:@"']*:([^\s/@"']+)@`),
	regexp.MustCompile(`\bcurl\b[^\n|;]*?\s(?:-u|--user)[\s=]*["']?[^\s:"']+:([^\s"']+)`),
	regexp.MustCompile(`\b(?:mysql|mysqldump|mysqladmin|mariadb|mariadb-dump)\b[^\n|;]*?\s-p["']?([^\s"']+)`),
	regexp.MustCompile(`\b(?:sshpass\s+-p|redis-cli\b[^\n|;]*?\s-a)\s*["']?([^\s"']+)`),
	regexp.MustCompile(`(?i)\b[a-z0-9_.-]*(?:api[_-]?key|access[_-]?key(?:[_-]?id)?|private[_-]?key|secret[_-]?key|token|secret|password|passwd|passphrase)` +
		`(?:\\?["'])?\s*(?::=|==?|:)\s*(?:\\"((?:[^"\\]|\\[^"])+)\\"|"((?:[^"\\]|\\.)+)"|'([^']+)'|([^"'\\,\s}]+))`),
}

// notSecret matches values that only refer to a secret: variables,
// placeholders, code expressions, type names and plain words after "bearer".
var notSecret = regexp.MustCompile(`^(?:\$\w+|\$\{[^}]*\}?|\$\(.*|%\w+%|<[^>]*>?|\{\{.*|\*+` +
	`|[A-Za-z_][\w.]*[(\[].*|process\.env\.\w+[;,)]*` +
	`|(?i:string|str|number|int|bool|boolean|null|nil|none|undefined|true|false|any|unknown|required|optional|authentication|authorization)[;,)|?]*)$`)

var envSensitiveKey = regexp.MustCompile(`(?i)(?:API_KEY|ACCESS_KEY|PRIVATE_KEY|TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE)`)
var entropyCandidate = regexp.MustCompile(`[A-Za-z0-9_+/=.-]{24,}`)
var entropyAssignmentPrefix = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,31}$`)
var hexValue = regexp.MustCompile(`(?i)^[0-9a-f]+$`)
var uuidValue = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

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
	return ScanWithEnv(input, env).Redacted
}

func TextWithApproved(input string, approvedFingerprints []string) string {
	return TextWithEnvAndApproved(input, OSEnv(), approvedFingerprints)
}

func TextWithEnvAndApproved(input string, env Env, approvedFingerprints []string) string {
	findings := scanFindings(input, env)
	approved := make(map[string]struct{}, len(approvedFingerprints))
	for _, fingerprint := range approvedFingerprints {
		approved[fingerprint] = struct{}{}
	}
	return applyFindings(input, findings, approved)
}

func Scan(input string) ScanResult {
	return ScanWithEnv(input, OSEnv())
}

func ScanWithEnv(input string, env Env) ScanResult {
	findings := scanFindings(input, env)
	return ScanResult{Redacted: applyFindings(input, findings, nil), Findings: findings}
}

func scanFindings(input string, env Env) []Finding {
	findings := knownFindings(input)
	findings = append(findings, environmentFindings(input, env, findings)...)
	findings = append(findings, entropyFindings(input, findings)...)
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Start == findings[j].Start {
			return findings[i].End > findings[j].End
		}
		return findings[i].Start < findings[j].Start
	})
	findings = removeOverlaps(findings)
	return findings
}

func knownFindings(input string) []Finding {
	var findings []Finding
	markers := markerPattern.FindAllStringIndex(input, -1)
	for _, rule := range secretRules {
		for _, loc := range rule.FindAllStringSubmatchIndex(input, -1) {
			start, end := loc[0], loc[1]
			for group := 2; group < len(loc); group += 2 {
				if loc[group] >= 0 {
					start, end = loc[group], loc[group+1]
					break
				}
			}
			value := input[start:end]
			if overlapsAny(start, end, findings) || notSecret.MatchString(value) || slices.ContainsFunc(markers, func(marker []int) bool {
				return start < marker[1] && end > marker[0]
			}) {
				continue
			}
			findings = append(findings, newFinding(FindingKnownPattern, "high", start, end, value))
		}
	}
	return findings
}

func environmentFindings(input string, env Env, existing []Finding) []Finding {
	if env == nil {
		return nil
	}
	var findings []Finding
	env.Each(func(key, value string) {
		if len(value) < 8 || !envSensitiveKey.MatchString(key) {
			return
		}
		start := 0
		for {
			index := strings.Index(input[start:], value)
			if index < 0 {
				return
			}
			from := start + index
			to := from + len(value)
			if !overlapsAny(from, to, existing) && !overlapsAny(from, to, findings) {
				findings = append(findings, newFinding(FindingEnvironment, "high", from, to, value))
			}
			start = to
		}
	})
	return findings
}

func entropyFindings(input string, existing []Finding) []Finding {
	var findings []Finding
	for _, loc := range entropyCandidate.FindAllStringIndex(input, -1) {
		if overlapsAny(loc[0], loc[1], existing) {
			continue
		}
		value := input[loc[0]:loc[1]]
		if index := strings.IndexByte(value, '='); index > 0 && len(value)-index-1 >= 24 && entropyAssignmentPrefix.MatchString(value[:index]) {
			loc[0] += index + 1
			value = input[loc[0]:loc[1]]
		}
		if entropyExempt(value) || shannonEntropy(value) < 4.0 {
			continue
		}
		findings = append(findings, newFinding(FindingHighEntropy, "medium", loc[0], loc[1], value))
	}
	return findings
}

func entropyExempt(value string) bool {
	trimmed := strings.Trim(value, ".")
	if uuidValue.MatchString(trimmed) {
		return true
	}
	if hexValue.MatchString(trimmed) {
		switch len(trimmed) {
		case 32, 40, 64, 96, 128:
			return true
		}
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "sha256-") || strings.HasPrefix(lower, "sha384-") || strings.HasPrefix(lower, "sha512-") ||
		looksLikeWords(trimmed) || looksLikePath(trimmed)
}

// looksLikePath accepts lower-case paths whose long segments are readable.
// Mixed-case values with slashes may be base64, so they need looksLikeWords.
func looksLikePath(value string) bool {
	if !strings.Contains(value, "/") || strings.ContainsAny(value, "+=") || strings.ToLower(value) != value {
		return false
	}
	for _, segment := range strings.Split(value, "/") {
		if len(segment) >= 24 && !entropyExempt(segment) {
			return false
		}
	}
	return true
}

// looksLikeWords reports whether value reads as names joined by separators or
// camel case. Random strings change character class every one or two letters.
func looksLikeWords(value string) bool {
	const longestWord, longestNumber = 16, 14
	words, letters := 0, 0
	for i := 0; i < len(value); {
		class := characterClass(value[i])
		end := i + 1
		for end < len(value) && characterClass(value[end]) == class {
			end++
		}
		switch class {
		case digitCharacter:
			if end-i > longestNumber {
				return false
			}
		case upperCharacter:
			// The last capital before lower-case letters starts the next word.
			if end < len(value) && characterClass(value[end]) == lowerCharacter {
				if end-i > 1 {
					words, letters = words+1, letters+end-i-1
				}
				i = end - 1
				for end < len(value) && characterClass(value[end]) == lowerCharacter {
					end++
				}
			}
			fallthrough
		case lowerCharacter:
			if end-i > longestWord {
				return false
			}
			words, letters = words+1, letters+end-i
		}
		i = end
	}
	return words > 0 && float64(letters)/float64(words) >= 3.5
}

type character int

const (
	separatorCharacter character = iota
	lowerCharacter
	upperCharacter
	digitCharacter
)

func characterClass(c byte) character {
	switch {
	case c >= 'a' && c <= 'z':
		return lowerCharacter
	case c >= 'A' && c <= 'Z':
		return upperCharacter
	case c >= '0' && c <= '9':
		return digitCharacter
	default:
		return separatorCharacter
	}
}

func shannonEntropy(value string) float64 {
	if value == "" {
		return 0
	}
	counts := make(map[byte]int)
	for index := 0; index < len(value); index++ {
		counts[value[index]]++
	}
	total := float64(len(value))
	entropy := 0.0
	for _, count := range counts {
		probability := float64(count) / total
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}

func newFinding(kind FindingKind, confidence string, start, end int, value string) Finding {
	return Finding{
		Kind: kind, Confidence: confidence, Start: start, End: end,
		Length: len(value), Fingerprint: fingerprint(value), Masked: mask(value), replacement: redactionMarker(value),
	}
}

func redactionMarker(value string) string {
	return markerPrefix + fingerprint(value) + "]"
}

func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "fp_" + hex.EncodeToString(sum[:4])
}

func mask(value string) string {
	if len(value) < 20 {
		return strings.Repeat("*", len(value))
	}
	return value[:4] + "…" + value[len(value)-4:] + " (" + strconv.Itoa(len(value)) + ")"
}

func overlapsAny(start, end int, findings []Finding) bool {
	for _, finding := range findings {
		if start < finding.End && end > finding.Start {
			return true
		}
	}
	return false
}

func removeOverlaps(findings []Finding) []Finding {
	out := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		if overlapsAny(finding.Start, finding.End, out) {
			continue
		}
		out = append(out, finding)
	}
	return out
}

func applyFindings(input string, findings []Finding, approved map[string]struct{}) string {
	if len(findings) == 0 {
		return input
	}
	var out strings.Builder
	start := 0
	for _, finding := range findings {
		out.WriteString(input[start:finding.Start])
		if _, ok := approved[finding.Fingerprint]; ok {
			out.WriteString(input[finding.Start:finding.End])
		} else {
			out.WriteString(finding.replacement)
		}
		start = finding.End
	}
	out.WriteString(input[start:])
	return out.String()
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
