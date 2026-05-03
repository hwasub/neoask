import { rm } from "node:fs/promises";
import { loadConfig, type NeoaskConfig } from "../core/config.js";
import { getNeoaskPaths } from "../core/paths.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export async function runConfigCommand(action = "show"): Promise<void> {
  const paths = getNeoaskPaths();
  try {
    if (action === "path") {
      process.stdout.write(`${paths.configFile}\n`);
      return;
    }
    if (action === "reset") {
      await rm(paths.configFile, { force: true });
      process.stdout.write(`Removed ${paths.configFile}\n`);
      return;
    }
    if (action === "edit") {
      process.stdout.write(`Edit ${paths.configFile} with your preferred editor.\n`);
      return;
    }
    process.stdout.write(`${redactText(JSON.stringify(redactConfigForDisplay(await loadConfig()), null, 2))}\n`);
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

export function redactConfigForDisplay(config: NeoaskConfig): NeoaskConfig {
  return {
    ...config,
    llm: {
      ...config.llm,
      apiKey: config.llm.apiKey === null ? null : "[REDACTED]"
    }
  };
}
