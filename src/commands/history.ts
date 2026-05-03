import { writeFile } from "node:fs/promises";
import type { Writable } from "node:stream";
import { confirm } from "@inquirer/prompts";
import { loadConfig } from "../core/config.js";
import { readHistoryEntries } from "../core/history.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export interface HistoryCommandDependencies {
  output?: Writable;
  errorOutput?: Writable;
  confirmClear?: () => Promise<boolean>;
}

export async function runHistoryCommand(action = "list", id?: string, dependencies: HistoryCommandDependencies = {}): Promise<void> {
  const output = dependencies.output ?? process.stdout;
  const errorOutput = dependencies.errorOutput ?? process.stderr;
  try {
    const config = await loadConfig();
    if (action === "clear") {
      const approved = await (dependencies.confirmClear ??
        (() =>
          confirm({
            message: "Clear neoask history?",
            default: false
          })))();
      if (!approved) {
        output.write("History clear cancelled.\n");
        return;
      }
      await writeFile(config.history.path, "", { mode: 0o600 });
      output.write("History cleared.\n");
      return;
    }

    const entries = await readHistoryEntries(config.history.path);
    if (action === "show") {
      const entry = entries.find((candidate) => candidate.id === id);
      output.write(`${entry === undefined ? "History entry not found." : JSON.stringify(entry, null, 2)}\n`);
      return;
    }

    const now = Date.now();
    for (const entry of entries.slice(-20).reverse()) {
      const when = formatRelativeTime(entry.timestamp, now);
      const shortId = entry.id.slice(0, 8);
      const prompt = truncate(entry.userPrompt, 80);
      output.write(`${when.padEnd(8)}  ${shortId}  ${entry.decision.padEnd(11)} ${entry.responseMode.padEnd(7)} ${prompt}\n`);
    }
  } catch (error) {
    errorOutput.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

export function formatRelativeTime(timestamp: string, now: number): string {
  const then = Date.parse(timestamp);
  if (Number.isNaN(then)) return "unknown";
  const deltaSeconds = Math.max(0, Math.round((now - then) / 1000));
  if (deltaSeconds < 60) return `${deltaSeconds}s ago`;
  const deltaMinutes = Math.round(deltaSeconds / 60);
  if (deltaMinutes < 60) return `${deltaMinutes}m ago`;
  const deltaHours = Math.round(deltaMinutes / 60);
  if (deltaHours < 24) return `${deltaHours}h ago`;
  const deltaDays = Math.round(deltaHours / 24);
  if (deltaDays < 30) return `${deltaDays}d ago`;
  const deltaMonths = Math.round(deltaDays / 30);
  if (deltaMonths < 12) return `${deltaMonths}mo ago`;
  return `${Math.round(deltaMonths / 12)}y ago`;
}

export function truncate(text: string, maxLength: number): string {
  return text.length <= maxLength ? text : `${text.slice(0, maxLength - 1)}…`;
}
