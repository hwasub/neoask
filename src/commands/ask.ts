import type { Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import { loadConfig } from "../core/config.js";
import { collectRuntimeContext, readStdin } from "../core/context.js";
import { executeCommand, type ExecutionResult } from "../core/executor.js";
import { appendHistoryEntry, createHistoryId, type HistoryEntry } from "../core/history.js";
import {
  addTurn,
  createSession,
  recordExecution,
  recordProposal,
  recordSafety,
  summarizeAssistantTurn,
  type Session
} from "../core/session.js";
import { formatLLMDebugEvent } from "../llm/debug.js";
import { buildSaferAlternativeConversationInput } from "../llm/prompt.js";
import { createLLMBackend } from "../llm/registry.js";
import {
  AnswerResponseSchema,
  CommandProposalSchema,
  type ClarificationOption,
  type CommandPlaceholder,
  type CommandProposal,
  type LLMResponse
} from "../llm/schema.js";
import type { LLMBackend, ResponseMode, StdinContext } from "../llm/types.js";
import { createSafetyEngine } from "../safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import { renderAnswer } from "../ui/answer.js";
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
import { shouldUseRichUI } from "../ui/runtime.js";
import { withStatus } from "../ui/status.js";
import { formatUserFacingError, UserCancelledError } from "../utils/errors.js";
import { detectArch, detectOS, detectShell } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";
import {
  detectExecutionMode,
  parseSimpleArgv,
  placeholdersForCommand,
  proposalFromEditedCommand,
  proposalFromPlaceholderValues,
  proposalFromSuggestedCommand
} from "../utils/shell.js";

export interface AskCliOptions {
  command?: boolean;
  answer?: boolean;
  stdin?: boolean;
  dryRun?: boolean;
  verbose?: boolean;
  plain?: boolean;
  rich?: boolean;
}

type RichAskModule = typeof import("../ui/rich/ask.js");
type RichPromptOptions = import("../ui/rich/ask.js").RichPromptOptions;

export interface AskFlowDependencies {
  config?: NeoaskConfig;
  configPath?: string;
  llm?: LLMBackend;
  safety?: SafetyEngine;
  output?: Writable;
  errorOutput?: Writable;
  stdinStream?: NodeJS.ReadableStream & { isTTY?: boolean };
  promptDecision?: (safety: SafetyCheckResult, proposal: CommandProposal) => Promise<Decision>;
  promptPlaceholderDecision?: (proposal: CommandProposal) => Promise<Decision>;
  promptEdit?: (command: string) => Promise<string>;
  promptClarification?: (question: string, options: ClarificationOption[]) => Promise<string>;
  promptPlaceholderValues?: (placeholders: CommandPlaceholder[]) => Promise<Record<string, string>>;
  promptFollowUp?: () => Promise<string>;
  execute?: (proposal: CommandProposal) => Promise<ExecutionResult>;
  appendHistory?: (entry: HistoryEntry) => Promise<void>;
  cwd?: string;
  env?: NodeJS.ProcessEnv;
}

export async function runAskFlow(
  request: string,
  options: AskCliOptions = {},
  dependencies: AskFlowDependencies = {}
): Promise<void> {
  const output = dependencies.output ?? process.stdout;
  const errorOutput = dependencies.errorOutput ?? process.stderr;
  const config = dependencies.config ?? (await loadConfig(dependencies.configPath));
  const ui = { ...config.ui, mode: options.rich === true ? "rich" : options.plain === true ? "plain" : config.ui.mode };
  const stdinConfig = { ...config.stdin, enabled: options.stdin ?? config.stdin.enabled };
  const stdin = await readStdin(stdinConfig, dependencies.stdinStream !== undefined ? { stream: dependencies.stdinStream } : {});
  const responseMode = decideResponseMode(request, stdin, options);
  const cwd = dependencies.cwd ?? process.cwd();
  const contextOptions = {
    cwd,
    userPrompt: request,
    ...(dependencies.env !== undefined ? { env: dependencies.env } : {})
  };
  const context = await collectRuntimeContext(config.context, contextOptions);
  const llm =
    dependencies.llm ??
    (options.dryRun
      ? createDryRunBackend(config.llm.provider, config.llm.model)
      : createLLMBackend(config.llm, {
          ...(options.verbose === true ? { debug: (event) => errorOutput.write(`${formatLLMDebugEvent(event)}\n`) } : {})
        }));
  const appendHistory =
    dependencies.appendHistory ??
    ((entry: HistoryEntry) => (config.history.enabled ? appendHistoryEntry(config.history.path, entry) : Promise.resolve()));
  const rich = await maybeCreateRichUI(request, stdin, ui, output, errorOutput, dependencies.stdinStream, dependencies.env, options.verbose);

  if (responseMode === "answer") {
    const answer = AnswerResponseSchema.parse(
      await withModelStatus(
        "Asking model",
        () =>
          llm.generateAnswer({
            userPrompt: request,
            responseMode,
            cwd,
            os: context.os,
            arch: context.arch,
            shell: context.shell,
            context,
            stdin
          }),
        errorOutput,
        options.verbose,
        rich
      )
    );

    if (answer.requiresClarification) {
      output.write(`${answer.clarificationQuestion ?? "Clarification required."}\n`);
      return;
    }

    output.write(`${renderAnswer(answer, stdin)}\n`);
    if (options.dryRun === true) return;
    await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { answer, decision: "answered" }));
    return;
  }

  const safety = dependencies.safety ?? createSafetyEngine(config.safety);
  let proposal = CommandProposalSchema.parse(
    await withModelStatus(
      "Asking model",
      () =>
        llm.generateCommandProposal({
          userPrompt: request,
          responseMode,
          cwd,
          os: context.os,
          arch: context.arch,
          shell: context.shell,
          context,
          stdin
        }),
        errorOutput,
        options.verbose,
        rich
      )
    );

  let session = recordProposal(addTurn(createSession(), { role: "user", content: request }), proposal);
  let activeSafety: SafetyCheckResult | undefined;
  let activeSafetyCommand: string | undefined;
  let followUpNotes: FollowUpNote[] = [];

  while (true) {
    if (proposal.requiresClarification) {
      const question = proposal.clarificationQuestion ?? "Clarification required.";
      const sessionWithQuestion = addTurn(session, summarizeAssistantTurn({ proposal }));
      const clarification = await (dependencies.promptClarification ??
        (rich !== undefined
          ? (currentQuestion, options) => rich.module.promptForRichClarification(currentQuestion, options, rich.options, { proposal, safety: activeSafety, followUpNotes })
          : promptForClarification))(question, proposal.clarificationOptions);
      const response = await withModelStatus(
        "Asking model",
        () =>
          llm.continueConversation({
            sessionId: session.id,
            userMessage: clarification,
            responseMode: "command",
            cwd,
            os: context.os,
            shell: context.shell,
            context,
            turns: sessionWithQuestion.turns,
            lastProposal: proposal,
            ...(activeSafety !== undefined ? { lastSafetyResult: activeSafety } : {})
          }),
        errorOutput,
        options.verbose,
        rich,
        { proposal, safety: activeSafety, followUpNotes }
      );
      const handled = await handleContinuationResponse(
        response,
        config,
        request,
        cwd,
        stdin,
        appendHistory,
        addTurn(sessionWithQuestion, { role: "user", content: clarification }),
        clarification
      );
      if (handled.kind === "answer") {
        followUpNotes = [...followUpNotes, handled.note];
        session = handled.session;
        output.write(`${renderProposal(proposal, undefined, stdin, ui, followUpNotes)}\n`);
        return;
      }
      proposal = handled.proposal;
      session = handled.session;
      activeSafety = undefined;
      activeSafetyCommand = undefined;
      followUpNotes = [];
      continue;
    }

    const unresolvedPlaceholders = placeholdersForCommand(proposal);
    if (unresolvedPlaceholders.length > 0) {
      const useRichPlaceholderPrompt = rich !== undefined && dependencies.promptPlaceholderDecision === undefined && options.dryRun !== true;
      if (!useRichPlaceholderPrompt) output.write(`${renderProposal(proposal, undefined, stdin, ui, followUpNotes)}\n`);

      if (options.dryRun === true) {
        return;
      }

      const decision = await (
        dependencies.promptPlaceholderDecision ??
        (useRichPlaceholderPrompt
          ? (current) => rich.module.promptForRichPlaceholderDecision(current, rich.options, followUpNotes)
          : promptForPlaceholderDecision)
      )(proposal);

      if (decision.type === "run") {
        const values = await promptForValues(unresolvedPlaceholders, dependencies, rich, { proposal, safety: undefined, followUpNotes });
        proposal = proposalFromPlaceholderValues(proposal, values);
        activeSafety = undefined;
        activeSafetyCommand = undefined;
        session = recordProposal(addTurn(session, { role: "user", content: `Fill placeholders: ${Object.keys(values).join(", ")}` }), proposal);
        continue;
      }

      if (decision.type === "edit") {
        await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, decision: "edited" }));
        const edited = await (dependencies.promptEdit ??
          (rich !== undefined ? (command) => rich.module.promptForRichEditedCommand(command, rich.options) : promptForEditedCommand))(proposal.command);
        proposal = proposalFromEditedCommand(proposal, edited, context.shell);
        activeSafety = undefined;
        activeSafetyCommand = undefined;
        followUpNotes = [];
        session = recordProposal(addTurn(session, { role: "user", content: `Edit command: ${edited}` }), proposal);
        continue;
      }

      if (decision.type === "run_alternative") {
        await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, decision: "edited" }));
        const selected = selectedSuggestedCommand(proposal, decision);
        if (selected === undefined) continue;
        proposal = proposalFromSuggestedCommand(proposal, selected.command, "alternative");
        activeSafety = undefined;
        activeSafetyCommand = undefined;
        followUpNotes = [];
        session = recordProposal(addTurn(session, { role: "user", content: `Select ${decision.type}: ${selected.command}` }), proposal);
        continue;
      }

      if (decision.type === "follow_up") {
        await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, decision: "followed_up" }));
        const followUp = await (dependencies.promptFollowUp ??
          (rich !== undefined ? () => rich.module.promptForRichFollowUp(rich.options, { proposal, safety: undefined, followUpNotes }) : promptForFollowUp))();
        const response = await withModelStatus(
          "Asking model",
          () =>
            llm.continueConversation({
              sessionId: session.id,
              userMessage: followUp,
              cwd,
              os: context.os,
              shell: context.shell,
              context,
              turns: session.turns,
              lastProposal: proposal
            }),
          errorOutput,
          options.verbose,
          rich,
          { proposal, safety: undefined, followUpNotes }
        );
        const handled = await handleContinuationResponse(
          response,
          config,
          request,
          cwd,
          stdin,
          appendHistory,
          addTurn(session, { role: "user", content: followUp }),
          followUp
        );
        if (handled.kind === "answer") {
          followUpNotes = [...followUpNotes, handled.note];
          session = handled.session;
        } else {
          proposal = handled.proposal;
          session = handled.session;
          activeSafety = undefined;
          activeSafetyCommand = undefined;
          followUpNotes = [];
        }
        continue;
      }

      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, decision: "cancelled" }));
      return;
    }

    if (activeSafety === undefined || activeSafetyCommand !== proposal.command) {
      activeSafety = await safety.checkCommand(proposal.command);
      activeSafetyCommand = proposal.command;
      session = recordSafety(recordProposal(session, proposal), activeSafety);
    }
    const safetyResult = activeSafety;
    const useRichPrompt = rich !== undefined && dependencies.promptDecision === undefined && options.dryRun !== true;
    if (!useRichPrompt) output.write(`${renderProposal(proposal, safetyResult, stdin, ui, followUpNotes)}\n`);

    if (options.dryRun === true) {
      output.write("(dry-run, not executed)\n");
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "cancelled" }));
      return;
    }

    const decision = await (
      dependencies.promptDecision ??
      (useRichPrompt
        ? (result, current) => rich.module.promptForRichDecision(result, config.safety.allowExecutionOnSafetyError, current, rich.options, followUpNotes)
        : (result, current) => promptForDecision(result, config.safety.allowExecutionOnSafetyError, current))
    )(safetyResult, proposal);

    if (decision.type === "retry_safety") {
      activeSafety = undefined;
      continue;
    }

    if (decision.type === "run") {
      const execution = await (dependencies.execute ?? ((current) => executeCommand(current, { cwd })))(proposal);
      output.write(`Executed command : ${proposal.command}\n`);
      session = recordExecution(session, execution);
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "ran", execution }));
      return;
    }

    if (decision.type === "edit") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "edited" }));
      const edited = await (dependencies.promptEdit ?? (rich !== undefined ? (command) => rich.module.promptForRichEditedCommand(command, rich.options) : promptForEditedCommand))(
        proposal.command
      );
      proposal = proposalFromEditedCommand(proposal, edited, context.shell);
      activeSafety = undefined;
      followUpNotes = [];
      session = recordProposal(addTurn(session, { role: "user", content: `Edit command: ${edited}` }), proposal);
      continue;
    }

    if (decision.type === "run_alternative") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "edited" }));
      const selected = selectedSuggestedCommand(proposal, decision);
      if (selected === undefined) continue;
      proposal = proposalFromSuggestedCommand(proposal, selected.command, "alternative");
      activeSafety = undefined;
      followUpNotes = [];
      session = recordProposal(addTurn(session, { role: "user", content: `Select ${decision.type}: ${selected.command}` }), proposal);
      continue;
    }

    if (decision.type === "safer_alternative") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "followed_up" }));
      const response = await withModelStatus(
        "Asking for safer alternative",
        () =>
          llm.continueConversation(
            buildSaferAlternativeConversationInput(
              {
                sessionId: session.id,
                cwd,
                os: context.os,
                shell: context.shell,
                context,
                turns: session.turns
              },
              proposal,
              safetyResult
            )
          ),
        errorOutput,
        options.verbose,
        rich,
        { proposal, safety: safetyResult, followUpNotes }
      );
      const handled = await handleContinuationResponse(response, config, request, cwd, stdin, appendHistory, session, "Ask for safer alternative");
      if (handled.kind === "answer") {
        followUpNotes = [...followUpNotes, handled.note];
        session = handled.session;
      } else {
        proposal = handled.proposal;
        session = handled.session;
        activeSafety = undefined;
        followUpNotes = [];
      }
      continue;
    }

    if (decision.type === "follow_up") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "followed_up" }));
      const followUp = await (dependencies.promptFollowUp ??
        (rich !== undefined ? () => rich.module.promptForRichFollowUp(rich.options, { proposal, safety: safetyResult, followUpNotes }) : promptForFollowUp))();
      const response = await withModelStatus(
        "Asking model",
        () =>
          llm.continueConversation({
            sessionId: session.id,
            userMessage: followUp,
            cwd,
            os: context.os,
            shell: context.shell,
            context,
            turns: session.turns,
            lastProposal: proposal,
            lastSafetyResult: safetyResult
          }),
        errorOutput,
        options.verbose,
        rich,
        { proposal, safety: safetyResult, followUpNotes }
      );
      const handled = await handleContinuationResponse(
        response,
        config,
        request,
        cwd,
        stdin,
        appendHistory,
        addTurn(session, { role: "user", content: followUp }),
        followUp
      );
      if (handled.kind === "answer") {
        followUpNotes = [...followUpNotes, handled.note];
        session = handled.session;
      } else {
        proposal = handled.proposal;
        session = handled.session;
        activeSafety = undefined;
        followUpNotes = [];
      }
      continue;
    }

    await appendHistory(
      baseHistoryEntry(config, request, responseMode, cwd, stdin, {
        proposal,
        safety: safetyResult,
        decision: safetyResult.verdict === "block" ? "blocked" : "cancelled"
      })
    );
    return;
  }
}

async function handleContinuationResponse(
  response: LLMResponse,
  config: NeoaskConfig,
  originalRequest: string,
  cwd: string,
  stdin: StdinContext,
  appendHistory: (entry: HistoryEntry) => Promise<void>,
  session: Session,
  question: string
): Promise<{ kind: "command"; proposal: CommandProposal; session: Session } | { kind: "answer"; note: FollowUpNote; session: Session }> {
  if (response.kind === "answer") {
    const { kind: _kind, ...answerPayload } = response;
    const answer = AnswerResponseSchema.parse(answerPayload);
    await appendHistory(baseHistoryEntry(config, originalRequest, "answer", cwd, stdin, { answer, decision: "answered" }));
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

async function promptForValues(
  placeholders: CommandPlaceholder[],
  dependencies: AskFlowDependencies,
  rich: { module: RichAskModule; options: RichPromptOptions } | undefined,
  screen: { proposal: CommandProposal; safety?: SafetyCheckResult | undefined; followUpNotes?: FollowUpNote[] }
): Promise<Record<string, string>> {
  if (dependencies.promptPlaceholderValues !== undefined) return dependencies.promptPlaceholderValues(placeholders);
  if (rich !== undefined) return rich.module.promptForRichPlaceholderValues(placeholders, rich.options, screen);
  return promptForPlaceholderValues(placeholders);
}

export function decideResponseMode(request: string, stdin: StdinContext, options: AskCliOptions): ResponseMode {
  if (options.command === true) return "command";
  if (options.answer === true) return "answer";
  if (stdin.present && /\b(?:summari[sz]e|explain|extract|rewrite|analy[sz]e|review|describe)\b/i.test(request)) return "answer";
  return "command";
}

export async function runAskCommand(request: string, options: AskCliOptions = {}): Promise<void> {
  try {
    await runAskFlow(request, options);
  } catch (error) {
    if (error instanceof UserCancelledError) {
      process.stderr.write("Cancelled\n");
      process.exitCode = 0;
      return;
    }
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

function selectedSuggestedCommand(proposal: CommandProposal, decision: Decision): { command: string } | undefined {
  const index = decision.index ?? 0;
  if (decision.type === "run_alternative") return proposal.alternatives[index];
  return undefined;
}

async function maybeCreateRichUI(
  request: string,
  stdin: StdinContext,
  ui: NeoaskConfig["ui"],
  output: Writable,
  errorOutput: Writable,
  stdinStream: AskFlowDependencies["stdinStream"],
  env: NodeJS.ProcessEnv | undefined,
  verbose: boolean | undefined
): Promise<{ module: RichAskModule; options: RichPromptOptions } | undefined> {
  const input = (stdinStream ?? process.stdin) as NodeJS.ReadStream & { isTTY?: boolean };
  const stdout = output as Writable & { isTTY?: boolean; columns?: number };
  const stderr = errorOutput as Writable & { isTTY?: boolean };
  if (!shouldUseRichUI({ ui, stdin: input, stdout, stderr, env, verbose })) return undefined;
  const module = await import("../ui/rich/ask.js");
  return {
    module,
    options: {
      request,
      stdin,
      output: stdout,
      input,
      ui
    }
  };
}

function withModelStatus<T>(
  label: string,
  task: () => Promise<T>,
  stream: Writable,
  verbose: boolean | undefined,
  rich: { module: RichAskModule; options: RichPromptOptions } | undefined,
  richScreen?: { proposal: CommandProposal; safety?: SafetyCheckResult | undefined; followUpNotes?: FollowUpNote[] }
): Promise<T> {
  if (verbose === true) return task();
  if (rich !== undefined) return rich.module.withRichStatus(label, task, rich.options, richScreen);
  return withStatus(label, task, { stream: stream as Writable & { isTTY?: boolean } });
}

function baseHistoryEntry(
  config: NeoaskConfig,
  userPrompt: string,
  responseMode: ResponseMode,
  cwd: string,
  stdin: StdinContext,
  values: Pick<HistoryEntry, "decision"> & Partial<HistoryEntry>
): HistoryEntry {
  return {
    id: createHistoryId(),
    timestamp: new Date().toISOString(),
    cwd,
    os: detectOS(),
    shell: detectShell(),
    userPrompt: redactText(userPrompt),
    responseMode,
    provider: config.llm.provider,
    model: config.llm.model,
    ...(stdin.present
      ? {
          stdinPreview: {
            bytes: stdin.bytes,
            truncated: stdin.truncated,
            contentPreview: truncateUtf8(stdin.contentPreview, config.stdin.historyPreviewBytes)
          }
        }
      : {}),
    ...values
  };
}

function createDryRunBackend(provider: NeoaskConfig["llm"]["provider"], model: string): LLMBackend {
  return {
    provider,
    model,
    async generateCommandProposal(input) {
      const executionMode = detectExecutionMode(input.userPrompt);
      const argv = executionMode === "argv" ? parseSimpleArgv(input.userPrompt) : null;
      return {
        intent: "dry-run",
        command: input.userPrompt,
        executionMode,
        argv,
        cwdRequired: false,
        explanation: "Dry run proposal; no command will be executed.",
        placeholders: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async generateAnswer(input) {
      return {
        intent: "dry-run-answer",
        answer: input.stdin?.contentPreview ?? "Dry run answer mode; no command will be executed.",
        inputSummary: input.stdin?.present === true ? `stdin: ${input.stdin.bytes} bytes received` : null,
        citations: [],
        warnings: input.stdin?.truncated === true ? ["input was truncated"] : [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async continueConversation() {
      return {
        kind: "command",
        intent: "dry-run",
        command: "true",
        executionMode: "argv",
        argv: { program: "true", args: [] },
        cwdRequired: false,
        explanation: "Dry run follow-up proposal.",
        placeholders: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async validateConfig() {
      return { ok: true, message: "dry-run" };
    }
  };
}
