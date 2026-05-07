package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	jsv "github.com/santhosh-tekuri/jsonschema/v6"
)

// CommandPlaceholder mirrors src/llm/schema.ts CommandPlaceholderSchema.
//
// `Description` and `DefaultValue` are nullable in the TS schema with a
// default of `null`. Decoding accepts JSON null; pointers are nil when null
// or absent.
type CommandPlaceholder struct {
	Name         string  `json:"name"`
	Prompt       string  `json:"prompt"`
	Description  *string `json:"description,omitempty"`
	DefaultValue *string `json:"defaultValue,omitempty"`
}

// ClarificationOption mirrors src/llm/schema.ts ClarificationOptionSchema.
type ClarificationOption struct {
	Label       string  `json:"label"`
	Value       string  `json:"value"`
	Description *string `json:"description,omitempty"`
}

// CommandArgv mirrors `argv` of CommandProposalSchema (object | null).
type CommandArgv struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
}

// CommandAlternative mirrors entries of `alternatives` in CommandProposalSchema.
type CommandAlternative struct {
	Label   string `json:"label"`
	Command string `json:"command"`
}

// CommandProposal mirrors src/llm/schema.ts CommandProposalSchema.
//
// IMPORTANT: this struct (and its schema) MUST NOT contain risk, allow, warn,
// or block fields. That exclusion is part of the safety contract — see
// AGENTS.md and the system prompt under the i18n key
// `llm.prompt.system.preamble`.
type CommandProposal struct {
	Intent                string               `json:"intent"`
	Command               string               `json:"command"`
	ExecutionMode         string               `json:"executionMode"`
	Argv                  *CommandArgv         `json:"argv"`
	CwdRequired           bool                 `json:"cwdRequired"`
	Explanation           string               `json:"explanation"`
	Placeholders          []CommandPlaceholder `json:"placeholders"`
	Alternatives          []CommandAlternative `json:"alternatives"`
	RequiresClarification bool                 `json:"requiresClarification"`
	ClarificationQuestion *string              `json:"clarificationQuestion"`
	ClarificationOptions  []ClarificationOption `json:"clarificationOptions"`
}

// AnswerResponse mirrors src/llm/schema.ts AnswerResponseSchema.
type AnswerResponse struct {
	Intent                string                `json:"intent"`
	Answer                string                `json:"answer"`
	InputSummary          *string               `json:"inputSummary"`
	Citations             []string              `json:"citations"`
	Warnings              []string              `json:"warnings"`
	RequiresClarification bool                  `json:"requiresClarification"`
	ClarificationQuestion *string               `json:"clarificationQuestion"`
	ClarificationOptions  []ClarificationOption `json:"clarificationOptions"`
}

// ResponseKind is the discriminator for LLMResponse on the wire.
type ResponseKind string

const (
	KindCommand ResponseKind = "command"
	KindAnswer  ResponseKind = "answer"
)

// LLMResponse is the discriminated union returned by ContinueConversation.
//
// The TS shape is a discriminatedUnion("kind", [...]) over the command
// proposal and answer response. We model it as a tagged struct: the caller
// inspects Kind and reads the corresponding inner pointer.
type LLMResponse struct {
	Kind    ResponseKind     `json:"kind"`
	Command *CommandProposal `json:"-"`
	Answer  *AnswerResponse  `json:"-"`
}

// MarshalJSON serializes LLMResponse as a flat object with the `kind`
// discriminator + the inner shape's fields, matching the TS wire format.
func (r LLMResponse) MarshalJSON() ([]byte, error) {
	switch r.Kind {
	case KindCommand:
		if r.Command == nil {
			return nil, fmt.Errorf("llm: LLMResponse.Kind=command but Command is nil")
		}
		return marshalWithKind(r.Command, KindCommand)
	case KindAnswer:
		if r.Answer == nil {
			return nil, fmt.Errorf("llm: LLMResponse.Kind=answer but Answer is nil")
		}
		return marshalWithKind(r.Answer, KindAnswer)
	default:
		return nil, fmt.Errorf("llm: LLMResponse.Kind=%q not in {command, answer}", r.Kind)
	}
}

func marshalWithKind(value any, kind ResponseKind) ([]byte, error) {
	inner, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(inner) < 2 || inner[0] != '{' {
		return nil, fmt.Errorf("llm: inner JSON for LLMResponse is not an object")
	}
	prefix := []byte(fmt.Sprintf(`{"kind":%q`, string(kind)))
	if len(inner) == 2 {
		return append(prefix, '}'), nil
	}
	out := append(prefix, ',')
	return append(out, inner[1:]...), nil
}

// ----- JSON Schema construction (manual, mirrors zod source) -----

func nullable(typeStr string) any {
	return map[string]any{"type": []any{typeStr, "null"}}
}

func nullableObject(properties map[string]any, required []string) map[string]any {
	return map[string]any{
		"type": []any{"object", "null"},
		"properties": properties,
		"additionalProperties": false,
		"required": required,
	}
}

func placeholderSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"name": map[string]any{
				"type":    "string",
				"pattern": "^[A-Z][A-Z0-9_]*$",
			},
			"prompt":       map[string]any{"type": "string", "minLength": 1},
			"description":  nullable("string"),
			"defaultValue": nullable("string"),
		},
		// `description` and `defaultValue` have `.default(null)` in zod →
		// optional in input. `name` and `prompt` are required.
		"required": []string{"name", "prompt"},
	}
}

func clarificationOptionSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"label":       map[string]any{"type": "string", "minLength": 1},
			"value":       map[string]any{"type": "string", "minLength": 1},
			"description": nullable("string"),
		},
		"required": []string{"label", "value"},
	}
}

func argvSchema() map[string]any {
	return nullableObject(
		map[string]any{
			"program": map[string]any{"type": "string", "minLength": 1},
			"args":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		[]string{"program", "args"},
	)
}

func alternativeSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"label":   map[string]any{"type": "string", "minLength": 1},
			"command": map[string]any{"type": "string", "minLength": 1},
		},
		"required": []string{"label", "command"},
	}
}

func commandProposalSchemaMap() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"intent":      map[string]any{"type": "string", "minLength": 1},
			"command":     map[string]any{"type": "string", "minLength": 1},
			"executionMode": map[string]any{
				"type": "string",
				"enum": []any{"argv", "shell"},
			},
			"argv":        argvSchema(),
			"cwdRequired": map[string]any{"type": "boolean"},
			"explanation": map[string]any{"type": "string", "minLength": 1},
			"placeholders": map[string]any{
				"type":     "array",
				"items":    placeholderSchema(),
				"maxItems": 8,
			},
			"alternatives": map[string]any{
				"type":     "array",
				"items":    alternativeSchema(),
				"maxItems": 3,
			},
			"requiresClarification": map[string]any{"type": "boolean"},
			"clarificationQuestion": nullable("string"),
			"clarificationOptions": map[string]any{
				"type":     "array",
				"items":    clarificationOptionSchema(),
				"maxItems": 4,
			},
		},
		// `placeholders`, `alternatives`, `clarificationOptions` have `.default([])`
		// → optional in input. The other non-defaulted, non-optional fields stay
		// required, including the nullable `argv` and `clarificationQuestion`.
		"required": []string{
			"intent",
			"command",
			"executionMode",
			"argv",
			"cwdRequired",
			"explanation",
			"requiresClarification",
			"clarificationQuestion",
		},
	}
}

func answerResponseSchemaMap() map[string]any {
	return map[string]any{
		"type": "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"intent":       map[string]any{"type": "string", "minLength": 1},
			"answer":       map[string]any{"type": "string", "minLength": 1},
			"inputSummary": nullable("string"),
			"citations": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"warnings": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
			"requiresClarification": map[string]any{"type": "boolean"},
			"clarificationQuestion": nullable("string"),
			"clarificationOptions": map[string]any{
				"type":     "array",
				"items":    clarificationOptionSchema(),
				"maxItems": 4,
			},
		},
		"required": []string{
			"intent",
			"answer",
			"inputSummary",
			"requiresClarification",
			"clarificationQuestion",
		},
	}
}

func withKindMap(base map[string]any, kind string) map[string]any {
	// Shallow-copy with kind added to properties + required.
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	props := cloneMap(out["properties"].(map[string]any))
	props["kind"] = map[string]any{
		"type":  "string",
		"const": kind,
	}
	out["properties"] = props
	required, _ := out["required"].([]string)
	out["required"] = append(append([]string{}, required...), "kind")
	return out
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CommandProposalJSONSchema returns the JSON Schema bytes for CommandProposal.
//
// This is the schema we hand to providers as the structured-output target; it
// is also the schema we use for runtime validation via santhosh-tekuri.
func CommandProposalJSONSchema() []byte {
	if err := ensureSchemas(); err != nil {
		panic(err)
	}
	return commandProposalSchemaBytes
}

// AnswerResponseJSONSchema returns the JSON Schema bytes for AnswerResponse.
func AnswerResponseJSONSchema() []byte {
	if err := ensureSchemas(); err != nil {
		panic(err)
	}
	return answerResponseSchemaBytes
}

// LLMResponseJSONSchema returns the JSON Schema bytes for the discriminated
// union (used when a provider supports oneOf-style structured outputs).
func LLMResponseJSONSchema() []byte {
	if err := ensureSchemas(); err != nil {
		panic(err)
	}
	return llmResponseSchemaBytes
}

var (
	commandProposalSchemaBytes []byte
	answerResponseSchemaBytes  []byte
	llmResponseSchemaBytes     []byte

	commandValidator *jsv.Schema
	answerValidator  *jsv.Schema
	unionValidator   *jsv.Schema

	schemaInitOnce sync.Once
	schemaInitErr  error
)

func ensureSchemas() error {
	schemaInitOnce.Do(func() { schemaInitErr = initSchemas() })
	return schemaInitErr
}

func initSchemas() error {
	cmd := commandProposalSchemaMap()
	ans := answerResponseSchemaMap()
	cmdK := withKindMap(cmd, string(KindCommand))
	ansK := withKindMap(ans, string(KindAnswer))
	union := map[string]any{
		"oneOf": []any{cmdK, ansK},
	}

	cmdBytes, err := json.Marshal(cmd)
	if err != nil {
		return fmt.Errorf("llm: marshal CommandProposal schema: %w", err)
	}
	ansBytes, err := json.Marshal(ans)
	if err != nil {
		return fmt.Errorf("llm: marshal AnswerResponse schema: %w", err)
	}
	unionBytes, err := json.Marshal(union)
	if err != nil {
		return fmt.Errorf("llm: marshal LLMResponse schema: %w", err)
	}

	commandProposalSchemaBytes = cmdBytes
	answerResponseSchemaBytes = ansBytes
	llmResponseSchemaBytes = unionBytes

	cv, err := compileSchema(cmdBytes)
	if err != nil {
		return fmt.Errorf("llm: compile CommandProposal validator: %w", err)
	}
	av, err := compileSchema(ansBytes)
	if err != nil {
		return fmt.Errorf("llm: compile AnswerResponse validator: %w", err)
	}
	uv, err := compileSchema(unionBytes)
	if err != nil {
		return fmt.Errorf("llm: compile LLMResponse validator: %w", err)
	}
	commandValidator = cv
	answerValidator = av
	unionValidator = uv
	return nil
}

func compileSchema(schemaBytes []byte) (*jsv.Schema, error) {
	c := jsv.NewCompiler()
	doc, err := jsv.UnmarshalJSON(bytes.NewReader(schemaBytes))
	if err != nil {
		return nil, err
	}
	if err := c.AddResource("internal", doc); err != nil {
		return nil, err
	}
	return c.Compile("internal")
}

// CommandProposalValidator returns a compiled validator for CommandProposal.
//
// The validator is shared and immutable; callers must treat it as read-only.
func CommandProposalValidator() (*jsv.Schema, error) {
	if err := ensureSchemas(); err != nil {
		return nil, err
	}
	return commandValidator, nil
}

// AnswerResponseValidator returns a compiled validator for AnswerResponse.
func AnswerResponseValidator() (*jsv.Schema, error) {
	if err := ensureSchemas(); err != nil {
		return nil, err
	}
	return answerValidator, nil
}

// LLMResponseValidator returns the union validator (kind=command|answer).
func LLMResponseValidator() (*jsv.Schema, error) {
	if err := ensureSchemas(); err != nil {
		return nil, err
	}
	return unionValidator, nil
}

// ValidateCommandProposal validates a JSON value against the CommandProposal
// schema and returns a typed value.
//
// `value` may be []byte, json.RawMessage, string, or an already-decoded any.
func ValidateCommandProposal(value any) (CommandProposal, error) {
	if err := ensureSchemas(); err != nil {
		return CommandProposal{}, err
	}
	v, err := normalizeValidationInput(value)
	if err != nil {
		return CommandProposal{}, err
	}
	if err := commandValidator.Validate(v); err != nil {
		return CommandProposal{}, err
	}
	withDefaults := applyCommandProposalDefaults(v)
	var out CommandProposal
	if err := decodeStrict(withDefaults, &out); err != nil {
		return CommandProposal{}, err
	}
	return out, nil
}

// ValidateAnswerResponse validates a JSON value against the AnswerResponse
// schema and returns a typed value.
func ValidateAnswerResponse(value any) (AnswerResponse, error) {
	if err := ensureSchemas(); err != nil {
		return AnswerResponse{}, err
	}
	v, err := normalizeValidationInput(value)
	if err != nil {
		return AnswerResponse{}, err
	}
	if err := answerValidator.Validate(v); err != nil {
		return AnswerResponse{}, err
	}
	withDefaults := applyAnswerResponseDefaults(v)
	var out AnswerResponse
	if err := decodeStrict(withDefaults, &out); err != nil {
		return AnswerResponse{}, err
	}
	return out, nil
}

// applyCommandProposalDefaults fills in zod defaults that the schema treats
// as optional in input but produces in output: empty arrays for placeholders,
// alternatives, clarificationOptions; nulls for description/defaultValue.
func applyCommandProposalDefaults(value any) any {
	m, ok := value.(map[string]any)
	if !ok {
		return value
	}
	out := cloneMap(m)
	if _, ok := out["placeholders"]; !ok {
		out["placeholders"] = []any{}
	}
	if _, ok := out["alternatives"]; !ok {
		out["alternatives"] = []any{}
	}
	if _, ok := out["clarificationOptions"]; !ok {
		out["clarificationOptions"] = []any{}
	}
	if phs, ok := out["placeholders"].([]any); ok {
		for i, ph := range phs {
			if pm, ok := ph.(map[string]any); ok {
				phs[i] = applyPlaceholderDefaults(pm)
			}
		}
	}
	if cos, ok := out["clarificationOptions"].([]any); ok {
		for i, co := range cos {
			if cm, ok := co.(map[string]any); ok {
				cos[i] = applyClarificationOptionDefaults(cm)
			}
		}
	}
	return out
}

func applyAnswerResponseDefaults(value any) any {
	m, ok := value.(map[string]any)
	if !ok {
		return value
	}
	out := cloneMap(m)
	if _, ok := out["citations"]; !ok {
		out["citations"] = []any{}
	}
	if _, ok := out["warnings"]; !ok {
		out["warnings"] = []any{}
	}
	if _, ok := out["clarificationOptions"]; !ok {
		out["clarificationOptions"] = []any{}
	}
	if cos, ok := out["clarificationOptions"].([]any); ok {
		for i, co := range cos {
			if cm, ok := co.(map[string]any); ok {
				cos[i] = applyClarificationOptionDefaults(cm)
			}
		}
	}
	return out
}

func applyPlaceholderDefaults(m map[string]any) map[string]any {
	out := cloneMap(m)
	if _, ok := out["description"]; !ok {
		out["description"] = nil
	}
	if _, ok := out["defaultValue"]; !ok {
		out["defaultValue"] = nil
	}
	return out
}

func applyClarificationOptionDefaults(m map[string]any) map[string]any {
	out := cloneMap(m)
	if _, ok := out["description"]; !ok {
		out["description"] = nil
	}
	return out
}

// normalizeValidationInput converts either []byte/string/json.RawMessage or
// already-decoded JSON (map[string]any/[]any/etc.) into the shape
// jsonschema/v6 expects.
func normalizeValidationInput(value any) (any, error) {
	switch v := value.(type) {
	case []byte:
		return jsv.UnmarshalJSON(bytes.NewReader(v))
	case json.RawMessage:
		return jsv.UnmarshalJSON(bytes.NewReader(v))
	case string:
		return jsv.UnmarshalJSON(bytes.NewReader([]byte(v)))
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return jsv.UnmarshalJSON(bytes.NewReader(b))
	}
}

func decodeStrict(value any, target any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(target)
}

// ParseLLMResponsePayload mirrors src/llm/schema.ts parseLLMResponsePayload.
//
// Tries CommandProposal, then AnswerResponse, then the strict union.
func ParseLLMResponsePayload(payload []byte) (LLMResponse, error) {
	if err := ensureSchemas(); err != nil {
		return LLMResponse{}, err
	}
	value, err := jsv.UnmarshalJSON(bytes.NewReader(payload))
	if err != nil {
		return LLMResponse{}, fmt.Errorf("llm: payload is not valid JSON: %w", err)
	}
	return ParseLLMResponseValue(value)
}

// ParseLLMResponseValue is the variant that operates on an already-decoded
// JSON value (map[string]any/etc.). Adapters that have parsed tool-call
// arguments directly from an SDK envelope should call this.
func ParseLLMResponseValue(value any) (LLMResponse, error) {
	if err := ensureSchemas(); err != nil {
		return LLMResponse{}, err
	}

	if cmd, err := ValidateCommandProposal(value); err == nil {
		return LLMResponse{Kind: KindCommand, Command: &cmd}, nil
	}

	if ans, err := ValidateAnswerResponse(value); err == nil {
		return LLMResponse{Kind: KindAnswer, Answer: &ans}, nil
	}

	normalized, err := normalizeValidationInput(value)
	if err != nil {
		return LLMResponse{}, fmt.Errorf("llm: payload could not be normalized: %w", err)
	}
	if err := unionValidator.Validate(normalized); err != nil {
		return LLMResponse{}, fmt.Errorf("llm: payload did not match LLMResponse union: %w", err)
	}
	tag := struct {
		Kind ResponseKind `json:"kind"`
	}{}
	b, err := json.Marshal(normalized)
	if err != nil {
		return LLMResponse{}, err
	}
	if err := json.Unmarshal(b, &tag); err != nil {
		return LLMResponse{}, err
	}
	switch tag.Kind {
	case KindCommand:
		stripped := stripKey(normalized, "kind")
		cmd, err := ValidateCommandProposal(stripped)
		if err != nil {
			return LLMResponse{}, err
		}
		return LLMResponse{Kind: KindCommand, Command: &cmd}, nil
	case KindAnswer:
		stripped := stripKey(normalized, "kind")
		ans, err := ValidateAnswerResponse(stripped)
		if err != nil {
			return LLMResponse{}, err
		}
		return LLMResponse{Kind: KindAnswer, Answer: &ans}, nil
	default:
		return LLMResponse{}, errors.New("llm: payload kind discriminator not recognized")
	}
}

func stripKey(value any, key string) any {
	m, ok := value.(map[string]any)
	if !ok {
		return value
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == key {
			continue
		}
		out[k] = v
	}
	return out
}
