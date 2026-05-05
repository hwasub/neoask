import type { NeoaskConfig } from "../core/config.js";
import type { LLMBackend } from "../llm/types.js";
import { detectExecutionMode, parseSimpleArgv } from "../utils/shell.js";

export function createDryRunBackend(provider: NeoaskConfig["llm"]["provider"], model: string): LLMBackend {
  return {
    provider,
    model,
    async generateCommandProposal(input) {
      const executionMode = detectExecutionMode(input.userPrompt);
      const argv = executionMode === "argv" ? parseSimpleArgv(input.userPrompt) : null;
      return {
        intent: "dry-run",
        command: input.userPrompt,
        executionMode,
        argv,
        cwdRequired: false,
        explanation: "Dry run proposal; no command will be executed.",
        placeholders: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async generateAnswer(input) {
      return {
        intent: "dry-run-answer",
        answer: input.stdin?.contentPreview ?? "Dry run answer mode; no command will be executed.",
        inputSummary: input.stdin?.present === true ? `stdin: ${input.stdin.bytes} bytes received` : null,
        citations: [],
        warnings: input.stdin?.truncated === true ? ["input was truncated"] : [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async continueConversation() {
      return {
        kind: "command",
        intent: "dry-run",
        command: "true",
        executionMode: "argv",
        argv: { program: "true", args: [] },
        cwdRequired: false,
        explanation: "Dry run follow-up proposal.",
        placeholders: [],
        alternatives: [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      };
    },
    async validateConfig() {
      return { ok: true, message: "dry-run" };
    }
  };
}
