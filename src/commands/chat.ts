import { createInterface } from "node:readline/promises";
import type { Readable, Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import { loadConfig } from "../core/config.js";
import { collectRuntimeContext } from "../core/context.js";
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
import { createLLMBackend } from "../llm/registry.js";
import { AnswerResponseSchema, CommandProposalSchema, type CommandProposal } from "../llm/schema.js";
import type { LLMBackend } from "../llm/types.js";
import { createSafetyEngine } from "../safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import { renderAnswer } from "../ui/answer.js";
import { renderProposal } from "../ui/proposal.js";
import { promptForDecision, promptForEditedCommand, type Decision } from "../ui/prompts.js";
import { withStatus } from "../ui/status.js";
import { formatUserFacingError } from "../utils/errors.js";
import { detectOS, detectShell } from "../utils/platform.js";
import { redactText } from "../utils/redact.js";
import { proposalFromEditedCommand, proposalFromSuggestedCommand } from "../utils/shell.js";

export interface ChatSessionDependencies {
  config?: NeoaskConfig;
  llm?: LLMBackend;
  safety?: SafetyEngine;
  input?: Readable;
  output?: Writable;
  errorOutput?: Writable;
  cwd?: string;
  env?: NodeJS.ProcessEnv;
  promptDecision?: (safety: SafetyCheckResult, proposal: CommandProposal) => Promise<Decision>;
  promptEdit?: (command: string) => Promise<string>;
  execute?: (proposal: CommandProposal) => Promise<ExecutionResult>;
  appendHistory?: (entry: HistoryEntry) => Promise<void>;
}

export async function runChatCommand(): Promise<void> {
  try {
    await runChatSession();
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

export async function runChatSession(seed: Session = createSession(), dependencies: ChatSessionDependencies = {}): Promise<Session> {
  const input = dependencies.input ?? process.stdin;
  const output = dependencies.output ?? process.stdout;
  const rl = createInterface({ input, output });
  rl.on("SIGINT", () => rl.close());

  let session = seed;
  output.write("neoask chat. Type exit or press Ctrl+C to quit.\n");

  try {
    while (true) {
      const line = (await rl.question("> ").catch(() => "")).trim();
      if (line.length === 0 || line === "exit" || line === "quit") break;
      session = await runChatTurn(session, line, dependencies);
    }
  } finally {
    rl.close();
  }

  return session;
}

export async function runChatTurn(session: Session, userMessage: string, dependencies: ChatSessionDependencies = {}): Promise<Session> {
  const output = dependencies.output ?? process.stdout;
  const errorOutput = dependencies.errorOutput ?? process.stderr;
  const config = dependencies.config ?? (await loadConfig());
  const cwd = dependencies.cwd ?? process.cwd();
  const context = await collectRuntimeContext(config.context, {
    cwd,
    userPrompt: userMessage,
    ...(dependencies.env !== undefined ? { env: dependencies.env } : {})
  });
  const llm = dependencies.llm ?? createLLMBackend(config.llm);
  const safety = dependencies.safety ?? createSafetyEngine(config.safety);
  const appendHistory =
    dependencies.appendHistory ??
    ((entry: HistoryEntry) => (config.history.enabled ? appendHistoryEntry(config.history.path, entry) : Promise.resolve()));

  const withUser = addTurn(session, { role: "user", content: userMessage });
  const response = await withStatus(
    "Asking model",
    () =>
      llm.continueConversation({
        sessionId: withUser.id,
        userMessage,
        cwd,
        os: context.os,
        shell: context.shell,
        context,
        turns: session.turns,
        ...(session.lastProposal !== undefined ? { lastProposal: session.lastProposal } : {}),
        ...(session.lastSafetyResult !== undefined ? { lastSafetyResult: session.lastSafetyResult } : {}),
        ...(session.lastExecutionResult !== undefined ? { lastExecutionResult: session.lastExecutionResult } : {})
      }),
    { stream: errorOutput as Writable & { isTTY?: boolean } }
  );

  if (response.kind === "answer") {
    const { kind: _kind, ...answerPayload } = response;
    const answer = AnswerResponseSchema.parse(answerPayload);
    output.write(`${renderAnswer(answer)}\n`);
    await appendHistory(historyEntry(config, cwd, userMessage, "answer", { answer, decision: "answered" }));
    return addTurn(withUser, summarizeAssistantTurn({ answer }));
  }

  const { kind: _kind, ...proposalPayload } = response;
  let proposal = CommandProposalSchema.parse(proposalPayload);
  let next = recordProposal(withUser, proposal);

  while (true) {
    const safetyResult = await safety.checkCommand(proposal.command);
    next = recordSafety(recordProposal(next, proposal), safetyResult);
    output.write(`${renderProposal(proposal, safetyResult, undefined, config.ui)}\n`);
    const decision = await (dependencies.promptDecision ?? ((result, current) => promptForDecision(result, config.safety.allowExecutionOnSafetyError, current)))(
      safetyResult,
      proposal
    );

    if (decision.type === "retry_safety") continue;

    if (decision.type === "edit") {
      await appendHistory(historyEntry(config, cwd, userMessage, "command", { proposal, safety: safetyResult, decision: "edited" }));
      const edited = await (dependencies.promptEdit ?? promptForEditedCommand)(proposal.command);
      proposal = proposalFromEditedCommand(proposal, edited, context.shell);
      next = recordProposal(addTurn(next, { role: "user", content: `Edit command: ${edited}` }), proposal);
      continue;
    }

    if (decision.type === "run_preflight" || decision.type === "run_alternative") {
      await appendHistory(historyEntry(config, cwd, userMessage, "command", { proposal, safety: safetyResult, decision: "edited" }));
      const selected = selectedSuggestedCommand(proposal, decision);
      if (selected === undefined) continue;
      proposal = proposalFromSuggestedCommand(proposal, selected.command, decision.type === "run_preflight" ? "preflight" : "alternative");
      next = recordProposal(addTurn(next, { role: "user", content: `Select ${decision.type}: ${selected.command}` }), proposal);
      continue;
    }

    if (decision.type === "run") {
      const execution = await (dependencies.execute ?? ((current) => executeCommand(current, { cwd })))(proposal);
      next = recordExecution(next, execution);
      await appendHistory(historyEntry(config, cwd, userMessage, "command", { proposal, safety: safetyResult, decision: "ran", execution }));
      return addTurn(next, summarizeAssistantTurn({ proposal, safety: safetyResult, execution }));
    }

    await appendHistory(
      historyEntry(config, cwd, userMessage, "command", {
        proposal,
        safety: safetyResult,
        decision: safetyResult.verdict === "block" ? "blocked" : "cancelled"
      })
    );
    return addTurn(next, summarizeAssistantTurn({ proposal, safety: safetyResult }));
  }
}

function selectedSuggestedCommand(proposal: CommandProposal, decision: Decision): { command: string } | undefined {
  const index = decision.index ?? 0;
  if (decision.type === "run_preflight") return proposal.preflightCommands[index];
  if (decision.type === "run_alternative") return proposal.alternatives[index];
  return undefined;
}

function historyEntry(
  config: NeoaskConfig,
  cwd: string,
  userPrompt: string,
  responseMode: HistoryEntry["responseMode"],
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
    ...values
  };
}
