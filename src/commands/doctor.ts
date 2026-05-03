import { mkdir, writeFile, rm } from "node:fs/promises";
import type { Writable } from "node:stream";
import path from "node:path";
import { loadConfig, type NeoaskConfig } from "../core/config.js";
import { FallbackSafetyEngine } from "../safety/fallback.js";
import { findTirithExecutable } from "../safety/tirithBinary.js";
import { probeTirithVersion } from "../safety/tirith.js";
import { createLLMBackend } from "../llm/registry.js";
import type { LLMBackend } from "../llm/types.js";
import { platformSummary } from "../utils/platform.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export interface DoctorOptions {
  offline?: boolean;
}

export interface DoctorDependencies {
  config?: NeoaskConfig;
  output?: Writable;
  errorOutput?: Writable;
  env?: NodeJS.ProcessEnv;
  createLLM?: (config: NeoaskConfig["llm"]) => LLMBackend;
  findTirith?: (configuredPath: string) => Promise<string | null>;
  probeVersion?: (executable: string) => Promise<string>;
  fallback?: FallbackSafetyEngine;
}

export async function runDoctorCommand(options: DoctorOptions = {}, dependencies: DoctorDependencies = {}): Promise<void> {
  const output = dependencies.output ?? process.stdout;
  const errorOutput = dependencies.errorOutput ?? process.stderr;
  try {
    const config = dependencies.config ?? (await loadConfig());
    const env = dependencies.env ?? process.env;
    const results: string[] = [];
    results.push(`Platform: ${platformSummary()}`);
    results.push(`Config: ok`);
    const apiKeyPresent = config.llm.apiKey !== null || (config.llm.apiKeyEnv !== null && env[config.llm.apiKeyEnv] !== undefined);
    results.push(`API key env presence: ${apiKeyPresent ? "present" : "missing"} (${config.llm.apiKeyEnv ?? "config value"})`);

    if (options.offline === true) {
      results.push("LLM network validation: skipped (offline)");
    } else {
      try {
        const validation = await (dependencies.createLLM ?? createLLMBackend)(config.llm).validateConfig(config.llm);
        results.push(`LLM network validation: ${validation.ok ? "ok" : "failed"} - ${validation.message}`);
      } catch (error) {
        results.push(`LLM network validation: failed - ${redactText(error instanceof Error ? error.message : String(error))}`);
      }
    }

    const tirith = await (dependencies.findTirith ?? findTirithExecutable)(config.safety.tirithPath);
    if (tirith === null) {
      results.push("tirith: missing");
    } else {
      const version = await (dependencies.probeVersion ?? probeTirithVersion)(tirith);
      results.push(`tirith: ${tirith} (${version})`);
    }

    const fallback = await (dependencies.fallback ?? new FallbackSafetyEngine()).checkCommand("git status");
    results.push(`Fallback smoke: ${fallback.verdict}`);
    await mkdir(path.dirname(config.history.path), { recursive: true });
    const probe = path.join(path.dirname(config.history.path), ".neoask-write-test");
    await writeFile(probe, "ok");
    await rm(probe, { force: true });
    results.push("History directory: writable");
    output.write(`${results.join("\n")}\n`);
  } catch (error) {
    errorOutput.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
