import type { ModelConfig } from "../core/config.js";
import type { ExecutionResult } from "../core/executor.js";
import type { SafetyCheckResult } from "../safety/types.js";
import type { RuntimeArch, RuntimeOS, RuntimeShell } from "../utils/platform.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "./schema.js";

export type ResponseMode = "command" | "answer";
export type LLMProvider = "openai" | "anthropic" | "openai-compatible";

export interface ProviderCapabilities {
  structuredOutput: boolean;
  toolUse: boolean;
  jsonMode: boolean;
  streaming: boolean;
}

export interface StdinConfig {
  enabled: boolean;
  maxBytes: number;
  historyPreviewBytes: number;
}

export interface StdinContext {
  present: boolean;
  bytes: number;
  truncated: boolean;
  contentPreview: string;
  content?: string;
  notice?: string;
}

export interface ProjectContext {
  markers: string[];
  packageScripts?: Record<string, string>;
}

export interface GitContext {
  isRepository: boolean;
  branch?: string;
  statusShort?: string;
  remotes?: string[];
  branchVerbose?: string;
}

export interface RuntimeContext {
  cwd: string;
  os: RuntimeOS;
  osVersion: string;
  arch: RuntimeArch;
  shell: RuntimeShell;
  cwdExists: boolean;
  cwdWritable: boolean;
  git: GitContext;
  project: ProjectContext;
}

export interface ConversationTurn {
  role: "user" | "assistant";
  content: string;
}

export interface CommandGenerationInput {
  userPrompt: string;
  responseMode: ResponseMode;
  cwd: string;
  os: RuntimeOS;
  arch: RuntimeArch;
  shell: RuntimeShell;
  context: RuntimeContext;
  stdin?: StdinContext;
  conversation?: ConversationTurn[];
}

export interface ConversationInput {
  sessionId: string;
  userMessage: string;
  responseMode?: ResponseMode | "auto";
  cwd: string;
  os: RuntimeOS;
  shell: RuntimeShell;
  context: RuntimeContext;
  turns: ConversationTurn[];
  lastProposal?: CommandProposal;
  lastSafetyResult?: SafetyCheckResult;
  lastExecutionResult?: ExecutionResult;
}

export interface ModelValidationResult {
  ok: boolean;
  message: string;
}

export interface ModelInfo {
  id: string;
  name?: string;
}

export interface LLMBackend {
  readonly provider: LLMProvider;
  readonly model: string;
  generateCommandProposal(input: CommandGenerationInput): Promise<CommandProposal>;
  generateAnswer(input: CommandGenerationInput): Promise<AnswerResponse>;
  continueConversation(input: ConversationInput): Promise<LLMResponse>;
  validateConfig(config: ModelConfig): Promise<ModelValidationResult>;
  listModels?(): Promise<ModelInfo[]>;
}
