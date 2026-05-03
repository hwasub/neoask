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
import { AnswerResponseSchema, CommandProposalSchema, type CommandProposal, type LLMResponse } from "../llm/schema.js";
import type { LLMBackend, ResponseMode, StdinContext } from "../llm/types.js";
import { createSafetyEngine } from "../safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import { renderAnswer } from "../ui/answer.js";
import { renderProposal } from "../ui/proposal.js";
import { promptForDecision, promptForEditedCommand, promptForFollowUp, type Decision } from "../ui/prompts.js";
import { shouldUseRichUI } from "../ui/runtime.js";
import { withStatus } from "../ui/status.js";
import { formatUserFacingError } from "../utils/errors.js";
import { detectArch, detectOS, detectShell } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";
import { detectExecutionMode, parseSimpleArgv, proposalFromEditedCommand, proposalFromSuggestedCommand } from "../utils/shell.js";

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
  promptEdit?: (command: string) => Promise<string>;
  promptFollowUp?: () => Promise<string>;
  startChat?: (session: Session) => Promise<void>;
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
  const stdin = await readStdin(stdinConfig, { stream: dependencies.stdinStream as never });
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

  if (proposal.requiresClarification) {
    output.write(`${proposal.clarificationQuestion ?? "Clarification required."}\n`);
    return;
  }

  let session = recordProposal(addTurn(createSession(), { role: "user", content: request }), proposal);

  while (true) {
    const safetyResult = await safety.checkCommand(proposal.command);
    session = recordSafety(recordProposal(session, proposal), safetyResult);
    const useRichPrompt = rich !== undefined && dependencies.promptDecision === undefined && options.dryRun !== true;
    if (!useRichPrompt) output.write(`${renderProposal(proposal, safetyResult, stdin, ui)}\n`);

    if (options.dryRun === true) {
      return;
    }

    const decision = await (
      dependencies.promptDecision ??
      (useRichPrompt
        ? (result, current) => rich.module.promptForRichDecision(result, config.safety.allowExecutionOnSafetyError, current, rich.options)
        : (result, current) => promptForDecision(result, config.safety.allowExecutionOnSafetyError, current))
    )(safetyResult, proposal);

    if (decision.type === "retry_safety") continue;

    if (decision.type === "run") {
      const execution = await (dependencies.execute ?? ((current) => executeCommand(current, { cwd })))(proposal);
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
      session = recordProposal(addTurn(session, { role: "user", content: `Edit command: ${edited}` }), proposal);
      continue;
    }

    if (decision.type === "run_preflight" || decision.type === "run_alternative") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "edited" }));
      const selected = selectedSuggestedCommand(proposal, decision);
      if (selected === undefined) continue;
      proposal = proposalFromSuggestedCommand(proposal, selected.command, decision.type === "run_preflight" ? "preflight" : "alternative");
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
        rich
      );
      const handled = await handleContinuationResponse(response, config, request, cwd, stdin, output, appendHistory, session);
      if (handled.kind === "answer") return;
      proposal = handled.proposal;
      session = handled.session;
      continue;
    }

    if (decision.type === "follow_up") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "followed_up" }));
      const followUp = await (dependencies.promptFollowUp ?? (rich !== undefined ? () => rich.module.promptForRichFollowUp(rich.options) : promptForFollowUp))();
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
        rich
      );
      const handled = await handleContinuationResponse(
        response,
        config,
        request,
        cwd,
        stdin,
        output,
        appendHistory,
        addTurn(session, { role: "user", content: followUp })
      );
      if (handled.kind === "answer") return;
      proposal = handled.proposal;
      session = handled.session;
      continue;
    }

    if (decision.type === "continue_chat") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "followed_up" }));
      if (dependencies.startChat !== undefined) {
        await dependencies.startChat(session);
      } else {
        const { runChatSession } = await import("./chat.js");
        await runChatSession(session, {
          config,
          llm,
          safety,
          output,
          errorOutput,
          cwd,
          appendHistory,
          ...(dependencies.promptDecision !== undefined ? { promptDecision: dependencies.promptDecision } : {}),
          ...(dependencies.promptEdit !== undefined ? { promptEdit: dependencies.promptEdit } : {}),
          ...(dependencies.execute !== undefined ? { execute: dependencies.execute } : {})
        });
      }
      return;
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
  output: Writable,
  appendHistory: (entry: HistoryEntry) => Promise<void>,
  session: Session
): Promise<{ kind: "command"; proposal: CommandProposal; session: Session } | { kind: "answer"; session: Session }> {
  if (response.kind === "answer") {
    const { kind: _kind, ...answerPayload } = response;
    const answer = AnswerResponseSchema.parse(answerPayload);
    output.write(`${renderAnswer(answer, stdin)}\n`);
    await appendHistory(baseHistoryEntry(config, originalRequest, "answer", cwd, stdin, { answer, decision: "answered" }));
    return { kind: "answer", session: addTurn(session, summarizeAssistantTurn({ answer })) };
  }

  const { kind: _kind, ...proposalPayload } = response;
  const proposal = CommandProposalSchema.parse(proposalPayload);
  return {
    kind: "command",
    proposal,
    session: recordProposal(addTurn(session, summarizeAssistantTurn({ proposal })), proposal)
  };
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
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

function selectedSuggestedCommand(proposal: CommandProposal, decision: Decision): { command: string } | undefined {
  const index = decision.index ?? 0;
  if (decision.type === "run_preflight") return proposal.preflightCommands[index];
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
  rich: { module: RichAskModule; options: RichPromptOptions } | undefined
): Promise<T> {
  if (verbose === true) return task();
  if (rich !== undefined) return rich.module.withRichStatus(label, task, rich.options);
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
        preflightCommands: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null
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
        clarificationQuestion: null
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
        preflightCommands: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null
      };
    },
    async validateConfig() {
      return { ok: true, message: "dry-run" };
    }
  };
}
