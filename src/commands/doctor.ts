import { mkdir, writeFile, rm } from "node:fs/promises";
import path from "node:path";
import { loadConfig } from "../core/config.js";
import { FallbackSafetyEngine } from "../safety/fallback.js";
import { findTirithExecutable } from "../safety/tirithBinary.js";
import { platformSummary } from "../utils/platform.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export interface DoctorOptions {
  offline?: boolean;
}

export async function runDoctorCommand(options: DoctorOptions = {}): Promise<void> {
  try {
    const config = await loadConfig();
    const results: string[] = [];
    results.push(`Platform: ${platformSummary()}`);
    results.push(`Config: ok`);
    const apiKeyPresent =
      config.llm.apiKey !== null || (config.llm.apiKeyEnv !== null && process.env[config.llm.apiKeyEnv] !== undefined);
    results.push(`API key env presence: ${apiKeyPresent ? "present" : "missing"} (${config.llm.apiKeyEnv ?? "config value"})`);
    results.push(`LLM network validation: ${options.offline === true ? "skipped (offline)" : "not implemented in Stage 1"}`);
    results.push(`tirith: ${(await findTirithExecutable(config.safety.tirithPath)) ?? "missing"}`);
    const fallback = await new FallbackSafetyEngine().checkCommand("git status");
    results.push(`Fallback smoke: ${fallback.verdict}`);
    await mkdir(path.dirname(config.history.path), { recursive: true });
    const probe = path.join(path.dirname(config.history.path), ".neoask-write-test");
    await writeFile(probe, "ok");
    await rm(probe, { force: true });
    results.push("History directory: writable");
    process.stdout.write(`${results.join("\n")}\n`);
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
