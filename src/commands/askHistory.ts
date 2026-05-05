import type { NeoaskConfig } from "../core/config.js";
import { createHistoryId, type HistoryEntry } from "../core/history.js";
import type { ResponseMode, StdinContext } from "../llm/types.js";
import { detectOS, detectShell } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";

export function baseHistoryEntry(
  config: NeoaskConfig,
  userPrompt: string,
  responseMode: ResponseMode,
  cwd: string,
  stdin: StdinContext,
  values: Pick<HistoryEntry, "decision"> & Partial<HistoryEntry>
): HistoryEntry {
  return {
    id: createHistoryId(),
    timestamp: new Date().toISOString(),
    cwd,
    os: detectOS(),
    shell: detectShell(),
    userPrompt: redactText(userPrompt),
    responseMode,
    provider: config.llm.provider,
    model: config.llm.model,
    ...(stdin.present
      ? {
          stdinPreview: {
            bytes: stdin.bytes,
            truncated: stdin.truncated,
            contentPreview: truncateUtf8(stdin.contentPreview, config.stdin.historyPreviewBytes)
          }
        }
      : {}),
    ...values
  };
}
