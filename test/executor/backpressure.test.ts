import { describe, expect, test } from "bun:test";
import { Readable, Writable } from "node:stream";
import { executeCommand, type ExecaLike } from "../../src/core/executor.js";
import type { CommandProposal } from "../../src/llm/schema.js";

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

describe("pipeAndCapture", () => {
  test("respects maxStdoutPreviewBytes without re-summing chunks", async () => {
    const execaFn: ExecaLike = (() => {
      const child = Promise.resolve({ exitCode: 0, stdout: "", stderr: "" }) as ReturnType<ExecaLike>;
      child.stdout = Readable.from([Buffer.from("ABCDE"), Buffer.from("FGHIJ"), Buffer.from("KLMNO")]);
      child.stderr = Readable.from([]);
      child.kill = () => true;
      return child;
    }) as ExecaLike;

    const result = await executeCommand(proposal, {
      stdout: nullSink(),
      stderr: nullSink(),
      execaFn,
      maxStdoutPreviewBytes: 7
    });

    expect(result.stdoutPreview?.length).toBeLessThanOrEqual(7);
    expect(result.stdoutPreview).toBe("ABCDEFG");
  });

  test("pauses source when destination signals backpressure", async () => {
    let pauseCalls = 0;
    const dataHandlers: Array<(chunk: Buffer | string) => void> = [];
    const drainHandlers: Array<() => void> = [];

    const source = {
      on(event: string, handler: (chunk: Buffer | string) => void) {
        if (event === "data") dataHandlers.push(handler);
        return source;
      },
      pause() {
        pauseCalls += 1;
      },
      resume() {}
    } as unknown as NodeJS.ReadableStream & { pause: () => void; resume: () => void };

    const stuckSink = {
      write: () => false,
      once(event: string, handler: () => void) {
        if (event === "drain") drainHandlers.push(handler);
        return stuckSink;
      }
    } as unknown as Writable;

    const execaFn: ExecaLike = (() => {
      const child = Promise.resolve({ exitCode: 0, stdout: "", stderr: "" }) as ReturnType<ExecaLike>;
      child.stdout = source;
      child.stderr = Readable.from([]);
      child.kill = () => true;
      return child;
    }) as ExecaLike;

    const executing = executeCommand(proposal, {
      stdout: stuckSink,
      stderr: nullSink(),
      execaFn
    });

    dataHandlers[0]?.(Buffer.from("X".repeat(100)));
    drainHandlers[0]?.();

    await executing;

    expect(pauseCalls).toBe(1);
    expect(drainHandlers.length).toBe(1);
  });
});

function nullSink(): Writable {
  return new Writable({
    write(_chunk, _encoding, callback) {
      callback();
    }
  });
}
