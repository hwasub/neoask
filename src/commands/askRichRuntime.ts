import type { Writable } from "node:stream";
import type { NeoaskConfig } from "../core/config.js";
import type { CommandProposal } from "../llm/schema.js";
import type { StdinContext } from "../llm/types.js";
import type { SafetyCheckResult } from "../safety/types.js";
import type { FollowUpNote } from "../ui/followUp.js";
import { shouldUseRichUI } from "../ui/runtime.js";
import { withStatus } from "../ui/status.js";

export type RichAskModule = typeof import("../ui/rich/ask.js");
export type RichPromptOptions = import("../ui/rich/ask.js").RichPromptOptions;

export interface RichRuntime {
  module: RichAskModule;
  options: RichPromptOptions;
}

export async function maybeCreateRichUI(
  request: string,
  stdin: StdinContext,
  ui: NeoaskConfig["ui"],
  output: Writable,
  errorOutput: Writable,
  stdinStream: (NodeJS.ReadableStream & { isTTY?: boolean }) | undefined,
  env: NodeJS.ProcessEnv | undefined,
  verbose: boolean | undefined
): Promise<RichRuntime | undefined> {
  const input = (stdinStream ?? process.stdin) as NodeJS.ReadStream & { isTTY?: boolean };
  const stdout = output as Writable & { isTTY?: boolean; columns?: number };
  const stderr = errorOutput as Writable & { isTTY?: boolean };
  if (!shouldUseRichUI({ ui, stdin: input, stdout, stderr, env, verbose })) return undefined;
  const module = await import("../ui/rich/ask.js");
  return {
    module,
    options: {
      request,
      stdin,
      output: stdout,
      input,
      ui
    }
  };
}

export function withModelStatus<T>(
  label: string,
  task: () => Promise<T>,
  stream: Writable,
  verbose: boolean | undefined,
  rich: RichRuntime | undefined,
  richScreen?: { proposal: CommandProposal; safety?: SafetyCheckResult | undefined; followUpNotes?: FollowUpNote[] }
): Promise<T> {
  if (verbose === true) return task();
  if (rich !== undefined) return rich.module.withRichStatus(label, task, rich.options, richScreen);
  return withStatus(label, task, { stream: stream as Writable & { isTTY?: boolean } });
}
