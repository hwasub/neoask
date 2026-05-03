import { describe, expect, test } from "bun:test";
import { Readable, Writable } from "node:stream";
import { runAskFlow } from "../../src/commands/ask.js";
import { NeoaskConfigSchema, type NeoaskConfig } from "../../src/core/config.js";
import type { ExecutionResult } from "../../src/core/executor.js";
import type { HistoryEntry } from "../../src/core/history.js";
import type { CommandProposal } from "../../src/llm/schema.js";
import type { LLMBackend } from "../../src/llm/types.js";
import type { SafetyCheckResult, SafetyEngine } from "../../src/safety/types.js";

describe("ask --dry-run", () => {
  test("runs safety check, displays result, and skips execution", async () => {
    const history: HistoryEntry[] = [];
    let executed = false;
    const safety = sequenceSafety([allow()]);
    const output = captureSink();

    await runAskFlow(
      "show current branch",
      { dryRun: true },
      {
        config: testConfig(),
        llm: fakeLLM(testCommand("git status")),
        safety,
        output,
        stdinStream: tty(),
        execute: async () => {
          executed = true;
          return execResult("git status");
        },
        appendHistory: async (entry) => {
          history.push(entry);
        }
      }
    );

    expect(safety.calls).toEqual(["git status"]);
    expect(executed).toBe(false);
    expect(output.text()).toContain("(dry-run, not executed)");
    expect(history.at(-1)?.decision).toBe("cancelled");
    expect(history.at(-1)?.safety?.verdict).toBe("allow");
  });
});

function testConfig(): NeoaskConfig {
  return {
    ...NeoaskConfigSchema.parse({}),
    history: { enabled: true, path: "/tmp/neoask-test-dry-run.jsonl", maxStdoutPreviewBytes: 8192, maxStderrPreviewBytes: 8192 }
  };
}

function testCommand(commandText: string): CommandProposal {
  return {
    intent: "test",
    command: commandText,
    executionMode: "argv",
    argv: { program: commandText.split(" ")[0] ?? commandText, args: commandText.split(" ").slice(1) },
    cwdRequired: false,
    explanation: "test",
    placeholders: [],
    alternatives: [],
    requiresClarification: false,
    clarificationQuestion: null,
    clarificationOptions: []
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
        inputSummary: null,
        citations: [],
        warnings: [],
        requiresClarification: false,
        clarificationQuestion: null,
        clarificationOptions: []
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

function captureSink(): Writable & { text: () => string } {
  const chunks: string[] = [];
  const stream = new Writable({
    write(chunk, _encoding, callback) {
      chunks.push(String(chunk));
      callback();
    }
  });
  return Object.assign(stream, { text: () => chunks.join("") });
}

function tty(): Readable & { isTTY?: boolean } {
  const stream = Readable.from([]) as Readable & { isTTY?: boolean };
  stream.isTTY = true;
  return stream;
}
