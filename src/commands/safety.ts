import { loadConfig } from "../core/config.js";
import { FallbackSafetyEngine } from "../safety/fallback.js";
import { createSafetyEngine } from "../safety/registry.js";
import { findTirithExecutable } from "../safety/tirithBinary.js";
import { renderSafety } from "../ui/safety.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export async function runSafetyCommand(action = "status", command?: string): Promise<void> {
  try {
    const config = await loadConfig();
    if (action === "check") {
      const engine = createSafetyEngine(config.safety);
      const result = await engine.checkCommand(command ?? "");
      process.stdout.write(`${renderSafety(result)}\n`);
      return;
    }

    if (action === "path") {
      process.stdout.write(`${(await findTirithExecutable(config.safety.tirithPath)) ?? "not installed"}\n`);
      return;
    }

    const tirithPath = await findTirithExecutable(config.safety.tirithPath);
    const fallback = new FallbackSafetyEngine();
    process.stdout.write(
      [
        "Safety",
        "Engine: tirith",
        `Path: ${tirithPath ?? "not installed"}`,
        `Status: ${tirithPath === null ? "missing" : "available"}`,
        `Fallback: ${(await fallback.isAvailable()) ? "enabled" : "unavailable"}`,
        "Daemon: not used by neoask",
        "Shell hooks: not managed by neoask"
      ].join("\n") + "\n"
    );
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
