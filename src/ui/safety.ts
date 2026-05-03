import type { SafetyCheckResult, SafetyFinding, SafetyVerdict } from "../safety/types.js";
import { heading, indent, label, muted, sectionTitle, style } from "./formatting.js";

export function renderSafety(result: SafetyCheckResult, color = false): string {
  const summary = summarizeSafety(result);
  const lines = [sectionTitle("Safety", color), indent(`${verdictBadge(result.verdict, color)} ${summary}`)];

  for (const finding of result.findings) {
    lines.push(indent(renderFinding(finding, color)));
  }

  if (result.verdict === "block") {
    lines.push("", indent("This command is blocked and cannot be executed by neoask."));
  }

  if (result.verdict === "error") {
    lines.push("", indent("neoask could not complete the safety check, and the fallback engine also failed."));
  }

  if (result.fallbackUsed === true) {
    lines.push(
      indent(
        muted(
          result.primaryError !== undefined
            ? "tirith was unavailable; using built-in fallback rules."
            : "Built-in fallback safety rules raised this verdict in addition to tirith.",
          color
        )
      )
    );
    if (result.suggestion !== undefined) lines.push(indent(muted(result.suggestion, color)));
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

function renderFinding(finding: SafetyFinding, color: boolean): string {
  return `${label(`[${finding.severity.toUpperCase()}]`, color)} ${finding.ruleId} - ${finding.title}\n${muted(finding.message, color)}`;
}

function verdictBadge(verdict: SafetyVerdict, color: boolean): string {
  const text = `[${verdict.toUpperCase()}]`;
  if (verdict === "allow") return style(text, "green", color);
  if (verdict === "warn") return style(text, "yellow", color);
  if (verdict === "block" || verdict === "error") return style(text, "red", color);
  return text;
}
