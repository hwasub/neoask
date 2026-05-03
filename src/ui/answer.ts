import type { AnswerResponse } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import { formatBytes, heading } from "./formatting.js";

export function renderAnswer(answer: AnswerResponse, stdin?: StdinContext): string {
  const lines: string[] = [];
  const inputSummary =
    answer.inputSummary ?? (stdin?.present === true ? `stdin: ${formatBytes(stdin.bytes)} received${stdin.truncated ? " (truncated)" : ""}` : null);

  if (inputSummary !== null) {
    lines.push(heading("Input", false), inputSummary, "");
  }

  lines.push(heading("Answer", false), answer.answer);

  if (answer.citations.length > 0) {
    lines.push("", heading("Citations", false), ...answer.citations.map((citation) => `- ${citation}`));
  }

  if (answer.warnings.length > 0) {
    lines.push("", heading("Warnings", false), ...answer.warnings.map((warning) => `- ${warning}`));
  }

  return lines.join("\n");
}
