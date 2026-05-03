import type { ZodType } from "zod";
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

export function parseJsonLine<T>(schema: ZodType<T>, line: string): T {
  let parsed: unknown;
  try {
    parsed = JSON.parse(line);
  } catch (cause) {
    throw new SchemaValidationError("Expected JSON line, but parsing failed.", { cause });
  }
  const result = schema.safeParse(parsed);
  if (!result.success) {
    throw new SchemaValidationError("JSON line did not match expected schema.", { cause: result.error });
  }
  return result.data;
}
