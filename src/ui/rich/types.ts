import type { Writable } from "node:stream";
import { render } from "ink";
import type { UIConfig } from "../../core/config.js";
import type { CommandProposal } from "../../llm/schema.js";
import type { StdinContext } from "../../llm/types.js";
import type { SafetyCheckResult } from "../../safety/types.js";
import type { FollowUpNote } from "../followUp.js";

export type OutputStream = Writable & { isTTY?: boolean; columns?: number };
export type InputStream = NodeJS.ReadStream & { isTTY?: boolean };

export interface RichPromptOptions {
  request: string;
  stdin?: StdinContext | undefined;
  output: OutputStream;
  input?: InputStream | undefined;
  ui: UIConfig;
}

export interface RichProposalState {
  proposal: CommandProposal;
  safety?: SafetyCheckResult | undefined;
  followUpNotes?: FollowUpNote[];
}

export function renderOptions(options: { output: OutputStream; input?: InputStream | undefined }): Parameters<typeof render>[1] {
  return {
    stdout: options.output as NodeJS.WriteStream,
    stderr: options.output as NodeJS.WriteStream,
    stdin: options.input ?? process.stdin,
    exitOnCtrlC: false
  };
}

export function streamColumns(stream: OutputStream): number {
  return stream.columns ?? process.stdout.columns ?? 100;
}
