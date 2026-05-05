import type { DecisionChoice } from "../prompts.js";
import { promptForRichChoice } from "./promptPrimitives.js";
import type { RichPromptOptions } from "./types.js";

export function decisionHotkey(type: DecisionChoice["value"]): string {
  if (type === "run") return "r";
  if (type === "run_alternative") return "a";
  if (type === "edit") return "e";
  if (type === "follow_up") return "f";
  if (type === "safer_alternative") return "s";
  if (type === "retry_safety") return "t";
  return "q";
}

export async function promptForSuggestedCommand(
  title: string,
  commands: Array<{ command: string; reason?: string; label?: string }>,
  options: RichPromptOptions
): Promise<number> {
  if (commands.length <= 1) return 0;
  const selected = await promptForRichChoice({
    title,
    choices: commands.map((command, index) => ({ ...command, index })),
    renderChoice: (item) => `${item.index + 1}. ${item.label ?? item.reason ?? item.command}`,
    output: options.output,
    input: options.input,
    cancelValue: { ...commands[0], index: 0 },
    hotkeyFor: (_item, index) => String(index + 1)
  });
  return selected.index;
}
