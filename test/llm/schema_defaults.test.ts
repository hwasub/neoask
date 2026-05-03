import { describe, expect, test } from "bun:test";
import { CommandProposalSchema } from "../../src/llm/schema.js";

describe("CommandProposalSchema defaults", () => {
  const baseFields = {
    intent: "list files",
    command: "ls",
    executionMode: "argv" as const,
    argv: { program: "ls", args: [] },
    cwdRequired: false,
    explanation: "Lists current directory entries.",
    requiresClarification: false,
    clarificationQuestion: null
  };

  test("defaults alternatives, placeholders, clarificationOptions to empty arrays when omitted", () => {
    const parsed = CommandProposalSchema.parse({ ...baseFields });
    expect(parsed.alternatives).toEqual([]);
    expect(parsed.placeholders).toEqual([]);
    expect(parsed.clarificationOptions).toEqual([]);
  });

  test("preserves provided arrays", () => {
    const parsed = CommandProposalSchema.parse({
      ...baseFields,
      alternatives: [{ label: "verbose", command: "ls -la" }]
    });
    expect(parsed.alternatives).toHaveLength(1);
    expect(parsed.alternatives[0]).toEqual({ label: "verbose", command: "ls -la" });
  });
});
