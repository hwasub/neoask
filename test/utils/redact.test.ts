import { describe, expect, test } from "bun:test";
import { redactText, redactUnknown, truncateUtf8 } from "../../src/utils/redact.js";

describe("redactText", () => {
  test("redacts OpenAI-style sk- keys", () => {
    const out = redactText("token sk-ABCDEFGHIJKLMNOP rest");
    expect(out).toBe("token [REDACTED] rest");
  });

  test("redacts anthropic sk-ant- keys", () => {
    const out = redactText("auth sk-ant-ABCDEFGHIJKLMNOP rest");
    expect(out).toBe("auth [REDACTED] rest");
  });

  test("redacts Bearer tokens", () => {
    const out = redactText("Authorization: Bearer abcdef0123456789xyz");
    expect(out).toContain("[REDACTED]");
    expect(out).not.toContain("abcdef0123456789xyz");
  });

  test("redacts env-style key=value", () => {
    const out = redactText('OPENAI_API_KEY="sk-1234567890abcdef" hello');
    expect(out).toContain("OPENAI_API_KEY=[REDACTED]");
    expect(out).not.toContain("sk-1234567890abcdef");
  });

  test("substitutes long env var values", () => {
    const env = { MY_SECRET_TOKEN: "supersecretvalue123" } as NodeJS.ProcessEnv;
    const out = redactText("inline supersecretvalue123 reference", env);
    expect(out).toBe("inline [REDACTED] reference");
  });

  test("ignores short env values to avoid false positives", () => {
    const env = { MY_API_KEY: "short" } as NodeJS.ProcessEnv;
    const out = redactText("inline short value", env);
    expect(out).toBe("inline short value");
  });

  test("ignores env keys without secret-like names", () => {
    const env = { LANG: "en_US.UTF-8" } as NodeJS.ProcessEnv;
    const out = redactText("LANG=en_US.UTF-8", env);
    expect(out).toBe("LANG=en_US.UTF-8");
  });
});

describe("redactUnknown", () => {
  test("walks objects and arrays", () => {
    const out = redactUnknown({
      key: "sk-ABCDEFGHIJKLMNOPQ",
      list: ["plain", "Bearer abcdef0123456789xyz"]
    });
    expect(out).toEqual({
      key: "[REDACTED]",
      list: ["plain", "[REDACTED]"]
    });
  });

  test("preserves non-strings", () => {
    expect(redactUnknown(42)).toBe(42);
    expect(redactUnknown(null)).toBe(null);
    expect(redactUnknown(true)).toBe(true);
  });
});

describe("truncateUtf8", () => {
  test("returns input when within budget", () => {
    expect(truncateUtf8("hello", 10)).toBe("hello");
  });

  test("returns shorter string when input exceeds budget", () => {
    const original = "aaaaaaaaaaaaaaaaaaaa";
    const out = truncateUtf8(original, 5);
    expect(out.length).toBeLessThan(original.length);
  });
});
