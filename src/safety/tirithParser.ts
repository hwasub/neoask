import type { SafetyCheckResult, SafetyFinding, SafetySeverity, SafetyVerdict } from "./types.js";

export interface TirithProcessResult {
  stdout: string;
  stderr: string;
  exitCode: number | null;
  timedOut?: boolean;
}

export function parseTirithResult(result: TirithProcessResult): SafetyCheckResult {
  if (result.timedOut === true) {
    return {
      verdict: "error",
      source: "tirith",
      findings: [
        {
          ruleId: "tirith_timeout",
          severity: "medium",
          title: "Safety check timed out",
          message: "tirith did not return within the configured timeout."
        }
      ]
    };
  }

  const combined = `${result.stdout}\n${result.stderr}`.trim();
  if (/unknown option|unknown flag|invalid option|--format/i.test(result.stderr)) {
    return tirithError("tirith_json_unsupported", "tirith JSON output is unsupported by this binary.", result);
  }

  if (result.stdout.trim().startsWith("{") || result.stdout.trim().startsWith("[")) {
    const parsed = parseJsonOutput(result.stdout, result);
    if (parsed !== undefined) return parsed;
  }

  if (/\bwarn(?:ing)?\b/i.test(combined)) {
    return {
      verdict: "warn",
      source: "tirith",
      findings: [textFinding("tirith_warning", "medium", "tirith warning", combined)]
    };
  }

  if (/\bblock(?:ed)?\b|\bdeny\b|\bdanger/i.test(combined) || result.exitCode === 1) {
    return {
      verdict: "block",
      source: "tirith",
      findings: [textFinding("tirith_block", "high", "tirith blocked command", combined || "tirith blocked this command.")]
    };
  }

  if (result.exitCode === 0) {
    return { verdict: "allow", source: "tirith", findings: [] };
  }

  return tirithError("tirith_error", combined || "tirith returned an unexpected result.", result);
}

function parseJsonOutput(stdout: string, raw: TirithProcessResult): SafetyCheckResult | undefined {
  try {
    const parsed = JSON.parse(stdout) as unknown;
    const object = Array.isArray(parsed) ? { findings: parsed } : parsed;
    if (typeof object !== "object" || object === null) return undefined;
    const record = object as Record<string, unknown>;
    const verdict = normalizeVerdict(record.verdict ?? record.status ?? record.result);
    const findings = normalizeFindings(record.findings);
    if (verdict !== undefined) return { verdict, findings, source: "tirith", raw };
  } catch {
    return undefined;
  }
  return undefined;
}

function normalizeVerdict(value: unknown): SafetyVerdict | undefined {
  if (typeof value !== "string") return undefined;
  const normalized = value.toLowerCase();
  if (normalized === "clean" || normalized === "ok" || normalized === "safe" || normalized === "allow") return "allow";
  if (normalized === "warn" || normalized === "warning") return "warn";
  if (normalized === "block" || normalized === "blocked" || normalized === "deny" || normalized === "denied") return "block";
  if (normalized === "error" || normalized === "unsupported") return "error";
  return undefined;
}

function normalizeFindings(value: unknown): SafetyFinding[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((finding, index) => {
    if (typeof finding !== "object" || finding === null) return [];
    const record = finding as Record<string, unknown>;
    const severity = normalizeSeverity(record.severity) ?? "medium";
    return [
      {
        ruleId: typeof record.ruleId === "string" ? record.ruleId : typeof record.id === "string" ? record.id : `tirith_${index}`,
        severity,
        title: typeof record.title === "string" ? record.title : "tirith finding",
        message: typeof record.message === "string" ? record.message : JSON.stringify(record)
      }
    ];
  });
}

function normalizeSeverity(value: unknown): SafetySeverity | undefined {
  if (value === "info" || value === "low" || value === "medium" || value === "high" || value === "critical") return value;
  return undefined;
}

function textFinding(ruleId: string, severity: SafetySeverity, title: string, text: string): SafetyFinding {
  return {
    ruleId,
    severity,
    title,
    message: text.length > 0 ? text : title
  };
}

function tirithError(ruleId: string, message: string, raw: TirithProcessResult): SafetyCheckResult {
  return {
    verdict: "error",
    source: "tirith",
    findings: [
      {
        ruleId,
        severity: "medium",
        title: "tirith check failed",
        message
      }
    ],
    raw
  };
}
