import type { CommandPlaceholder, CommandProposal } from "../llm/schema.js";
import type { RuntimeShell } from "./platform.js";

const SHELL_OPERATOR_PATTERN = /(?:\|\||&&|[|<>;\\]|\$\(|\$[A-Za-z_][A-Za-z0-9_]*|\$\{)/;
const PLACEHOLDER_TOKEN_PATTERN = /<([A-Z][A-Z0-9_]*)>/g;

export function detectExecutionMode(command: string): "argv" | "shell" {
  return SHELL_OPERATOR_PATTERN.test(command) ? "shell" : "argv";
}

export function parseSimpleArgv(command: string): { program: string; args: string[] } | null {
  const tokens = tokenizeSimpleCommand(command);
  const program = tokens[0];
  if (program === undefined || program.length === 0) return null;
  return { program, args: tokens.slice(1) };
}

export function placeholderNamesInCommand(command: string): string[] {
  const names = new Set<string>();
  for (const match of command.matchAll(PLACEHOLDER_TOKEN_PATTERN)) {
    const name = match[1];
    if (name !== undefined) names.add(name);
  }
  return [...names];
}

export function placeholdersForCommand(proposal: CommandProposal, command = proposal.command): CommandPlaceholder[] {
  const byName = new Map(proposal.placeholders.map((placeholder) => [placeholder.name, placeholder]));
  return placeholderNamesInCommand(command).map(
    (name) =>
      byName.get(name) ?? {
        name,
        prompt: `Value for ${name}`,
        description: null,
        defaultValue: null
      }
  );
}

export function proposalFromPlaceholderValues(previous: CommandProposal, values: Record<string, string>): CommandProposal {
  const command = substitutePlaceholders(previous.command, values);
  const alternatives = previous.alternatives.map((alternative) => ({
    ...alternative,
    command: substitutePlaceholders(alternative.command, values)
  }));
  const executionMode = detectExecutionMode(command);
  const argv = executionMode === "argv" ? parseSimpleArgv(command) : null;
  const remainingNames = placeholderNamesInProposal({ ...previous, command, alternatives });
  return {
    ...previous,
    command,
    executionMode,
    argv,
    alternatives,
    placeholders: placeholdersForNames(previous.placeholders, remainingNames)
  };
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
  source: "alternative"
): CommandProposal {
  return proposalFromCommand(previous, command, `Selected ${source} command. It will be checked before execution.`);
}

function proposalFromCommand(previous: CommandProposal, command: string, explanation: string): CommandProposal {
  const executionMode = detectExecutionMode(command);
  const argv = executionMode === "argv" ? parseSimpleArgv(command) : null;
  const remainingNames = placeholderNamesInCommand(command);
  return {
    ...previous,
    command,
    executionMode,
    argv,
    explanation,
    placeholders: placeholdersForNames(previous.placeholders, remainingNames)
  };
}

function substitutePlaceholders(command: string, values: Record<string, string>): string {
  return command.replace(PLACEHOLDER_TOKEN_PATTERN, (token, name: string) => {
    const value = values[name];
    return value === undefined ? token : shellQuoteValue(value);
  });
}

function placeholderNamesInProposal(proposal: CommandProposal): string[] {
  const names = new Set(placeholderNamesInCommand(proposal.command));
  for (const alternative of proposal.alternatives) {
    for (const name of placeholderNamesInCommand(alternative.command)) names.add(name);
  }
  return [...names];
}

function placeholdersForNames(previous: CommandPlaceholder[], names: string[]): CommandPlaceholder[] {
  const byName = new Map(previous.map((placeholder) => [placeholder.name, placeholder]));
  return names.map(
    (name) =>
      byName.get(name) ?? {
        name,
        prompt: `Value for ${name}`,
        description: null,
        defaultValue: null
      }
  );
}

function shellQuoteValue(value: string): string {
  if (/^[A-Za-z0-9_./:@%+=,-]+$/.test(value)) return value;
  return `'${value.replaceAll("'", "'\\''")}'`;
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
