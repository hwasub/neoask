import { execa } from "execa";
import type { SafetyCheckResult, SafetyEngine } from "./types.js";
import { parseTirithResult, type TirithProcessResult } from "./tirithParser.js";
import { findTirithExecutable } from "./tirithBinary.js";

export interface TirithSafetyEngineOptions {
  tirithPath?: string;
  timeoutMs?: number;
  execaFn?: typeof execa;
}

export class TirithSafetyEngine implements SafetyEngine {
  readonly name = "tirith";
  private readonly tirithPath: string;
  private readonly timeoutMs: number;
  private readonly execaFn: typeof execa;

  constructor(options: TirithSafetyEngineOptions = {}) {
    this.tirithPath = options.tirithPath ?? "auto";
    this.timeoutMs = options.timeoutMs ?? 3000;
    this.execaFn = options.execaFn ?? execa;
  }

  async isAvailable(): Promise<boolean> {
    return (await findTirithExecutable(this.tirithPath)) !== null;
  }

  async checkCommand(command: string): Promise<SafetyCheckResult> {
    const executable = await findTirithExecutable(this.tirithPath);
    if (executable === null) {
      return {
        verdict: "error",
        source: "tirith",
        findings: [
          {
            ruleId: "tirith_unavailable",
            severity: "low",
            title: "tirith is unavailable",
            message: "tirith was not found on PATH or in neoask's data directory."
          }
        ]
      };
    }

    const jsonResult = await this.invoke(executable, ["check", "--format", "json", "--", command]);
    const parsedJson = parseTirithResult(jsonResult);
    if (parsedJson.verdict !== "error" || parsedJson.findings[0]?.ruleId === "tirith_timeout") return parsedJson;

    const textResult = await this.invoke(executable, ["check", "--", command]);
    return parseTirithResult(textResult);
  }

  private async invoke(executable: string, args: string[]): Promise<TirithProcessResult> {
    try {
      const result = await this.execaFn(executable, args, {
        reject: false,
        timeout: this.timeoutMs
      });
      return {
        stdout: result.stdout,
        stderr: result.stderr,
        exitCode: result.exitCode ?? null,
        timedOut: "timedOut" in result && result.timedOut === true
      };
    } catch (error) {
      if (typeof error === "object" && error !== null && "timedOut" in error && error.timedOut === true) {
        return { stdout: "", stderr: "", exitCode: null, timedOut: true };
      }
      return { stdout: "", stderr: error instanceof Error ? error.message : String(error), exitCode: null };
    }
  }
}

export async function probeTirithVersion(executable: string, execaFn: typeof execa = execa, timeoutMs = 1000): Promise<string> {
  try {
    const result = await execaFn(executable, ["--version"], {
      reject: false,
      timeout: timeoutMs
    });
    if ("timedOut" in result && result.timedOut === true) return "unknown";
    return parseVersionText(result.stdout) ?? parseVersionText(result.stderr) ?? "unknown";
  } catch (error) {
    if (typeof error === "object" && error !== null && "timedOut" in error && error.timedOut === true) return "unknown";
    return "unknown";
  }
}

function parseVersionText(text: string): string | null {
  const trimmed = text.trim();
  if (trimmed.length === 0) return null;
  return /\b\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?\b/.exec(trimmed)?.[0] ?? trimmed.split(/\r?\n/, 1)[0] ?? null;
}
