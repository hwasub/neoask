import { input, select } from "@inquirer/prompts";
import type { SafetyCheckResult } from "../safety/types.js";

export type DecisionType = "run" | "edit" | "follow_up" | "safer_alternative" | "continue_chat" | "retry_safety" | "cancel";

export interface DecisionChoice {
  name: string;
  value: DecisionType;
}

export interface Decision {
  type: DecisionType;
}

export function getDecisionChoices(safety: SafetyCheckResult, allowExecutionOnSafetyError = false): DecisionChoice[] {
  if (safety.verdict === "allow") {
    return [
      { name: "Run", value: "run" },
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
      { name: "Run", value: "run" },
      { name: "Continue in chat", value: "continue_chat" },
      { name: "Cancel", value: "cancel" }
    ];
  }

  if (safety.verdict === "block") {
    return [
      { name: "Ask for safer alternative", value: "safer_alternative" },
      { name: "Edit command", value: "edit" },
      { name: "Continue in chat", value: "continue_chat" },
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
  allowExecutionOnSafetyError = false
): Promise<Decision> {
  const choices = getDecisionChoices(safety, allowExecutionOnSafetyError);
  const answer = await select<DecisionType>({
    message: "Run this command?",
    choices,
    default: choices[0]?.value
  });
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
