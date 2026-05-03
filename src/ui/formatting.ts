export type ColorMode = "auto" | "always" | "never";

const ANSI = {
  reset: "\u001b[0m",
  bold: "\u001b[1m",
  dim: "\u001b[2m",
  red: "\u001b[31m",
  yellow: "\u001b[33m",
  green: "\u001b[32m",
  cyan: "\u001b[36m",
  black: "\u001b[30m",
  bgCyan: "\u001b[46m"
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

export function muted(text: string, enabled = shouldColor()): string {
  return style(text, "dim", enabled);
}

export function label(text: string, enabled = shouldColor()): string {
  return style(text, "cyan", enabled);
}

export function commandLine(command: string, enabled = shouldColor()): string {
  return `${muted("$", enabled)} ${highlightPlaceholders(command, enabled)}`;
}

export function sectionTitle(text: string, enabled = shouldColor()): string {
  return heading(label(text, enabled), enabled);
}

export function indent(text: string, spaces = 2): string {
  const prefix = " ".repeat(spaces);
  return text
    .split("\n")
    .map((line) => `${prefix}${line}`)
    .join("\n");
}

export function bullet(lines: string[]): string {
  return lines.map((line) => `- ${line}`).join("\n");
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function highlightPlaceholders(command: string, enabled: boolean): string {
  if (!enabled) return command;
  return command.replace(/<([A-Z][A-Z0-9_]*)>/g, (token) => `${ANSI.black}${ANSI.bgCyan}${token}${ANSI.reset}`);
}
