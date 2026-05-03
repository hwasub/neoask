import { loadConfig, type SafetyConfig } from "../core/config.js";
import { FallbackSafetyEngine } from "../safety/fallback.js";
import { createSafetyEngine } from "../safety/registry.js";
import { probeTirithVersion } from "../safety/tirith.js";
import { findTirithExecutable, installTirithBinary, updateTirithBinary } from "../safety/tirithBinary.js";
import { renderSafety } from "../ui/safety.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export interface SafetyStatusView {
  tirithPath: string | null;
  version: string;
  fallbackAvailable: boolean;
}

export async function runSafetyCommand(action = "status", command?: string): Promise<void> {
  try {
    const config = await loadConfig();
    if (action === "check") {
      const engine = createSafetyEngine(config.safety);
      const result = await engine.checkCommand(command ?? "");
      process.stdout.write(`${renderSafety(result)}\n`);
      if (result.verdict === "block" || result.verdict === "error") process.exitCode = 1;
      return;
    }

    if (action === "path") {
      process.stdout.write(`${(await findTirithExecutable(config.safety.tirithPath)) ?? "not installed"}\n`);
      return;
    }

    if (action === "install" || action === "update") {
      const result = action === "install" ? await installTirithBinary() : await updateTirithBinary();
      process.stdout.write(
        [
          `${action === "install" ? "Installed" : "Updated"} tirith ${result.version}.`,
          `Path: ${result.path}`,
          `Asset: ${result.assetName}`,
          `SHA256: ${result.sha256}`
        ].join("\n") + "\n"
      );
      return;
    }

    const tirithPath = await findTirithExecutable(config.safety.tirithPath);
    const fallback = new FallbackSafetyEngine();
    const version = tirithPath === null ? "unknown" : await probeTirithVersion(tirithPath);
    process.stdout.write(`${renderSafetyStatus({ tirithPath, version, fallbackAvailable: await fallback.isAvailable() }, config.safety.engine)}\n`);
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

export function renderSafetyStatus(status: SafetyStatusView, engine: SafetyConfig["engine"] = "tirith"): string {
  return [
    "Safety",
    `Engine: ${engine}`,
    `Path: ${status.tirithPath ?? "not installed"}`,
    `Version: ${status.version}`,
    `Status: ${status.tirithPath === null ? "missing" : "available"}`,
    `Fallback: ${status.fallbackAvailable ? "enabled" : "unavailable"}`,
    "Daemon: not used by neoask",
    "Shell hooks: not managed by neoask"
  ].join("\n");
}
