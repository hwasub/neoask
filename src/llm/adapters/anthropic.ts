import type { ModelConfig } from "../../core/config.js";
import { ConfigError } from "../../utils/errors.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";

export class AnthropicAdapter implements LLMBackend {
  readonly provider = "anthropic" as const;
  readonly model: string;

  constructor(config: ModelConfig) {
    this.model = config.model;
  }

  generateCommandProposal(_input: CommandGenerationInput): Promise<CommandProposal> {
    throw new ConfigError("AnthropicAdapter is outside the Stage 1 MVP scope. Use `neoask model` to choose OpenAI or OpenAI-compatible.");
  }

  generateAnswer(_input: CommandGenerationInput): Promise<AnswerResponse> {
    throw new ConfigError("AnthropicAdapter is outside the Stage 1 MVP scope. Use `neoask model` to choose OpenAI or OpenAI-compatible.");
  }

  continueConversation(_input: ConversationInput): Promise<LLMResponse> {
    throw new ConfigError("AnthropicAdapter is outside the Stage 1 MVP scope. Use `neoask model` to choose OpenAI or OpenAI-compatible.");
  }

  validateConfig(_config: ModelConfig): Promise<ModelValidationResult> {
    return Promise.resolve({ ok: false, message: "Anthropic is not implemented in Stage 1." });
  }
}
