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

    for (const entry of entries.slice(-20).reverse()) {
      output.write(`${entry.timestamp} ${entry.id} ${entry.decision} ${entry.responseMode} ${entry.userPrompt}\n`);
    }
  } catch (error) {
    errorOutput.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
