import { once } from "node:events";
import type { Writable } from "node:stream";
import { execa } from "execa";
import { z } from "zod";
import type { CommandProposal } from "../llm/schema.js";
import { ExecutionError } from "../utils/errors.js";
import { detectShellExecutable } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";

export const ExecutionResultSchema = z
  .object({
    command: z.string().min(1),
    executionMode: z.enum(["argv", "shell"]),
    cwd: z.string().min(1),
    startedAt: z.string().min(1),
    endedAt: z.string().min(1),
    exitCode: z.number().int().nullable(),
    signal: z.string().optional(),
    stdoutPreview: z.string().optional(),
    stderrPreview: z.string().optional()
  })
  .strict();

export type ExecutionResult = z.infer<typeof ExecutionResultSchema>;

export type ExecaLike = (
  file: string,
  argsOrOptions?: string[] | Record<string, unknown>,
  options?: Record<string, unknown>
) => PromiseLike<{
  exitCode: number | null;
  signal?: string;
  stdout?: string;
  stderr?: string;
}> & {
  stdout?: NodeJS.ReadableStream | null;
  stderr?: NodeJS.ReadableStream | null;
  kill?: (signal?: NodeJS.Signals | string) => boolean;
};

export interface ExecuteCommandOptions {
  cwd?: string;
  shell?: string;
  execaFn?: ExecaLike;
  stdout?: Writable;
  stderr?: Writable;
  maxStdoutPreviewBytes?: number;
  maxStderrPreviewBytes?: number;
  signalSource?: NodeJS.Process;
}

export async function executeCommand(
  proposal: CommandProposal,
  options: ExecuteCommandOptions = {}
): Promise<ExecutionResult> {
  const startedAt = new Date().toISOString();
  const cwd = options.cwd ?? process.cwd();
  const execaFn = options.execaFn ?? (execa as unknown as ExecaLike);
  const stdout = options.stdout ?? process.stdout;
  const stderr = options.stderr ?? process.stderr;
  const signalSource = options.signalSource ?? process;
  const maxStdoutPreviewBytes = options.maxStdoutPreviewBytes ?? 8192;
  const maxStderrPreviewBytes = options.maxStderrPreviewBytes ?? 8192;

  const child = startChild(proposal, execaFn, cwd, options.shell ?? detectShellExecutable());
  const stdoutChunks: Buffer[] = [];
  const stderrChunks: Buffer[] = [];

  pipeAndCapture(child.stdout, stdout, stdoutChunks, maxStdoutPreviewBytes);
  pipeAndCapture(child.stderr, stderr, stderrChunks, maxStderrPreviewBytes);

  const onSigint = (): void => {
    child.kill?.("SIGINT");
  };
  signalSource.once("SIGINT", onSigint);

  try {
    const result = await child;
    return {
      command: proposal.command,
      executionMode: proposal.executionMode,
      cwd,
      startedAt,
      endedAt: new Date().toISOString(),
      exitCode: result.exitCode,
      ...(result.signal !== undefined ? { signal: result.signal } : {}),
      stdoutPreview: redactText(Buffer.concat(stdoutChunks).toString("utf8")),
      stderrPreview: redactText(Buffer.concat(stderrChunks).toString("utf8"))
    };
  } catch (cause) {
    throw new ExecutionError("Command execution failed unexpectedly.", { cause });
  } finally {
    signalSource.off("SIGINT", onSigint);
  }
}

function startChild(proposal: CommandProposal, execaFn: ExecaLike, cwd: string, shell: string | undefined) {
  if (proposal.executionMode === "argv" && proposal.argv !== null) {
    return execaFn(proposal.argv.program, proposal.argv.args, {
      cwd,
      reject: false,
      stdin: "inherit",
      stdout: "pipe",
      stderr: "pipe"
    });
  }

  return execaFn(proposal.command, {
    cwd,
    reject: false,
    shell: shell ?? true,
    stdin: "inherit",
    stdout: "pipe",
    stderr: "pipe"
  });
}

function pipeAndCapture(
  stream: NodeJS.ReadableStream | null | undefined,
  destination: Writable,
  chunks: Buffer[],
  maxBytes: number
): void {
  if (stream === null || stream === undefined) return;
  let capturedBytes = 0;
  const pausable = stream as NodeJS.ReadableStream & { pause?: () => void; resume?: () => void };
  stream.on("data", (chunk: Buffer | string) => {
    const buffer = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk);
    const ok = destination.write(buffer);
    if (!ok && typeof pausable.pause === "function" && typeof pausable.resume === "function") {
      pausable.pause();
      destination.once("drain", () => pausable.resume?.());
    }
    if (capturedBytes >= maxBytes) return;
    const remaining = maxBytes - capturedBytes;
    const slice = buffer.byteLength <= remaining ? buffer : buffer.subarray(0, remaining);
    chunks.push(slice);
    capturedBytes += slice.byteLength;
  });
  stream.on("error", () => undefined);
}

export async function waitForStreamEnd(stream: NodeJS.ReadableStream): Promise<void> {
  if ((stream as { readableEnded?: boolean }).readableEnded === true) return;
  await once(stream, "end");
}

export function boundPreview(text: string, maxBytes: number): string {
  return redactText(truncateUtf8(text, maxBytes));
}
