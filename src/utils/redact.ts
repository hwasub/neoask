const SECRET_PATTERNS: RegExp[] = [
  /\bsk-[A-Za-z0-9_-]{12,}\b/g,
  /\bsk-ant-[A-Za-z0-9_-]{12,}\b/g,
  /\b(opai|or|oaik)-[A-Za-z0-9_-]{12,}\b/g,
  /\bBearer\s+[A-Za-z0-9._~+/=-]{12,}\b/gi,
  /\b(?:OPENAI_API_KEY|ANTHROPIC_API_KEY|OPENROUTER_API_KEY|[A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|API_KEY))\s*=\s*["']?[^"'\s]+["']?/g,
  /\b(?:api[_-]?key|token|secret|password)\s*[:=]\s*["']?[^"',\s}]+["']?/gi
];

export function redactText(input: string, env: NodeJS.ProcessEnv = process.env): string {
  let output = input;
  for (const pattern of SECRET_PATTERNS) {
    output = output.replace(pattern, (match) => {
      const prefix = match.includes("=") ? match.split("=")[0] ?? "" : match.includes(":") ? match.split(":")[0] ?? "" : "";
      return prefix.length > 0 ? `${prefix}=[REDACTED]` : "[REDACTED]";
    });
  }

  for (const [key, value] of Object.entries(env)) {
    if (value === undefined || value.length < 8) continue;
    if (!/(?:API_KEY|TOKEN|SECRET|PASSWORD)/i.test(key)) continue;
    output = output.split(value).join("[REDACTED]");
  }

  return output;
}

export function truncateUtf8(input: string, maxBytes: number): string {
  const bytes = Buffer.from(input, "utf8");
  if (bytes.byteLength <= maxBytes) return input;
  return new TextDecoder("utf-8", { fatal: false }).decode(bytes.subarray(0, maxBytes));
}

export function redactUnknown<T>(value: T): T {
  if (typeof value === "string") return redactText(value) as T;
  if (Array.isArray(value)) return value.map((item) => redactUnknown(item)) as T;
  if (value !== null && typeof value === "object") {
    const entries = Object.entries(value).map(([key, entryValue]) => [key, redactUnknown(entryValue)] as const);
    return Object.fromEntries(entries) as T;
  }
  return value;
}
