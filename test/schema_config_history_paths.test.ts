import { describe, expect, test } from "bun:test";
import { chmod, mkdtemp, stat, writeFile } from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { mergeModelConfig, NeoaskConfigSchema, saveConfig } from "../src/core/config.js";
import { appendHistoryEntry, readHistoryEntries, type HistoryEntry } from "../src/core/history.js";
import { getNeoaskPaths } from "../src/core/paths.js";
import { redactConfigForDisplay, resolveConfigEditor } from "../src/commands/config.js";
import { DEFAULT_LLM_PROVIDER, getProviderDefaults } from "../src/llm/providerDefaults.js";
import { CommandProposalSchema, AnswerResponseSchema, LLMResponseSchema, type CommandProposal } from "../src/llm/schema.js";
import { openAICompatibleSafeDefaults, parseApiKeyInput } from "../src/ui/modelSetup.js";
import {
  ConfigError,
  ExecutionError,
  formatUserFacingError,
  LLMError,
  SafetyError,
  SchemaValidationError,
  UserCancelledError
} from "../src/utils/errors.js";
import { redactText } from "../src/utils/redact.js";

const proposal: CommandProposal = {
  intent: "inspect branch",
  command: "git branch --show-current",
  executionMode: "argv",
  argv: { program: "git", args: ["branch", "--show-current"] },
  cwdRequired: false,
  explanation: "Shows the current Git branch.",
  placeholders: [],
  alternatives: [],
  requiresClarification: false,
  clarificationQuestion: null,
  clarificationOptions: []
};

describe("schemas and config", () => {
  test("CommandProposalSchema accepts valid proposals and rejects forbidden safety fields", () => {
    expect(CommandProposalSchema.parse(proposal).command).toBe("git branch --show-current");
    expect(
      CommandProposalSchema.parse({
        ...proposal,
        command: "git clone <REPO_URL>",
        placeholders: [{ name: "REPO_URL", prompt: "Repository URL", description: "The Git repository URL.", defaultValue: null }]
      }).placeholders[0]?.description
    ).toBe("The Git repository URL.");
    expect(CommandProposalSchema.safeParse({ ...proposal, risk: "low" }).success).toBe(false);
    expect(CommandProposalSchema.safeParse({ ...proposal, safety: { verdict: "allow" } }).success).toBe(false);
    expect(CommandProposalSchema.safeParse({ ...proposal, command: "" }).success).toBe(false);
  });

  test("AnswerResponseSchema accepts valid answers and rejects command/risk fields", () => {
    const answer = AnswerResponseSchema.parse({
      intent: "summarize",
      answer: "Short summary.",
      inputSummary: "stdin: 10 B",
      requiresClarification: false,
      clarificationQuestion: null
    });
    expect(answer.citations).toEqual([]);
    expect(AnswerResponseSchema.safeParse({ ...answer, command: "ls" }).success).toBe(false);
    expect(AnswerResponseSchema.safeParse({ ...answer, allow: true }).success).toBe(false);
    expect(AnswerResponseSchema.safeParse({ ...answer, answer: "" }).success).toBe(false);
  });

  test("LLMResponseSchema discriminates by kind", () => {
    expect(LLMResponseSchema.parse({ kind: "command", ...proposal }).kind).toBe("command");
    expect(
      LLMResponseSchema.parse({
        kind: "answer",
        intent: "summarize",
        answer: "Done.",
        inputSummary: null,
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
      }).kind
    ).toBe("answer");
    expect(LLMResponseSchema.safeParse({ ...proposal }).success).toBe(false);
  });

  test("config defaults include top-level stdin", () => {
    const config = NeoaskConfigSchema.parse({});
    expect(config.stdin).toEqual({ enabled: true, maxBytes: 65536, historyPreviewBytes: 4096 });
    expect("stdin" in config.context).toBe(false);
    expect(config.llm.provider).toBe(DEFAULT_LLM_PROVIDER);
    expect(config.llm.apiKeyEnv).toBe("OPENROUTER_API_KEY");
  });

  test("provider defaults centralize OpenRouter metadata", () => {
    const defaults = getProviderDefaults("openai-compatible", {
      OPENROUTER_API_MODEL: "openrouter/test-model"
    });

    expect(defaults.model).toBe("openrouter/test-model");
    expect(defaults.apiKeyEnv).toBe("OPENROUTER_API_KEY");
    expect(defaults.baseUrl).toBe("https://openrouter.ai/api/v1");
    expect(defaults.capabilities).toEqual({
      structuredOutput: false,
      toolUse: false,
      jsonMode: false,
      streaming: true
    });
    expect(NeoaskConfigSchema.parse({ llm: { provider: "openai-compatible" } }).llm.baseUrl).toBe(defaults.baseUrl);
  });

  test("typed errors have stable names", () => {
    for (const ErrorClass of [ConfigError, LLMError, SchemaValidationError, SafetyError, ExecutionError, UserCancelledError]) {
      expect(new ErrorClass("x").name).toBe(ErrorClass.name);
    }
  });

  test("redaction removes common secret shapes", () => {
    const redacted = redactText("Authorization: Bearer abcdefghijklmnop OPENAI_API_KEY=sk-secret123456789");
    expect(redacted).toContain("[REDACTED]");
    expect(redacted).not.toContain("sk-secret123456789");
    expect(redacted).not.toContain("abcdefghijklmnop");
  });

  test("model setup helpers preserve unrelated config and OpenAI-compatible defaults", () => {
    const config = NeoaskConfigSchema.parse({
      safety: { engine: "fallback" },
      ui: { compact: true }
    });
    const nextModel = NeoaskConfigSchema.parse({ llm: { provider: "anthropic", model: "claude-opus-4-7" } }).llm;
    const merged = mergeModelConfig(config, nextModel);

    expect(merged.llm.provider).toBe("anthropic");
    expect(merged.safety).toEqual(config.safety);
    expect(merged.ui).toEqual(config.ui);
    expect(openAICompatibleSafeDefaults()).toEqual({
      structuredOutput: false,
      toolUse: false,
      jsonMode: false,
      streaming: true
    });
  });

  test("model setup API key parser supports environment and inline keys", () => {
    expect(parseApiKeyInput("env:OPENROUTER_API_KEY", null)).toEqual({ apiKey: null, apiKeyEnv: "OPENROUTER_API_KEY" });
    expect(parseApiKeyInput("", "OPENAI_API_KEY")).toEqual({ apiKey: null, apiKeyEnv: "OPENAI_API_KEY" });
    expect(parseApiKeyInput("local", "OPENROUTER_API_KEY")).toEqual({ apiKey: "local", apiKeyEnv: null });
  });

  test("config display redacts inline API keys without changing env references", () => {
    const config = NeoaskConfigSchema.parse({ llm: { apiKey: "sk-secret123456789", apiKeyEnv: null } });
    const display = redactConfigForDisplay(config);
    expect(display.llm.apiKey).toBe("[REDACTED]");
    expect(display.llm.apiKeyEnv).toBe(config.llm.apiKeyEnv);
    expect(JSON.stringify(display)).not.toContain("sk-secret123456789");
  });

  test("config editor resolution honors VISUAL EDITOR and platform fallbacks", () => {
    expect(resolveConfigEditor("/tmp/config.json", { VISUAL: "code --wait", EDITOR: "vim" }, "linux")).toEqual({
      file: "code",
      args: ["--wait", "/tmp/config.json"]
    });
    expect(resolveConfigEditor("/tmp/config.json", { EDITOR: "vim" }, "linux")).toEqual({ file: "vim", args: ["/tmp/config.json"] });
    expect(resolveConfigEditor("/tmp/config.json", {}, "darwin")).toEqual({ file: "open", args: ["-W", "/tmp/config.json"] });
    expect(resolveConfigEditor("C:\\config.json", {}, "win32")).toEqual({ file: "notepad", args: ["C:\\config.json"] });
  });

  test("user-facing errors use type-specific next steps", () => {
    expect(formatUserFacingError(new SafetyError("Checksum mismatch."))).toContain("neoask safety status");
    expect(formatUserFacingError(new ExecutionError("Command failed."))).toContain("Edit command");
    expect(formatUserFacingError(new ConfigError("Missing key."))).toContain("neoask model");
    expect(formatUserFacingError(new UserCancelledError())).not.toContain("neoask model");
  });

  test("user-facing errors do not duplicate provider and model lines", () => {
    const formatted = formatUserFacingError(
      new LLMError("Model validation failed.\n\nReason: authentication failed.\n\nRun `neoask model` to configure a provider.", {
        provider: "openai",
        model: "gpt-5.2"
      })
    );
    expect(formatted.match(/^Provider:/gm)).toHaveLength(1);
    expect(formatted.match(/^Model:/gm)).toHaveLength(1);
  });
});

describe("history and paths", () => {
  test("history append/read round-trips and redacts secrets", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-history-"));
    const file = path.join(dir, "history.jsonl");
    const entry: HistoryEntry = {
      id: "1",
      timestamp: "2026-05-03T00:00:00.000Z",
      cwd: dir,
      os: "darwin",
      shell: "zsh",
      userPrompt: "use OPENAI_API_KEY=sk-secret123456789",
      responseMode: "command",
      proposal,
      safety: { verdict: "allow", findings: [], source: "fallback" },
      decision: "ran",
      execution: {
        command: proposal.command,
        executionMode: "argv",
        cwd: dir,
        startedAt: "2026-05-03T00:00:00.000Z",
        endedAt: "2026-05-03T00:00:01.000Z",
        exitCode: 0,
        stdoutPreview: "token=abc1234567890000"
      },
      provider: "openai-compatible",
      model: "openrouter/auto"
    };
    await appendHistoryEntry(file, entry);
    const read = await readHistoryEntries(file);
    expect(read).toHaveLength(1);
    expect(read[0]?.userPrompt).toContain("[REDACTED]");
    expect(read[0]?.decision).toBe("ran");
  });

  test("history reader drops legacy preflight proposal fields", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-history-legacy-"));
    const file = path.join(dir, "history.jsonl");
    await writeFile(
      file,
      `${JSON.stringify({
        id: "legacy",
        timestamp: "2026-05-03T00:00:00.000Z",
        cwd: dir,
        os: "darwin",
        shell: "zsh",
        userPrompt: "status",
        responseMode: "command",
        proposal: { ...proposal, preflightCommands: [{ command: "pwd", reason: "legacy field" }] },
        safety: { verdict: "allow", findings: [], source: "fallback" },
        decision: "cancelled",
        provider: "openai-compatible",
        model: "openrouter/auto"
      })}\n`
    );

    const read = await readHistoryEntries(file);
    expect(read[0]?.proposal?.alternatives).toEqual([]);
    expect(JSON.stringify(read[0]?.proposal)).not.toContain("preflightCommands");
  });

  test("history append and config save enforce restrictive file permissions", async () => {
    if (process.platform === "win32") return;
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-perms-"));
    const historyFile = path.join(dir, "history.jsonl");
    const configFile = path.join(dir, "config.json");
    await writeFile(historyFile, "");
    await chmod(historyFile, 0o666);
    await appendHistoryEntry(historyFile, {
      id: "perms",
      timestamp: "2026-05-03T00:00:00.000Z",
      cwd: dir,
      os: "darwin",
      shell: "zsh",
      userPrompt: "status",
      responseMode: "command",
      proposal,
      safety: { verdict: "allow", findings: [], source: "fallback" },
      decision: "cancelled",
      provider: "openai-compatible",
      model: "openrouter/auto"
    });
    await saveConfig(NeoaskConfigSchema.parse({}), configFile);

    expect((await stat(historyFile)).mode & 0o777).toBe(0o600);
    expect((await stat(configFile)).mode & 0o777).toBe(0o600);
  });

  test("interrupted run fixture round-trips as decision ran with SIGINT", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-sigint-"));
    const file = path.join(dir, "history.jsonl");
    await appendHistoryEntry(file, {
      id: "sigint",
      timestamp: "2026-05-03T00:00:00.000Z",
      cwd: dir,
      os: "linux",
      shell: "bash",
      userPrompt: "sleep",
      responseMode: "command",
      proposal,
      safety: { verdict: "allow", findings: [], source: "fallback" },
      decision: "ran",
      execution: {
        command: "sleep 10",
        executionMode: "argv",
        cwd: dir,
        startedAt: "2026-05-03T00:00:00.000Z",
        endedAt: "2026-05-03T00:00:01.000Z",
        exitCode: null,
        signal: "SIGINT"
      },
      provider: "openai",
      model: "gpt-5.2"
    });
    expect((await readHistoryEntries(file))[0]?.execution?.signal).toBe("SIGINT");
  });

  test("paths resolve for darwin linux and windows", () => {
    expect(getNeoaskPaths({ platform: "darwin", homeDir: "/Users/me" }).configFile).toBe("/Users/me/.config/neoask/config.json");
    expect(getNeoaskPaths({ platform: "linux", homeDir: "/home/me" }).historyFile).toBe("/home/me/.local/share/neoask/history.jsonl");
    expect(
      getNeoaskPaths({
        platform: "windows",
        homeDir: "C:\\Users\\me",
        env: { APPDATA: "C:\\Users\\me\\AppData\\Roaming", LOCALAPPDATA: "C:\\Users\\me\\AppData\\Local" }
      }).tirithPath
    ).toBe("C:\\Users\\me\\AppData\\Local\\neoask\\bin\\tirith.exe");
  });
});
