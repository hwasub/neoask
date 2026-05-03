import { describe, expect, test } from "bun:test";
import { NeoaskConfigSchema, type ModelConfig } from "../../src/core/config.js";
import { createLLMBackend } from "../../src/llm/registry.js";
import type { CommandGenerationInput } from "../../src/llm/types.js";
import { OpenAIAdapter, type OpenAIClientLike } from "../../src/llm/adapters/openai.js";
import { OpenAICompatibleAdapter } from "../../src/llm/adapters/openai-compatible.js";
import { buildPromptMessages, buildSystemInstruction } from "../../src/llm/prompt.js";
import { ConfigError, SchemaValidationError } from "../../src/utils/errors.js";

const commandJson = JSON.stringify({
  intent: "inspect",
  command: "git status",
  executionMode: "argv",
  argv: { program: "git", args: ["status"] },
  cwdRequired: false,
  explanation: "Shows status.",
  preflightCommands: [],
  alternatives: [],
  requiresClarification: false,
  clarificationQuestion: null
});

const answerJson = JSON.stringify({
  intent: "summarize",
  answer: "Summary.",
  inputSummary: "stdin: 10 B",
  citations: [],
  warnings: [],
  requiresClarification: false,
  clarificationQuestion: null
});

describe("prompt builder", () => {
  test("system instruction branches by responseMode", () => {
    expect(buildSystemInstruction("command")).toContain("Return one CommandProposal");
    expect(buildSystemInstruction("command")).not.toContain("Return one AnswerResponse");
    expect(buildSystemInstruction("answer")).toContain("Return one AnswerResponse");
    expect(buildSystemInstruction("answer")).toContain("do NOT propose a command");
  });

  test("prompt includes bounded stdin and excludes secrets", () => {
    const messages = buildPromptMessages(input("answer", "summarize sk-secret123456789", "OPENAI_API_KEY=sk-secret123456789"));
    const joined = messages.map((message) => message.content).join("\n");
    expect(joined).toContain("Runtime context");
    expect(joined).toContain("[REDACTED]");
    expect(joined).not.toContain("sk-secret123456789");
  });
});

describe("OpenAIAdapter", () => {
  test("parses valid structured JSON", async () => {
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: fakeOpenAI([commandJson])
    });
    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
  });

  test("invalid schema triggers exactly one repair retry", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: {
        responses: {
          async create(params) {
            calls.push(params);
            return { output_text: calls.length === 1 ? "{\"bad\":true}" : commandJson };
          }
        }
      }
    });
    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
    expect(calls).toHaveLength(2);
  });

  test("transient error retries once", async () => {
    let calls = 0;
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: {
        responses: {
          async create() {
            calls += 1;
            if (calls === 1) throw Object.assign(new Error("timeout"), { status: 500 });
            return { output_text: commandJson };
          }
        }
      }
    });
    await adapter.generateCommandProposal(input("command"));
    expect(calls).toBe(2);
  });

  test("invalid after repair throws SchemaValidationError", async () => {
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: fakeOpenAI(["not json", "{\"bad\":true}"])
    });
    await expect(adapter.generateCommandProposal(input("command"))).rejects.toBeInstanceOf(SchemaValidationError);
  });
});

describe("OpenAICompatibleAdapter and registry", () => {
  test("parses valid JSON response", async () => {
    const adapter = new OpenAICompatibleAdapter(compatibleConfig(), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async () => jsonResponse({ choices: [{ message: { content: answerJson } }] }) as Response
    });
    expect((await adapter.generateAnswer(input("answer"))).answer).toBe("Summary.");
  });

  test("invalid JSON triggers one repair retry", async () => {
    let calls = 0;
    const adapter = new OpenAICompatibleAdapter(compatibleConfig(), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async () => {
        calls += 1;
        return jsonResponse({ choices: [{ message: { content: calls === 1 ? "nope" : answerJson } }] }) as Response;
      }
    });
    await adapter.generateAnswer(input("answer"));
    expect(calls).toBe(2);
  });

  test("registry dispatches providers and rejects unknown provider", () => {
    expect(createLLMBackend(openAIConfig(), { openAI: { env: { OPENAI_API_KEY: "sk-test123456789" }, client: fakeOpenAI([commandJson]) } }).provider).toBe(
      "openai"
    );
    expect(
      createLLMBackend(compatibleConfig(), {
        openAICompatible: { env: { OPENROUTER_API_KEY: "or-test123456789" }, fetchFn: async () => jsonResponse({}) as Response }
      }).provider
    ).toBe("openai-compatible");
    expect(() => createLLMBackend({ ...compatibleConfig(), provider: "unknown" as never })).toThrow(ConfigError);
  });

  test("missing API key fails before request and suggests neoask model", () => {
    expect(() => createLLMBackend(compatibleConfig(), { openAICompatible: { env: {} } })).toThrow(/neoask model/);
  });
});

function input(responseMode: "command" | "answer", userPrompt = "git status", stdinContent = "hello"): CommandGenerationInput {
  return {
    userPrompt,
    responseMode,
    cwd: "/tmp/project",
    os: "darwin",
    arch: "arm64",
    shell: "zsh",
    context: {
      cwd: "/tmp/project",
      os: "darwin",
      arch: "arm64",
      shell: "zsh",
      cwdExists: true,
      cwdWritable: true,
      git: { isRepository: true, branch: "main" },
      project: { markers: ["package.json"] }
    },
    stdin: {
      present: true,
      bytes: stdinContent.length,
      truncated: false,
      contentPreview: stdinContent,
      content: stdinContent
    }
  };
}

function openAIConfig(): ModelConfig {
  return { ...NeoaskConfigSchema.parse({ llm: { provider: "openai" } }).llm, apiKeyEnv: "OPENAI_API_KEY" };
}

function compatibleConfig(): ModelConfig {
  return NeoaskConfigSchema.parse({}).llm;
}

function fakeOpenAI(outputs: string[]): OpenAIClientLike {
  let index = 0;
  return {
    responses: {
      async create() {
        const output = outputs[Math.min(index, outputs.length - 1)] ?? outputs[0] ?? "{}";
        index += 1;
        return { output_text: output };
      }
    }
  };
}

function jsonResponse(body: unknown): unknown {
  return {
    ok: true,
    status: 200,
    async json() {
      return body;
    },
    async text() {
      return JSON.stringify(body);
    }
  };
}
