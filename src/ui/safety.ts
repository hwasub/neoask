import type { SafetyCheckResult, SafetyFinding, SafetyVerdict } from "../safety/types.js";
import { heading, style } from "./formatting.js";

export function renderSafety(result: SafetyCheckResult, color = false): string {
  const summary = summarizeSafety(result);
  const lines = [heading("Safety", color), `${colorVerdict(result.verdict, color)} - ${summary}`];

  for (const finding of result.findings) {
    lines.push(renderFinding(finding));
  }

  if (result.verdict === "block") {
    lines.push("", "This command is blocked and cannot be executed by neoask.");
  }

  if (result.verdict === "error") {
    lines.push("", "neoask could not complete the safety check, and the fallback engine also failed.");
  }

  if (result.fallbackUsed === true) {
    lines.push(
      result.primaryError !== undefined
        ? "tirith was unavailable; using built-in fallback rules."
        : "Built-in fallback safety rules raised this verdict in addition to tirith."
    );
    if (result.suggestion !== undefined) lines.push(result.suggestion);
  }

  return lines.join("\n");
}

export function summarizeSafety(result: SafetyCheckResult): string {
  if (result.verdict === "allow") return "No issues detected.";
  if (result.verdict === "error") return "Safety checker failed";
  const suffix = result.fallbackUsed === true ? " (fallback engine)" : "";
  const count = result.findings.length;
  return `${count} ${count === 1 ? "finding" : "findings"}${suffix}`;
}

function renderFinding(finding: SafetyFinding): string {
  return `[${finding.severity.toUpperCase()}] ${finding.ruleId} — ${finding.title}\n${finding.message}`;
}

function colorVerdict(verdict: SafetyVerdict, color: boolean): string {
  if (verdict === "allow") return style(verdict, "green", color);
  if (verdict === "warn") return style(verdict, "yellow", color);
  if (verdict === "block" || verdict === "error") return style(verdict, "red", color);
  return verdict;
}
