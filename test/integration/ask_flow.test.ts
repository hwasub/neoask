import { describe, expect, test } from "bun:test";
import { Readable, Writable } from "node:stream";
import { NeoaskConfigSchema, type NeoaskConfig } from "../../src/core/config.js";
import type { ExecutionResult } from "../../src/core/executor.js";
import type { HistoryEntry } from "../../src/core/history.js";
import { runAskFlow } from "../../src/commands/ask.js";
import { createLLMBackend } from "../../src/llm/registry.js";
import type { LLMBackend } from "../../src/llm/types.js";
import type { ConversationInput } from "../../src/llm/types.js";
import type { CommandProposal } from "../../src/llm/schema.js";
import { applySafetyDecision } from "../../src/safety/registry.js";
import type { SafetyCheckResult, SafetyEngine } from "../../src/safety/types.js";

describe("ask flow acceptance scenarios", () => {
  test("A-1 one-shot command flow writes ran history", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([allow()]);
    const execution: ExecutionResult = execResult("git branch --show-current");
    const output = captureSink();
    await runAskFlow("show current git branch", {}, {
      config: config(),
      llm: fakeLLM(command("git branch --show-current")),
      safety,
      output,
      stdinStream: tty(),
      promptDecision: async () => ({ type: "run" }),
      execute: async () => execution,
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(safety.calls).toEqual(["git branch --show-current"]);
    expect(output.text()).toContain("Executed command : git branch --show-current");
    expect(history.at(-1)?.decision).toBe("ran");
    expect(history.at(-1)?.execution?.command).toBe("git branch --show-current");
  });

  test("A-2 ambiguous request offers clarification choices and continues with the selected turn", async () => {
    let captured: ConversationInput | undefined;
    let promptOptions: Array<{ label: string; value: string }> = [];
    await runAskFlow("rebase this", {}, {
      config: config(),
      llm: {
        ...fakeLLM({
          ...command("git branch --show-current"),
          requiresClarification: true,
          clarificationQuestion: "Which branch?",
          clarificationOptions: [
            { label: "origin/main", value: "Rebase onto origin/main", description: "Use the tracked main branch." },
            { label: "Other branch", value: "Use a different branch", description: "Pick another branch name." }
          ]
        }),
        async continueConversation(input) {
          captured = input;
          return { kind: "command", ...command("git fetch origin main && git rebase origin/main") };
        }
      },
      safety: sequenceSafety([allow()]),
      output: sink(),
      stdinStream: tty(),
      promptClarification: async (_question, options) => {
        promptOptions = options;
        return options[0]?.value ?? "origin/main";
      },
      promptDecision: async () => ({ type: "run" }),
      execute: async () => {
        return execResult("git fetch origin main && git rebase origin/main");
      },
      appendHistory: async () => undefined
    });
    expect(promptOptions.map((option) => option.label)).toEqual(["origin/main", "Other branch"]);
    expect(captured?.userMessage).toBe("Rebase onto origin/main");
    expect(captured?.turns.some((turn) => turn.role === "assistant" && turn.content.includes("Which branch?"))).toBe(true);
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

  test("alternative selection becomes a rechecked proposal before execution", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([allow(), allow()]);
    const proposal = {
      ...command("deploy --prod"),
      alternatives: [{ label: "dry-run deployment", command: "deploy --prod --dry-run" }]
    };
    await runAskFlow("deploy", {}, {
      config: config(),
      llm: fakeLLM(proposal),
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: safety.calls.length === 1 ? "run_alternative" : "run", index: 0 }),
      execute: async () => execResult("deploy --prod --dry-run"),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(safety.calls).toEqual(["deploy --prod", "deploy --prod --dry-run"]);
    expect(history.map((entry) => entry.decision)).toEqual(["edited", "ran"]);
    expect(history.at(-1)?.proposal?.command).toBe("deploy --prod --dry-run");
  });

  test("placeholder command asks for values before safety check and execution", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([allow()]);
    const output = captureSink();
    let prompted: string[] = [];
    await runAskFlow("clone the repo", {}, {
      config: config(),
      llm: fakeLLM({
        ...command("git clone <REPO_URL>"),
        executionMode: "shell",
        argv: null,
        placeholders: [
          {
            name: "REPO_URL",
            prompt: "Repository URL",
            description: "The Git repository URL to clone.",
            defaultValue: null
          }
        ]
      }),
      safety,
      output,
      stdinStream: tty(),
      promptPlaceholderDecision: async () => ({ type: "run" }),
      promptPlaceholderValues: async (placeholders) => {
        prompted = placeholders.map((placeholder) => placeholder.name);
        return { REPO_URL: "https://github.com/acme/repo.git" };
      },
      promptDecision: async () => ({ type: "run" }),
      execute: async (proposal) => execResult(proposal.command),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(prompted).toEqual(["REPO_URL"]);
    expect(safety.calls).toEqual(["git clone https://github.com/acme/repo.git"]);
    expect(output.text()).toContain("Values required");
    expect(output.text()).toContain("<REPO_URL>");
    expect(output.text()).toContain("Executed command : git clone https://github.com/acme/repo.git");
    expect(history.at(-1)?.proposal?.command).toBe("git clone https://github.com/acme/repo.git");
  });

  test("warned command can be cancelled without execution", async () => {
    const history: HistoryEntry[] = [];
    await runAskFlow("use sudo", {}, {
      config: config(),
      llm: fakeLLM(command("sudo ls")),
      safety: sequenceSafety([warn()]),
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: "cancel" }),
      execute: async () => {
        throw new Error("must not execute");
      },
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(history.at(-1)?.decision).toBe("cancelled");
  });

  test("safety error can be retried then cancelled", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([errorSafety(), errorSafety()]);
    await runAskFlow("status", {}, {
      config: config(),
      llm: fakeLLM(command("git status")),
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: safety.calls.length === 1 ? "retry_safety" : "cancel" }),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(safety.calls).toEqual(["git status", "git status"]);
    expect(history.at(-1)?.decision).toBe("cancelled");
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

  test("follow-up uses conversation input with original request, proposal, safety, and user follow-up", async () => {
    const history: HistoryEntry[] = [];
    let captured: ConversationInput | undefined;
    const safety = sequenceSafety([allow(), allow()]);
    await runAskFlow("show current branch", {}, {
      config: config(),
      llm: {
        ...fakeLLM(command("git status")),
        async continueConversation(input) {
          captured = input;
          return { kind: "command", ...command("git branch --show-current") };
        }
      },
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: safety.calls.length === 1 ? "follow_up" : "run" }),
      promptFollowUp: async () => "only print the branch name",
      execute: async () => execResult("git branch --show-current"),
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(captured?.turns[0]?.content).toContain("show current branch");
    expect(captured?.lastProposal?.command).toBe("git status");
    expect(captured?.lastSafetyResult?.verdict).toBe("allow");
    expect(captured?.userMessage).toBe("only print the branch name");
    expect(history.map((entry) => entry.decision)).toEqual(["followed_up", "ran"]);
  });

  test("follow-up answers render inline and keep the proposal loop open", async () => {
    const history: HistoryEntry[] = [];
    const safety = sequenceSafety([allow()]);
    const output = captureSink();
    let decisions = 0;
    await runAskFlow("show current branch", {}, {
      config: config(),
      llm: {
        ...fakeLLM(command("git status")),
        async continueConversation() {
          return {
            kind: "answer",
            intent: "explain",
            answer: "It shows the repository working tree status.",
            inputSummary: null,
            citations: [],
            warnings: [],
            requiresClarification: false,
            clarificationQuestion: null,
            clarificationOptions: []
          };
        }
      },
      safety,
      output,
      stdinStream: tty(),
      promptDecision: async () => {
        decisions += 1;
        return { type: decisions === 1 ? "follow_up" : "cancel" };
      },
      promptFollowUp: async () => "what does this do?",
      appendHistory: async (entry) => {
        history.push(entry);
      }
    });

    expect(safety.calls).toEqual(["git status"]);
    expect(output.text()).toContain("Follow-up answers");
    expect(output.text()).toContain("what does this do?");
    expect(output.text()).toContain("It shows the repository working tree status.");
    expect(history.map((entry) => entry.decision)).toEqual(["followed_up", "answered", "cancelled"]);
  });

  test("blocked command safer alternative prompt does not repeat blocked command as instruction", async () => {
    let captured: ConversationInput | undefined;
    const safety = sequenceSafety([block(), allow()]);
    await runAskFlow("remove temp files", {}, {
      config: config(),
      llm: {
        ...fakeLLM(command("sudo rm -rf /")),
        async continueConversation(input) {
          captured = input;
          return { kind: "command", ...command("find . -name '*.tmp' -print") };
        }
      },
      safety,
      output: sink(),
      stdinStream: tty(),
      promptDecision: async () => ({ type: safety.calls.length === 1 ? "safer_alternative" : "run" }),
      execute: async () => execResult("find . -name '*.tmp' -print"),
      appendHistory: async () => undefined
    });

    expect(captured?.userMessage).toContain("Generate a safer alternative");
    expect(captured?.userMessage).not.toContain("sudo rm -rf /");
    expect(captured?.lastProposal?.command).toBe("sudo rm -rf /");
    expect(captured?.lastSafetyResult?.findings[0]?.ruleId).toBe("rm_rf_root");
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
        inputSummary: "stdin: 11 B",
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

function block(): SafetyCheckResult {
  return {
    verdict: "block",
    source: "fallback",
    findings: [{ ruleId: "rm_rf_root", severity: "critical", title: "root delete", message: "blocked" }]
  };
}

function warn(): SafetyCheckResult {
  return {
    verdict: "warn",
    source: "fallback",
    findings: [{ ruleId: "sudo_anything", severity: "medium", title: "sudo", message: "warn" }]
  };
}

function errorSafety(): SafetyCheckResult {
  return {
    verdict: "error",
    source: "tirith",
    findings: [{ ruleId: "tirith_error", severity: "medium", title: "error", message: "error" }]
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
