import { Box, render } from "ink";
import type { CommandPlaceholder } from "../../llm/schema.js";
import { UserCancelledError } from "../../utils/errors.js";
import { promptForPlaceholderValues } from "../prompts.js";
import { CommandText, Header } from "./layout.js";
import { PlaceholderForm } from "./placeholderForm.js";
import { renderOptions, type RichPromptOptions, type RichProposalState } from "./types.js";

export async function promptForRichPlaceholderValues(
  placeholders: CommandPlaceholder[],
  options: RichPromptOptions,
  screen: RichProposalState
): Promise<Record<string, string>> {
  if (placeholders.length === 0) return {};
  try {
    return await new Promise<Record<string, string>>((resolve, reject) => {
      let instance: ReturnType<typeof render> | undefined;
      const finish = (values: Record<string, string>): void => {
        instance?.unmount();
        resolve(values);
      };
      const cancel = (): void => {
        instance?.unmount();
        reject(new UserCancelledError());
      };
      instance = render(
        <PlaceholderForm
          placeholders={placeholders}
          header={
            <Box flexDirection="column">
              <Header />
              <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
                <CommandText command={screen.proposal.command} />
              </Box>
            </Box>
          }
          onSubmit={finish}
          onCancel={cancel}
        />,
        renderOptions(options)
      );
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForPlaceholderValues(placeholders);
  }
}
