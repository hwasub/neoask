import { redactText, truncateUtf8 } from "../utils/redact.js";

export interface LLMDebugEvent {
  provider: string;
  model: string;
  phase: string;
  message: string;
  data?: unknown;
}

export type LLMDebugLogger = (event: LLMDebugEvent) => void;

export function formatLLMDebugEvent(event: LLMDebugEvent): string {
  const lines = [`[neoask:llm] ${event.provider}/${event.model} ${event.phase}: ${event.message}`];
  if (event.data !== undefined) {
    lines.push(truncateUtf8(redactText(stringifyDebugData(event.data)), 12000));
  }
  return lines.join("\n");
}

function stringifyDebugData(data: unknown): string {
  const seen = new WeakSet<object>();
  try {
    return JSON.stringify(
      data,
      (_key, value: unknown) => {
        if (typeof value === "bigint") return value.toString();
        if (typeof value === "object" && value !== null) {
          if (seen.has(value)) return "[Circular]";
          seen.add(value);
        }
        return value;
      },
      2
    );
  } catch (error) {
    return error instanceof Error ? `[Unserializable debug data: ${error.message}]` : "[Unserializable debug data]";
  }
}
