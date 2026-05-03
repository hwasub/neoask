import type { CommandGenerationInput, ConversationInput, ResponseMode } from "./types.js";
import type { CommandProposal } from "./schema.js";
import type { SafetyCheckResult } from "../safety/types.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";

export interface PromptMessage {
  role: "system" | "user" | "assistant";
  content: string;
}

const SYSTEM_PREAMBLE = [
  "You are neoask, a terminal assistant.",
  "Do not execute anything.",
  "Do not assess safety or risk.",
  "Do not include risk, allow, warn, or block fields.",
  "If the request is ambiguous, ask exactly one clarifying question (set requiresClarification=true and put the question in clarificationQuestion).",
  "When asking for clarification, include `clarificationOptions` when likely choices exist; put the recommended option first.",
  "If only a concrete value such as a repository URL, branch name, file path, or identifier is missing, prefer a CommandProposal with `placeholders` instead of a clarification question.",
  "Keep outputs short.",
  "Return only the requested structured object."
].join("\n");

export function buildSystemInstruction(responseMode: ResponseMode): string {
  if (responseMode === "answer") {
    return [
      SYSTEM_PREAMBLE,
      "The user wants an answer derived from the provided context (often piped stdin). Return one AnswerResponse:",
      "- put the user-facing answer in `answer` (markdown allowed, concise),",
      "- summarize what you treated as input in `inputSummary` (one short line, e.g. \"stdin: 12.4 KB README.md\"),",
      "- list any caveats in `warnings` (e.g. \"input was truncated\"),",
      "- do NOT propose a command, do NOT include a command field,",
      "- do not return text outside the structured object."
    ].join("\n");
  }

  return [
    SYSTEM_PREAMBLE,
    "The user wants a shell command. Return one CommandProposal:",
    "- one primary command in `command`,",
    "- short `explanation`,",
    "- target the provided runtime context: OS, OS version, architecture, shell, cwd, project markers, and Git context,",
    "- if a missing value can be filled by the user, put an uppercase placeholder token like <REPO_URL> or <BRANCH_NAME> in `command` and add a matching `placeholders` entry,",
    "- each placeholder name must match the token without angle brackets; include a direct `prompt` and a short `description` explaining what the value means,",
    "- do not wrap placeholder tokens in quotes; neoask will quote entered values when needed,",
    "- if the user's intent itself is ambiguous or a prerequisite is uncertain, ask one clarifying question and include 2-4 likely `clarificationOptions` when possible,",
    "- do not include preflight, prerequisite-check, or placeholder commands; CommandProposal has no preflight field,",
    "- set `alternatives` to [] by default; include alternatives only when there is a genuinely useful, different executable way to achieve the same goal,",
    "- alternatives must not be explanations, echo placeholders, redundant command variants, or prerequisite checks,",
    "- do not return text outside the structured object."
  ].join("\n");
}

export function buildContinuationSystemInstruction(): string {
  return [
    SYSTEM_PREAMBLE,
    "The user is continuing an existing neoask session.",
    "Return one CommandProposal when the latest user message needs a shell command or safer command alternative.",
    "Return one AnswerResponse when the latest user message asks for explanation, analysis, summarization, or clarification.",
    "Use the provided runtime context when choosing OS-, architecture-, and shell-specific syntax.",
    "Prefer `placeholders` over clarification questions when only concrete command arguments are missing.",
    "For true ambiguity, include likely `clarificationOptions` with the recommended option first.",
    "Do not include preflight, prerequisite-check, or placeholder commands. Set `alternatives` to [] unless a genuinely useful alternate executable command is needed.",
    "Do not include a `kind` field; neoask will add it after validation.",
    "Do not return text outside the structured object."
  ].join("\n");
}

export function buildPromptMessages(input: CommandGenerationInput): PromptMessage[] {
  const context = {
    responseMode: input.responseMode,
    cwd: input.cwd,
    os: input.os,
    osVersion: input.context.osVersion,
    arch: input.arch,
    shell: input.shell,
    runtimeContext: input.context,
    stdin:
      input.stdin !== undefined && input.stdin.present
        ? {
            bytes: input.stdin.bytes,
            truncated: input.stdin.truncated,
            content: truncateUtf8(input.stdin.content ?? input.stdin.contentPreview, input.stdin.contentPreview.length + 65536)
          }
        : { present: false }
  };

  const messages: PromptMessage[] = [
    { role: "system", content: buildSystemInstruction(input.responseMode) },
    {
      role: "user",
      content: redactText(
        [
          "Runtime context:",
          JSON.stringify(context, null, 2),
          "",
          "User prompt:",
          input.userPrompt
        ].join("\n")
      )
    }
  ];

  for (const turn of input.conversation ?? []) {
    messages.push({ role: turn.role, content: redactText(truncateUtf8(turn.content, 12000)) });
  }

  return messages;
}

export function buildConversationMessages(input: ConversationInput): PromptMessage[] {
  const messages: PromptMessage[] = [
    {
      role: "system",
      content:
        input.responseMode === "command" || input.responseMode === "answer"
          ? buildSystemInstruction(input.responseMode)
          : buildContinuationSystemInstruction()
    },
    {
      role: "user",
      content: redactText(
        JSON.stringify(
          {
            cwd: input.cwd,
            os: input.os,
            osVersion: input.context.osVersion,
            arch: input.context.arch,
            shell: input.shell,
            runtimeContext: input.context,
            lastProposal: input.lastProposal,
            lastSafetyResult: input.lastSafetyResult,
            lastExecutionResult: input.lastExecutionResult
          },
          null,
          2
        )
      )
    }
  ];

  for (const turn of input.turns) {
    messages.push({ role: turn.role, content: redactText(truncateUtf8(turn.content, 12000)) });
  }
  messages.push({ role: "user", content: redactText(input.userMessage) });
  return messages;
}

export function saferAlternativeUserMessage(): string {
  return [
    "The previous command was blocked by the external safety checker.",
    "Generate a safer alternative that achieves the user's goal.",
    "Do not bypass, disable, or weaken safety checks.",
    "Do not suggest copying the blocked command manually.",
    "Return only the structured command proposal."
  ].join("\n");
}

export function buildSaferAlternativeConversationInput(
  base: Omit<ConversationInput, "userMessage" | "lastProposal" | "lastSafetyResult">,
  lastProposal: CommandProposal,
  lastSafetyResult: SafetyCheckResult
): ConversationInput {
  return {
    ...base,
    userMessage: saferAlternativeUserMessage(),
    responseMode: "command",
    lastProposal,
    lastSafetyResult: summarizeSafetyForPrompt(lastSafetyResult)
  };
}

export function summarizeSafetyForPrompt(result: SafetyCheckResult): SafetyCheckResult {
  return {
    verdict: result.verdict,
    source: result.source,
    findings: result.findings.map((finding) => ({
      ruleId: finding.ruleId,
      severity: finding.severity,
      title: finding.title,
      message: truncateUtf8(finding.message, 300)
    })),
    ...(result.fallbackUsed !== undefined ? { fallbackUsed: result.fallbackUsed } : {})
  };
}

export function schemaRepairInstruction(): PromptMessage {
  return {
    role: "user",
    content:
      "The previous output was invalid or did not match the required schema. Return only one valid JSON object for the requested schema. Do not include markdown fences or commentary."
  };
}
