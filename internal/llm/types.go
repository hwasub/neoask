// Package llm contains the provider-agnostic LLM contract: types,
// schemas, prompt builders, and the registry that wires a ModelConfig
// to a concrete adapter under internal/llm/adapters/*.
//
// This package MUST NOT import internal/cli, internal/ask, or internal/ui;
// it is pure logic that can be exercised under test with a hermetic Env.
package llm

import (
	"context"
	"os"

	"github.com/sheeki03/neoask/internal/config"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/sheeki03/neoask/internal/safety"
)

// ResponseMode is the requested top-level shape from the provider.
type ResponseMode string

const (
	ModeCommand ResponseMode = "command"
	ModeAnswer  ResponseMode = "answer"
)

// Provider mirrors config.LLMProvider but lives in this package so adapters
// can reference it without a config import cycle. Values are string-equal.
type Provider string

const (
	ProviderOpenAI           Provider = "openai"
	ProviderAnthropic        Provider = "anthropic"
	ProviderOpenAICompatible Provider = "openai-compatible"
)

// ProviderCapabilities mirrors config.ProviderCapabilities. Adapters branch
// on these flags; the registry copies them out of ModelConfig.
type ProviderCapabilities = config.ProviderCapabilities

// StdinConfig mirrors src/llm/types.ts StdinConfig.
type StdinConfig struct {
	Enabled             bool `json:"enabled"`
	MaxBytes            int  `json:"maxBytes"`
	HistoryPreviewBytes int  `json:"historyPreviewBytes"`
}

// StdinContext mirrors src/llm/types.ts StdinContext.
//
// Pointer fields use omitempty so absent values match TS `undefined`.
type StdinContext struct {
	Present        bool    `json:"present"`
	Bytes          int     `json:"bytes"`
	Truncated      bool    `json:"truncated"`
	ContentPreview string  `json:"contentPreview"`
	Content        *string `json:"content,omitempty"`
	Notice         *string `json:"notice,omitempty"`
}

// ProjectContext mirrors src/llm/types.ts ProjectContext.
type ProjectContext struct {
	Markers         []string          `json:"markers"`
	PackageScripts  map[string]string `json:"packageScripts,omitempty"`
}

// GitContext mirrors src/llm/types.ts GitContext.
type GitContext struct {
	IsRepository  bool     `json:"isRepository"`
	Branch        string   `json:"branch,omitempty"`
	StatusShort   string   `json:"statusShort,omitempty"`
	Remotes       []string `json:"remotes,omitempty"`
	BranchVerbose string   `json:"branchVerbose,omitempty"`
}

// RuntimeContext mirrors src/llm/types.ts RuntimeContext.
type RuntimeContext struct {
	Cwd          string         `json:"cwd"`
	OS           platform.OS    `json:"os"`
	OSVersion    string         `json:"osVersion"`
	Arch         platform.Arch  `json:"arch"`
	Shell        platform.Shell `json:"shell"`
	CwdExists    bool           `json:"cwdExists"`
	CwdWritable  bool           `json:"cwdWritable"`
	Git          GitContext     `json:"git"`
	Project      ProjectContext `json:"project"`
}

// ConversationTurn mirrors src/llm/types.ts ConversationTurn. Roles are
// constrained to "user" or "assistant" by the prompt builder.
type ConversationTurn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ExecutionResult is a minimal mirror of internal/executor.ExecutionResult.
//
// We re-declare it here (instead of importing the executor) so the LLM
// package keeps its no-side-effect surface — internal/executor will land in
// S4 and import this type via a thin adapter at the call site.
type ExecutionResult struct {
	ExitCode       int    `json:"exitCode"`
	Signal         string `json:"signal,omitempty"`
	StdoutPreview  string `json:"stdoutPreview"`
	StderrPreview  string `json:"stderrPreview"`
	DurationMs     int64  `json:"durationMs"`
	StdoutTruncated bool  `json:"stdoutTruncated,omitempty"`
	StderrTruncated bool  `json:"stderrTruncated,omitempty"`
}

// CommandGenerationInput mirrors src/llm/types.ts CommandGenerationInput.
type CommandGenerationInput struct {
	UserPrompt   string             `json:"userPrompt"`
	ResponseMode ResponseMode       `json:"responseMode"`
	Cwd          string             `json:"cwd"`
	OS           platform.OS        `json:"os"`
	Arch         platform.Arch      `json:"arch"`
	Shell        platform.Shell     `json:"shell"`
	Context      RuntimeContext     `json:"context"`
	Stdin        *StdinContext      `json:"stdin,omitempty"`
	Conversation []ConversationTurn `json:"conversation,omitempty"`
}

// ConversationInput mirrors src/llm/types.ts ConversationInput.
//
// `ResponseMode` may be "command", "answer", or "auto" (sentinel "auto" is
// represented as the empty string when absent).
type ConversationInput struct {
	SessionID           string                    `json:"sessionId"`
	UserMessage         string                    `json:"userMessage"`
	ResponseMode        string                    `json:"responseMode,omitempty"`
	Cwd                 string                    `json:"cwd"`
	OS                  platform.OS               `json:"os"`
	Shell               platform.Shell            `json:"shell"`
	Context             RuntimeContext            `json:"context"`
	Turns               []ConversationTurn        `json:"turns"`
	LastProposal        *CommandProposal          `json:"lastProposal,omitempty"`
	LastSafetyResult    *safety.SafetyCheckResult `json:"lastSafetyResult,omitempty"`
	LastExecutionResult *ExecutionResult          `json:"lastExecutionResult,omitempty"`
}

// ModelValidationResult mirrors src/llm/types.ts ModelValidationResult.
type ModelValidationResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// ModelInfo mirrors src/llm/types.ts ModelInfo.
type ModelInfo struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// LLMBackend is the contract every adapter must satisfy.
//
// All methods may block on network IO; callers are expected to pass a context
// derived from the request lifecycle and to honor context.Cancellation.
type LLMBackend interface {
	Provider() Provider
	Model() string
	GenerateCommandProposal(ctx context.Context, input CommandGenerationInput) (CommandProposal, error)
	GenerateAnswer(ctx context.Context, input CommandGenerationInput) (AnswerResponse, error)
	ContinueConversation(ctx context.Context, input ConversationInput) (LLMResponse, error)
	ValidateConfig(ctx context.Context, cfg config.ModelConfig) (ModelValidationResult, error)
	// ListModels is optional — adapters that cannot enumerate models return an
	// empty slice and a nil error.
	ListModels(ctx context.Context) ([]ModelInfo, error)
}

// Env abstracts environment-variable access. Adapters must take an Env in
// their constructor and never call os.Getenv directly.
type Env interface {
	Lookup(key string) (string, bool)
}

// MapEnv is a hermetic Env backed by a Go map. Useful in tests.
type MapEnv map[string]string

func (m MapEnv) Lookup(key string) (string, bool) {
	v, ok := m[key]
	return v, ok
}

// OSEnv reads from os.LookupEnv. Constructed once in cmd/* and passed down.
type osEnv struct{}

func (osEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }

// OSEnv returns the process-environment-backed Env. Use only in main wiring.
func OSEnv() Env { return osEnv{} }
