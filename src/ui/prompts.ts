import { input, select } from "@inquirer/prompts";
import type { ClarificationOption, CommandPlaceholder, CommandProposal } from "../llm/schema.js";
import type { SafetyCheckResult } from "../safety/types.js";

export type DecisionType =
  | "run"
  | "edit"
  | "follow_up"
  | "safer_alternative"
  | "run_alternative"
  | "retry_safety"
  | "cancel";

export interface DecisionChoice {
  name: string;
  value: DecisionType;
}

export interface Decision {
  type: DecisionType;
  index?: number;
}

export function getDecisionChoices(safety: SafetyCheckResult, allowExecutionOnSafetyError = false, proposal?: CommandProposal): DecisionChoice[] {
  const suggestionChoices = getSuggestionChoices(proposal);
  if (safety.verdict === "allow") {
    return [
      { name: "Run", value: "run" },
      ...suggestionChoices,
      { name: "Edit command", value: "edit" },
      { name: "Ask a follow-up", value: "follow_up" },
      { name: "Cancel", value: "cancel" }
    ];
  }

  if (safety.verdict === "warn") {
    return [
      { name: "Ask for safer alternative", value: "safer_alternative" },
      { name: "Edit command", value: "edit" },
      ...suggestionChoices,
      { name: "Run", value: "run" },
      { name: "Cancel", value: "cancel" }
    ];
  }

  if (safety.verdict === "block") {
    return [
      { name: "Ask for safer alternative", value: "safer_alternative" },
      { name: "Edit command", value: "edit" },
      { name: "Cancel", value: "cancel" }
    ];
  }

  const choices: DecisionChoice[] = [
    { name: "Retry safety check", value: "retry_safety" },
    { name: "Cancel", value: "cancel" }
  ];
  if (allowExecutionOnSafetyError) choices.splice(1, 0, { name: "Run", value: "run" });
  return choices;
}

export function getPlaceholderDecisionChoices(proposal: CommandProposal): DecisionChoice[] {
  const suggestionChoices = getSuggestionChoices(proposal);
  return [
    { name: "Fill values and run", value: "run" },
    ...suggestionChoices,
    { name: "Edit command", value: "edit" },
    { name: "Ask a follow-up", value: "follow_up" },
    { name: "Cancel", value: "cancel" }
  ];
}

export async function promptForDecision(
  safety: SafetyCheckResult,
  allowExecutionOnSafetyError = false,
  proposal?: CommandProposal
): Promise<Decision> {
  const choices = getDecisionChoices(safety, allowExecutionOnSafetyError, proposal);
  const answer = await select<DecisionType>({
    message: "Run this command?",
    choices,
    default: choices[0]?.value
  });
  if (answer === "run_alternative") return { type: answer, index: await promptForSuggestedCommand("Alternative command", proposal?.alternatives ?? []) };
  return { type: answer };
}

export async function promptForPlaceholderDecision(proposal: CommandProposal): Promise<Decision> {
  const choices = getPlaceholderDecisionChoices(proposal);
  const answer = await select<DecisionType>({
    message: "Fill command values?",
    choices,
    default: choices[0]?.value
  });
  if (answer === "run_alternative") return { type: answer, index: await promptForSuggestedCommand("Alternative command", proposal.alternatives) };
  return { type: answer };
}

export async function promptForEditedCommand(currentCommand: string): Promise<string> {
  return input({
    message: "Edit command",
    default: currentCommand,
    required: true
  });
}

export async function promptForClarification(question: string, options: ClarificationOption[] = []): Promise<string> {
  if (options.length === 0) {
    return input({
      message: question,
      required: true
    });
  }

  const other = "__neoask_other__";
  const selected = await select<string>({
    message: question,
    choices: [
      ...options.map((option, index) => ({
        name: `${index + 1}. ${option.label}`,
        value: option.value,
        ...(option.description !== null ? { description: option.description } : {})
      })),
      { name: "Other", value: other }
    ],
    default: options[0]?.value
  });
  if (selected !== other) return selected;
  return input({
    message: "Other",
    required: true
  });
}

export async function promptForFollowUp(): Promise<string> {
  return input({
    message: "Follow-up",
    required: true
  });
}

export async function promptForPlaceholderValues(placeholders: CommandPlaceholder[]): Promise<Record<string, string>> {
  const values: Record<string, string> = {};
  for (const placeholder of placeholders) {
    const answer = await input({
      message: placeholder.description === null ? placeholder.prompt : `${placeholder.prompt} - ${placeholder.description}`,
      required: true,
      ...(placeholder.defaultValue !== null ? { default: placeholder.defaultValue } : {})
    });
    values[placeholder.name] = answer;
  }
  return values;
}

function getSuggestionChoices(proposal: CommandProposal | undefined): DecisionChoice[] {
  const choices: DecisionChoice[] = [];
  if ((proposal?.alternatives.length ?? 0) > 0) choices.push({ name: "Run alternative command", value: "run_alternative" });
  return choices;
}

async function promptForSuggestedCommand(
  message: string,
  commands: Array<{ command: string; reason?: string; label?: string }>
): Promise<number> {
  if (commands.length <= 1) return 0;
  return select<number>({
    message,
    choices: commands.map((command, index) => ({
      name: `${index + 1}. ${command.label ?? command.reason ?? command.command}`,
      value: index,
      description: command.command
    })),
    default: 0
  });
}
