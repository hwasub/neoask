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
    const object = Array.isArray(parsed) ? { findings: parsed } : unwrapResultObject(parsed);
    if (typeof object !== "object" || object === null) return undefined;
    const record = object as Record<string, unknown>;
    const findings = normalizeFindings(firstArray(record, ["findings", "issues", "violations", "rules", "diagnostics", "warnings"]));
    const verdict = normalizeVerdict(record.verdict ?? record.status ?? record.result ?? record.outcome) ?? inferVerdictFromJson(record, findings, raw);
    if (verdict !== undefined) return { verdict, findings, source: "tirith", raw };
  } catch {
    return undefined;
  }
  return undefined;
}

function normalizeVerdict(value: unknown): SafetyVerdict | undefined {
  if (typeof value !== "string") return undefined;
  const normalized = value.toLowerCase().replace(/[\s_-]+/g, "");
  if (["clean", "ok", "safe", "allow", "allowed", "pass", "passed"].includes(normalized)) return "allow";
  if (["warn", "warning", "warnings", "caution"].includes(normalized)) return "warn";
  if (["block", "blocked", "deny", "denied", "danger", "dangerous", "fail", "failed"].includes(normalized)) return "block";
  if (["error", "unsupported", "unknown"].includes(normalized)) return "error";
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
        ruleId: firstString(record, ["ruleId", "rule_id", "rule", "id", "code", "name"]) ?? `tirith_${index}`,
        severity,
        title: firstString(record, ["title", "name", "summary"]) ?? "tirith finding",
        message: firstString(record, ["message", "description", "details", "reason"]) ?? JSON.stringify(record)
      }
    ];
  });
}

function normalizeSeverity(value: unknown): SafetySeverity | undefined {
  if (typeof value !== "string") return undefined;
  const normalized = value.toLowerCase();
  if (normalized === "info" || normalized === "low" || normalized === "medium" || normalized === "high" || normalized === "critical") return normalized;
  return undefined;
}

function unwrapResultObject(value: unknown): unknown {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return value;
  const record = value as Record<string, unknown>;
  for (const key of ["result", "check", "data", "output"]) {
    const nested = record[key];
    if (typeof nested === "object" && nested !== null && !Array.isArray(nested)) {
      const nestedRecord = nested as Record<string, unknown>;
      if (
        nestedRecord.verdict !== undefined ||
        nestedRecord.status !== undefined ||
        nestedRecord.result !== undefined ||
        nestedRecord.findings !== undefined ||
        nestedRecord.issues !== undefined
      ) {
        return nested;
      }
    }
  }
  return value;
}

function inferVerdictFromJson(record: Record<string, unknown>, findings: SafetyFinding[], raw: TirithProcessResult): SafetyVerdict | undefined {
  const blocked = record.blocked;
  if (typeof blocked === "boolean") return blocked ? "block" : findings.length > 0 ? "warn" : "allow";
  const allowed = record.allowed;
  if (typeof allowed === "boolean") return allowed ? (findings.length > 0 ? "warn" : "allow") : "block";
  if (findings.some((finding) => finding.severity === "critical" || finding.severity === "high")) return "block";
  if (findings.length > 0) return "warn";
  if (raw.exitCode === 0) return "allow";
  if (raw.exitCode === 1) return "block";
  return undefined;
}

function firstArray(record: Record<string, unknown>, keys: string[]): unknown {
  for (const key of keys) {
    const value = record[key];
    if (Array.isArray(value)) return value;
  }
  return undefined;
}

function firstString(record: Record<string, unknown>, keys: string[]): string | undefined {
  for (const key of keys) {
    const value = record[key];
    if (typeof value === "string" && value.trim().length > 0) return value;
  }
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
