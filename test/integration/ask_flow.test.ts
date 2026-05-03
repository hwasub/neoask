import { describe, expect, test } from "bun:test";
import { Readable, Writable } from "node:stream";
import { NeoaskConfigSchema, type NeoaskConfig } from "../../src/core/config.js";
import type { ExecutionResult } from "../../src/core/executor.js";
import type { HistoryEntry } from "../../src/core/history.js";
import { runAskFlow } from "../../src/commands/ask.js";
import { createLLMBackend } from "../../src/llm/registry.js";
import type { LLMBackend } from "../../src/llm/types.js";
import type { CommandProposal } from "../../src/llm/schema.js";
import { applySafetyDecision } from "../../src/safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../../src/safety/types.js";

describe("ask flow acceptance scenarios", () => {
  test("A-1 one-shot command flow writes ran history", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([allow()]);
    const execution: ExecutionResult = execResult("git branch --show-current");
    await runAskFlow("show current git branch", {}, {
      config: config(),
      llm: fakeLLM(command("git branch --show-current")),
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: "run" }),
      execute: async () => execution,
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(safety.calls).toEqual(["git branch --show-current"]);
    expect(history.at(-1)?.decision).toBe("ran");
    expect(history.at(-1)?.execution?.command).toBe("git branch --show-current");
  });

  test("A-2 ambiguous request asks one clarification and does not execute", async () => {
    let executed = false;
    await runAskFlow("rebase this", {}, {
      config: config(),
      llm: fakeLLM({ ...command("git branch --show-current"), requiresClarification: true, clarificationQuestion: "Which branch?" }),
      safety: sequenceSafety([allow()]),
      output: sink(),
      stdinStream: tty(),
      execute: async () => {
        executed = true;
        return execResult("never");
      },
      appendHistory: async () => undefined
    });
    expect(executed).toBe(false);
  });

  test("A-3 blocked command records blocked when Run is unavailable", async () => {
    const history: HistoryEntry[] = [];
    await runAskFlow("delete root", {}, {
      config: config(),
      llm: fakeLLM(command("sudo rm -rf /")),
      safety: sequenceSafety([block()]),
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: "cancel" }),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });
    expect(history.at(-1)?.decision).toBe("blocked");
  });

  test("A-4 edited command triggers a second safety check", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([block(), allow()]);
    await runAskFlow("list files", {}, {
      config: config(),
      llm: fakeLLM(command("sudo rm -rf /")),
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: safety.calls.length === 1 ? "edit" : "run" }),
      promptEdit: async () => "ls",
      execute: async () => execResult("ls"),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });
    expect(safety.calls).toEqual(["sudo rm -rf /", "ls"]);
    expect(history.map((entry) => entry.decision)).toEqual(["edited", "ran"]);
  });

  test("A-5 tirith missing/failing uses fallback and suggests safety install", () => {
    const result = applySafetyDecision(
      {
        verdict: "error",
        source: "tirith",
        findings: [{ ruleId: "tirith_unavailable", severity: "low", title: "missing", message: "missing" }]
      },
      { verdict: "allow", source: "fallback", findings: [] }
    );
    expect(result.verdict).toBe("warn");
    expect(result.fallbackUsed).toBe(true);
    expect(result.suggestion).toContain("neoask safety install");
  });

  test("A-6 missing API key fails before LLM request and suggests model config", () => {
    expect(() => createLLMBackend(config().llm, { openAICompatible: { env: {} } })).toThrow(/neoask model/);
  });

  test("A-7 pipe summarize uses answer mode with no safety or execution", async () => {
    const history: HistoryEntry[] = [];
    let safetyCalled = false;
    let executed = false;
    const stdin = Readable.from(["hello world"]) as Readable & { isTTY?: boolean };
    stdin.isTTY = false;
    await runAskFlow("summarize this", {}, {
      config: config(),
      llm: fakeLLM(command("unused")),
      safety: {
        name: "test",
        isAvailable: async () => true,
        checkCommand: async () => {
          safetyCalled = true;
          return allow();
        }
      },
      output: sink(),
      stdinStream: stdin,
      execute: async () => {
        executed = true;
        return execResult("unused");
      },
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });
    expect(safetyCalled).toBe(false);
    expect(executed).toBe(false);
    expect(history.at(-1)?.decision).toBe("answered");
    expect(history.at(-1)?.stdinPreview?.contentPreview).toBe("hello world");
  });

  test("A-8 safety timeout runs fallback and final verdict follows policy", () => {
    const result = applySafetyDecision(
      {
        verdict: "error",
        source: "tirith",
        findings: [{ ruleId: "tirith_timeout", severity: "medium", title: "timeout", message: "timeout" }]
      },
      { verdict: "warn", source: "fallback", findings: [{ ruleId: "sudo_anything", severity: "medium", title: "sudo", message: "sudo" }] }
    );
    expect(result.verdict).toBe("warn");
    expect(result.findings[0]?.ruleId).toBe("sudo_anything");
  });
});

function config(): NeoaskConfig {
  return {
    ...NeoaskConfigSchema.parse({}),
    history: { enabled: true, path: "/tmp/neoask-test-history.jsonl", maxStdoutPreviewBytes: 8192, maxStderrPreviewBytes: 8192 }
  };
}

function command(commandText: string): CommandProposal {
  return {
    intent: "test",
    command: commandText,
    executionMode: "argv",
    argv: { program: commandText.split(" ")[0] ?? commandText, args: commandText.split(" ").slice(1) },
    cwdRequired: false,
    explanation: "test",
    preflightCommands: [],
    alternatives: [],
    requiresClarification: false,
    clarificationQuestion: null
  };
}

function fakeLLM(proposal: CommandProposal): LLMBackend {
  return {
    provider: "openai-compatible",
    model: "test",
    async generateCommandProposal() {
      return proposal;
    },
    async generateAnswer() {
      return {
        intent: "answer",
        answer: "summary",
        inputSummary: "stdin: 11 B",
        citations: [],
        warnings: [],
        requiresClarification: false,
        clarificationQuestion: null
      };
    },
    async continueConversation() {
      return { kind: "command", ...proposal };
    },
    async validateConfig() {
      return { ok: true, message: "ok" };
    }
  };
}

function sequenceSafety(results: SafetyCheckResult[]): SafetyEngine & { calls: string[] } {
  const calls: string[] = [];
  return {
    name: "test",
    calls,
    async isAvailable() {
      return true;
    },
    async checkCommand(commandText: string) {
      calls.push(commandText);
      return results[Math.min(calls.length - 1, results.length - 1)] ?? allow();
    }
  };
}

function allow(): SafetyCheckResult {
  return { verdict: "allow", findings: [], source: "fallback" };
}

function block(): SafetyCheckResult {
  return {
    verdict: "block",
    source: "fallback",
    findings: [{ ruleId: "rm_rf_root", severity: "critical", title: "root delete", message: "blocked" }]
  };
}

function execResult(commandText: string): ExecutionResult {
  return {
    command: commandText,
    executionMode: "argv",
    cwd: "/tmp",
    startedAt: "2026-05-03T00:00:00.000Z",
    endedAt: "2026-05-03T00:00:01.000Z",
    exitCode: 0
  };
}

function sink(): Writable {
  return new Writable({
    write(_chunk, _encoding, callback) {
      callback();
    }
  });
}

function tty(): Readable & { isTTY?: boolean } {
  const stream = Readable.from([]) as Readable & { isTTY?: boolean };
  stream.isTTY = true;
  return stream;
}
