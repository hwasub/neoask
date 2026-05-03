import { SchemaValidationError } from "./errors.js";

export function parseJsonStrict(text: string): unknown {
  try {
    return JSON.parse(text) as unknown;
  } catch (cause) {
    throw new SchemaValidationError("Expected strict JSON output, but parsing failed.", { cause });
  }
}

export function stringifyJsonLine(value: unknown): string {
  return `${JSON.stringify(value)}\n`;
}

export function parseJsonLine<T>(line: string): T {
  return JSON.parse(line) as T;
}
