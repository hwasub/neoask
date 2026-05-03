import { describe, expect, test } from "bun:test";
import { mkdtemp } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { Writable } from "node:stream";
import { runDoctorCommand, type DoctorDependencies } from "../../src/commands/doctor.js";
import { NeoaskConfigSchema } from "../../src/core/config.js";
import type { LLMBackend } from "../../src/llm/types.js";

describe("doctor command", () => {
  test("--offline skips network validation but runs local checks", async () => {
    const text = await captureDoctor({ offline: true });
    expect(text).toContain("Config: ok");
    expect(text).toContain("LLM network validation: skipped (offline)");
    expect(text).toContain("Fallback smoke: allow");
    expect(text).toContain("History directory: writable");
  });

  test("online mode validates the configured provider", async () => {
    const text = await captureDoctor(
      { offline: false },
      {
        createLLM: () => fakeLLM("Validated test model."),
        env: { OPENROUTER_API_KEY: "or-test123456789" }
      }
    );

    expect(text).toContain("API key env presence: present");
    expect(text).toContain("LLM network validation: ok - Validated test model.");
  });
});

async function captureDoctor(
  options: { offline?: boolean },
  overrides: DoctorDependencies = {}
): Promise<string> {
  const chunks: string[] = [];
  const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-doctor-"));
  const config = {
    ...NeoaskConfigSchema.parse({}),
    history: { enabled: true, path: path.join(dir, "history.jsonl"), maxStdoutPreviewBytes: 8192, maxStderrPreviewBytes: 8192 }
  };
  await runDoctorCommand(options, {
    config,
    output: sink(chunks),
    findTirith: async () => null,
    ...overrides
  });
  return chunks.join("");
}

function fakeLLM(message: string): LLMBackend {
  return {
    provider: "openai-compatible",
    model: "test",
    async generateCommandProposal() {
      throw new Error("not used");
    },
    async generateAnswer() {
      throw new Error("not used");
    },
    async continueConversation() {
      throw new Error("not used");
    },
    async validateConfig() {
      return { ok: true, message };
    }
  };
}

function sink(chunks: string[]): Writable {
  return new Writable({
    write(chunk, _encoding, callback) {
      chunks.push(String(chunk));
      callback();
    }
  });
}
