import type { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { LLMError, SchemaValidationError } from "../../utils/errors.js";
import { AnswerResponseSchema, CommandProposalSchema, LLMResponseSchema } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";
import { buildConversationMessages, buildPromptMessages, schemaRepairInstruction } from "../prompt.js";
import type { PromptMessage } from "../prompt.js";
import { extractTextFromResponse, resolveApiKey, validateProviderJson } from "./openai.js";

export interface OpenAICompatibleAdapterOptions {
  fetchFn?: FetchLike;
  env?: NodeJS.ProcessEnv;
}

export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

export class OpenAICompatibleAdapter implements LLMBackend {
  readonly provider = "openai-compatible" as const;
  readonly model: string;
  private readonly config: ModelConfig;
  private readonly apiKey: string;
  private readonly fetchFn: FetchLike;

  constructor(config: ModelConfig, options: OpenAICompatibleAdapterOptions = {}) {
    this.config = config;
    this.model = config.model;
    this.apiKey = resolveApiKey(config, options.env);
    this.fetchFn = options.fetchFn ?? fetch;
  }

  async generateCommandProposal(input: CommandGenerationInput): Promise<CommandProposal> {
    return this.requestAndValidate(buildPromptMessages(input), CommandProposalSchema);
  }

  async generateAnswer(input: CommandGenerationInput): Promise<AnswerResponse> {
    return this.requestAndValidate(buildPromptMessages(input), AnswerResponseSchema);
  }

  async continueConversation(input: ConversationInput): Promise<LLMResponse> {
    return this.requestAndValidate(buildConversationMessages(input), LLMResponseSchema);
  }

  async validateConfig(config: ModelConfig): Promise<ModelValidationResult> {
    resolveApiKey(config);
    return { ok: true, message: "API key is configured." };
  }

  private async requestAndValidate<T>(messages: PromptMessage[], schema: z.ZodType<T>): Promise<T> {
    const firstText = await this.requestText(messages);
    const first = validateProviderJson(firstText, schema);
    if (first.ok) return first.value;

    const repairText = await this.requestText([...messages, schemaRepairInstruction()]);
    const repaired = validateProviderJson(repairText, schema);
    if (repaired.ok) return repaired.value;

    throw new SchemaValidationError("OpenAI-compatible provider returned invalid JSON after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestText(messages: PromptMessage[]): Promise<string> {
    const baseUrl = this.config.baseUrl ?? "https://openrouter.ai/api/v1";
    const url = `${baseUrl.replace(/\/+$/, "")}/chat/completions`;
    let response: Response;
    try {
      response = await this.fetchFn(url, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${this.apiKey}`
        },
        body: JSON.stringify({
          model: this.model,
          messages,
          temperature: 0,
          response_format: { type: "json_object" }
        }),
        signal: AbortSignal.timeout(this.config.timeoutMs)
      });
    } catch (cause) {
      throw new LLMError(`LLM request failed.\n\nProvider: ${this.provider}\nModel: ${this.model}\nReason: network or timeout error`, {
        provider: this.provider,
        model: this.model,
        cause
      });
    }

    if (!response.ok) {
      const body = await response.text().catch(() => "");
      throw new LLMError(
        `LLM request failed.\n\nProvider: ${this.provider}\nModel: ${this.model}\nReason: HTTP ${response.status} ${body}`.trim(),
        { provider: this.provider, model: this.model }
      );
    }

    return extractTextFromResponse((await response.json()) as unknown);
  }
}
