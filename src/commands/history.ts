import { writeFile } from "node:fs/promises";
import { loadConfig } from "../core/config.js";
import { readHistoryEntries } from "../core/history.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export async function runHistoryCommand(action = "list", id?: string): Promise<void> {
  try {
    const config = await loadConfig();
    if (action === "clear") {
      await writeFile(config.history.path, "", { mode: 0o600 });
      process.stdout.write("History cleared.\n");
      return;
    }

    const entries = await readHistoryEntries(config.history.path);
    if (action === "show") {
      const entry = entries.find((candidate) => candidate.id === id);
      process.stdout.write(`${entry === undefined ? "History entry not found." : JSON.stringify(entry, null, 2)}\n`);
      return;
    }

    for (const entry of entries.slice(-20).reverse()) {
      process.stdout.write(`${entry.timestamp} ${entry.decision} ${entry.responseMode} ${entry.userPrompt}\n`);
    }
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
