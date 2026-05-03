import OpenAI from "openai";
import { z as zod } from "zod";
import type { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { ConfigError, LLMError, SchemaValidationError } from "../../utils/errors.js";
import { parseJsonStrict } from "../../utils/json.js";
import { redactText } from "../../utils/redact.js";
import { AnswerResponseSchema, CommandProposalSchema, ContinuationPayloadSchema, parseLLMResponsePayload } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { LLMDebugLogger } from "../debug.js";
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
  debug?: LLMDebugLogger;
}

export class OpenAIAdapter implements LLMBackend {
  readonly provider = "openai" as const;
  readonly model: string;
  private readonly config: ModelConfig;
  private readonly client: OpenAIClientLike;
  private readonly env: NodeJS.ProcessEnv;
  private readonly debug: LLMDebugLogger | undefined;

  constructor(config: ModelConfig, options: OpenAIAdapterOptions = {}) {
    this.config = config;
    this.model = config.model;
    this.env = options.env ?? process.env;
    this.debug = options.debug;
    const apiKey = resolveApiKey(config, this.env);
    this.client =
      options.client ??
      (new OpenAI({
        apiKey,
        ...(config.baseUrl !== null ? { baseURL: config.baseUrl } : {}),
        timeout: config.timeoutMs
      }) as unknown as OpenAIClientLike);
  }

  async generateCommandProposal(input: CommandGenerationInput): Promise<CommandProposal> {
    return this.requestAndValidate(buildPromptMessages(input), CommandProposalSchema, "command_proposal");
  }

  async generateAnswer(input: CommandGenerationInput): Promise<AnswerResponse> {
    return this.requestAndValidate(buildPromptMessages(input), AnswerResponseSchema, "answer_response");
  }

  async continueConversation(input: ConversationInput): Promise<LLMResponse> {
    return this.requestAndValidateContinuation(buildConversationMessages(input));
  }

  async validateConfig(config: ModelConfig): Promise<ModelValidationResult> {
    resolveApiKey(config, this.env);
    await this.validationProbeWithTransientRetry(config);
    return { ok: true, message: `Validated ${config.provider} model ${config.model}.` };
  }

  private async requestAndValidate<T>(messages: PromptMessage[], schema: z.ZodType<T>, schemaName: string): Promise<T> {
    const firstText = await this.requestTextWithTransientRetry(messages, schema, schemaName);
    const first = validateProviderJson(firstText, schema);
    if (first.ok) return first.value;
    this.emitDebug("validation", "First provider output failed schema validation; retrying with repair instruction.", {
      error: first.error instanceof Error ? first.error.message : String(first.error),
      output: { kind: "text", text: firstText }
    });

    const repairText = await this.requestTextWithTransientRetry([...messages, schemaRepairInstruction()], schema, schemaName);
    const repaired = validateProviderJson(repairText, schema);
    if (repaired.ok) return repaired.value;
    this.emitDebug("validation", "Repaired provider output failed schema validation.", {
      error: repaired.error instanceof Error ? repaired.error.message : String(repaired.error),
      output: { kind: "text", text: repairText }
    });

    throw new SchemaValidationError("OpenAI returned invalid structured output after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestAndValidateContinuation(messages: PromptMessage[]): Promise<LLMResponse> {
    const firstText = await this.requestTextWithTransientRetry(messages, ContinuationPayloadSchema, "continue_response");
    const first = validateContinuationJson(firstText);
    if (first.ok) return first.value;
    this.emitDebug("validation", "First continuation output failed schema validation; retrying with repair instruction.", {
      error: first.error instanceof Error ? first.error.message : String(first.error),
      output: { kind: "text", text: firstText }
    });

    const repairText = await this.requestTextWithTransientRetry(
      [...messages, schemaRepairInstruction()],
      ContinuationPayloadSchema,
      "continue_response"
    );
    const repaired = validateContinuationJson(repairText);
    if (repaired.ok) return repaired.value;
    this.emitDebug("validation", "Repaired continuation output failed schema validation.", {
      error: repaired.error instanceof Error ? repaired.error.message : String(repaired.error),
      output: { kind: "text", text: repairText }
    });

    throw new SchemaValidationError("OpenAI returned invalid continuation output after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestTextWithTransientRetry(messages: PromptMessage[], schema: z.ZodType<unknown>, schemaName: string): Promise<string> {
    try {
      return await this.requestText(messages, schema, schemaName);
    } catch (error) {
      if (isAuthError(error) || !isTransientError(error)) throw normalizeLLMError(error, this.provider, this.model);
      try {
        return await this.requestText(messages, schema, schemaName);
      } catch (cause) {
        throw normalizeLLMError(cause, this.provider, this.model);
      }
    }
  }

  private async requestText(messages: PromptMessage[], schema: z.ZodType<unknown>, schemaName: string): Promise<string> {
    const input = messages.map((message) => ({
      role: message.role,
      content: message.content
    }));

    if (this.client.responses?.parse !== undefined && this.config.capabilities.structuredOutput) {
      const body = {
        model: this.model,
        input,
        text: { format: jsonSchemaFormat(schemaName, schema) },
        temperature: 0
      };
      this.emitDebug("request", "Sending Responses API structured parse request.", { path: "responses_parse", body });
      const response = await this.client.responses.parse(body);
      this.emitDebug("response", "Provider returned Responses API parsed response.", response);
      const text = extractTextFromResponse(response);
      this.emitDebug("response", "Extracted parsed content from response envelope.", { kind: "text", text });
      return text;
    }

    if (this.client.responses?.create !== undefined) {
      const body = {
        model: this.model,
        input,
        text: { format: this.config.capabilities.structuredOutput ? jsonSchemaFormat(schemaName, schema) : { type: "json_object" } },
        temperature: 0
      };
      this.emitDebug("request", "Sending Responses API request.", { path: "responses", body });
      const response = await this.client.responses.create(body);
      this.emitDebug("response", "Provider returned Responses API response.", response);
      const text = extractTextFromResponse(response);
      this.emitDebug("response", "Extracted text content from response envelope.", { kind: "text", text });
      return text;
    }

    if (this.client.chat?.completions?.create !== undefined) {
      const body = {
        model: this.model,
        messages: input,
        response_format: this.config.capabilities.structuredOutput ? chatJsonSchemaFormat(schemaName, schema) : { type: "json_object" },
        temperature: 0
      };
      this.emitDebug("request", "Sending chat completions request.", { path: "chat_completions", body });
      const response = await this.client.chat.completions.create(body);
      this.emitDebug("response", "Provider returned chat completions response.", response);
      const text = extractTextFromResponse(response);
      this.emitDebug("response", "Extracted text content from response envelope.", { kind: "text", text });
      return text;
    }

    throw new LLMError("OpenAI client does not expose a supported request method.", {
      provider: this.provider,
      model: this.model
    });
  }

  private async validationProbeWithTransientRetry(config: ModelConfig): Promise<void> {
    try {
      await this.validationProbe(config);
    } catch (error) {
      if (isAuthError(error) || !isTransientError(error)) throw validationLLMError(error, config.provider, config.model);
      try {
        await this.validationProbe(config);
      } catch (cause) {
        throw validationLLMError(cause, config.provider, config.model);
      }
    }
  }

  private async validationProbe(config: ModelConfig): Promise<void> {
    if (this.client.responses?.create !== undefined) {
      await this.client.responses.create({
        model: config.model,
        input: [{ role: "user", content: "Reply with ok." }],
        max_output_tokens: 1
      });
      return;
    }

    if (this.client.chat?.completions?.create !== undefined) {
      await this.client.chat.completions.create({
        model: config.model,
        messages: [{ role: "user", content: "Reply with ok." }],
        max_tokens: 1
      });
      return;
    }

    throw new LLMError("OpenAI client does not expose a supported validation method.", {
      provider: config.provider,
      model: config.model
    });
  }

  private emitDebug(phase: string, message: string, data?: unknown): void {
    this.debug?.({
      provider: this.provider,
      model: this.model,
      phase,
      message,
      data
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

export function validateContinuationJson(text: string): { ok: true; value: LLMResponse } | { ok: false; error: unknown } {
  try {
    return validateContinuationValue(parseJsonStrict(stripJsonFence(text)));
  } catch (error) {
    return { ok: false, error };
  }
}

export function validateContinuationValue(value: unknown): { ok: true; value: LLMResponse } | { ok: false; error: unknown } {
  try {
    return { ok: true, value: parseLLMResponsePayload(value) };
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

function jsonSchemaFormat(name: string, schema: z.ZodType<unknown>): Record<string, unknown> {
  return {
    type: "json_schema",
    name,
    schema: toJsonSchema(schema),
    strict: true
  };
}

function chatJsonSchemaFormat(name: string, schema: z.ZodType<unknown>): Record<string, unknown> {
  return {
    type: "json_schema",
    json_schema: {
      name,
      strict: true,
      schema: toJsonSchema(schema)
    }
  };
}

function toJsonSchema(schema: z.ZodType<unknown>): Record<string, unknown> {
  return zod.toJSONSchema(schema) as Record<string, unknown>;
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

function validationLLMError(error: unknown, provider: string, model: string): LLMError {
  if (error instanceof LLMError && error.message.startsWith("Model validation failed.")) return error;
  return new LLMError(
    [
      "Model validation failed.",
      "",
      `Provider: ${provider}`,
      `Model: ${model}`,
      `Reason: ${validationReason(error)}`,
      "",
      "Run `neoask model` to configure a provider."
    ].join("\n"),
    { provider, model, cause: error }
  );
}

function validationReason(error: unknown): string {
  const status = getErrorStatus(error);
  if (status === 401 || status === 403) return `authentication failed (HTTP ${status})`;
  if (status === 408) return "timeout";
  const message = error instanceof Error ? redactText(error.message) : redactText(String(error));
  if (/timeout/i.test(message)) return `timeout: ${message}`;
  return message.length === 0 ? "unknown provider error" : message;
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
