import type { CommandProposal } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import type { SafetyCheckResult } from "../safety/types.js";
import { formatBytes, heading } from "./formatting.js";
import { renderSafety } from "./safety.js";

export function renderProposal(proposal: CommandProposal, safety: SafetyCheckResult, stdin?: StdinContext): string {
  const lines: string[] = [];
  if (stdin?.present === true) {
    lines.push(heading("Input", false), `stdin: ${formatBytes(stdin.bytes)} received${stdin.truncated ? " (truncated)" : ""}`, "");
  }

  lines.push(heading("Proposed command", false), proposal.command, "", heading("Explanation", false), proposal.explanation, "");

  if (proposal.preflightCommands.length > 0) {
    lines.push(heading("Preflight commands", false));
    for (const preflight of proposal.preflightCommands) {
      lines.push(`${preflight.command}\n${preflight.reason}`);
    }
    lines.push("");
  }

  if (proposal.alternatives.length > 0) {
    lines.push(heading("Alternatives", false));
    for (const alternative of proposal.alternatives) {
      lines.push(`${alternative.label}: ${alternative.command}`);
    }
    lines.push("");
  }

  lines.push(renderSafety(safety, false));
  return lines.join("\n");
}
