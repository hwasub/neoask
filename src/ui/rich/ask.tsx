import { render } from "ink";
import type { ClarificationOption, CommandProposal } from "../../llm/schema.js";
import type { SafetyCheckResult } from "../../safety/types.js";
import { UserCancelledError } from "../../utils/errors.js";
import type { FollowUpNote } from "../followUp.js";
import {
  getDecisionChoices,
  getPlaceholderDecisionChoices,
  promptForClarification,
  promptForDecision,
  promptForEditedCommand,
  promptForFollowUp,
  promptForPlaceholderDecision,
  type Decision,
  type DecisionChoice
} from "../prompts.js";
import { decisionHotkey, promptForSuggestedCommand } from "./choiceHelpers.js";
import { promptForRichChoice, promptForRichInput } from "./promptPrimitives.js";
import { LoadingScreen, ProposalScreen } from "./screens.js";
import { renderOptions, streamColumns, type RichPromptOptions, type RichProposalState } from "./types.js";

export type { RichPromptOptions, RichProposalState } from "./types.js";
export { promptForRichPlaceholderValues } from "./placeholderValues.js";

export async function withRichStatus<T>(
  label: string,
  task: () => Promise<T>,
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<T> {
  let instance: ReturnType<typeof render> | undefined;
  try {
    instance = render(
      <LoadingScreen label={label} request={options.request} stdin={options.stdin} width={streamColumns(options.output)} screen={screen} />,
      renderOptions(options)
    );
  } catch {
    return task();
  }

  try {
    return await task();
  } finally {
    instance.unmount();
  }
}

export async function promptForRichDecision(
  safety: SafetyCheckResult,
  allowExecutionOnSafetyError: boolean,
  proposal: CommandProposal,
  options: RichPromptOptions,
  followUpNotes: FollowUpNote[] = []
): Promise<Decision> {
  try {
    const choices = getDecisionChoices(safety, allowExecutionOnSafetyError, proposal);
    const cancelChoice = choices.find((choice) => choice.value === "cancel") ?? choices[0];
    const choice = await promptForRichChoice<DecisionChoice>({
      title: "Run this command?",
      choices,
      renderChoice: (item) => item.name,
      header: (
        <ProposalScreen
          request={options.request}
          proposal={proposal}
          safety={safety}
          stdin={options.stdin}
          width={streamColumns(options.output)}
          followUpNotes={followUpNotes}
        />
      ),
      output: options.output,
      input: options.input,
      cancelValue: cancelChoice,
      hotkeyFor: (item) => decisionHotkey(item.value)
    });

    if (choice.value === "run_alternative") {
      return {
        type: choice.value,
        index: await promptForSuggestedCommand("Alternative command", proposal.alternatives, options)
      };
    }

    return { type: choice.value };
  } catch (error) {
    if (error instanceof UserCancelledError) return { type: "cancel" };
    return promptForDecision(safety, allowExecutionOnSafetyError, proposal);
  }
}

export async function promptForRichPlaceholderDecision(
  proposal: CommandProposal,
  options: RichPromptOptions,
  followUpNotes: FollowUpNote[] = []
): Promise<Decision> {
  try {
    const choices = getPlaceholderDecisionChoices(proposal);
    const cancelChoice = choices.find((choice) => choice.value === "cancel") ?? choices[0];
    const choice = await promptForRichChoice<DecisionChoice>({
      title: "Fill required values?",
      choices,
      renderChoice: (item) => item.name,
      header: (
        <ProposalScreen
          request={options.request}
          proposal={proposal}
          safety={undefined}
          stdin={options.stdin}
          width={streamColumns(options.output)}
          followUpNotes={followUpNotes}
        />
      ),
      output: options.output,
      input: options.input,
      cancelValue: cancelChoice,
      hotkeyFor: (item) => decisionHotkey(item.value)
    });

    if (choice.value === "run_alternative") {
      return {
        type: choice.value,
        index: await promptForSuggestedCommand("Alternative command", proposal.alternatives, options)
      };
    }

    return { type: choice.value };
  } catch (error) {
    if (error instanceof UserCancelledError) return { type: "cancel" };
    return promptForPlaceholderDecision(proposal);
  }
}

export async function promptForRichEditedCommand(command: string, options: RichPromptOptions): Promise<string> {
  try {
    return await promptForRichInput({
      title: "Edit command",
      initialValue: command,
      submitLabel: "Submit for safety check",
      output: options.output,
      input: options.input
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForEditedCommand(command);
  }
}

export async function promptForRichClarification(
  question: string,
  clarificationOptions: ClarificationOption[],
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<string> {
  try {
    if (clarificationOptions.length > 0) {
      const other = { label: "Other", value: "__neoask_other__", description: null, index: clarificationOptions.length };
      const selected = await promptForRichChoice({
        title: question,
        choices: [...clarificationOptions.map((option, index) => ({ ...option, index })), other],
        renderChoice: (item) => `${item.index + 1}. ${item.label}${item.description === null ? "" : ` - ${item.description}`}`,
        header:
          screen === undefined ? undefined : (
            <ProposalScreen
              request={options.request}
              proposal={screen.proposal}
              safety={screen.safety}
              stdin={options.stdin}
              width={streamColumns(options.output)}
              followUpNotes={screen.followUpNotes ?? []}
            />
          ),
        output: options.output,
        input: options.input,
        cancelValue: other,
        hotkeyFor: (_item, index) => String(index + 1)
      });
      if (selected.value !== other.value) return selected.value;
    }

    return await promptForRichInput({
      title: clarificationOptions.length > 0 ? "Other" : question,
      initialValue: "",
      submitLabel: "Continue",
      output: options.output,
      input: options.input,
      header:
        screen === undefined ? undefined : (
          <ProposalScreen
            request={options.request}
            proposal={screen.proposal}
            safety={screen.safety}
            stdin={options.stdin}
            width={streamColumns(options.output)}
            followUpNotes={screen.followUpNotes ?? []}
          />
        )
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForClarification(question, clarificationOptions);
  }
}

export async function promptForRichFollowUp(
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<string> {
  try {
    return await promptForRichInput({
      title: "Follow-up",
      initialValue: "",
      submitLabel: "Ask model",
      output: options.output,
      input: options.input,
      header:
        screen === undefined ? undefined : (
          <ProposalScreen
            request={options.request}
            proposal={screen.proposal}
            safety={screen.safety}
            stdin={options.stdin}
            width={streamColumns(options.output)}
            followUpNotes={screen.followUpNotes ?? []}
          />
        )
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForFollowUp();
  }
}
