import type { Writable } from "node:stream";
import { shouldColor, style } from "./formatting.js";

export interface StatusOptions {
  stream?: Writable & { isTTY?: boolean };
  color?: boolean;
  intervalMs?: number;
}

const FRAMES = ["-", "\\", "|", "/"] as const;

export async function withStatus<T>(label: string, task: () => Promise<T>, options: StatusOptions = {}): Promise<T> {
  const stream = options.stream ?? (process.stderr as Writable & { isTTY?: boolean });
  if (stream.isTTY !== true) return task();

  const color = options.color ?? shouldColor("auto", stream as NodeJS.WriteStream);
  const intervalMs = options.intervalMs ?? 80;
  let frameIndex = 0;
  let lastLine = "";

  const render = (): void => {
    const frame = FRAMES[frameIndex % FRAMES.length] ?? "-";
    frameIndex += 1;
    lastLine = `${style(frame, "cyan", color)} ${label}...`;
    stream.write(`\r${lastLine}`);
  };

  render();
  const timer = setInterval(render, intervalMs);

  try {
    return await task();
  } finally {
    clearInterval(timer);
    stream.write(`\r${" ".repeat(stripAnsi(lastLine).length + 4)}\r`);
  }
}

function stripAnsi(text: string): string {
  return text.replace(/\u001b\[[0-9;]*m/g, "");
}
