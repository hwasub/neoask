import type { ConversationTurn } from "../llm/types.js";
import type { CommandProposal } from "../llm/schema.js";
import type { ExecutionResult } from "./executor.js";
import type { SafetyCheckResult } from "../safety/types.js";
import { redactText, redactUnknown, truncateUtf8 } from "../utils/redact.js";

export interface Session {
  id: string;
  turns: ConversationTurn[];
  lastProposal?: CommandProposal;
  lastSafetyResult?: SafetyCheckResult;
  lastExecutionResult?: ExecutionResult;
}

export interface SessionSeed {
  id?: string;
  turns?: ConversationTurn[];
  lastProposal?: CommandProposal;
  lastSafetyResult?: SafetyCheckResult;
  lastExecutionResult?: ExecutionResult;
}

export function createSession(seed: string | SessionSeed = crypto.randomUUID()): Session {
  if (typeof seed === "string") return { id: seed, turns: [] };
  return {
    id: seed.id ?? crypto.randomUUID(),
    turns: (seed.turns ?? []).map(sanitizeTurn),
    ...(seed.lastProposal !== undefined ? { lastProposal: redactUnknown(seed.lastProposal) } : {}),
    ...(seed.lastSafetyResult !== undefined ? { lastSafetyResult: redactUnknown(seed.lastSafetyResult) } : {}),
    ...(seed.lastExecutionResult !== undefined ? { lastExecutionResult: sanitizeExecution(seed.lastExecutionResult) } : {})
  };
}

export function addTurn(session: Session, turn: ConversationTurn): Session {
  return { ...session, turns: [...session.turns, sanitizeTurn(turn)] };
}

export function recordProposal(session: Session, proposal: CommandProposal): Session {
  return { ...session, lastProposal: redactUnknown(proposal) };
}

export function recordSafety(session: Session, safety: SafetyCheckResult): Session {
  return { ...session, lastSafetyResult: redactUnknown(safety) };
}

export function recordExecution(session: Session, execution: ExecutionResult): Session {
  return { ...session, lastExecutionResult: sanitizeExecution(execution) };
}

export function summarizeAssistantTurn(values: {
  proposal?: CommandProposal;
  safety?: SafetyCheckResult;
  execution?: ExecutionResult;
  answer?: unknown;
}): ConversationTurn {
  return {
    role: "assistant",
    content: redactText(
      truncateUtf8(
        JSON.stringify(
          {
            ...(values.proposal !== undefined ? { proposal: values.proposal } : {}),
            ...(values.safety !== undefined ? { safety: values.safety } : {}),
            ...(values.execution !== undefined ? { execution: sanitizeExecution(values.execution) } : {}),
            ...(values.answer !== undefined ? { answer: values.answer } : {})
          },
          null,
          2
        ),
        12000
      )
    )
  };
}

function sanitizeTurn(turn: ConversationTurn): ConversationTurn {
  return {
    role: turn.role,
    content: redactText(truncateUtf8(turn.content, 12000))
  };
}

function sanitizeExecution(execution: ExecutionResult): ExecutionResult {
  const redacted = redactUnknown(execution);
  return {
    ...redacted,
    ...(redacted.stdoutPreview !== undefined ? { stdoutPreview: truncateUtf8(redacted.stdoutPreview, 8192) } : {}),
    ...(redacted.stderrPreview !== undefined ? { stderrPreview: truncateUtf8(redacted.stderrPreview, 8192) } : {})
  };
}
