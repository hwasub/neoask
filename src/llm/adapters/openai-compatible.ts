import type { z } from "zod";
import { z as zod } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { LLMError, SchemaValidationError } from "../../utils/errors.js";
import { redactText } from "../../utils/redact.js";
import { AnswerResponseSchema, CommandProposalSchema, ContinuationPayloadSchema } from "../schema.js";
import type { AnswerResponse, CommandProposal, LLMResponse } from "../schema.js";
import type { LLMDebugLogger } from "../debug.js";
import type { CommandGenerationInput, ConversationInput, LLMBackend, ModelValidationResult } from "../types.js";
import { buildConversationMessages, buildPromptMessages, schemaRepairInstruction } from "../prompt.js";
import type { PromptMessage } from "../prompt.js";
import { extractTextFromResponse, resolveApiKey, validateContinuationJson, validateContinuationValue, validateProviderJson } from "./openai.js";

const PROPOSE_COMMAND_TOOL = "propose_command";
const ANSWER_RESPONSE_TOOL = "answer_response";
const CONTINUE_RESPONSE_TOOL = "continue_response";

export interface OpenAICompatibleAdapterOptions {
  fetchFn?: FetchLike;
  env?: NodeJS.ProcessEnv;
  debug?: LLMDebugLogger;
}

export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;
type ProviderOutput = { kind: "text"; text: string } | { kind: "tool"; input: unknown };

export class OpenAICompatibleAdapter implements LLMBackend {
  readonly provider = "openai-compatible" as const;
  readonly model: string;
  private readonly config: ModelConfig;
  private readonly apiKey: string;
  private readonly fetchFn: FetchLike;
  private readonly env: NodeJS.ProcessEnv;
  private readonly debug: LLMDebugLogger | undefined;

  constructor(config: ModelConfig, options: OpenAICompatibleAdapterOptions = {}) {
    this.config = config;
    this.model = config.model;
    this.env = options.env ?? process.env;
    this.apiKey = resolveApiKey(config, this.env);
    this.fetchFn = options.fetchFn ?? fetch;
    this.debug = options.debug;
  }

  async generateCommandProposal(input: CommandGenerationInput): Promise<CommandProposal> {
    return this.requestAndValidate(buildPromptMessages(input), CommandProposalSchema, PROPOSE_COMMAND_TOOL);
  }

  async generateAnswer(input: CommandGenerationInput): Promise<AnswerResponse> {
    return this.requestAndValidate(buildPromptMessages(input), AnswerResponseSchema, ANSWER_RESPONSE_TOOL);
  }

  async continueConversation(input: ConversationInput): Promise<LLMResponse> {
    return this.requestAndValidateContinuation(buildConversationMessages(input));
  }

  async validateConfig(config: ModelConfig): Promise<ModelValidationResult> {
    const apiKey = resolveApiKey(config, this.env);
    await this.validationProbeWithTransientRetry(config, apiKey);
    return { ok: true, message: `Validated ${config.provider} model ${config.model}.` };
  }

  private async requestAndValidate<T>(messages: PromptMessage[], schema: z.ZodType<T>, toolName: string): Promise<T> {
    const firstOutput = await this.requestOutputWithTransientRetry(messages, schema, toolName);
    const first = validateProviderOutput(firstOutput, schema);
    if (first.ok) return first.value;
    this.emitDebug("validation", "First provider output failed schema validation; retrying with repair instruction.", {
      error: first.error instanceof Error ? first.error.message : String(first.error),
      output: summarizeProviderOutput(firstOutput)
    });

    const repairOutput = await this.requestOutputWithTransientRetry([...messages, schemaRepairInstruction()], schema, toolName);
    const repaired = validateProviderOutput(repairOutput, schema);
    if (repaired.ok) return repaired.value;
    this.emitDebug("validation", "Repaired provider output failed schema validation.", {
      error: repaired.error instanceof Error ? repaired.error.message : String(repaired.error),
      output: summarizeProviderOutput(repairOutput)
    });

    throw new SchemaValidationError("OpenAI-compatible provider returned invalid JSON after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestAndValidateContinuation(messages: PromptMessage[]): Promise<LLMResponse> {
    const firstOutput = await this.requestOutputWithTransientRetry(messages, ContinuationPayloadSchema, CONTINUE_RESPONSE_TOOL);
    const first = validateContinuationProviderOutput(firstOutput);
    if (first.ok) return first.value;
    this.emitDebug("validation", "First continuation output failed schema validation; retrying with repair instruction.", {
      error: first.error instanceof Error ? first.error.message : String(first.error),
      output: summarizeProviderOutput(firstOutput)
    });

    const repairOutput = await this.requestOutputWithTransientRetry(
      [...messages, schemaRepairInstruction()],
      ContinuationPayloadSchema,
      CONTINUE_RESPONSE_TOOL
    );
    const repaired = validateContinuationProviderOutput(repairOutput);
    if (repaired.ok) return repaired.value;
    this.emitDebug("validation", "Repaired continuation output failed schema validation.", {
      error: repaired.error instanceof Error ? repaired.error.message : String(repaired.error),
      output: summarizeProviderOutput(repairOutput)
    });

    throw new SchemaValidationError("OpenAI-compatible provider returned invalid continuation output after one repair retry.", {
      provider: this.provider,
      model: this.model,
      cause: repaired.error
    });
  }

  private async requestOutputWithTransientRetry(messages: PromptMessage[], schema: z.ZodType<unknown>, toolName: string): Promise<ProviderOutput> {
    try {
      return await this.requestOutput(messages, schema, toolName);
    } catch (error) {
      if (isAuthError(error) || !isTransientError(error)) throw error;
      return this.requestOutput(messages, schema, toolName);
    }
  }

  private async requestOutput(messages: PromptMessage[], schema: z.ZodType<unknown>, toolName: string): Promise<ProviderOutput> {
    const baseUrl = this.config.baseUrl ?? "https://openrouter.ai/api/v1";
    const url = `${baseUrl.replace(/\/+$/, "")}/chat/completions`;
    const requestMessages =
      (this.config.capabilities.toolUse || this.config.capabilities.structuredOutput) && toolName !== CONTINUE_RESPONSE_TOOL
        ? messages
        : withJsonSchemaInstruction(messages, schema, toolName);
    const body = buildRequestBody(this.model, requestMessages, schema, toolName, this.config.capabilities);
    this.emitDebug("request", "Sending chat completion request.", {
      url,
      path: requestPath(this.config.capabilities, toolName),
      capabilities: this.config.capabilities,
      body
    });
    let response: Response;
    try {
      response = await this.fetchFn(url, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${this.apiKey}`
        },
        body: JSON.stringify(body),
        signal: AbortSignal.timeout(this.config.timeoutMs)
      });
    } catch (cause) {
      throw new LLMError("LLM request failed.\n\nReason: network or timeout error", {
        provider: this.provider,
        model: this.model,
        cause
      });
    }

    if (!response.ok) {
      const body = await response.text().catch(() => "");
      this.emitDebug("response", "Provider returned non-OK HTTP response.", {
        status: response.status,
        body
      });
      throw httpLLMError(this.provider, this.model, response.status, body);
    }

    this.emitDebug("response", "Provider returned HTTP response.", {
      status: response.status,
      contentType: response.headers.get("content-type") ?? ""
    });

    if (this.config.capabilities.streaming && isEventStream(response)) {
      const output = await readStreamingOutput(response, this.config.capabilities.toolUse && toolName !== CONTINUE_RESPONSE_TOOL);
      this.emitDebug("response", "Assembled streaming provider output.", summarizeProviderOutput(output));
      return output;
    }

    const responseJson = (await response.json()) as unknown;
    this.emitDebug("response", "Parsed JSON provider response envelope.", responseJson);
    if (this.config.capabilities.toolUse && toolName !== CONTINUE_RESPONSE_TOOL) {
      const toolInput = extractToolInput(responseJson, toolName);
      if (toolInput.ok) {
        const output = { kind: "tool", input: toolInput.value } as const;
        this.emitDebug("response", "Extracted tool-call arguments.", summarizeProviderOutput(output));
        return output;
      }
      this.emitDebug("response", "Tool-call arguments were missing.", {
        error: toolInput.error instanceof Error ? toolInput.error.message : String(toolInput.error)
      });
      return { kind: "text", text: "" };
    }

    const output = { kind: "text", text: extractTextFromResponse(responseJson) } as const;
    this.emitDebug("response", "Extracted text content from response envelope.", summarizeProviderOutput(output));
    return output;
  }

  private async validationProbeWithTransientRetry(config: ModelConfig, apiKey: string): Promise<void> {
    try {
      await this.validationProbe(config, apiKey);
    } catch (error) {
      if (isAuthError(error) || !isTransientError(error)) throw validationLLMError(error, config.provider, config.model);
      try {
        await this.validationProbe(config, apiKey);
      } catch (cause) {
        throw validationLLMError(cause, config.provider, config.model);
      }
    }
  }

  private async validationProbe(config: ModelConfig, apiKey: string): Promise<void> {
    const baseUrl = config.baseUrl ?? "https://openrouter.ai/api/v1";
    const url = `${baseUrl.replace(/\/+$/, "")}/chat/completions`;
    let response: Response;
    try {
      response = await this.fetchFn(url, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${apiKey}`
        },
        body: JSON.stringify({
          model: config.model,
          messages: [{ role: "user", content: "Reply with ok." }],
          max_tokens: 1
        }),
        signal: AbortSignal.timeout(config.timeoutMs)
      });
    } catch (cause) {
      throw validationLLMError(cause, config.provider, config.model);
    }

    if (!response.ok) {
      const body = await response.text().catch(() => "");
      throw httpLLMError(config.provider, config.model, response.status, body);
    }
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

function buildRequestBody(
  model: string,
  messages: PromptMessage[],
  schema: z.ZodType<unknown>,
  toolName: string,
  capabilities: ModelConfig["capabilities"]
): Record<string, unknown> {
  const body: Record<string, unknown> = {
    model,
    messages,
    temperature: 0
  };

  if (capabilities.streaming) body.stream = true;

  if (toolName === CONTINUE_RESPONSE_TOOL) {
    body.response_format = { type: "json_object" };
    return body;
  }

  if (capabilities.toolUse) {
    body.tools = [buildTool(toolName, schema)];
    body.tool_choice = { type: "function", function: { name: toolName } };
    return body;
  }

  if (capabilities.structuredOutput) {
    body.response_format = {
      type: "json_schema",
      json_schema: {
        name: toolName,
        strict: true,
        schema: toJsonSchema(schema)
      }
    };
    return body;
  }

  body.response_format = { type: "json_object" };
  return body;
}

function withJsonSchemaInstruction(messages: PromptMessage[], schema: z.ZodType<unknown>, toolName: string): PromptMessage[] {
  return [
    ...messages,
    {
      role: "user",
      content: [
        `Return only one valid JSON object for ${toolName}.`,
        "Do not include markdown fences, prose, code blocks, or comments.",
        "The JSON object must validate against this JSON Schema:",
        JSON.stringify(toJsonSchema(schema))
      ].join("\n")
    }
  ];
}

function buildTool(name: string, schema: z.ZodType<unknown>): Record<string, unknown> {
  return {
    type: "function",
    function: {
      name,
      description: toolDescription(name),
      parameters: toJsonSchema(schema),
      strict: true
    }
  };
}

function toolDescription(name: string): string {
  if (name === ANSWER_RESPONSE_TOOL) return "Return one AnswerResponse for the user's answer-mode request.";
  if (name === CONTINUE_RESPONSE_TOOL) return "Return one CommandProposal or AnswerResponse for the current conversation turn without a kind field.";
  return "Return one CommandProposal for the user's command-mode request.";
}

function toJsonSchema(schema: z.ZodType<unknown>): Record<string, unknown> {
  return zod.toJSONSchema(schema) as Record<string, unknown>;
}

function validateProviderOutput<T>(output: ProviderOutput, schema: z.ZodType<T>): { ok: true; value: T } | { ok: false; error: unknown } {
  if (output.kind === "tool") {
    const parsed = schema.safeParse(output.input);
    if (parsed.success) return { ok: true, value: parsed.data };
    return { ok: false, error: parsed.error };
  }
  return validateProviderJson(output.text, schema);
}

function validateContinuationProviderOutput(output: ProviderOutput): { ok: true; value: LLMResponse } | { ok: false; error: unknown } {
  if (output.kind === "tool") return validateContinuationValue(output.input);
  return validateContinuationJson(output.text);
}

function summarizeProviderOutput(output: ProviderOutput): unknown {
  if (output.kind === "tool") return output;
  return {
    kind: output.kind,
    text: output.text
  };
}

function requestPath(capabilities: ModelConfig["capabilities"], toolName: string): string {
  if (toolName === CONTINUE_RESPONSE_TOOL) return capabilities.streaming ? "json_object_streaming" : "json_object";
  if (capabilities.toolUse) return capabilities.streaming ? "tool_use_streaming" : "tool_use";
  if (capabilities.structuredOutput) return capabilities.streaming ? "json_schema_streaming" : "json_schema";
  return capabilities.streaming ? "json_object_streaming" : "json_object";
}

function extractToolInput(response: unknown, toolName: string): { ok: true; value: unknown } | { ok: false; error: unknown } {
  const toolCalls = getPath(response, ["choices", 0, "message", "tool_calls"]);
  if (!Array.isArray(toolCalls)) return { ok: false, error: new Error("OpenAI-compatible response did not include tool_calls.") };

  for (const toolCall of toolCalls) {
    if (!isRecord(toolCall)) continue;
    const functionCall = toolCall.function;
    if (!isRecord(functionCall) || functionCall.name !== toolName) continue;
    return parseToolArguments(functionCall.arguments);
  }

  return { ok: false, error: new Error(`OpenAI-compatible response did not include ${toolName} tool arguments.`) };
}

function parseToolArguments(value: unknown): { ok: true; value: unknown } | { ok: false; error: unknown } {
  if (typeof value !== "string") return { ok: true, value };
  try {
    return { ok: true, value: JSON.parse(value) as unknown };
  } catch (error) {
    return { ok: false, error };
  }
}

async function readStreamingOutput(response: Response, toolUse: boolean): Promise<ProviderOutput> {
  const reader = response.body?.getReader();
  if (reader === undefined) return { kind: "text", text: "" };

  const decoder = new TextDecoder();
  let buffer = "";
  let text = "";
  let toolArguments = "";

  const processEvent = (rawEvent: string): void => {
    for (const line of rawEvent.split(/\r?\n/)) {
      if (!line.startsWith("data:")) continue;
      const data = line.slice(5).trim();
      if (data.length === 0 || data === "[DONE]") continue;
      const parsed = JSON.parse(data) as unknown;
      text += collectStringDeltas(parsed, ["choices", 0, "delta", "content"]);
      toolArguments += collectStringDeltas(parsed, ["choices", 0, "delta", "tool_calls", 0, "function", "arguments"]);
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const events = buffer.split(/\r?\n\r?\n/);
    buffer = events.pop() ?? "";
    for (const event of events) processEvent(event);
  }

  buffer += decoder.decode();
  if (buffer.trim().length > 0) processEvent(buffer);

  if (!toolUse) return { kind: "text", text };

  const parsed = parseToolArguments(toolArguments);
  if (parsed.ok) return { kind: "tool", input: parsed.value };
  return { kind: "tool", input: toolArguments };
}

function collectStringDeltas(value: unknown, path: Array<string | number>): string {
  const found = getPath(value, path);
  return typeof found === "string" ? found : "";
}

function isEventStream(response: Response): boolean {
  const headers = response.headers as Headers | undefined;
  const contentType = typeof headers?.get === "function" ? headers.get("content-type") ?? "" : "";
  return contentType.toLowerCase().includes("text/event-stream") && response.body !== null;
}

function httpLLMError(provider: string, model: string, status: number, body: string): LLMError {
  const reason =
    status === 401 || status === 403
      ? `authentication failed (HTTP ${status})`
      : status === 408
        ? `timeout (HTTP ${status})`
        : `HTTP ${status} ${body}`.trim();
  return Object.assign(
    new LLMError(`LLM request failed.\n\nReason: ${reason}`, {
      provider,
      model
    }),
    { status }
  );
}

function validationLLMError(error: unknown, provider: string, model: string): LLMError {
  if (error instanceof LLMError && error.message.startsWith("Model validation failed.")) return error;
  return new LLMError(
    [
      "Model validation failed.",
      "",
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
  if (!isRecord(error)) return undefined;
  const status = error.status ?? error.statusCode;
  return typeof status === "number" ? status : undefined;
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

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}
