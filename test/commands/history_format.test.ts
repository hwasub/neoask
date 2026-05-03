import { describe, expect, test } from "bun:test";
import { formatRelativeTime, truncate } from "../../src/commands/history.js";

describe("formatRelativeTime", () => {
  const now = Date.parse("2026-05-03T12:00:00Z");

  test("seconds when within a minute", () => {
    const ts = new Date(now - 30_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("30s ago");
  });

  test("minutes when under an hour", () => {
    const ts = new Date(now - 5 * 60_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("5m ago");
  });

  test("hours when under a day", () => {
    const ts = new Date(now - 3 * 60 * 60_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("3h ago");
  });

  test("days when under a month", () => {
    const ts = new Date(now - 2 * 24 * 60 * 60_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("2d ago");
  });

  test("months when under a year", () => {
    const ts = new Date(now - 100 * 24 * 60 * 60_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("3mo ago");
  });

  test("years when older", () => {
    const ts = new Date(now - 800 * 24 * 60 * 60_000).toISOString();
    expect(formatRelativeTime(ts, now)).toBe("2y ago");
  });

  test("unknown when timestamp unparseable", () => {
    expect(formatRelativeTime("not-a-date", now)).toBe("unknown");
  });
});

describe("truncate", () => {
  test("returns input when within budget", () => {
    expect(truncate("hello", 10)).toBe("hello");
  });

  test("truncates long input with ellipsis", () => {
    const out = truncate("a".repeat(100), 10);
    expect(out).toHaveLength(10);
    expect(out.endsWith("…")).toBe(true);
  });
});
