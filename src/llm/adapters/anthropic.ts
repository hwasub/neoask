import Anthropic from "@anthropic-ai/sdk";
import { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { LLMError } from "../../utils/errors.js";
import { isRecord } from "../../utils/typeGuards.js";
import {
  normalizeLLMError,
  requestAndValidateWithRepair,
  resolveApiKey,
  validateSchemaValue,
  validationLLMError,
  withTransientRetry
} from "./shared.js";
import { AnswerResponseSchema, CommandProposalSchema } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { LLMDebugLogger } from "../debug.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";
import { buildConversationMessages, buildPromptMessages, schemaRepairInstruction } from "../prompt.js";
import type { PromptMessage } from "../prompt.js";

const PROPOSE_COMMAND_TOOL = "propose_command";
const ANSWER_RESPONSE_TOOL = "answer_response";
const CONTINUE_RESPONSE_TOOL = "continue_response";

export interface AnthropicClientLike {
  messages?: {
    create(params: Record<string, unknown>): Promise<unknown>;
  };
}

export interface AnthropicAdapterOptions {
  client?: AnthropicClientLike;
  env?: NodeJS.ProcessEnv;
  debug?: LLMDebugLogger;
}

export class AnthropicAdapter implements LLMBackend {
  readonly provider = "anthropic" as const;
  readonly model: string;
  private readonly config: ModelConfig;
  private readonly client: AnthropicClientLike;
  private readonly env: NodeJS.ProcessEnv;
  private readonly debug: LLMDebugLogger | undefined;

  constructor(config: ModelConfig, options: AnthropicAdapterOptions = {}) {
    this.config = config;
    this.model = config.model;
    this.env = options.env ?? process.env;
    this.debug = options.debug;
    const apiKey = resolveApiKey(config, this.env);
    this.client =
      options.client ??
      (new Anthropic({
        apiKey,
        ...(config.baseUrl !== null ? { baseURL: config.baseUrl } : {}),
        timeout: config.timeoutMs
      }) as unknown as AnthropicClientLike);
  }

  generateCommandProposal(_input: CommandGenerationInput): Promise<CommandProposal> {
    return this.requestAndValidate(buildPromptMessages(_input), CommandProposalSchema, PROPOSE_COMMAND_TOOL);
  }

  generateAnswer(_input: CommandGenerationInput): Promise<AnswerResponse> {
    return this.requestAndValidate(buildPromptMessages(_input), AnswerResponseSchema, ANSWER_RESPONSE_TOOL);
  }

  continueConversation(_input: ConversationInput): Promise<LLMResponse> {
    return this.requestAndValidateContinuation(buildConversationMessages(_input));
  }

  async validateConfig(_config: ModelConfig): Promise<ModelValidationResult> {
    resolveApiKey(_config, this.env);
    await this.validationProbeWithTransientRetry(_config);
    return {
      ok: true,
      message: `Validated ${_config.provider} model ${_config.model}.`
    };
  }

  private async requestAndValidate<T>(messages: PromptMessage[], schema: z.ZodType<T>, toolName: string): Promise<T> {
    return requestAndValidateWithRepair({
      provider: this.provider,
      model: this.model,
      initialInput: messages,
      repairInput: [...messages, schemaRepairInstruction()],
      request: (requestMessages) => this.requestToolWithTransientRetry(requestMessages, schema, toolName),
      validate: (response) => this.validateToolResponse(response, schema, toolName),
      firstFailureMessage: "First tool output failed schema validation; retrying with repair instruction.",
      repairFailureMessage: "Repaired tool output failed schema validation.",
      finalFailureMessage: `Anthropic returned invalid ${toolName} tool output after one repair retry.`,
      debug: (phase, message, data) => this.emitDebug(phase, message, data)
    });
  }

  private async requestAndValidateContinuation(messages: PromptMessage[]): Promise<LLMResponse> {
    return requestAndValidateWithRepair({
      provider: this.provider,
      model: this.model,
      initialInput: messages,
      repairInput: [...messages, schemaRepairInstruction()],
      request: (requestMessages) => this.requestContinuationToolWithTransientRetry(requestMessages),
      validate: (response) => this.validateContinuationToolResponse(response),
      firstFailureMessage: "First continuation tool output failed schema validation; retrying with repair instruction.",
      repairFailureMessage: "Repaired continuation tool output failed schema validation.",
      finalFailureMessage: "Anthropic returned invalid continuation tool output after one repair retry.",
      debug: (phase, message, data) => this.emitDebug(phase, message, data)
    });
  }

  private validateContinuationToolResponse(response: unknown): { ok: true; value: LLMResponse } | { ok: false; error: unknown } {
    const toolInput = extractContinuationToolInput(response);
    if (!toolInput.ok) {
      this.emitDebug("response", "Continuation tool-use input was missing.", {
        error: toolInput.error instanceof Error ? toolInput.error.message : String(toolInput.error)
      });
      return toolInput;
    }
    this.emitDebug("response", "Extracted continuation tool-use input.", { kind: "tool", input: toolInput.value });
    return toolInput;
  }

  private validateToolResponse<T>(
    response: unknown,
    schema: z.ZodType<T>,
    toolName: string
  ): { ok: true; value: T } | { ok: false; error: unknown } {
    const toolInput = extractToolInput(response, toolName);
    if (!toolInput.ok) {
      this.emitDebug("response", "Tool-use input was missing.", {
        error: toolInput.error instanceof Error ? toolInput.error.message : String(toolInput.error)
      });
      return toolInput;
    }
    this.emitDebug("response", "Extracted tool-use input.", { kind: "tool", input: toolInput.value });

    return validateSchemaValue(toolInput.value, schema);
  }

  private async requestToolWithTransientRetry(messages: PromptMessage[], schema: z.ZodType<unknown>, toolName: string): Promise<unknown> {
    return withTransientRetry(() => this.requestTool(messages, schema, toolName), {
      mapError: (error) => normalizeLLMError(error, this.provider, this.model)
    });
  }

  private async requestContinuationToolWithTransientRetry(messages: PromptMessage[]): Promise<unknown> {
    return withTransientRetry(() => this.requestContinuationTool(messages), {
      mapError: (error) => normalizeLLMError(error, this.provider, this.model)
    });
  }

  private async requestTool(messages: PromptMessage[], schema: z.ZodType<unknown>, toolName: string): Promise<unknown> {
    if (this.client.messages?.create === undefined) {
      throw new LLMError("Anthropic client does not expose messages.create.", {
        provider: this.provider,
        model: this.model
      });
    }

    const prompt = toAnthropicPrompt(messages);
    const body = {
      model: this.model,
      max_tokens: 2048,
      system: prompt.system,
      messages: prompt.messages,
      tools: [buildTool(toolName, schema)],
      tool_choice: { type: "tool", name: toolName }
    };
    this.emitDebug("request", "Sending Messages API tool-use request.", { path: "messages_tool_use", body });
    const response = await this.client.messages.create(body);
    this.emitDebug("response", "Provider returned Messages API response.", response);
    return response;
  }

  private async requestContinuationTool(messages: PromptMessage[]): Promise<unknown> {
    if (this.client.messages?.create === undefined) {
      throw new LLMError("Anthropic client does not expose messages.create.", {
        provider: this.provider,
        model: this.model
      });
    }

    const prompt = toAnthropicPrompt(messages);
    const body = {
      model: this.model,
      max_tokens: 2048,
      system: prompt.system,
      messages: prompt.messages,
      tools: [buildTool(PROPOSE_COMMAND_TOOL, CommandProposalSchema), buildTool(ANSWER_RESPONSE_TOOL, AnswerResponseSchema)],
      tool_choice: { type: "auto" }
    };
    this.emitDebug("request", "Sending Messages API continuation tool-use request.", { path: "messages_continuation_tools", body });
    const response = await this.client.messages.create(body);
    this.emitDebug("response", "Provider returned Messages API response.", response);
    return response;
  }

  private async validationProbeWithTransientRetry(config: ModelConfig): Promise<void> {
    await withTransientRetry(() => this.validationProbe(config), {
      mapError: (error) => validationLLMError(error, config.provider, config.model)
    });
  }

  private async validationProbe(config: ModelConfig): Promise<void> {
    if (this.client.messages?.create === undefined) {
      throw new LLMError("Anthropic client does not expose messages.create.", {
        provider: config.provider,
        model: config.model
      });
    }

    await this.client.messages.create({
      model: config.model,
      max_tokens: 1,
      messages: [{ role: "user", content: "Reply with ok." }]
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

function buildTool(name: string, schema: z.ZodType<unknown>): Record<string, unknown> {
  return {
    name,
    description: toolDescription(name),
    input_schema: toToolInputSchema(schema),
    strict: true
  };
}

function toolDescription(name: string): string {
  if (name === ANSWER_RESPONSE_TOOL) return "Return one AnswerResponse for the user's answer-mode request.";
  if (name === CONTINUE_RESPONSE_TOOL) return "Return one CommandProposal or AnswerResponse for the current conversation turn without a kind field.";
  return "Return one CommandProposal for the user's command-mode request.";
}

function toToolInputSchema(schema: z.ZodType<unknown>): Record<string, unknown> {
  const jsonSchema = z.toJSONSchema(schema) as Record<string, unknown>;
  return {
    ...jsonSchema,
    type: "object"
  };
}

function toAnthropicPrompt(messages: PromptMessage[]): { system: string; messages: Array<{ role: "user" | "assistant"; content: string }> } {
  const system: string[] = [];
  const nonSystem: Array<{ role: "user" | "assistant"; content: string }> = [];

  for (const message of messages) {
    if (message.role === "system") {
      system.push(message.content);
    } else {
      nonSystem.push({ role: message.role, content: message.content });
    }
  }

  return { system: system.join("\n\n"), messages: nonSystem };
}

function extractToolInput(response: unknown, toolName: string): { ok: true; value: unknown } | { ok: false; error: unknown } {
  const content = getRecordValue(response, "content");
  if (!Array.isArray(content)) {
    return { ok: false, error: new Error("Anthropic response did not contain content blocks.") };
  }

  for (const block of content) {
    if (!isRecord(block)) continue;
    if (block.type === "tool_use" && block.name === toolName) {
      return { ok: true, value: block.input };
    }
  }

  return { ok: false, error: new Error(`Anthropic response did not include a ${toolName} tool_use block.`) };
}

function extractContinuationToolInput(response: unknown): { ok: true; value: LLMResponse } | { ok: false; error: unknown } {
  const content = getRecordValue(response, "content");
  if (!Array.isArray(content)) {
    return { ok: false, error: new Error("Anthropic response did not contain content blocks.") };
  }

  for (const block of content) {
    if (!isRecord(block) || block.type !== "tool_use") continue;
    if (block.name === PROPOSE_COMMAND_TOOL) {
      const parsed = CommandProposalSchema.safeParse(block.input);
      if (parsed.success) return { ok: true, value: { kind: "command", ...parsed.data } };
      return { ok: false, error: parsed.error };
    }
    if (block.name === ANSWER_RESPONSE_TOOL) {
      const parsed = AnswerResponseSchema.safeParse(block.input);
      if (parsed.success) return { ok: true, value: { kind: "answer", ...parsed.data } };
      return { ok: false, error: parsed.error };
    }
  }

  return { ok: false, error: new Error("Anthropic response did not include continuation tool_use output.") };
}

function getRecordValue(value: unknown, key: string): unknown {
  if (!isRecord(value)) return undefined;
  return value[key];
}
