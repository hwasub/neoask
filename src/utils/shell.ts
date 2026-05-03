import type { CommandProposal } from "../llm/schema.js";
import type { RuntimeShell } from "./platform.js";

const SHELL_OPERATOR_PATTERN = /(?:\|\||&&|[|<>;\\]|\$\(|\$[A-Za-z_][A-Za-z0-9_]*|\$\{)/;

export function detectExecutionMode(command: string): "argv" | "shell" {
  return SHELL_OPERATOR_PATTERN.test(command) ? "shell" : "argv";
}

export function parseSimpleArgv(command: string): { program: string; args: string[] } | null {
  const tokens = tokenizeSimpleCommand(command);
  const program = tokens[0];
  if (program === undefined || program.length === 0) return null;
  return { program, args: tokens.slice(1) };
}

export function proposalFromEditedCommand(
  previous: CommandProposal,
  command: string,
  shell: RuntimeShell
): CommandProposal {
  return proposalFromCommand(previous, command, `Edited command for ${shell === "unknown" ? "the detected shell" : shell}.`);
}

export function proposalFromSuggestedCommand(
  previous: CommandProposal,
  command: string,
  source: "preflight" | "alternative"
): CommandProposal {
  return proposalFromCommand(previous, command, `Selected ${source} command. It will be checked before execution.`);
}

function proposalFromCommand(previous: CommandProposal, command: string, explanation: string): CommandProposal {
  const executionMode = detectExecutionMode(command);
  const argv = executionMode === "argv" ? parseSimpleArgv(command) : null;
  return {
    ...previous,
    command,
    executionMode,
    argv,
    explanation
  };
}

function tokenizeSimpleCommand(command: string): string[] {
  const tokens: string[] = [];
  let current = "";
  let quote: "'" | "\"" | null = null;

  for (let index = 0; index < command.length; index += 1) {
    const char = command[index];
    if (char === undefined) continue;

    if (quote !== null) {
      if (char === quote) {
        quote = null;
      } else {
        current += char;
      }
      continue;
    }

    if (char === "'" || char === "\"") {
      quote = char;
      continue;
    }

    if (/\s/.test(char)) {
      if (current.length > 0) {
        tokens.push(current);
        current = "";
      }
      continue;
    }

    current += char;
  }

  if (current.length > 0) tokens.push(current);
  return tokens;
}
