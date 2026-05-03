import type { CommandProposal } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import type { SafetyCheckResult } from "../safety/types.js";
import type { UIConfig } from "../core/config.js";
import type { FollowUpNote } from "./followUp.js";
import { commandLine, formatBytes, heading, indent, label, sectionTitle, shouldColor } from "./formatting.js";
import { renderSafety } from "./safety.js";
import { placeholdersForCommand } from "../utils/shell.js";

export function renderProposal(
  proposal: CommandProposal,
  safety: SafetyCheckResult | undefined,
  stdin?: StdinContext,
  ui?: UIConfig,
  followUpNotes: FollowUpNote[] = []
): string {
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

  const placeholders = placeholdersForCommand(proposal);
  if (!compact && placeholders.length > 0) {
    lines.push(sectionTitle("Values required", color));
    for (const placeholder of placeholders) {
      lines.push(
        indent(
          `${label(`<${placeholder.name}>`, color)} ${placeholder.description ?? "Value required before safety check and execution."}`
        )
      );
    }
    lines.push("");
  }

  if (!compact && followUpNotes.length > 0) {
    lines.push(sectionTitle("Follow-up answers", color));
    for (const note of followUpNotes) {
      lines.push(indent(`${label("Q", color)} ${note.question}`), indent(`${label("A", color)} ${note.answer}`));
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

  lines.push(safety === undefined ? renderPendingSafety(color) : renderSafety(safety, color));
  return lines.join("\n");
}

function renderPendingSafety(color: boolean): string {
  return [
    sectionTitle("Safety", color),
    indent(`${label("[PENDING]", color)} Fill required values before the safety check.`)
  ].join("\n");
}
