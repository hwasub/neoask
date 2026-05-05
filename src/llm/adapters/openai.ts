import OpenAI from "openai";
import { z as zod } from "zod";
import type { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { LLMError } from "../../utils/errors.js";
import {
  extractTextFromResponse,
  normalizeLLMError,
  requestAndValidateWithRepair,
  resolveApiKey,
  validateContinuationJson,
  validationLLMError,
  validateProviderJson,
  withTransientRetry
} from "./shared.js";

import { AnswerResponseSchema, CommandProposalSchema, ContinuationPayloadSchema } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { LLMDebugLogger } from "../debug.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";
import { buildConversationMessages, buildPromptMessages, schemaRepairInstruction } from "../prompt.js";
import type { PromptMessage } from "../prompt.js";

export {
  extractTextFromResponse,
  resolveApiKey,
  validateContinuationJson,
  validateContinuationValue,
  validateProviderJson
} from "./shared.js";

const CONTINUE_RESPONSE_SCHEMA = "continue_response";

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
    return requestAndValidateWithRepair({
      provider: this.provider,
      model: this.model,
      initialInput: messages,
      repairInput: [...messages, schemaRepairInstruction()],
      request: (requestMessages) => this.requestTextWithTransientRetry(requestMessages, schema, schemaName),
      validate: (text) => validateProviderJson(text, schema),
      firstFailureMessage: "First provider output failed schema validation; retrying with repair instruction.",
      repairFailureMessage: "Repaired provider output failed schema validation.",
      finalFailureMessage: "OpenAI returned invalid structured output after one repair retry.",
      debug: (phase, message, data) => this.emitDebug(phase, message, data),
      summarizeOutput: (text) => ({ kind: "text", text })
    });
  }

  private async requestAndValidateContinuation(messages: PromptMessage[]): Promise<LLMResponse> {
    return requestAndValidateWithRepair({
      provider: this.provider,
      model: this.model,
      initialInput: messages,
      repairInput: [...messages, schemaRepairInstruction()],
      request: (requestMessages) => this.requestTextWithTransientRetry(requestMessages, ContinuationPayloadSchema, CONTINUE_RESPONSE_SCHEMA),
      validate: validateContinuationJson,
      firstFailureMessage: "First continuation output failed schema validation; retrying with repair instruction.",
      repairFailureMessage: "Repaired continuation output failed schema validation.",
      finalFailureMessage: "OpenAI returned invalid continuation output after one repair retry.",
      debug: (phase, message, data) => this.emitDebug(phase, message, data),
      summarizeOutput: (text) => ({ kind: "text", text })
    });
  }

  private async requestTextWithTransientRetry(messages: PromptMessage[], schema: z.ZodType<unknown>, schemaName: string): Promise<string> {
    return withTransientRetry(() => this.requestText(messages, schema, schemaName), {
      mapError: (error) => normalizeLLMError(error, this.provider, this.model)
    });
  }

  private async requestText(messages: PromptMessage[], schema: z.ZodType<unknown>, schemaName: string): Promise<string> {
    const input = messages.map((message) => ({
      role: message.role,
      content: message.content
    }));
    const useStructuredOutput = this.config.capabilities.structuredOutput && schemaName !== CONTINUE_RESPONSE_SCHEMA;

    if (this.client.responses?.parse !== undefined && useStructuredOutput) {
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
        text: { format: useStructuredOutput ? jsonSchemaFormat(schemaName, schema) : { type: "json_object" } },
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
        response_format: useStructuredOutput ? chatJsonSchemaFormat(schemaName, schema) : { type: "json_object" },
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
    await withTransientRetry(() => this.validationProbe(config), {
      mapError: (error) => validationLLMError(error, config.provider, config.model)
    });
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
