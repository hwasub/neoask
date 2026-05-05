import type { Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import { executeCommand } from "../core/executor.js";
import type { HistoryEntry } from "../core/history.js";
import {
  addTurn,
  createSession,
  recordProposal,
  recordSafety,
  summarizeAssistantTurn,
  type Session
} from "../core/session.js";
import { buildSaferAlternativeConversationInput } from "../llm/prompt.js";
import { AnswerResponseSchema, CommandProposalSchema, type CommandPlaceholder, type CommandProposal, type LLMResponse } from "../llm/schema.js";
import type { LLMBackend, ResponseMode, RuntimeContext, StdinContext } from "../llm/types.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import type { FollowUpNote } from "../ui/followUp.js";
import { renderProposal } from "../ui/proposal.js";
import {
  promptForClarification,
  promptForDecision,
  promptForEditedCommand,
  promptForFollowUp,
  promptForPlaceholderDecision,
  promptForPlaceholderValues,
  type Decision
} from "../ui/prompts.js";
import { placeholdersForCommand, proposalFromEditedCommand, proposalFromPlaceholderValues, proposalFromSuggestedCommand } from "../utils/shell.js";
import { baseHistoryEntry } from "./askHistory.js";
import type { RichRuntime } from "./askRichRuntime.js";
import { withModelStatus } from "./askRichRuntime.js";
import type { AskCliOptions, AskFlowDependencies } from "./askTypes.js";

interface CommandFlowRuntime {
  request: string;
  options: AskCliOptions;
  dependencies: AskFlowDependencies;
  config: NeoaskConfig;
  responseMode: ResponseMode;
  cwd: string;
  context: RuntimeContext;
  stdin: StdinContext;
  llm: LLMBackend;
  safety: SafetyEngine;
  output: Writable;
  errorOutput: Writable;
  ui: NeoaskConfig["ui"];
  appendHistory: (entry: HistoryEntry) => Promise<void>;
  rich: RichRuntime | undefined;
}

interface CommandFlowState {
  proposal: CommandProposal;
  session: Session;
  activeSafety?: SafetyCheckResult | undefined;
  activeSafetyCommand?: string | undefined;
  followUpNotes: FollowUpNote[];
}

type CommandFlowStateWithSafety = CommandFlowState & { activeSafety: SafetyCheckResult };
type StepResult = { done: true } | { done: false; state: CommandFlowState };
type ContinuationResult =
  | { kind: "command"; proposal: CommandProposal; session: Session }
  | { kind: "answer"; note: FollowUpNote; session: Session };

export async function runCommandMode(runtime: CommandFlowRuntime, initialProposal: CommandProposal): Promise<void> {
  let state: CommandFlowState = {
    proposal: initialProposal,
    session: recordProposal(addTurn(createSession(), { role: "user", content: runtime.request }), initialProposal),
    followUpNotes: []
  };

  while (true) {
    if (state.proposal.requiresClarification) {
      const result = await handleClarification(runtime, state);
      if (result.done) return;
      state = result.state;
      continue;
    }

    const unresolvedPlaceholders = placeholdersForCommand(state.proposal);
    if (unresolvedPlaceholders.length > 0) {
      const result = await handlePlaceholderDecision(runtime, state, unresolvedPlaceholders);
      if (result.done) return;
      state = result.state;
      continue;
    }

    const stateWithSafety = await ensureSafety(runtime, state);
    const result = await handleSafetyDecision(runtime, stateWithSafety);
    if (result.done) return;
    state = result.state;
  }
}

async function handleClarification(runtime: CommandFlowRuntime, state: CommandFlowState): Promise<StepResult> {
  const question = state.proposal.clarificationQuestion ?? "Clarification required.";
  const sessionWithQuestion = addTurn(state.session, summarizeAssistantTurn({ proposal: state.proposal }));
  const clarification = await (runtime.dependencies.promptClarification ??
    (runtime.rich !== undefined
      ? (currentQuestion, options) =>
          runtime.rich?.module.promptForRichClarification(currentQuestion, options, runtime.rich.options, {
            proposal: state.proposal,
            safety: state.activeSafety,
            followUpNotes: state.followUpNotes
          }) ?? promptForClarification(currentQuestion, options)
      : promptForClarification))(question, state.proposal.clarificationOptions);

  const response = await withModelStatus(
    "Asking model",
    () =>
      runtime.llm.continueConversation({
        sessionId: state.session.id,
        userMessage: clarification,
        responseMode: "command",
        cwd: runtime.cwd,
        os: runtime.context.os,
        shell: runtime.context.shell,
        context: runtime.context,
        turns: sessionWithQuestion.turns,
        lastProposal: state.proposal,
        ...(state.activeSafety !== undefined ? { lastSafetyResult: state.activeSafety } : {})
      }),
    runtime.errorOutput,
    runtime.options.verbose,
    runtime.rich,
    { proposal: state.proposal, safety: state.activeSafety, followUpNotes: state.followUpNotes }
  );
  const handled = await handleContinuationResponse(
    response,
    runtime,
    addTurn(sessionWithQuestion, { role: "user", content: clarification }),
    clarification
  );
  if (handled.kind === "answer") {
    runtime.output.write(`${renderProposal(state.proposal, undefined, runtime.stdin, runtime.ui, [...state.followUpNotes, handled.note])}\n`);
    return { done: true };
  }
  return { done: false, state: resetForNewProposal(state, handled.proposal, handled.session) };
}

async function handlePlaceholderDecision(
  runtime: CommandFlowRuntime,
  state: CommandFlowState,
  unresolvedPlaceholders: CommandPlaceholder[]
): Promise<StepResult> {
  const useRichPlaceholderPrompt =
    runtime.rich !== undefined && runtime.dependencies.promptPlaceholderDecision === undefined && runtime.options.dryRun !== true;
  if (!useRichPlaceholderPrompt) runtime.output.write(`${renderProposal(state.proposal, undefined, runtime.stdin, runtime.ui, state.followUpNotes)}\n`);

  if (runtime.options.dryRun === true) {
    return { done: true };
  }

  const decision = await (
    runtime.dependencies.promptPlaceholderDecision ??
    (useRichPlaceholderPrompt
      ? (current) => runtime.rich?.module.promptForRichPlaceholderDecision(current, runtime.rich.options, state.followUpNotes) ?? promptForPlaceholderDecision(current)
      : promptForPlaceholderDecision)
  )(state.proposal);

  if (decision.type === "run") {
    const values = await promptForValues(unresolvedPlaceholders, runtime, { proposal: state.proposal, safety: undefined, followUpNotes: state.followUpNotes });
    const proposal = proposalFromPlaceholderValues(state.proposal, values);
    return {
      done: false,
      state: {
        proposal,
        session: recordProposal(addTurn(state.session, { role: "user", content: `Fill placeholders: ${Object.keys(values).join(", ")}` }), proposal),
        followUpNotes: state.followUpNotes
      }
    };
  }

  if (decision.type === "edit") {
    return handleEditDecision(runtime, state, undefined);
  }

  if (decision.type === "run_alternative") {
    return handleAlternativeDecision(runtime, state, decision, undefined);
  }

  if (decision.type === "follow_up") {
    return handleFollowUpDecision(runtime, state, undefined);
  }

  await runtime.appendHistory(baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, { proposal: state.proposal, decision: "cancelled" }));
  return { done: true };
}

async function ensureSafety(runtime: CommandFlowRuntime, state: CommandFlowState): Promise<CommandFlowStateWithSafety> {
  if (state.activeSafety !== undefined && state.activeSafetyCommand === state.proposal.command) {
    return { ...state, activeSafety: state.activeSafety };
  }
  const activeSafety = await runtime.safety.checkCommand(state.proposal.command);
  return {
    ...state,
    activeSafety,
    activeSafetyCommand: state.proposal.command,
    session: recordSafety(recordProposal(state.session, state.proposal), activeSafety)
  };
}

async function handleSafetyDecision(runtime: CommandFlowRuntime, state: CommandFlowStateWithSafety): Promise<StepResult> {
  const safetyResult = state.activeSafety;
  const useRichPrompt = runtime.rich !== undefined && runtime.dependencies.promptDecision === undefined && runtime.options.dryRun !== true;
  if (!useRichPrompt) runtime.output.write(`${renderProposal(state.proposal, safetyResult, runtime.stdin, runtime.ui, state.followUpNotes)}\n`);

  if (runtime.options.dryRun === true) {
    runtime.output.write("(dry-run, not executed)\n");
    await runtime.appendHistory(
      baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
        proposal: state.proposal,
        safety: safetyResult,
        decision: "cancelled"
      })
    );
    return { done: true };
  }

  const decision = await (
    runtime.dependencies.promptDecision ??
    (useRichPrompt
      ? (result, current) =>
          runtime.rich?.module.promptForRichDecision(result, runtime.config.safety.allowExecutionOnSafetyError, current, runtime.rich.options, state.followUpNotes) ??
          promptForDecision(result, runtime.config.safety.allowExecutionOnSafetyError, current)
      : (result, current) => promptForDecision(result, runtime.config.safety.allowExecutionOnSafetyError, current))
  )(safetyResult, state.proposal);

  if (decision.type === "retry_safety") {
    return { done: false, state: { ...state, activeSafety: undefined, activeSafetyCommand: undefined } };
  }

  if (decision.type === "run") {
    const execution = await (runtime.dependencies.execute ?? ((current) => executeCommand(current, { cwd: runtime.cwd })))(state.proposal);
    runtime.output.write(`Executed command : ${state.proposal.command}\n`);
    await runtime.appendHistory(
      baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
        proposal: state.proposal,
        safety: safetyResult,
        decision: "ran",
        execution
      })
    );
    return { done: true };
  }

  if (decision.type === "edit") {
    return handleEditDecision(runtime, state, safetyResult);
  }

  if (decision.type === "run_alternative") {
    return handleAlternativeDecision(runtime, state, decision, safetyResult);
  }

  if (decision.type === "safer_alternative") {
    return handleSaferAlternativeDecision(runtime, state, safetyResult);
  }

  if (decision.type === "follow_up") {
    return handleFollowUpDecision(runtime, state, safetyResult);
  }

  await runtime.appendHistory(
    baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
      proposal: state.proposal,
      safety: safetyResult,
      decision: safetyResult.verdict === "block" ? "blocked" : "cancelled"
    })
  );
  return { done: true };
}

async function handleEditDecision(runtime: CommandFlowRuntime, state: CommandFlowState, safety: SafetyCheckResult | undefined): Promise<StepResult> {
  await runtime.appendHistory(
    baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
      proposal: state.proposal,
      ...(safety !== undefined ? { safety } : {}),
      decision: "edited"
    })
  );
  const edited = await (runtime.dependencies.promptEdit ??
    (runtime.rich !== undefined ? (command) => runtime.rich?.module.promptForRichEditedCommand(command, runtime.rich.options) ?? promptForEditedCommand(command) : promptForEditedCommand))(
    state.proposal.command
  );
  const proposal = proposalFromEditedCommand(state.proposal, edited, runtime.context.shell);
  return {
    done: false,
    state: {
      proposal,
      session: recordProposal(addTurn(state.session, { role: "user", content: `Edit command: ${edited}` }), proposal),
      followUpNotes: []
    }
  };
}

async function handleAlternativeDecision(
  runtime: CommandFlowRuntime,
  state: CommandFlowState,
  decision: Decision,
  safety: SafetyCheckResult | undefined
): Promise<StepResult> {
  await runtime.appendHistory(
    baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
      proposal: state.proposal,
      ...(safety !== undefined ? { safety } : {}),
      decision: "edited"
    })
  );
  const selected = selectedSuggestedCommand(state.proposal, decision);
  if (selected === undefined) return { done: false, state };
  const proposal = proposalFromSuggestedCommand(state.proposal, selected.command, "alternative");
  return {
    done: false,
    state: {
      proposal,
      session: recordProposal(addTurn(state.session, { role: "user", content: `Select ${decision.type}: ${selected.command}` }), proposal),
      followUpNotes: []
    }
  };
}

async function handleSaferAlternativeDecision(runtime: CommandFlowRuntime, state: CommandFlowState, safetyResult: SafetyCheckResult): Promise<StepResult> {
  await runtime.appendHistory(
    baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
      proposal: state.proposal,
      safety: safetyResult,
      decision: "followed_up"
    })
  );
  const response = await withModelStatus(
    "Asking for safer alternative",
    () =>
      runtime.llm.continueConversation(
        buildSaferAlternativeConversationInput(
          {
            sessionId: state.session.id,
            cwd: runtime.cwd,
            os: runtime.context.os,
            shell: runtime.context.shell,
            context: runtime.context,
            turns: state.session.turns
          },
          state.proposal,
          safetyResult
        )
      ),
    runtime.errorOutput,
    runtime.options.verbose,
    runtime.rich,
    { proposal: state.proposal, safety: safetyResult, followUpNotes: state.followUpNotes }
  );
  const handled = await handleContinuationResponse(response, runtime, state.session, "Ask for safer alternative");
  return { done: false, state: applyContinuation(state, handled) };
}

async function handleFollowUpDecision(runtime: CommandFlowRuntime, state: CommandFlowState, safetyResult: SafetyCheckResult | undefined): Promise<StepResult> {
  await runtime.appendHistory(
    baseHistoryEntry(runtime.config, runtime.request, runtime.responseMode, runtime.cwd, runtime.stdin, {
      proposal: state.proposal,
      ...(safetyResult !== undefined ? { safety: safetyResult } : {}),
      decision: "followed_up"
    })
  );
  const followUp = await (runtime.dependencies.promptFollowUp ??
    (runtime.rich !== undefined
      ? () =>
          runtime.rich?.module.promptForRichFollowUp(runtime.rich.options, {
            proposal: state.proposal,
            safety: safetyResult,
            followUpNotes: state.followUpNotes
          }) ?? promptForFollowUp()
      : promptForFollowUp))();
  const response = await withModelStatus(
    "Asking model",
    () =>
      runtime.llm.continueConversation({
        sessionId: state.session.id,
        userMessage: followUp,
        cwd: runtime.cwd,
        os: runtime.context.os,
        shell: runtime.context.shell,
        context: runtime.context,
        turns: state.session.turns,
        lastProposal: state.proposal,
        ...(safetyResult !== undefined ? { lastSafetyResult: safetyResult } : {})
      }),
    runtime.errorOutput,
    runtime.options.verbose,
    runtime.rich,
    { proposal: state.proposal, safety: safetyResult, followUpNotes: state.followUpNotes }
  );
  const handled = await handleContinuationResponse(response, runtime, addTurn(state.session, { role: "user", content: followUp }), followUp);
  return { done: false, state: applyContinuation(state, handled) };
}

async function handleContinuationResponse(
  response: LLMResponse,
  runtime: CommandFlowRuntime,
  session: Session,
  question: string
): Promise<ContinuationResult> {
  if (response.kind === "answer") {
    const { kind: _kind, ...answerPayload } = response;
    const answer = AnswerResponseSchema.parse(answerPayload);
    await runtime.appendHistory(baseHistoryEntry(runtime.config, runtime.request, "answer", runtime.cwd, runtime.stdin, { answer, decision: "answered" }));
    return {
      kind: "answer",
      note: { question, answer: answer.answer },
      session: addTurn(session, summarizeAssistantTurn({ answer }))
    };
  }

  const { kind: _kind, ...proposalPayload } = response;
  const proposal = CommandProposalSchema.parse(proposalPayload);
  return {
    kind: "command",
    proposal,
    session: recordProposal(addTurn(session, summarizeAssistantTurn({ proposal })), proposal)
  };
}

function applyContinuation(state: CommandFlowState, handled: ContinuationResult): CommandFlowState {
  if (handled.kind === "answer") {
    return {
      ...state,
      session: handled.session,
      followUpNotes: [...state.followUpNotes, handled.note]
    };
  }
  return resetForNewProposal(state, handled.proposal, handled.session);
}

function resetForNewProposal(state: CommandFlowState, proposal: CommandProposal, session: Session): CommandFlowState {
  return {
    ...state,
    proposal,
    session,
    activeSafety: undefined,
    activeSafetyCommand: undefined,
    followUpNotes: []
  };
}

async function promptForValues(
  placeholders: CommandPlaceholder[],
  runtime: CommandFlowRuntime,
  screen: { proposal: CommandProposal; safety?: SafetyCheckResult | undefined; followUpNotes?: FollowUpNote[] }
): Promise<Record<string, string>> {
  if (runtime.dependencies.promptPlaceholderValues !== undefined) return runtime.dependencies.promptPlaceholderValues(placeholders);
  if (runtime.rich !== undefined) return runtime.rich.module.promptForRichPlaceholderValues(placeholders, runtime.rich.options, screen);
  return promptForPlaceholderValues(placeholders);
}

function selectedSuggestedCommand(proposal: CommandProposal, decision: Decision): { command: string } | undefined {
  const index = decision.index ?? 0;
  if (decision.type === "run_alternative") return proposal.alternatives[index];
  return undefined;
}
