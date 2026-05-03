export function normalizeCommandForFallback(command: string): string {
  const withoutComments = command
    .split("\n")
    .filter((line) => !/^\s*#/.test(line))
    .join("\n");
  return withoutComments.replace(/\\\n/g, " ").replace(/\s+/g, " ").trim();
}
