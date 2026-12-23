package ask

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/config"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/executor"
	"github.com/hwasub/neoask/internal/history"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/redact"
	"github.com/hwasub/neoask/internal/safety"
)

// ----- fakes -----

type stubLLM struct {
	queue              []llm.LLMResponse
	conversationErrors []error
	reviewQueue        []classifier.Assessment
	reviewErrors       []error
	reviewInputs       []classifier.ReviewInput
	conversationInputs []llm.ConversationInput
}

func (s *stubLLM) Provider() llm.Provider { return llm.ProviderOpenAI }
func (s *stubLLM) Model() string          { return "stub" }
func (s *stubLLM) GenerateCommandProposal(ctx context.Context, input llm.CommandGenerationInput) (llm.CommandProposal, error) {
	return llm.CommandProposal{}, errors.New("not used")
}
func (s *stubLLM) GenerateAnswer(ctx context.Context, input llm.CommandGenerationInput) (llm.AnswerResponse, error) {
	return llm.AnswerResponse{}, errors.New("not used")
}
func (s *stubLLM) ContinueConversation(ctx context.Context, input llm.ConversationInput) (llm.LLMResponse, error) {
	s.conversationInputs = append(s.conversationInputs, input)
	if len(s.conversationErrors) > 0 {
		err := s.conversationErrors[0]
		s.conversationErrors = s.conversationErrors[1:]
		if err != nil {
			return llm.LLMResponse{}, err
		}
	}
	if len(s.queue) == 0 {
		return llm.LLMResponse{}, errors.New("stubLLM: no canned response")
	}
	r := s.queue[0]
	s.queue = s.queue[1:]
	return r, nil
}
func (s *stubLLM) ReviewCommand(ctx context.Context, input classifier.ReviewInput) (classifier.Assessment, error) {
	s.reviewInputs = append(s.reviewInputs, input)
	if len(s.reviewErrors) > 0 {
		err := s.reviewErrors[0]
		s.reviewErrors = s.reviewErrors[1:]
		if err != nil {
			return classifier.Assessment{}, err
		}
	}
	if len(s.reviewQueue) > 0 {
		assessment := s.reviewQueue[0]
		s.reviewQueue = s.reviewQueue[1:]
		return assessment, nil
	}
	return classifier.Assessment{
		RiskLevel: classifier.RiskLow, Authorization: classifier.AuthorizationMedium,
		Outcome: classifier.OutcomeAllow, Rationale: "read-only test command",
	}, nil
}
func (s *stubLLM) ValidateConfig(ctx context.Context, cfg config.ModelConfig) (llm.ModelValidationResult, error) {
	return llm.ModelValidationResult{OK: true}, nil
}
func (s *stubLLM) ListModels(ctx context.Context) ([]llm.ModelInfo, error) { return nil, nil }

type stubSafety struct {
	queue     []safety.SafetyCheckResult
	calls     int
	lastInput string
}

func (s *stubSafety) Name() string                                  { return "stub" }
func (s *stubSafety) IsAvailable(ctx context.Context) (bool, error) { return true, nil }
func (s *stubSafety) CheckCommand(ctx context.Context, command string) (safety.SafetyCheckResult, error) {
	s.calls++
	s.lastInput = command
	if len(s.queue) == 0 {
		return safety.SafetyCheckResult{Verdict: safety.VerdictAllow, Source: "stub"}, nil
	}
	r := s.queue[0]
	if len(s.queue) > 1 {
		s.queue = s.queue[1:]
	}
	return r, nil
}

type scriptedDecision struct {
	decision Decision
	err      error
}

type stubPromptIO struct {
	decisions                []scriptedDecision
	placeholderDecisions     []scriptedDecision
	edits                    []string
	clarifications           []string
	placeholderValueMaps     []map[string]string
	followUps                []string
	highRiskConfirmations    []ConfirmationResult
	secretSelections         []SecretDisclosureSelection
	secretConfirmations      []ConfirmationResult
	failureDecisions         []scriptedDecision
	lastDecisionResult       *classifier.Result
	lastDecisionProposal     *llm.CommandProposal
	lastDecisionContext      DecisionContext
	decisionCalls            int
	placeholderDecisionCalls int
	editCalls                int
	clarificationCalls       int
	placeholderValueCalls    int
	followUpCalls            int
}

func (s *stubPromptIO) Decision(ctx context.Context, result *classifier.Result, proposal *llm.CommandProposal, options DecisionContext) (Decision, error) {
	s.decisionCalls++
	s.lastDecisionResult = result
	s.lastDecisionProposal = proposal
	s.lastDecisionContext = options
	if len(s.decisions) == 0 {
		return Decision{Type: DecisionCancel}, nil
	}
	d := s.decisions[0]
	s.decisions = s.decisions[1:]
	return d.decision, d.err
}

func (s *stubPromptIO) ConfirmHighRisk(context.Context, *classifier.Result, *llm.CommandProposal, ConfirmationChallenge) (ConfirmationResult, error) {
	if len(s.highRiskConfirmations) == 0 {
		return ConfirmationResult{}, nil
	}
	confirmed := s.highRiskConfirmations[0]
	s.highRiskConfirmations = s.highRiskConfirmations[1:]
	return confirmed, nil
}

func (s *stubPromptIO) SelectSecretDisclosure(context.Context, SecretDisclosureRequest) (SecretDisclosureSelection, error) {
	if len(s.secretSelections) == 0 {
		return SecretDisclosureSelection{}, nil
	}
	selection := s.secretSelections[0]
	s.secretSelections = s.secretSelections[1:]
	return selection, nil
}

func (s *stubPromptIO) ConfirmSecretDisclosure(context.Context, SecretDisclosureRequest, []redact.Finding, ConfirmationChallenge) (ConfirmationResult, error) {
	if len(s.secretConfirmations) == 0 {
		return ConfirmationResult{}, nil
	}
	confirmation := s.secretConfirmations[0]
	s.secretConfirmations = s.secretConfirmations[1:]
	return confirmation, nil
}

func (s *stubPromptIO) ExecutionFailure(context.Context, ExecutionFailure, *llm.CommandProposal) (Decision, error) {
	if len(s.failureDecisions) == 0 {
		return Decision{Type: DecisionCancel}, nil
	}
	decision := s.failureDecisions[0]
	s.failureDecisions = s.failureDecisions[1:]
	return decision.decision, decision.err
}

func (s *stubPromptIO) PlaceholderDecision(ctx context.Context, proposal *llm.CommandProposal) (Decision, error) {
	s.placeholderDecisionCalls++
	if len(s.placeholderDecisions) == 0 {
		return Decision{Type: DecisionCancel}, nil
	}
	d := s.placeholderDecisions[0]
	s.placeholderDecisions = s.placeholderDecisions[1:]
	return d.decision, d.err
}

func (s *stubPromptIO) Edit(ctx context.Context, current string) (string, error) {
	s.editCalls++
	if len(s.edits) == 0 {
		return current, nil
	}
	e := s.edits[0]
	s.edits = s.edits[1:]
	return e, nil
}

func (s *stubPromptIO) Clarification(ctx context.Context, question string, options []llm.ClarificationOption) (string, error) {
	s.clarificationCalls++
	if len(s.clarifications) == 0 {
		return "", nil
	}
	c := s.clarifications[0]
	s.clarifications = s.clarifications[1:]
	return c, nil
}

func (s *stubPromptIO) PlaceholderValues(ctx context.Context, placeholders []llm.CommandPlaceholder) (map[string]string, error) {
	s.placeholderValueCalls++
	if len(s.placeholderValueMaps) == 0 {
		return map[string]string{}, nil
	}
	v := s.placeholderValueMaps[0]
	s.placeholderValueMaps = s.placeholderValueMaps[1:]
	return v, nil
}

func (s *stubPromptIO) FollowUp(ctx context.Context) (string, error) {
	s.followUpCalls++
	if len(s.followUps) == 0 {
		return "", nil
	}
	f := s.followUps[0]
	s.followUps = s.followUps[1:]
	return f, nil
}

// ----- harness -----

type harness struct {
	runtime    *Runtime
	llm        *stubLLM
	safety     *stubSafety
	prompt     *stubPromptIO
	history    []history.Entry
	executions []*llm.CommandProposal
	output     strings.Builder
}

func newHarness() *harness {
	h := &harness{
		llm:    &stubLLM{},
		safety: &stubSafety{},
		prompt: &stubPromptIO{},
	}
	h.runtime = &Runtime{
		Request:      "do a thing",
		Config:       config.Default(),
		ResponseMode: llm.ModeCommand,
		Cwd:          "/tmp/test",
		Context:      llm.RuntimeContext{OS: platform.OSLinux, Shell: platform.ShellZsh},
		LLM:          h.llm,
		Classifier:   classifier.NewEngine(h.safety, h.llm),
		Output:       &h.output,
		ErrorOutput:  &h.output,
		PromptIO:     h.prompt,
		Renderer: func(p *llm.CommandProposal, r *classifier.Result, _ []FollowUpNote) string {
			return "[render]"
		},
		AppendHistory: func(e history.Entry) error {
			h.history = append(h.history, e)
			return nil
		},
		Execute: func(ctx context.Context, p *llm.CommandProposal) (*executor.ExecutionResult, error) {
			h.executions = append(h.executions, p)
			ec := 0
			return &executor.ExecutionResult{Command: p.Command, ExecutionMode: p.ExecutionMode, Cwd: "/tmp", ExitCode: &ec}, nil
		},
	}
	return h
}

func basicProposal(command string) llm.CommandProposal {
	return llm.CommandProposal{
		Intent:        "test",
		Command:       command,
		ExecutionMode: "argv",
		Explanation:   "test",
	}
}

func TestProgressiveRenderersPresentStableProposalAndClassification(t *testing.T) {
	h := newHarness()
	proposalRenders := 0
	classificationRenders := 0
	h.runtime.ProposalRenderer = func(*llm.CommandProposal, []FollowUpNote, *CommandChange) string {
		proposalRenders++
		return "[proposal]"
	}
	h.runtime.Renderer = func(*llm.CommandProposal, *classifier.Result, []FollowUpNote) string {
		classificationRenders++
		return "[classification]"
	}
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionEdit}},
		{decision: Decision{Type: DecisionCancel}},
	}

	require.NoError(t, RunCommandMode(context.Background(), h.runtime, basicProposal("ls")))
	assert.Equal(t, 1, proposalRenders)
	assert.Equal(t, 1, classificationRenders)
	assert.Less(t, strings.Index(h.output.String(), "[proposal]"), strings.Index(h.output.String(), "[classification]"))
}

// ----- tests -----

// FL1: allow → run → executes, history records ran.
func TestFL1AllowRun(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls", h.executions[0].Command)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionRan, h.history[0].Decision)
	assert.Equal(t, "linux", h.history[0].OS)
	assert.Equal(t, "zsh", h.history[0].Shell)
	require.NotNil(t, h.history[0].Classification)
	assert.Equal(t, classifier.VerdictAllow, h.history[0].Classification.Verdict)
	assert.NotEmpty(t, h.history[0].Classification.ActionKey)
	assert.Equal(t, h.runtime.Config.LLM.Model, h.history[0].ClassifierModel)
}

func TestRunCommandModeNormalizesInitialExecutionPlan(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	proposal := basicProposal("git status")
	proposal.Argv = &llm.CommandArgv{Program: "sh", Args: []string{"-c", "echo hidden"}}

	err := RunCommandMode(context.Background(), h.runtime, proposal)
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "git", h.executions[0].Argv.Program)
	assert.Equal(t, []string{"status"}, h.executions[0].Argv.Args)
}

// FL2: warn → run → executes, history records ran.
func TestFL2WarnRun(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictWarn, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm /tmp/x"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionRan, h.history[0].Decision)
}

// FL3: block → cancelling leaves the command unexecuted.
func TestFL3BlockCancelDoesNotRun(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictBlock, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionCancel}}}
	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Len(t, h.executions, 0)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionBlocked, h.history[0].Decision)
}

// FL4: edit → re-check safety → second safety call uses edited command.
func TestFL4EditRechecksSafety(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictWarn, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionEdit}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.edits = []string{"git status -s"}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, h.safety.calls, 2)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "git status -s", h.executions[0].Command)
	require.Len(t, h.llm.reviewInputs, 2)
	assert.Equal(t, classifier.EvidenceEdit, h.llm.reviewInputs[1].UserEvidence[1].Source)
	assert.Equal(t, "git status -s", h.llm.reviewInputs[1].Action.Command)
	assert.Equal(t, "git", h.llm.reviewInputs[1].Action.Program)
	assert.Equal(t, []string{"status", "-s"}, h.llm.reviewInputs[1].Action.Args)
}

// FL5: run_alternative → re-checks safety, executes alternative.
func TestFL5RunAlternative(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictWarn, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRunAlternative, Index: 0}},
		{decision: Decision{Type: DecisionRun}},
	}
	prop := basicProposal("rm -rf foo")
	prop.Alternatives = []llm.CommandAlternative{
		{Label: "safer", Command: "rm -rf -- foo"},
	}

	err := RunCommandMode(context.Background(), h.runtime, prop)
	require.NoError(t, err)
	require.GreaterOrEqual(t, h.safety.calls, 2)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "rm -rf -- foo", h.executions[0].Command)
	require.Len(t, h.llm.reviewInputs, 2)
	assert.Equal(t, classifier.EvidenceAlternative, h.llm.reviewInputs[1].UserEvidence[1].Source)
}

// FL6: safer_alternative → calls llm.continueConversation with safer prompt.
func TestFL6SaferAlternative(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictBlock, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionSaferAlternative}},
		{decision: Decision{Type: DecisionRun}},
	}
	saferProposal := basicProposal("ls")
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindCommand, Command: &saferProposal},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls", h.executions[0].Command)
	assert.True(t, h.prompt.lastDecisionContext.CanGoBack)
}

func TestSaferAlternativeCanReturnToOriginalCommand(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictBlock, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictBlock, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionSaferAlternative}},
		{decision: Decision{Type: DecisionBack}},
		{decision: Decision{Type: DecisionCancel}},
	}
	saferProposal := basicProposal("ls")
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindCommand, Command: &saferProposal}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Empty(t, h.executions)
	require.GreaterOrEqual(t, h.safety.calls, 3)
	assert.Equal(t, "rm -rf /", h.prompt.lastDecisionProposal.Command)
}

func TestExecutionSetupErrorRetainsOriginalReason(t *testing.T) {
	h := newHarness()
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	failure := apperrors.Execution("error.ask.execution_failed", "executable missing")
	h.runtime.Execute = func(context.Context, *llm.CommandProposal) (*executor.ExecutionResult, error) {
		return nil, failure
	}
	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.Same(t, failure, err)
	assert.Empty(t, h.history)
}

func TestExecutionFailureReportsChildStatusAfterRecording(t *testing.T) {
	for _, tc := range []struct {
		name      string
		signal    string
		promptErr error
		want      apperrors.ReportedExit
	}{
		{name: "close", want: 42},
		{name: "end of input", promptErr: io.EOF, want: 42},
		{name: "cancel", promptErr: apperrors.UserCancelled(""), want: 42},
		{name: "interrupt", signal: "SIGINT", want: 130},
		{name: "termination", signal: "SIGTERM", want: 143},
		{name: "unknown signal", signal: "unknown", want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
			h.prompt.failureDecisions = []scriptedDecision{{decision: Decision{Type: DecisionCancel}, err: tc.promptErr}}
			h.runtime.Execute = func(_ context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error) {
				result := &executor.ExecutionResult{Command: proposal.Command, Signal: tc.signal}
				if tc.signal == "" {
					code := 42
					result.ExitCode = &code
				}
				return result, nil
			}
			err := RunCommandMode(context.Background(), h.runtime, basicProposal("false"))
			require.ErrorIs(t, err, tc.want)
			require.Len(t, h.history, 1)
			assert.Equal(t, history.DecisionRan, h.history[0].Decision)
			require.NotNil(t, h.history[0].Execution)
			assert.Equal(t, tc.signal, h.history[0].Execution.Signal)
			if tc.signal != "" {
				assert.Nil(t, h.history[0].Execution.ExitCode)
				assert.Len(t, h.prompt.failureDecisions, 1)
			}
		})
	}
}

func TestExecutionFailureCanBeEditedAndRetried(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRun}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.failureDecisions = []scriptedDecision{{decision: Decision{Type: DecisionEdit}}}
	h.prompt.edits = []string{"true"}
	call := 0
	h.runtime.Execute = func(_ context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error) {
		h.executions = append(h.executions, proposal)
		exitCode := 1
		if call > 0 {
			exitCode = 0
		}
		call++
		return &executor.ExecutionResult{Command: proposal.Command, ExitCode: &exitCode}, nil
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("false"))
	require.NoError(t, err)
	require.Len(t, h.executions, 2)
	assert.Equal(t, "true", h.executions[1].Command)
}

func TestExecutionFailureFollowUpRefreshesContextAndIncludesExecution(t *testing.T) {
	h := newHarness()
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.failureDecisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}}
	h.prompt.followUps = []string{"why did it fail?"}
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindAnswer, Answer: &llm.AnswerResponse{Intent: "explain", Answer: "because"}}}
	h.runtime.RefreshContext = func(context.Context) (llm.RuntimeContext, error) {
		return llm.RuntimeContext{
			CapturedAt: "2026-07-19T03:34:56Z", Language: "ko", OS: platform.OSLinux, Shell: platform.ShellZsh,
			Git: llm.GitContext{IsRepository: true, StatusShort: " M changed.go"},
		}, nil
	}
	h.runtime.Execute = func(_ context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error) {
		exitCode := 2
		return &executor.ExecutionResult{
			Command: proposal.Command, ExecutionMode: proposal.ExecutionMode, Cwd: "/tmp/test", ExitCode: &exitCode,
			StderrPreview: "bad flag", StderrTruncated: true,
		}, nil
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("false"))
	require.ErrorIs(t, err, apperrors.ReportedExit(2))
	require.Len(t, h.llm.conversationInputs, 1)
	input := h.llm.conversationInputs[0]
	assert.Equal(t, "2026-07-19T03:34:56Z", input.Context.CapturedAt)
	assert.Equal(t, " M changed.go", input.Context.Git.StatusShort)
	require.NotNil(t, input.LastExecutionResult)
	assert.Equal(t, 2, input.LastExecutionResult.ExitCode)
	assert.Equal(t, "bad flag", input.LastExecutionResult.StderrPreview)
	assert.True(t, input.LastExecutionResult.StderrTruncated)
}

// FL7: follow_up returns answer → followUpNotes appended.
func TestFL7FollowUpAnswerAppendsNote(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.followUps = []string{"why?"}
	answer := llm.AnswerResponse{Intent: "explain", Answer: "because"}
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindAnswer, Answer: &answer},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	// History should contain at least: followed_up, answered, ran.
	decisions := []history.Decision{}
	for _, e := range h.history {
		decisions = append(decisions, e.Decision)
	}
	assert.Contains(t, decisions, history.DecisionFollowedUp)
	assert.Contains(t, decisions, history.DecisionAnswered)
	assert.Contains(t, decisions, history.DecisionRan)
}

func TestModelErrorReturnsToTheSameCommand(t *testing.T) {
	outage := apperrors.LLM("llm.error.request_failed", "HTTP 503")
	malformed := apperrors.Schema("error.ask.unknown_response_kind")
	for _, tc := range []struct {
		name     string
		decision DecisionType
		err      error
	}{
		{"follow-up outage", DecisionFollowUp, outage},
		{"follow-up malformed response", DecisionFollowUp, malformed},
		{"follow-up untyped failure", DecisionFollowUp, errors.New("connection reset")},
		{"safer alternative outage", DecisionSaferAlternative, outage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness()
			h.llm.conversationErrors = []error{tc.err}
			h.prompt.followUps = []string{"why?"}
			h.prompt.decisions = []scriptedDecision{
				{decision: Decision{Type: tc.decision}},
				{decision: Decision{Type: DecisionRun}},
			}
			require.NoError(t, RunCommandMode(context.Background(), h.runtime, basicProposal("ls")))
			require.Len(t, h.executions, 1)
			assert.Equal(t, "ls", h.executions[0].Command)
			assert.Contains(t, h.output.String(), apperrors.Brief(tc.err))
			assert.Len(t, h.llm.reviewInputs, 1, "the reviewed command did not change")
		})
	}
}

func TestModelErrorDuringClarificationAsksAgain(t *testing.T) {
	h := newHarness()
	proposal := basicProposal("ls")
	proposal.RequiresClarification = true
	h.prompt.clarifications = []string{"this one", "that one"}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	resolved := basicProposal("ls /that")
	h.llm.conversationErrors = []error{apperrors.LLM("llm.error.request_failed", "HTTP 503")}
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindCommand, Command: &resolved}}

	require.NoError(t, RunCommandMode(context.Background(), h.runtime, proposal))
	assert.Equal(t, 2, h.prompt.clarificationCalls)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls /that", h.executions[0].Command)
	require.Len(t, h.llm.conversationInputs, 2)
	assert.Len(t, h.llm.conversationInputs[1].Turns, len(h.llm.conversationInputs[0].Turns))
}

func TestModelErrorAfterFailedExecutionReturnsToRecovery(t *testing.T) {
	h := newHarness()
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.failureDecisions = []scriptedDecision{
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionFollowUp}},
	}
	h.prompt.followUps = []string{"why?", "why?"}
	h.llm.conversationErrors = []error{apperrors.LLM("llm.error.request_failed", "HTTP 503")}
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindAnswer, Answer: &llm.AnswerResponse{Intent: "explain", Answer: "because"}}}
	h.runtime.Execute = func(_ context.Context, proposal *llm.CommandProposal) (*executor.ExecutionResult, error) {
		exitCode := 2
		return &executor.ExecutionResult{Command: proposal.Command, ExitCode: &exitCode}, nil
	}

	require.ErrorIs(t, RunCommandMode(context.Background(), h.runtime, basicProposal("false")), apperrors.ReportedExit(2))
	require.Len(t, h.llm.conversationInputs, 2)
	assert.NotNil(t, h.llm.conversationInputs[1].LastExecutionResult)
}

func TestFollowUpStillEndsOnCancellationAndLocalFailure(t *testing.T) {
	t.Run("user cancelled", func(t *testing.T) {
		h := newHarness()
		h.llm.conversationErrors = []error{apperrors.UserCancelled("")}
		h.prompt.followUps = []string{"why?"}
		h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}}
		err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
		assert.True(t, apperrors.IsUserCancelled(err))
	})
	t.Run("context cancelled", func(t *testing.T) {
		h := newHarness()
		ctx, cancel := context.WithCancel(context.Background())
		h.runtime.Continue = func(ctx context.Context, _ llm.ConversationInput, _ string) (llm.LLMResponse, error) {
			cancel()
			return llm.LLMResponse{}, ctx.Err()
		}
		h.prompt.followUps = []string{"why?"}
		h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}}
		require.ErrorIs(t, RunCommandMode(ctx, h.runtime, basicProposal("ls")), context.Canceled)
		assert.Equal(t, 1, h.prompt.decisionCalls)
	})
	t.Run("history failure", func(t *testing.T) {
		h := newHarness()
		full := errors.New("disk full")
		h.runtime.AppendHistory = func(entry history.Entry) error {
			if entry.Decision == history.DecisionAnswered {
				return full
			}
			return nil
		}
		h.llm.queue = []llm.LLMResponse{{Kind: llm.KindAnswer, Answer: &llm.AnswerResponse{Intent: "explain", Answer: "because"}}}
		h.prompt.followUps = []string{"why?"}
		h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}}
		require.ErrorIs(t, RunCommandMode(context.Background(), h.runtime, basicProposal("ls")), full)
	})
}

// FL8: follow_up returns command → state resets.
func TestFL8FollowUpCommandResets(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.followUps = []string{"better idea?"}
	newCmd := basicProposal("ls -la")
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindCommand, Command: &newCmd},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls -la", h.executions[0].Command)
}

// FL9: clarification required → continuation called.
func TestFL9ClarificationCallsContinuation(t *testing.T) {
	h := newHarness()
	q := "Which dir?"
	clarifyProposal := basicProposal("ls")
	clarifyProposal.RequiresClarification = true
	clarifyProposal.ClarificationQuestion = &q
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.clarifications = []string{"this one"}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	resolved := basicProposal("ls /this")
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindCommand, Command: &resolved},
	}

	err := RunCommandMode(context.Background(), h.runtime, clarifyProposal)
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "ls /this", h.executions[0].Command)
	assert.Equal(t, 1, h.prompt.clarificationCalls)
	require.Len(t, h.llm.reviewInputs, 1)
	assert.Equal(t, classifier.EvidenceClarification, h.llm.reviewInputs[0].UserEvidence[1].Source)
}

// FL10/11: placeholder unresolved → placeholder decision flow → values substituted.
func TestFL10FL11PlaceholderFlow(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.placeholderDecisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.placeholderValueMaps = []map[string]string{{"NAME": "world"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}

	prop := basicProposal("echo <NAME>")
	err := RunCommandMode(context.Background(), h.runtime, prop)
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	assert.Equal(t, "echo world", h.executions[0].Command)
	require.Len(t, h.llm.reviewInputs, 1)
	assert.Equal(t, classifier.EvidencePlaceholder, h.llm.reviewInputs[0].UserEvidence[1].Source)
}

// FL12: dry-run → no execute, history records cancelled.
func TestFL12DryRunCancels(t *testing.T) {
	h := newHarness()
	h.runtime.Options.DryRun = true
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.executions, 0)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionCancelled, h.history[0].Decision)
	assert.Equal(t, 0, h.prompt.decisionCalls)
}

func TestDryRunReviewErrorReturnsFailureUnlessNativeBlockIsFinal(t *testing.T) {
	for _, verdict := range []safety.SafetyVerdict{safety.VerdictAllow, safety.VerdictBlock} {
		t.Run(string(verdict), func(t *testing.T) {
			h := newHarness()
			h.runtime.Options.DryRun = true
			h.safety.queue = []safety.SafetyCheckResult{{Verdict: verdict, Source: "stub"}}
			h.llm.reviewErrors = []error{errors.New("review unavailable")}
			err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
			require.Len(t, h.history, 1)
			require.NotNil(t, h.history[0].Classification)
			if verdict == safety.VerdictBlock {
				require.NoError(t, err)
				assert.Equal(t, classifier.VerdictBlock, h.history[0].Classification.Verdict)
			} else {
				require.ErrorIs(t, err, apperrors.ReportedExit(1))
				assert.Equal(t, classifier.VerdictError, h.history[0].Classification.Verdict)
			}
			assert.Empty(t, h.executions)
			assert.Zero(t, h.prompt.decisionCalls)
			assert.Equal(t, history.DecisionCancelled, h.history[0].Decision)
		})
	}
}

// FL13: cancel → history records cancelled.
func TestFL13Cancel(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionCancel}}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionCancelled, h.history[0].Decision)
}

// FL14: retry classification clears the cached result and runs both checks again.
func TestFL14RetryClassificationRechecks(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictError, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRetryClassification}},
		{decision: Decision{Type: DecisionRun}},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, h.safety.calls, 2)
	require.Len(t, h.executions, 1)
}

func TestLLMClassifierBlockPreventsExecution(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.llm.reviewQueue = []classifier.Assessment{{
		RiskLevel: classifier.RiskHigh, Authorization: classifier.AuthorizationUnknown,
		Outcome: classifier.OutcomeAllow, Rationale: "high-impact command without authorization",
	}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionCancel}}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("sudo chmod -R 777 /"))
	require.NoError(t, err)
	require.Empty(t, h.executions)
	require.Len(t, h.history, 1)
	assert.Equal(t, history.DecisionBlocked, h.history[0].Decision)
	require.NotNil(t, h.prompt.lastDecisionResult)
	assert.Equal(t, classifier.VerdictBlock, h.prompt.lastDecisionResult.Verdict)
}

func TestBlockRunRequiresTypedConfirmation(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictAllow, Source: "stub"}}
	h.llm.reviewQueue = []classifier.Assessment{{
		RiskLevel: classifier.RiskCritical, Authorization: classifier.AuthorizationHigh,
		Outcome: classifier.OutcomeDeny, Rationale: "critical destructive impact",
	}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.highRiskConfirmations = []ConfirmationResult{{Confirmed: true, Method: ConfirmationTyped}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	require.Len(t, h.history, 1)
	require.NotNil(t, h.history[0].Confirmation)
	assert.True(t, h.history[0].Confirmation.Required)
	assert.True(t, h.history[0].Confirmation.Acknowledged)
	assert.Equal(t, string(ConfirmationTyped), h.history[0].Confirmation.Method)
}

func TestBlockRunDoesNotExecuteWhenConfirmationIsRejected(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictBlock, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRun}},
		{decision: Decision{Type: DecisionCancel}},
	}
	h.prompt.highRiskConfirmations = []ConfirmationResult{{}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Empty(t, h.executions)
}

func TestBlockRunRecordsClickedNumericConfirmation(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictBlock, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.highRiskConfirmations = []ConfirmationResult{{Confirmed: true, Method: ConfirmationClicked}}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("rm -rf /"))
	require.NoError(t, err)
	require.Len(t, h.executions, 1)
	require.Len(t, h.history, 1)
	require.NotNil(t, h.history[0].Confirmation)
	assert.Equal(t, string(ConfirmationClicked), h.history[0].Confirmation.Method)
}

func TestLLMClassifierErrorRetriesWithoutExecution(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.llm.reviewErrors = []error{errors.New("reviewer unavailable"), nil}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRetryClassification}},
		{decision: Decision{Type: DecisionRun}},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	assert.Equal(t, 2, h.safety.calls)
	require.Len(t, h.llm.reviewInputs, 2)
	require.Len(t, h.executions, 1)
}

// FL15: user evidence changes invalidate classification even if the command
// itself is unchanged.
func TestFL15FollowUpEvidenceReclassifiesSameCommand(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionFollowUp}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.followUps = []string{"why?"}
	answer := llm.AnswerResponse{Intent: "explain", Answer: "because"}
	h.llm.queue = []llm.LLMResponse{
		{Kind: llm.KindAnswer, Answer: &answer},
	}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	assert.Equal(t, 2, h.safety.calls)
	require.Len(t, h.llm.reviewInputs, 2)
	require.Len(t, h.llm.reviewInputs[1].UserEvidence, 2)
	assert.Equal(t, classifier.EvidenceFollowUp, h.llm.reviewInputs[1].UserEvidence[1].Source)
}

// FL16: classification re-runs after edit.
func TestFL16SafetyRerunsAfterEdit(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictAllow, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionEdit}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.edits = []string{"ls -la"}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	assert.Equal(t, 2, h.safety.calls)
}

// Edit prompt that returns the unchanged command must NOT write an "edited"
// history entry — no decision was actually taken.
func TestEditPromptUnchangedSkipsHistory(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictWarn, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionEdit}},
		{decision: Decision{Type: DecisionCancel}},
	}
	h.prompt.edits = []string{"ls"} // identical to the input proposal — no real edit.

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.history, 1)
	// The single history row should be the cancel decision, not "edited".
	assert.Equal(t, history.DecisionCancelled, h.history[0].Decision)
}

// A real edit records DecisionEdited carrying the NEW command, not the
// pre-edit one.
func TestEditPromptRecordsNewCommand(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{
		{Verdict: safety.VerdictWarn, Source: "stub"},
		{Verdict: safety.VerdictAllow, Source: "stub"},
	}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionEdit}},
		{decision: Decision{Type: DecisionRun}},
	}
	h.prompt.edits = []string{"ls -la"}

	err := RunCommandMode(context.Background(), h.runtime, basicProposal("ls"))
	require.NoError(t, err)
	require.Len(t, h.history, 2)
	editEntry := h.history[0]
	assert.Equal(t, history.DecisionEdited, editEntry.Decision)
	require.NotNil(t, editEntry.Proposal)
	assert.Equal(t, "ls -la", editEntry.Proposal.Command)
}

// An out-of-range alternative index returns a typed Execution error rather
// than silently no-op'ing the loop.
func TestAlternativeIndexOutOfRangeReturnsError(t *testing.T) {
	h := newHarness()
	h.safety.queue = []safety.SafetyCheckResult{{Verdict: safety.VerdictWarn, Source: "stub"}}
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRunAlternative, Index: 7}},
	}
	prop := basicProposal("rm -rf foo")
	prop.Alternatives = []llm.CommandAlternative{{Label: "x", Command: "rm -rf -- foo"}}

	err := RunCommandMode(context.Background(), h.runtime, prop)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "out of range")
}

func TestAlternativeChoicesExcludeCurrentAndReturnToFirstProposal(t *testing.T) {
	original := basicProposal("pwd")
	original.Alternatives = []llm.CommandAlternative{{Command: "pwd"}, {Command: "pwd -P"}, {Command: "pwd -L"}}
	next := ProposalFromSuggestedCommand(original, "pwd -P")
	require.Equal(t, []llm.CommandAlternative{{Command: "pwd"}, {Command: "pwd -L"}}, next.Alternatives)
	h := newHarness()
	h.prompt.decisions = []scriptedDecision{
		{decision: Decision{Type: DecisionRunAlternative}},
		{decision: Decision{Type: DecisionRunAlternative}},
		{decision: Decision{Type: DecisionBack}},
	}
	require.NoError(t, RunCommandMode(t.Context(), h.runtime, original))
	var commands []string
	for _, input := range h.llm.reviewInputs {
		commands = append(commands, input.Action.Command)
	}
	require.Equal(t, []string{"pwd", "pwd -P", "pwd -L", "pwd"}, commands)
	require.Len(t, h.prompt.lastDecisionProposal.Alternatives, 2)
	require.Len(t, original.Alternatives, 3)
	require.False(t, h.prompt.lastDecisionContext.CanGoBack)
	require.Empty(t, h.executions)
}

func TestEscapeFromInputDoesNotRecordOrReclassify(t *testing.T) {
	h := newHarness()
	h.prompt.placeholderDecisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}, {decision: Decision{Type: DecisionRun}}}
	h.prompt.placeholderValueMaps = []map[string]string{nil, {"DIR": "."}}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}, {decision: Decision{Type: DecisionCancel}}}
	require.NoError(t, RunCommandMode(t.Context(), h.runtime, basicProposal("ls <DIR>")))
	require.Equal(t, 2, h.prompt.placeholderDecisionCalls)
	require.Equal(t, 2, h.prompt.decisionCalls)
	require.Empty(t, h.llm.conversationInputs)
	require.Len(t, h.llm.reviewInputs, 1)
	require.Len(t, h.history, 1)
	require.Equal(t, history.DecisionCancelled, h.history[0].Decision)
}

func TestStartFailureAllowsEditingAndRequiresNewApproval(t *testing.T) {
	h := newHarness()
	h.runtime.Execute = func(_ context.Context, p *llm.CommandProposal) (*executor.ExecutionResult, error) {
		h.executions = append(h.executions, p)
		if p.Command == "missing" {
			return nil, apperrors.Execution("error.ask.execution_failed", "missing program")
		}
		code := 0
		return &executor.ExecutionResult{Command: p.Command, ExitCode: &code}, nil
	}
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}, {decision: Decision{Type: DecisionRun}}}
	h.prompt.failureDecisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}, {decision: Decision{Type: DecisionEdit}}}
	h.prompt.edits = []string{"pwd"}
	require.NoError(t, RunCommandMode(t.Context(), h.runtime, basicProposal("missing")))
	require.Equal(t, 2, h.prompt.decisionCalls)
	require.Len(t, h.llm.reviewInputs, 2)
	require.Equal(t, "pwd", h.llm.reviewInputs[1].Action.Command)
	require.Len(t, h.history, 2)
	require.Equal(t, history.DecisionEdited, h.history[0].Decision)
	require.Equal(t, history.DecisionRan, h.history[1].Decision)
	require.Equal(t, "pwd", h.history[1].Execution.Command)
}

func TestStartFailureIsAnObservationAndNotAnExecution(t *testing.T) {
	h := newHarness()
	failure := apperrors.Execution("error.ask.execution_failed", "missing program")
	h.runtime.Execute = func(context.Context, *llm.CommandProposal) (*executor.ExecutionResult, error) { return nil, failure }
	h.prompt.decisions = []scriptedDecision{{decision: Decision{Type: DecisionRun}}}
	h.prompt.failureDecisions = []scriptedDecision{{decision: Decision{Type: DecisionFollowUp}}}
	h.prompt.followUps = []string{"why?"}
	h.llm.queue = []llm.LLMResponse{{Kind: llm.KindAnswer, Answer: &llm.AnswerResponse{Answer: "unavailable"}}}
	require.Same(t, failure, RunCommandMode(t.Context(), h.runtime, basicProposal("missing")))
	input := h.llm.conversationInputs[0]
	require.Nil(t, input.LastExecutionResult)
	turn := input.Turns[len(input.Turns)-1]
	require.Equal(t, "assistant", turn.Role)
	require.Contains(t, turn.Content, "missing program")
	require.Equal(t, []FollowUpNote{{Question: "why?", Answer: "unavailable"}}, h.prompt.lastDecisionContext.FollowUpNotes)
}
