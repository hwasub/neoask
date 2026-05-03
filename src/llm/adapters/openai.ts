import OpenAI from "openai";
import type { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { ConfigError, LLMError, SchemaValidationError } from "../../utils/errors.js";
import { parseJsonStrict } from "../../utils/json.js";
import { redactText } from "../../utils/redact.js";
import { AnswerResponseSchema, CommandProposalSchema, LLMResponseSchema } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";
import { buildConversationMessages, buildPromptMessages, schemaRepairInstruction } from "../prompt.js";
import type { PromptMessage } from "../prompt.js";

export interface OpenAIClientLike {
  responses?: {
    create(params: Record<string, unknown>): Promise<unknown>;
    parse?(params: Record<string, unknown>): Promise<unknown>;
  };
  chat?: {
    completions?: {
      create(params: Record<string, unknown>): Promise<unknown>;
    };
  };
}

export interface OpenAIAdapterOptions {
  client?: OpenAIClientLike;
  env?: NodeJS.ProcessEnv;
}

export class OpenAIAdapter implements LLMBackend {
  readonly provider = "openai" as const;
  readonly model: string;
  private readonly config: ModelConfig;
  private readonly client: OpenAIClientLike;

  constructor(config: ModelConfig, options: OpenAIAdapterOptions = {}) {
    this.config = config;
    this.model = config.model;
    const apiKey = resolveApiKey(config, options.env);
    this.client =
      options.client ??
      (new OpenAI({
        apiKey,
        ...(config.baseUrl !== null ? { baseURL: config.baseUrl } : {}),
        timeout: config.timeoutMs
      }) as unknown as OpenAIClientLike);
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
    const firstText = await this.requestTextWithTransientRetry(messages);
    const first = validateProviderJson(firstText, schema);
    if (first.ok) return first.value;

    const repairText = await this.requestTextWithTransientRetry([...messages, schemaRepairInstruction()]);
    const repaired = validateProviderJson(repairText, schema);
    if (repaired.ok) return repaired.value;

    throw new SchemaValidationError("OpenAI returned invalid structured output after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestTextWithTransientRetry(messages: PromptMessage[]): Promise<string> {
    try {
      return await this.requestText(messages);
    } catch (error) {
      if (isAuthError(error) || !isTransientError(error)) throw normalizeLLMError(error, this.provider, this.model);
      try {
        return await this.requestText(messages);
      } catch (cause) {
        throw normalizeLLMError(cause, this.provider, this.model);
      }
    }
  }

  private async requestText(messages: PromptMessage[]): Promise<string> {
    const input = messages.map((message) => ({
      role: message.role,
      content: message.content
    }));

    if (this.client.responses?.create !== undefined) {
      const response = await this.client.responses.create({
        model: this.model,
        input,
        text: { format: { type: "json_object" } },
        temperature: 0
      });
      return extractTextFromResponse(response);
    }

    if (this.client.chat?.completions?.create !== undefined) {
      const response = await this.client.chat.completions.create({
        model: this.model,
        messages: input,
        response_format: { type: "json_object" },
        temperature: 0
      });
      return extractTextFromResponse(response);
    }

    throw new LLMError("OpenAI client does not expose a supported request method.", {
      provider: this.provider,
      model: this.model
    });
  }
}

export function resolveApiKey(config: ModelConfig, env: NodeJS.ProcessEnv = process.env): string {
  const apiKey = config.apiKey ?? (config.apiKeyEnv !== null ? env[config.apiKeyEnv] : undefined);
  if (apiKey === undefined || apiKey.length === 0) {
    const source = config.apiKeyEnv ?? "configured API key";
    throw new ConfigError(
      `Model validation failed.\n\nProvider: ${config.provider}\nModel: ${config.model}\nReason: ${source} is not set.\n\nRun \`neoask model\` to configure a provider.`,
      { provider: config.provider, model: config.model }
    );
  }
  return apiKey;
}

export function validateProviderJson<T>(
  text: string,
  schema: z.ZodType<T>
): { ok: true; value: T } | { ok: false; error: unknown } {
  try {
    return { ok: true, value: schema.parse(parseJsonStrict(stripJsonFence(text))) };
  } catch (error) {
    return { ok: false, error };
  }
}

export function extractTextFromResponse(response: unknown): string {
  if (typeof response === "string") return response;
  if (typeof response !== "object" || response === null) return JSON.stringify(response);

  if ("output_parsed" in response) return JSON.stringify(response.output_parsed);
  if ("output_text" in response && typeof response.output_text === "string") return response.output_text;

  const choiceContent = getPath(response, ["choices", 0, "message", "content"]);
  if (typeof choiceContent === "string") return choiceContent;

  const parsed = getPath(response, ["choices", 0, "message", "parsed"]);
  if (parsed !== undefined) return JSON.stringify(parsed);

  const outputContent = getPath(response, ["output", 0, "content", 0, "text"]);
  if (typeof outputContent === "string") return outputContent;

  return JSON.stringify(response);
}

function getPath(value: unknown, path: Array<string | number>): unknown {
  let current = value;
  for (const segment of path) {
    if (typeof current !== "object" || current === null) return undefined;
    if (typeof segment === "number") {
      if (!Array.isArray(current)) return undefined;
      current = current[segment];
    } else {
      current = (current as Record<string, unknown>)[segment];
    }
  }
  return current;
}

function stripJsonFence(text: string): string {
  const trimmed = text.trim();
  const match = /^```(?:json)?\s*([\s\S]*?)\s*```$/i.exec(trimmed);
  return match?.[1] ?? trimmed;
}

function normalizeLLMError(error: unknown, provider: string, model: string): LLMError {
  if (error instanceof LLMError) return error;
  const message = error instanceof Error ? redactText(error.message) : redactText(String(error));
  return new LLMError(`LLM request failed.\n\nProvider: ${provider}\nModel: ${model}\nReason: ${message}`, {
    provider,
    model,
    cause: error
  });
}

function isAuthError(error: unknown): boolean {
  const status = getErrorStatus(error);
  return status === 401 || status === 403;
}

function isTransientError(error: unknown): boolean {
  const status = getErrorStatus(error);
  if (status !== undefined) return status === 408 || status === 409 || status === 429 || status >= 500;
  return error instanceof TypeError || (error instanceof Error && /timeout|network|temporar/i.test(error.message));
}

function getErrorStatus(error: unknown): number | undefined {
  if (typeof error !== "object" || error === null) return undefined;
  const status = (error as { status?: unknown; statusCode?: unknown }).status ?? (error as { statusCode?: unknown }).statusCode;
  return typeof status === "number" ? status : undefined;
}
