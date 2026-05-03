import { LLMError } from "../../utils/errors.js";
import { redactText } from "../../utils/redact.js";
import { isRecord } from "../../utils/typeGuards.js";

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
