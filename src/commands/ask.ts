import type { Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import { loadConfig } from "../core/config.js";
import { collectRuntimeContext, readStdin } from "../core/context.js";
import { executeCommand, type ExecutionResult } from "../core/executor.js";
import { appendHistoryEntry, createHistoryId, type HistoryEntry } from "../core/history.js";
import { createLLMBackend } from "../llm/registry.js";
import { AnswerResponseSchema, CommandProposalSchema, type CommandProposal } from "../llm/schema.js";
import type { LLMBackend, ResponseMode, StdinContext } from "../llm/types.js";
import { createSafetyEngine } from "../safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import { renderAnswer } from "../ui/answer.js";
import { renderProposal } from "../ui/proposal.js";
import { promptForDecision, promptForEditedCommand, promptForFollowUp, type Decision } from "../ui/prompts.js";
import { formatUserFacingError } from "../utils/errors.js";
import { detectArch, detectOS, detectShell } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";
import { detectExecutionMode, parseSimpleArgv, proposalFromEditedCommand } from "../utils/shell.js";

export interface AskCliOptions {
  command?: boolean;
  answer?: boolean;
  stdin?: boolean;
  dryRun?: boolean;
}

export interface AskFlowDependencies {
  config?: NeoaskConfig;
  configPath?: string;
  llm?: LLMBackend;
  safety?: SafetyEngine;
  output?: Writable;
  errorOutput?: Writable;
  stdinStream?: NodeJS.ReadableStream & { isTTY?: boolean };
  promptDecision?: (safety: SafetyCheckResult) => Promise<Decision>;
  promptEdit?: (command: string) => Promise<string>;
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
  const config = dependencies.config ?? (await loadConfig(dependencies.configPath));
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
  const llm = dependencies.llm ?? (options.dryRun ? createDryRunBackend(config.llm.provider, config.llm.model) : createLLMBackend(config.llm));
  const appendHistory =
    dependencies.appendHistory ??
    ((entry: HistoryEntry) => (config.history.enabled ? appendHistoryEntry(config.history.path, entry) : Promise.resolve()));

  if (responseMode === "answer") {
    const answer = AnswerResponseSchema.parse(
      await llm.generateAnswer({
        userPrompt: request,
        responseMode,
        cwd,
        os: context.os,
        arch: context.arch,
        shell: context.shell,
        context,
        stdin
      })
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
    await llm.generateCommandProposal({
      userPrompt: request,
      responseMode,
      cwd,
      os: context.os,
      arch: context.arch,
      shell: context.shell,
      context,
      stdin
    })
  );

  if (proposal.requiresClarification) {
    output.write(`${proposal.clarificationQuestion ?? "Clarification required."}\n`);
    return;
  }

  while (true) {
    const safetyResult = await safety.checkCommand(proposal.command);
    output.write(`${renderProposal(proposal, safetyResult, stdin)}\n`);

    if (options.dryRun === true) {
      return;
    }

    const decision = await (dependencies.promptDecision ?? ((result) => promptForDecision(result, config.safety.allowExecutionOnSafetyError)))(
      safetyResult
    );

    if (decision.type === "retry_safety") continue;

    if (decision.type === "run") {
      const execution = await (dependencies.execute ?? ((current) => executeCommand(current, { cwd })))(proposal);
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "ran", execution }));
      return;
    }

    if (decision.type === "edit") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "edited" }));
      const edited = await (dependencies.promptEdit ?? promptForEditedCommand)(proposal.command);
      proposal = proposalFromEditedCommand(proposal, edited, context.shell);
      continue;
    }

    if (decision.type === "follow_up") {
      await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { proposal, safety: safetyResult, decision: "followed_up" }));
      const followUp = await (dependencies.promptFollowUp ?? promptForFollowUp)();
      proposal = CommandProposalSchema.parse(
        await llm.generateCommandProposal({
          userPrompt: `${request}\n\nFollow-up: ${followUp}`,
          responseMode: "command",
          cwd,
          os: context.os,
          arch: context.arch,
          shell: context.shell,
          context,
          stdin,
          conversation: [
            { role: "user", content: request },
            { role: "assistant", content: JSON.stringify({ proposal, safety: safetyResult }) },
            { role: "user", content: followUp }
          ]
        })
      );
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
