export function normalizeCommandForFallback(command: string): string {
  return command.replace(/\\\n/g, " ").replace(/\s+/g, " ").trim();
}
