import type { SafetyConfig } from "../core/config.js";
import type { SafetyCheckResult, SafetyEngine, SafetyFinding } from "./types.js";
import { FallbackSafetyEngine } from "./fallback.js";
import { TirithSafetyEngine, type TirithSafetyEngineOptions } from "./tirith.js";

export interface SafetyRegistryOptions {
  tirith?: TirithSafetyEngineOptions;
  fallback?: SafetyEngine;
}

export function createSafetyEngine(config: SafetyConfig, options: SafetyRegistryOptions = {}): SafetyEngine {
  const fallback = options.fallback ?? new FallbackSafetyEngine();
  if (config.engine === "fallback") return fallback;
  const tirith = new TirithSafetyEngine({
    tirithPath: config.tirithPath,
    timeoutMs: config.checkTimeoutMs,
    ...options.tirith
  });
  return new PolicySafetyEngine(tirith, fallback, config.fallbackEnabled);
}

export function applySafetyDecision(primary: SafetyCheckResult, fallback?: SafetyCheckResult): SafetyCheckResult {
  if (primary.verdict === "block") return primary;
  if (fallback === undefined) return primary;

  if (primary.verdict !== "error") {
    if (fallback.verdict === "block") {
      return {
        ...fallback,
        fallbackUsed: true,
        suggestion: "tirith did not block this command, but neoask's conservative fallback rules did."
      };
    }

    if (primary.verdict === "allow" && fallback.verdict === "warn") {
      return {
        ...fallback,
        fallbackUsed: true,
        suggestion: "tirith allowed this command, but neoask's conservative fallback rules raised a warning."
      };
    }

    return primary;
  }

  if (fallback.verdict === "block" || fallback.verdict === "warn") {
    return {
      ...fallback,
      fallbackUsed: true,
      primaryError: primary,
      suggestion: "Run `neoask safety install` to configure the primary safety checker."
    };
  }

  if (fallback.verdict === "allow") {
    return {
      verdict: "warn",
      source: "fallback",
      fallbackUsed: true,
      primaryError: primary,
      suggestion: "Run `neoask safety install` to configure the primary safety checker.",
      findings: [
        {
          ruleId: "primary_checker_unavailable",
          severity: "low",
          title: "Primary safety checker unavailable",
          message: "tirith failed; only the conservative fallback rules ran."
        }
      ]
    };
  }

  return {
    verdict: "error",
    source: "tirith",
    fallbackUsed: true,
    primaryError: primary,
    suggestion: "Run `neoask safety status` and `neoask safety install` to repair tirith.",
    findings: [...primary.findings, bothEnginesFailedFinding(), ...fallback.findings]
  };
}

class PolicySafetyEngine implements SafetyEngine {
  readonly name = "tirith-with-fallback";

  constructor(
    private readonly primary: SafetyEngine,
    private readonly fallback: SafetyEngine,
    private readonly fallbackEnabled: boolean
  ) {}

  async isAvailable(): Promise<boolean> {
    return this.primary.isAvailable();
  }

  async checkCommand(command: string): Promise<SafetyCheckResult> {
    const primaryResult = await this.primary.checkCommand(command);
    if (!this.fallbackEnabled) return primaryResult;

    try {
      return applySafetyDecision(primaryResult, await this.fallback.checkCommand(command));
    } catch (error) {
      return applySafetyDecision(primaryResult, {
        verdict: "error",
        source: "fallback",
        findings: [fallbackExceptionFinding(error)]
      });
    }
  }
}

function fallbackExceptionFinding(error: unknown): SafetyFinding {
  return {
    ruleId: "fallback_error",
    severity: "medium",
    title: "Fallback safety checker failed",
    message: error instanceof Error ? error.message : String(error)
  };
}

function bothEnginesFailedFinding(): SafetyFinding {
  return {
    ruleId: "both_engines_failed",
    severity: "medium",
    title: "Both safety checkers failed",
    message: "tirith failed, and the built-in fallback checker also failed."
  };
}
