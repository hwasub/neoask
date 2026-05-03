import type { CommandProposal } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import type { SafetyCheckResult } from "../safety/types.js";
import type { UIConfig } from "../core/config.js";
import { formatBytes, heading, shouldColor } from "./formatting.js";
import { renderSafety } from "./safety.js";

export function renderProposal(proposal: CommandProposal, safety: SafetyCheckResult, stdin?: StdinContext, ui?: UIConfig): string {
  const color = shouldColor(ui?.color ?? "auto");
  const compact = ui?.compact === true;
  const lines: string[] = [];
  if (stdin?.present === true) {
    lines.push(heading("Input", color), `stdin: ${formatBytes(stdin.bytes)} received${stdin.truncated ? " (truncated)" : ""}`, "");
  }

  if (compact) {
    lines.push(`${heading("Command", color)} ${proposal.command}`, `${heading("Why", color)} ${proposal.explanation}`, "");
  } else {
    lines.push(heading("Proposed command", color), proposal.command, "", heading("Explanation", color), proposal.explanation, "");
  }

  if (!compact && proposal.preflightCommands.length > 0) {
    lines.push(heading("Preflight commands", color));
    for (const preflight of proposal.preflightCommands) {
      lines.push(`${preflight.command}\n${preflight.reason}`);
    }
    lines.push("");
  }

  if (!compact && proposal.alternatives.length > 0) {
    lines.push(heading("Alternatives", color));
    for (const alternative of proposal.alternatives) {
      lines.push(`${alternative.label}: ${alternative.command}`);
    }
    lines.push("");
  }

  lines.push(renderSafety(safety, color));
  return lines.join("\n");
}
