import { describe, expect, test } from "bun:test";
import { addTurn, createSession, recordExecution, summarizeAssistantTurn } from "../../src/core/session.js";

describe("Session", () => {
  test("turns accumulate with redaction", () => {
    const session = addTurn(createSession("s1"), {
      role: "user",
      content: "use OPENAI_API_KEY=sk-secret123456789"
    });

    expect(session.id).toBe("s1");
    expect(session.turns).toHaveLength(1);
    expect(session.turns[0]?.content).toContain("[REDACTED]");
  });

  test("execution previews are redacted before storing in session", () => {
    const session = recordExecution(createSession("s1"), {
      command: "echo hi",
      executionMode: "argv",
      cwd: "/tmp",
      startedAt: "2026-05-03T00:00:00.000Z",
      endedAt: "2026-05-03T00:00:01.000Z",
      exitCode: 0,
      stdoutPreview: "token=sk-secret123456789"
    });

    expect(session.lastExecutionResult?.stdoutPreview).toContain("[REDACTED]");
  });

  test("assistant summaries stay bounded and structured", () => {
    const turn = summarizeAssistantTurn({
      answer: { text: "x".repeat(20000) }
    });

    expect(turn.role).toBe("assistant");
    expect(Buffer.byteLength(turn.content)).toBeLessThanOrEqual(12000);
  });
});
