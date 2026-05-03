import type { CommandProposal } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import type { SafetyCheckResult } from "../safety/types.js";
import type { UIConfig } from "../core/config.js";
import { commandLine, formatBytes, heading, indent, label, muted, sectionTitle, shouldColor } from "./formatting.js";
import { renderSafety } from "./safety.js";

export function renderProposal(proposal: CommandProposal, safety: SafetyCheckResult, stdin?: StdinContext, ui?: UIConfig): string {
  const color = shouldColor(ui?.color ?? "auto");
  const compact = ui?.compact === true;
  const lines: string[] = [];
  if (stdin?.present === true) {
    lines.push(sectionTitle("Input", color), indent(`stdin: ${formatBytes(stdin.bytes)} received${stdin.truncated ? " (truncated)" : ""}`), "");
  }

  if (compact) {
    lines.push(`${heading("Command", color)} ${commandLine(proposal.command, color)}`, `${heading("Why", color)} ${proposal.explanation}`, "");
  } else {
    lines.push(sectionTitle("Command", color), indent(commandLine(proposal.command, color)), "", sectionTitle("Why", color), indent(proposal.explanation), "");
  }

  if (!compact && proposal.preflightCommands.length > 0) {
    lines.push(sectionTitle("Preflight", color));
    for (const [index, preflight] of proposal.preflightCommands.entries()) {
      lines.push(indent(`${label(`[${index + 1}]`, color)} ${commandLine(preflight.command, color)}`), indent(muted(preflight.reason, color), 4));
    }
    lines.push("");
  }

  if (!compact && proposal.alternatives.length > 0) {
    lines.push(sectionTitle("Alternatives", color));
    for (const [index, alternative] of proposal.alternatives.entries()) {
      lines.push(indent(`${label(`[${index + 1}] ${alternative.label}`, color)} ${commandLine(alternative.command, color)}`));
    }
    lines.push("");
  }

  lines.push(renderSafety(safety, color));
  return lines.join("\n");
}
