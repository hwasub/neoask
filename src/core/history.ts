import { appendFile, chmod, mkdir, readFile } from "node:fs/promises";
import path from "node:path";
import { z } from "zod";
import { CommandProposalSchema, AnswerResponseSchema } from "../llm/schema.js";
import { SafetyCheckResultSchema } from "../safety/types.js";
import { redactUnknown } from "../utils/redact.js";
import { parseJsonLine, stringifyJsonLine } from "../utils/json.js";
import { ExecutionResultSchema } from "./executor.js";

const HistoryCommandProposalSchema = z.preprocess((value) => {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return value;
  const { preflightCommands: _preflightCommands, ...rest } = value as Record<string, unknown>;
  return rest;
}, CommandProposalSchema);

export const HistoryDecisionSchema = z.enum([
  "ran",
  "edited",
  "followed_up",
  "cancelled",
  "blocked",
  "answered"
]);

export const HistoryEntrySchema = z
  .object({
    id: z.string().min(1),
    timestamp: z.string().min(1),
    cwd: z.string().min(1),
    os: z.enum(["darwin", "linux", "windows", "unknown"]),
    shell: z.enum(["bash", "zsh", "fish", "powershell", "cmd", "unknown"]),
    userPrompt: z.string(),
    responseMode: z.enum(["command", "answer"]),
    proposal: HistoryCommandProposalSchema.optional(),
    answer: AnswerResponseSchema.optional(),
    safety: SafetyCheckResultSchema.optional(),
    decision: HistoryDecisionSchema,
    execution: ExecutionResultSchema.optional(),
    provider: z.enum(["openai", "anthropic", "openai-compatible"]),
    model: z.string().min(1),
    stdinPreview: z
      .object({
        bytes: z.number().int().nonnegative(),
        truncated: z.boolean(),
        contentPreview: z.string()
      })
      .strict()
      .optional()
  })
  .strict();

export type HistoryDecision = z.infer<typeof HistoryDecisionSchema>;
export type HistoryEntry = z.infer<typeof HistoryEntrySchema>;

export async function appendHistoryEntry(filePath: string, entry: HistoryEntry): Promise<void> {
  const redacted = redactUnknown(entry);
  const parsed = HistoryEntrySchema.parse(redacted);
  await mkdir(path.dirname(filePath), { recursive: true });
  await appendFile(filePath, stringifyJsonLine(parsed), { mode: 0o600 });
  await chmod(filePath, 0o600).catch(() => undefined);
}

export async function readHistoryEntries(filePath: string): Promise<HistoryEntry[]> {
  let text = "";
  try {
    text = await readFile(filePath, "utf8");
  } catch (error) {
    if (typeof error === "object" && error !== null && "code" in error && error.code === "ENOENT") return [];
    throw error;
  }

  return text
    .split("\n")
    .filter((line) => line.trim().length > 0)
    .map((line) => HistoryEntrySchema.parse(parseJsonLine<unknown>(line)));
}

export function createHistoryId(now = new Date()): string {
  return `${now.toISOString()}-${crypto.randomUUID()}`;
}
