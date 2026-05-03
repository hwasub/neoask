export type ColorMode = "auto" | "always" | "never";

const ANSI = {
  reset: "\u001b[0m",
  bold: "\u001b[1m",
  dim: "\u001b[2m",
  red: "\u001b[31m",
  yellow: "\u001b[33m",
  green: "\u001b[32m",
  cyan: "\u001b[36m"
} as const;

export function shouldColor(mode: ColorMode = "auto", stream: NodeJS.WriteStream = process.stdout): boolean {
  if (mode === "always") return true;
  if (mode === "never") return false;
  return stream.isTTY === true;
}

export function style(text: string, code: keyof typeof ANSI, enabled = shouldColor()): string {
  if (!enabled) return text;
  return `${ANSI[code]}${text}${ANSI.reset}`;
}

export function heading(text: string, enabled = shouldColor()): string {
  return style(text, "bold", enabled);
}

export function bullet(lines: string[]): string {
  return lines.map((line) => `- ${line}`).join("\n");
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
