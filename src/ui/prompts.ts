import { input, select } from "@inquirer/prompts";
import type { CommandProposal } from "../llm/schema.js";
import type { SafetyCheckResult } from "../safety/types.js";

export type DecisionType =
  | "run"
  | "edit"
  | "follow_up"
  | "safer_alternative"
  | "continue_chat"
  | "run_preflight"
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
      { name: "Continue in chat", value: "continue_chat" },
      { name: "Cancel", value: "cancel" }
    ];
  }

  if (safety.verdict === "warn") {
    return [
      { name: "Ask for safer alternative", value: "safer_alternative" },
      { name: "Edit command", value: "edit" },
      ...suggestionChoices,
      { name: "Run", value: "run" },
      { name: "Continue in chat", value: "continue_chat" },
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
  if (answer === "run_preflight") return { type: answer, index: await promptForSuggestedCommand("Preflight command", proposal?.preflightCommands ?? []) };
  if (answer === "run_alternative") return { type: answer, index: await promptForSuggestedCommand("Alternative command", proposal?.alternatives ?? []) };
  return { type: answer };
}

export async function promptForEditedCommand(currentCommand: string): Promise<string> {
  return input({
    message: "Edit command",
    default: currentCommand,
    required: true
  });
}

export async function promptForFollowUp(): Promise<string> {
  return input({
    message: "Follow-up",
    required: true
  });
}

function getSuggestionChoices(proposal: CommandProposal | undefined): DecisionChoice[] {
  const choices: DecisionChoice[] = [];
  if ((proposal?.preflightCommands.length ?? 0) > 0) choices.push({ name: "Run preflight command", value: "run_preflight" });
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
