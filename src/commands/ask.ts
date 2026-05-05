import { loadConfig } from "../core/config.js";
import { collectRuntimeContext, readStdin } from "../core/context.js";
import { appendHistoryEntry, type HistoryEntry } from "../core/history.js";
import { formatLLMDebugEvent } from "../llm/debug.js";
import { createLLMBackend } from "../llm/registry.js";
import { AnswerResponseSchema, CommandProposalSchema } from "../llm/schema.js";
import type { ResponseMode, StdinContext } from "../llm/types.js";
import { createSafetyEngine } from "../safety/registry.js";
import { renderAnswer } from "../ui/answer.js";
import { formatUserFacingError, UserCancelledError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";
import { runCommandMode } from "./askCommandFlow.js";
import { createDryRunBackend } from "./askDryRun.js";
import { baseHistoryEntry } from "./askHistory.js";
import { maybeCreateRichUI, withModelStatus } from "./askRichRuntime.js";
import type { AskCliOptions, AskFlowDependencies } from "./askTypes.js";

export type { AskCliOptions, AskFlowDependencies } from "./askTypes.js";

export async function runAskFlow(
  request: string,
  options: AskCliOptions = {},
  dependencies: AskFlowDependencies = {}
): Promise<void> {
  const output = dependencies.output ?? process.stdout;
  const errorOutput = dependencies.errorOutput ?? process.stderr;
  const config = dependencies.config ?? (await loadConfig(dependencies.configPath));
  const ui = { ...config.ui, mode: options.rich === true ? "rich" : options.plain === true ? "plain" : config.ui.mode };
  const stdinConfig = { ...config.stdin, enabled: options.stdin ?? config.stdin.enabled };
  const stdin = await readStdin(stdinConfig, dependencies.stdinStream !== undefined ? { stream: dependencies.stdinStream } : {});
  const responseMode = decideResponseMode(request, stdin, options);
  const cwd = dependencies.cwd ?? process.cwd();
  const contextOptions = {
    cwd,
    userPrompt: request,
    ...(dependencies.env !== undefined ? { env: dependencies.env } : {})
  };
  const context = await collectRuntimeContext(config.context, contextOptions);
  const llm =
    dependencies.llm ??
    (options.dryRun
      ? createDryRunBackend(config.llm.provider, config.llm.model)
      : createLLMBackend(config.llm, {
          ...(options.verbose === true ? { debug: (event) => errorOutput.write(`${formatLLMDebugEvent(event)}\n`) } : {})
        }));
  const appendHistory =
    dependencies.appendHistory ??
    ((entry: HistoryEntry) => (config.history.enabled ? appendHistoryEntry(config.history.path, entry) : Promise.resolve()));
  const rich = await maybeCreateRichUI(request, stdin, ui, output, errorOutput, dependencies.stdinStream, dependencies.env, options.verbose);

  if (responseMode === "answer") {
    const answer = AnswerResponseSchema.parse(
      await withModelStatus(
        "Asking model",
        () =>
          llm.generateAnswer({
            userPrompt: request,
            responseMode,
            cwd,
            os: context.os,
            arch: context.arch,
            shell: context.shell,
            context,
            stdin
          }),
        errorOutput,
        options.verbose,
        rich
      )
    );

    if (answer.requiresClarification) {
      output.write(`${answer.clarificationQuestion ?? "Clarification required."}\n`);
      return;
    }

    output.write(`${renderAnswer(answer, stdin)}\n`);
    if (options.dryRun === true) return;
    await appendHistory(baseHistoryEntry(config, request, responseMode, cwd, stdin, { answer, decision: "answered" }));
    return;
  }

  const safety = dependencies.safety ?? createSafetyEngine(config.safety);
  const proposal = CommandProposalSchema.parse(
    await withModelStatus(
      "Asking model",
      () =>
        llm.generateCommandProposal({
          userPrompt: request,
          responseMode,
          cwd,
          os: context.os,
          arch: context.arch,
          shell: context.shell,
          context,
          stdin
        }),
        errorOutput,
        options.verbose,
        rich
      )
    );
  await runCommandMode({
    request,
    options,
    dependencies,
    config,
    responseMode,
    cwd,
    context,
    stdin,
    llm,
    safety,
    output,
    errorOutput,
    ui,
    appendHistory,
    rich
  }, proposal);
}

export function decideResponseMode(request: string, stdin: StdinContext, options: AskCliOptions): ResponseMode {
  if (options.command === true) return "command";
  if (options.answer === true) return "answer";
  if (stdin.present && /\b(?:summari[sz]e|explain|extract|rewrite|analy[sz]e|review|describe)\b/i.test(request)) return "answer";
  return "command";
}

export async function runAskCommand(request: string, options: AskCliOptions = {}): Promise<void> {
  try {
    await runAskFlow(request, options);
  } catch (error) {
    if (error instanceof UserCancelledError) {
      process.stderr.write("Cancelled\n");
      process.exitCode = 0;
      return;
    }
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
