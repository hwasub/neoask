import type { z } from "zod";
import type { ModelConfig } from "../../core/config.js";
import { ConfigError, LLMError, SchemaValidationError } from "../../utils/errors.js";
import { parseJsonStrict } from "../../utils/json.js";
import { redactText } from "../../utils/redact.js";
import { isRecord } from "../../utils/typeGuards.js";
import { parseLLMResponsePayload } from "../schema.js";
import type { LLMResponse } from "../schema.js";

export type AdapterValidationResult<T> = { ok: true; value: T } | { ok: false; error: unknown };
export type AdapterDebugEmitter = (phase: string, message: string, data?: unknown) => void;

export interface SchemaRepairRetryOptions<TInput, TOutput, TValue> {
  provider: string;
  model: string;
  initialInput: TInput;
  repairInput: TInput;
  request: (input: TInput) => Promise<TOutput>;
  validate: (output: TOutput) => AdapterValidationResult<TValue>;
  firstFailureMessage: string;
  repairFailureMessage: string;
  finalFailureMessage: string;
  debug: AdapterDebugEmitter;
  summarizeOutput?: (output: TOutput) => unknown;
}

export async function withTransientRetry<T>(
  operation: () => Promise<T>,
  options: { mapError: (error: unknown) => unknown }
): Promise<T> {
  try {
    return await operation();
  } catch (error) {
    if (isAuthError(error) || !isTransientError(error)) throw options.mapError(error);
    try {
      return await operation();
    } catch (cause) {
      throw options.mapError(cause);
    }
  }
}

export async function requestAndValidateWithRepair<TInput, TOutput, TValue>(
  options: SchemaRepairRetryOptions<TInput, TOutput, TValue>
): Promise<TValue> {
  const firstOutput = await options.request(options.initialInput);
  const first = options.validate(firstOutput);
  if (first.ok) return first.value;
  emitValidationDebug(options, options.firstFailureMessage, first.error, firstOutput);

  const repairOutput = await options.request(options.repairInput);
  const repaired = options.validate(repairOutput);
  if (repaired.ok) return repaired.value;
  emitValidationDebug(options, options.repairFailureMessage, repaired.error, repairOutput);

  throw new SchemaValidationError(options.finalFailureMessage, {
    provider: options.provider,
    model: options.model,
    cause: repaired.error
  });
}

function emitValidationDebug<TInput, TOutput, TValue>(
  options: SchemaRepairRetryOptions<TInput, TOutput, TValue>,
  message: string,
  error: unknown,
  output: TOutput
): void {
  const data: Record<string, unknown> = { error: error instanceof Error ? error.message : String(error) };
  if (options.summarizeOutput !== undefined) data.output = options.summarizeOutput(output);
  options.debug("validation", message, data);
}

export function getErrorStatus(error: unknown): number | undefined {
  if (!isRecord(error)) return undefined;
  const status = error.status ?? error.statusCode;
  return typeof status === "number" ? status : undefined;
}

export function isAuthError(error: unknown): boolean {
  const status = getErrorStatus(error);
  return status === 401 || status === 403;
}

export function isTransientError(error: unknown): boolean {
  const status = getErrorStatus(error);
  if (status !== undefined) return status === 408 || status === 409 || status === 429 || status >= 500;
  return error instanceof TypeError || (error instanceof Error && /timeout|network|temporar/i.test(error.message));
}

export function validationReason(error: unknown): string {
  const status = getErrorStatus(error);
  if (status === 401 || status === 403) return `authentication failed (HTTP ${status})`;
  if (status === 408) return "timeout";
  const message = error instanceof Error ? redactText(error.message) : redactText(String(error));
  if (/timeout/i.test(message)) return `timeout: ${message}`;
  return message.length === 0 ? "unknown provider error" : message;
}

export function normalizeLLMError(error: unknown, provider: string, model: string): LLMError {
  if (error instanceof LLMError) return error;
  const message = error instanceof Error ? redactText(error.message) : redactText(String(error));
  return new LLMError(`LLM request failed.\n\nReason: ${message}`, {
    provider,
    model,
    cause: error
  });
}

export function validationLLMError(error: unknown, provider: string, model: string): LLMError {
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

export function resolveApiKey(config: ModelConfig, env: NodeJS.ProcessEnv = process.env): string {
  const apiKey = config.apiKey ?? (config.apiKeyEnv !== null ? env[config.apiKeyEnv] : undefined);
  if (apiKey === undefined || apiKey.length === 0) {
    const source = config.apiKeyEnv ?? "configured API key";
    throw new ConfigError(
      `Model validation failed.\n\nReason: ${source} is not set.\n\nRun \`neoask model\` to configure a provider.`,
      { provider: config.provider, model: config.model }
    );
  }
  return apiKey;
}

export function validateSchemaValue<T>(value: unknown, schema: z.ZodType<T>): AdapterValidationResult<T> {
  try {
    return { ok: true, value: schema.parse(value) };
  } catch (error) {
    return { ok: false, error };
  }
}

export function validateProviderJson<T>(text: string, schema: z.ZodType<T>): AdapterValidationResult<T> {
  try {
    return validateSchemaValue(parseJsonStrict(stripJsonFence(text)), schema);
  } catch (error) {
    return { ok: false, error };
  }
}

export function validateContinuationJson(text: string): AdapterValidationResult<LLMResponse> {
  try {
    return validateContinuationValue(parseJsonStrict(stripJsonFence(text)));
  } catch (error) {
    return { ok: false, error };
  }
}

export function validateContinuationValue(value: unknown): AdapterValidationResult<LLMResponse> {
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

export function getPath(value: unknown, path: Array<string | number>): unknown {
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
