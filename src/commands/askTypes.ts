import type { Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import type { ExecutionResult } from "../core/executor.js";
import type { HistoryEntry } from "../core/history.js";
import type { ClarificationOption, CommandPlaceholder, CommandProposal } from "../llm/schema.js";
import type { LLMBackend } from "../llm/types.js";
import type { SafetyCheckResult, SafetyEngine } from "../safety/types.js";
import type { Decision } from "../ui/prompts.js";

export interface AskCliOptions {
  command?: boolean;
  answer?: boolean;
  stdin?: boolean;
  dryRun?: boolean;
  verbose?: boolean;
  plain?: boolean;
  rich?: boolean;
}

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
