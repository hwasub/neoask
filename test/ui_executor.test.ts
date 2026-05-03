import { describe, expect, test } from "bun:test";
import { EventEmitter } from "node:events";
import { Writable, Readable } from "node:stream";
import { executeCommand, type ExecaLike } from "../src/core/executor.js";
import type { CommandProposal } from "../src/llm/schema.js";
import type { SafetyCheckResult } from "../src/safety/types.js";
import { renderAnswer } from "../src/ui/answer.js";
import { getDecisionChoices } from "../src/ui/prompts.js";
import { renderProposal } from "../src/ui/proposal.js";
import { shouldUseRichUI } from "../src/ui/runtime.js";
import { renderSafety } from "../src/ui/safety.js";
import { withStatus } from "../src/ui/status.js";
import { detectExecutionMode, parseSimpleArgv, placeholdersForCommand, proposalFromPlaceholderValues } from "../src/utils/shell.js";

const proposal: CommandProposal = {
  intent: "echo",
  command: "echo hi",
  executionMode: "argv",
  argv: { program: "echo", args: ["hi"] },
  cwdRequired: false,
  explanation: "Prints hi.",
  placeholders: [],
  alternatives: [],
  requiresClarification: false,
  clarificationQuestion: null,
  clarificationOptions: []
};

describe("UI decisions and renderers", () => {
  test("warn default is not Run and block choices omit Run", () => {
    const warnChoices = getDecisionChoices(safety("warn"));
    expect(warnChoices[0]?.value).not.toBe("run");
    expect(warnChoices.map((choice) => choice.value)).toContain("run");
    expect(getDecisionChoices(safety("allow")).map((choice) => choice.value)).toEqual(["run", "edit", "follow_up", "cancel"]);
    expect(getDecisionChoices(safety("block")).map((choice) => choice.value)).toEqual(["safer_alternative", "edit", "cancel"]);
    expect(getDecisionChoices(safety("error")).map((choice) => choice.value)).not.toContain("run");
  });

  test("allow and warn choices can expose runnable suggestions", () => {
    const withSuggestions = {
      ...proposal,
      alternatives: [{ label: "short", command: "ls" }]
    };
    expect(getDecisionChoices(safety("allow"), false, withSuggestions).map((choice) => choice.value)).toContain("run_alternative");
    expect(getDecisionChoices(safety("warn"), false, withSuggestions).map((choice) => choice.value)).toContain("run_alternative");
    expect(getDecisionChoices(safety("block"), false, withSuggestions).map((choice) => choice.value)).not.toContain("run_alternative");
  });

  test("fallback-used notice appears", () => {
    expect(renderSafety({ ...safety("warn"), fallbackUsed: true, suggestion: "Run `neoask safety install`." })).toContain("fallback safety rules");
    expect(renderSafety({ ...safety("block"), fallbackUsed: true })).toContain("in addition to tirith");
  });

  test("answer-mode rendering has no execution prompt", () => {
    const rendered = renderAnswer({
      intent: "summarize",
      answer: "Summary",
      inputSummary: "stdin: 1 KB",
      citations: ["line 1"],
      warnings: ["truncated"],
      requiresClarification: false,
      clarificationQuestion: null,
      clarificationOptions: []
    });
    expect(rendered).toContain("Answer");
    expect(rendered).not.toContain("Run this command");
  });

  test("proposal rendering honors compact mode", () => {
    const rendered = renderProposal(
      {
        ...proposal,
        alternatives: [{ label: "short", command: "ls" }]
      },
      safety("allow"),
      undefined,
      { mode: "plain", color: "never", compact: true }
    );
    expect(rendered).toContain("Command $ echo hi");
    expect(rendered).not.toContain("Alternatives");
    expect(rendered).not.toContain("\u001b[");
  });

  test("proposal rendering shows follow-up answers under explanation", () => {
    const rendered = renderProposal(proposal, safety("allow"), undefined, { mode: "plain", color: "never", compact: false }, [
      { question: "what does this do?", answer: "It prints a greeting." }
    ]);
    expect(rendered).toContain("Follow-up answers");
    expect(rendered).toContain("Q what does this do?");
    expect(rendered).toContain("A It prints a greeting.");
  });

  test("proposal rendering marks placeholder values before safety", () => {
    const rendered = renderProposal(
      {
        ...proposal,
        command: "git clone <REPO_URL>",
        executionMode: "shell",
        argv: null,
        placeholders: [{ name: "REPO_URL", prompt: "Repository URL", description: "The Git repository URL.", defaultValue: null }]
      },
      undefined,
      undefined,
      { mode: "plain", color: "never", compact: false }
    );
    expect(rendered).toContain("Values required");
    expect(rendered).toContain("<REPO_URL>");
    expect(rendered).toContain("The Git repository URL.");
    expect(rendered).toContain("[PENDING]");
  });

  test("rich UI is TTY-only and respects plain/CI fallbacks", () => {
    const tty = { isTTY: true };
    const plain = { isTTY: false };
    const ui = { mode: "auto" as const, color: "auto" as const, compact: false };
    expect(shouldUseRichUI({ ui, stdin: tty, stdout: tty, stderr: tty, env: {} })).toBe(true);
    expect(shouldUseRichUI({ ui, stdin: tty, stdout: plain, stderr: tty, env: {} })).toBe(false);
    expect(shouldUseRichUI({ ui, stdin: tty, stdout: tty, stderr: tty, env: { CI: "true" } })).toBe(false);
    expect(shouldUseRichUI({ ui: { ...ui, mode: "plain" }, stdin: tty, stdout: tty, stderr: tty, env: {} })).toBe(false);
  });
});

describe("executeCommand", () => {
  test("argv execution calls execa with program and args", async () => {
    const calls: unknown[][] = [];
    const result = await executeCommand(proposal, {
      cwd: "/tmp",
      stdout: sink(),
      stderr: sink(),
      execaFn: fakeExeca(calls)
    });
    expect(calls[0]?.[0]).toBe("echo");
    expect(calls[0]?.[1]).toEqual(["hi"]);
    expect(result.exitCode).toBe(0);
    expect(result.stdoutPreview).toContain("out");
  });

  test("shell execution calls execa with detected shell", async () => {
    const calls: unknown[][] = [];
    await executeCommand(
      { ...proposal, command: "echo hi | cat", executionMode: "shell", argv: null },
      { cwd: "/tmp", shell: "/bin/zsh", stdout: sink(), stderr: sink(), execaFn: fakeExeca(calls) }
    );
    expect(calls[0]?.[0]).toBe("echo hi | cat");
    expect(calls[0]?.[1]).toMatchObject({ shell: "/bin/zsh", cwd: "/tmp" });
  });

  test("SIGINT is forwarded to child and surfaced", async () => {
    const emitter = new EventEmitter();
    let killed = false;
    const execaFn: ExecaLike = () => {
      const promise = new Promise<{ exitCode: number | null; signal: string }>((resolve) => {
        setTimeout(() => resolve({ exitCode: null, signal: "SIGINT" }), 10);
      }) as ReturnType<ExecaLike>;
      promise.stdout = Readable.from([]);
      promise.stderr = Readable.from([]);
      promise.kill = () => {
        killed = true;
        return true;
      };
      return promise;
    };
    const executing = executeCommand(proposal, {
      stdout: sink(),
      stderr: sink(),
      execaFn,
      signalSource: emitter as never
    });
    emitter.emit("SIGINT");
    const result = await executing;
    expect(killed).toBe(true);
    expect(result.signal).toBe("SIGINT");
  });
});

describe("shell command parsing", () => {
  test("escape and variable expansion force shell mode", () => {
    expect(detectExecutionMode("echo hello\\ world")).toBe("shell");
    expect(detectExecutionMode("echo $HOME")).toBe("shell");
    expect(detectExecutionMode("echo ${HOME}")).toBe("shell");
    expect(parseSimpleArgv("echo \"hello world\"")).toEqual({ program: "echo", args: ["hello world"] });
  });

  test("placeholder substitution recomputes argv and keeps alternatives deferred", () => {
    const withPlaceholder = {
      ...proposal,
      command: "git clone <REPO_URL>",
      executionMode: "shell" as const,
      argv: null,
      placeholders: [
        { name: "REPO_URL", prompt: "Repository URL", description: "The Git repository URL.", defaultValue: null },
        { name: "BRANCH_NAME", prompt: "Branch name", description: "The branch to clone.", defaultValue: "main" }
      ],
      alternatives: [{ label: "Specific branch", command: "git clone --branch <BRANCH_NAME> <REPO_URL>" }]
    };
    const resolved = proposalFromPlaceholderValues(withPlaceholder, { REPO_URL: "https://github.com/acme/repo.git" });
    expect(resolved.executionMode).toBe("argv");
    expect(resolved.argv).toEqual({ program: "git", args: ["clone", "https://github.com/acme/repo.git"] });
    expect(placeholdersForCommand(resolved)).toEqual([]);
    expect(placeholdersForCommand(resolved, resolved.alternatives[0]?.command ?? "")[0]?.name).toBe("BRANCH_NAME");
  });
});

describe("status indicator", () => {
  test("writes immediately on TTY and stays silent off TTY", async () => {
    const tty = captureStream(true);
    await withStatus("Asking model", async () => "ok", { stream: tty, intervalMs: 1000, color: false });
    expect(tty.text).toContain("Asking model");

    const plain = captureStream(false);
    await withStatus("Asking model", async () => "ok", { stream: plain, intervalMs: 1000, color: false });
    expect(plain.text).toBe("");
  });
});

function safety(verdict: SafetyCheckResult["verdict"]): SafetyCheckResult {
  return {
    verdict,
    source: "fallback",
    findings:
      verdict === "allow"
        ? []
        : [
            {
              ruleId: verdict,
              severity: "medium",
              title: verdict,
              message: verdict
            }
          ]
  };
}

function fakeExeca(calls: unknown[][]): ExecaLike {
  return ((file: string, argsOrOptions?: string[] | Record<string, unknown>, options?: Record<string, unknown>) => {
    calls.push([file, argsOrOptions, options]);
    const promise = Promise.resolve({ exitCode: 0, stdout: "out", stderr: "" }) as ReturnType<ExecaLike>;
    promise.stdout = Readable.from(["out"]);
    promise.stderr = Readable.from([]);
    promise.kill = () => true;
    return promise;
  }) as ExecaLike;
}

function sink(): Writable {
  return new Writable({
    write(_chunk, _encoding, callback) {
      callback();
    }
  });
}

function captureStream(isTTY: boolean): Writable & { isTTY: boolean; text: string } {
  const stream = new Writable({
    write(chunk, _encoding, callback) {
      stream.text += String(chunk);
      callback();
    }
  }) as Writable & { isTTY: boolean; text: string };
  stream.isTTY = isTTY;
  stream.text = "";
  return stream;
}
