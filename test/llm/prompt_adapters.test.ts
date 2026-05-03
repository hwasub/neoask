import { describe, expect, test } from "bun:test";
import { NeoaskConfigSchema, type ModelConfig } from "../../src/core/config.js";
import { createLLMBackend } from "../../src/llm/registry.js";
import type { CommandGenerationInput, ConversationInput } from "../../src/llm/types.js";
import { AnthropicAdapter, type AnthropicClientLike } from "../../src/llm/adapters/anthropic.js";
import { OpenAIAdapter, type OpenAIClientLike } from "../../src/llm/adapters/openai.js";
import { OpenAICompatibleAdapter } from "../../src/llm/adapters/openai-compatible.js";
import { buildConversationMessages, buildPromptMessages, buildSystemInstruction } from "../../src/llm/prompt.js";
import { ConfigError, LLMError, SchemaValidationError } from "../../src/utils/errors.js";

const commandJson = JSON.stringify({
  intent: "inspect",
  command: "git status",
  executionMode: "argv",
  argv: { program: "git", args: ["status"] },
  cwdRequired: false,
  explanation: "Shows status.",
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
    expect(buildSystemInstruction("command")).toContain("CommandProposal has no preflight field");
    expect(buildSystemInstruction("command")).toContain("placeholder token like <REPO_URL>");
    expect(buildSystemInstruction("command")).toContain("clarificationOptions");
    expect(buildSystemInstruction("command")).toContain("set `alternatives` to [] by default");
    expect(buildSystemInstruction("command")).not.toContain("Return one AnswerResponse");
    expect(buildSystemInstruction("answer")).toContain("Return one AnswerResponse");
    expect(buildSystemInstruction("answer")).toContain("do NOT propose a command");
  });

  test("prompt includes bounded stdin and excludes secrets", () => {
    const messages = buildPromptMessages(input("answer", "summarize sk-secret123456789", "OPENAI_API_KEY=sk-secret123456789"));
    const joined = messages.map((message) => message.content).join("\n");
    expect(joined).toContain("Runtime context");
    expect(joined).toContain("\"osVersion\"");
    expect(joined).toContain("[REDACTED]");
    expect(joined).not.toContain("sk-secret123456789");
  });

  test("conversation prompt does not require the model to emit kind", () => {
    const messages = buildConversationMessages(conversationInput("explain that command"));
    expect(messages[0]?.content).toContain("Do not include a `kind` field");
    expect(messages[0]?.content).toContain("Return one CommandProposal");
    expect(messages[0]?.content).toContain("Return one AnswerResponse");
  });
});

describe("OpenAIAdapter", () => {
  test("parses valid structured JSON", async () => {
    const debugEvents: unknown[] = [];
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: fakeOpenAI([commandJson]),
      debug: (event) => debugEvents.push(event)
    });
    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
    expect(debugEvents.length).toBeGreaterThan(0);
  });

  test("uses Responses API structured parse when available", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: {
        responses: {
          async create() {
            throw new Error("create should not be called");
          },
          async parse(params) {
            calls.push(params);
            return { output_parsed: JSON.parse(commandJson) as unknown };
          }
        }
      }
    });

    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
    expect(calls).toHaveLength(1);
    expect(getPath(calls[0], ["text", "format", "type"])).toBe("json_schema");
    expect(getPath(calls[0], ["text", "format", "name"])).toBe("command_proposal");
  });

  test("continueConversation wraps kindless command payloads", async () => {
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: fakeOpenAI([commandJson])
    });

    const response = await adapter.continueConversation(conversationInput("only print the branch"));
    expect(response.kind).toBe("command");
    if (response.kind === "command") expect(response.command).toBe("git status");
  });

  test("continueConversation avoids union json_schema structured output", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: {
        responses: {
          async create(params) {
            calls.push(params);
            return { output_text: answerJson };
          },
          async parse() {
            throw new Error("parse should not be called for continuation unions");
          }
        }
      }
    });

    const response = await adapter.continueConversation(conversationInput("explain the last command"));
    expect(response.kind).toBe("answer");
    expect(getPath(calls[0], ["text", "format", "type"])).toBe("json_object");
    expect(JSON.stringify(calls[0])).not.toContain("anyOf");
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

  test("validateConfig probes endpoint and maps missing/auth/timeout failures", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAIAdapter(openAIConfig(), {
      env: { OPENAI_API_KEY: "sk-test123456789" },
      client: {
        responses: {
          async create(params) {
            calls.push(params);
            return { output_text: "ok" };
          }
        }
      }
    });
    expect((await adapter.validateConfig(openAIConfig())).ok).toBe(true);
    expect(getPath(calls[0], ["max_output_tokens"])).toBe(1);
    await expect(adapter.validateConfig({ ...openAIConfig(), apiKeyEnv: "MISSING_OPENAI_KEY", apiKey: null })).rejects.toBeInstanceOf(ConfigError);

    const authError = await rejectedBy(
      new OpenAIAdapter(openAIConfig(), {
        env: { OPENAI_API_KEY: "sk-test123456789" },
        client: { responses: { async create() { throw Object.assign(new Error("unauthorized"), { status: 401 }); } } }
      }).validateConfig(openAIConfig())
    );
    expect(authError).toBeInstanceOf(LLMError);
    expect(errorMessage(authError)).toContain("authentication");

    const timeoutError = await rejectedBy(
      new OpenAIAdapter(openAIConfig(), {
        env: { OPENAI_API_KEY: "sk-test123456789" },
        client: { responses: { async create() { throw new Error("timeout"); } } }
      }).validateConfig(openAIConfig())
    );
    expect(timeoutError).toBeInstanceOf(LLMError);
    expect(errorMessage(timeoutError)).toContain("timeout");
  });
});

describe("AnthropicAdapter", () => {
  test("forces propose_command tool use and validates tool input", async () => {
    const calls: unknown[] = [];
    const debugEvents: unknown[] = [];
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: fakeAnthropic(calls, [toolResponse("propose_command", JSON.parse(commandJson) as unknown)]),
      debug: (event) => debugEvents.push(event)
    });

    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
    expect(getPath(calls[0], ["tool_choice", "name"])).toBe("propose_command");
    expect(getPath(calls[0], ["tools", 0, "input_schema", "type"])).toBe("object");
    expect(debugEvents.length).toBeGreaterThan(0);
  });

  test("non-tool response throws SchemaValidationError after repair retry", async () => {
    const calls: unknown[] = [];
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: fakeAnthropic(calls, [
        { content: [{ type: "text", text: commandJson }] },
        { content: [{ type: "text", text: commandJson }] }
      ])
    });

    await expect(adapter.generateCommandProposal(input("command"))).rejects.toBeInstanceOf(SchemaValidationError);
    expect(calls).toHaveLength(2);
  });

  test("transient API error retries once", async () => {
    const calls: unknown[] = [];
    let attempts = 0;
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: {
        messages: {
          async create(params) {
            calls.push(params);
            attempts += 1;
            if (attempts === 1) throw Object.assign(new Error("timeout"), { status: 500 });
            return toolResponse("propose_command", JSON.parse(commandJson) as unknown);
          }
        }
      }
    });

    await adapter.generateCommandProposal(input("command"));
    expect(calls).toHaveLength(2);
  });

  test("answer mode dispatches to answer_response tool", async () => {
    const calls: unknown[] = [];
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: fakeAnthropic(calls, [toolResponse("answer_response", JSON.parse(answerJson) as unknown)])
    });

    expect((await adapter.generateAnswer(input("answer"))).answer).toBe("Summary.");
    expect(getPath(calls[0], ["tool_choice", "name"])).toBe("answer_response");
  });

  test("continueConversation wraps kindless tool input", async () => {
    const calls: unknown[] = [];
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: fakeAnthropic(calls, [toolResponse("answer_response", JSON.parse(answerJson) as unknown)])
    });

    const response = await adapter.continueConversation(conversationInput("explain the last command"));
    expect(response.kind).toBe("answer");
    if (response.kind === "answer") expect(response.answer).toBe("Summary.");
    expect(getPath(calls[0], ["tool_choice", "type"])).toBe("auto");
    expect(getPath(calls[0], ["tools", 0, "name"])).toBe("propose_command");
    expect(getPath(calls[0], ["tools", 1, "name"])).toBe("answer_response");
    expect(getPath(calls[0], ["tools", 0, "input_schema", "anyOf"])).toBeUndefined();
    expect(getPath(calls[0], ["tools", 1, "input_schema", "anyOf"])).toBeUndefined();
    expect(JSON.stringify(calls[0])).not.toContain("continue_response");
  });

  test("validateConfig probes endpoint and maps missing/auth/timeout failures", async () => {
    const calls: unknown[] = [];
    const adapter = new AnthropicAdapter(anthropicConfig(), {
      env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
      client: {
        messages: {
          async create(params) {
            calls.push(params);
            return { content: [{ type: "text", text: "ok" }] };
          }
        }
      }
    });
    expect((await adapter.validateConfig(anthropicConfig())).ok).toBe(true);
    expect(getPath(calls[0], ["max_tokens"])).toBe(1);
    await expect(adapter.validateConfig({ ...anthropicConfig(), apiKeyEnv: "MISSING_ANTHROPIC_KEY", apiKey: null })).rejects.toBeInstanceOf(ConfigError);

    const authError = await rejectedBy(
      new AnthropicAdapter(anthropicConfig(), {
        env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
        client: { messages: { async create() { throw Object.assign(new Error("unauthorized"), { status: 401 }); } } }
      }).validateConfig(anthropicConfig())
    );
    expect(authError).toBeInstanceOf(LLMError);
    expect(errorMessage(authError)).toContain("authentication");

    const timeoutError = await rejectedBy(
      new AnthropicAdapter(anthropicConfig(), {
        env: { ANTHROPIC_API_KEY: "sk-ant-test123456789" },
        client: { messages: { async create() { throw new Error("timeout"); } } }
      }).validateConfig(anthropicConfig())
    );
    expect(timeoutError).toBeInstanceOf(LLMError);
    expect(errorMessage(timeoutError)).toContain("timeout");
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

  test("structuredOutput capability sends json_schema response format", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(
      compatibleConfig({ structuredOutput: true, toolUse: false, jsonMode: false, streaming: false }),
      {
        env: { OPENROUTER_API_KEY: "or-test123456789" },
        fetchFn: async (_url, init) => {
          calls.push(JSON.parse(String(init?.body)) as unknown);
          return jsonResponse({ choices: [{ message: { content: commandJson } }] }) as Response;
        }
      }
    );

    await adapter.generateCommandProposal(input("command"));
    expect(getPath(calls[0], ["response_format", "type"])).toBe("json_schema");
    expect(getPath(calls[0], ["response_format", "json_schema", "name"])).toBe("propose_command");
    expect(JSON.stringify(getPath(calls[0], ["messages"]))).not.toContain("The JSON object must validate against this JSON Schema");
  });

  test("continueConversation wraps kindless compatible responses", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(compatibleConfig({ structuredOutput: true, toolUse: true, jsonMode: false, streaming: false }), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async (_url, init) => {
        calls.push(JSON.parse(String(init?.body)) as unknown);
        return jsonResponse({ choices: [{ message: { content: answerJson } }] }) as Response;
      }
    });

    const response = await adapter.continueConversation(conversationInput("explain the last command"));
    expect(response.kind).toBe("answer");
    if (response.kind === "answer") expect(response.answer).toBe("Summary.");
    expect(getPath(calls[0], ["response_format", "type"])).toBe("json_object");
    expect(getPath(calls[0], ["tools"])).toBeUndefined();
    expect(JSON.stringify(calls[0])).not.toContain("\"json_schema\"");
  });

  test("toolUse capability sends propose_command tool and parses arguments", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(compatibleConfig({ structuredOutput: false, toolUse: true, jsonMode: false, streaming: false }), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async (_url, init) => {
        calls.push(JSON.parse(String(init?.body)) as unknown);
        return jsonResponse({
          choices: [
            {
              message: {
                tool_calls: [
                  {
                    type: "function",
                    function: { name: "propose_command", arguments: commandJson }
                  }
                ]
              }
            }
          ]
        }) as Response;
      }
    });

    expect((await adapter.generateCommandProposal(input("command"))).command).toBe("git status");
    expect(getPath(calls[0], ["tools", 0, "function", "name"])).toBe("propose_command");
    expect(getPath(calls[0], ["tool_choice", "function", "name"])).toBe("propose_command");
  });

  test("streaming capability reassembles SSE content deltas before validation", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(compatibleConfig({ structuredOutput: false, toolUse: false, jsonMode: false, streaming: true }), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async (_url, init) => {
        calls.push(JSON.parse(String(init?.body)) as unknown);
        return eventStreamResponse([answerJson.slice(0, 20), answerJson.slice(20)]) as Response;
      }
    });

    expect((await adapter.generateAnswer(input("answer"))).answer).toBe("Summary.");
    expect(getPath(calls[0], ["stream"])).toBe(true);
  });

  test("all capability flags false keeps the Stage 1 JSON-mode fallback", async () => {
    const calls: unknown[] = [];
    const debugEvents: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(compatibleConfig({ structuredOutput: false, toolUse: false, jsonMode: false, streaming: false }), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      debug: (event) => debugEvents.push(event),
      fetchFn: async (_url, init) => {
        calls.push(JSON.parse(String(init?.body)) as unknown);
        return jsonResponse({ choices: [{ message: { content: answerJson } }] }) as Response;
      }
    });

    expect((await adapter.generateAnswer(input("answer"))).answer).toBe("Summary.");
    expect(getPath(calls[0], ["response_format", "type"])).toBe("json_object");
    expect(getPath(calls[0], ["stream"])).toBeUndefined();
    expect(JSON.stringify(getPath(calls[0], ["messages"]))).toContain("Return only one valid JSON object");
    expect(JSON.stringify(getPath(calls[0], ["messages"]))).toContain("answer");
    expect(debugEvents.length).toBeGreaterThan(0);
  });

  test("validateConfig probes chat completions and maps missing/auth/timeout failures", async () => {
    const calls: unknown[] = [];
    const adapter = new OpenAICompatibleAdapter(compatibleConfig({ structuredOutput: false, toolUse: false, jsonMode: false, streaming: false }), {
      env: { OPENROUTER_API_KEY: "or-test123456789" },
      fetchFn: async (_url, init) => {
        calls.push(JSON.parse(String(init?.body)) as unknown);
        return jsonResponse({ choices: [{ message: { content: "ok" } }] }) as Response;
      }
    });
    expect((await adapter.validateConfig(compatibleConfig())).ok).toBe(true);
    expect(getPath(calls[0], ["max_tokens"])).toBe(1);
    await expect(adapter.validateConfig({ ...compatibleConfig(), apiKeyEnv: "MISSING_OPENROUTER_KEY", apiKey: null })).rejects.toBeInstanceOf(
      ConfigError
    );

    const authError = await rejectedBy(
      new OpenAICompatibleAdapter(compatibleConfig(), {
        env: { OPENROUTER_API_KEY: "or-test123456789" },
        fetchFn: async () => httpResponse("no", 401) as Response
      }).validateConfig(compatibleConfig())
    );
    expect(authError).toBeInstanceOf(LLMError);
    expect(errorMessage(authError)).toContain("authentication");

    const timeoutError = await rejectedBy(
      new OpenAICompatibleAdapter(compatibleConfig(), {
        env: { OPENROUTER_API_KEY: "or-test123456789" },
        fetchFn: async () => {
          throw new Error("timeout");
        }
      }).validateConfig(compatibleConfig())
    );
    expect(timeoutError).toBeInstanceOf(LLMError);
    expect(errorMessage(timeoutError)).toContain("timeout");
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
      osVersion: "14.4.1",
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

function conversationInput(userMessage: string): ConversationInput {
  return {
    sessionId: "session-test",
    userMessage,
    cwd: "/tmp/project",
    os: "darwin",
    shell: "zsh",
    context: {
      cwd: "/tmp/project",
      os: "darwin",
      osVersion: "14.4.1",
      arch: "arm64",
      shell: "zsh",
      cwdExists: true,
      cwdWritable: true,
      git: { isRepository: true, branch: "main" },
      project: { markers: ["package.json"] }
    },
    turns: [{ role: "user", content: "show git status" }]
  };
}

function openAIConfig(): ModelConfig {
  return { ...NeoaskConfigSchema.parse({ llm: { provider: "openai" } }).llm, apiKeyEnv: "OPENAI_API_KEY" };
}

function anthropicConfig(): ModelConfig {
  return NeoaskConfigSchema.parse({ llm: { provider: "anthropic" } }).llm;
}

function compatibleConfig(capabilities?: ModelConfig["capabilities"]): ModelConfig {
  return {
    ...NeoaskConfigSchema.parse({}).llm,
    ...(capabilities === undefined ? {} : { capabilities })
  };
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

function fakeAnthropic(calls: unknown[], outputs: unknown[]): AnthropicClientLike {
  let index = 0;
  return {
    messages: {
      async create(params) {
        calls.push(params);
        const output = outputs[Math.min(index, outputs.length - 1)] ?? outputs[0] ?? { content: [] };
        index += 1;
        return output;
      }
    }
  };
}

function toolResponse(name: string, toolInput: unknown): unknown {
  return {
    content: [
      {
        type: "tool_use",
        id: "toolu_test",
        name,
        input: toolInput
      }
    ]
  };
}

function jsonResponse(body: unknown): unknown {
  return {
    ok: true,
    status: 200,
    headers: new Headers({ "Content-Type": "application/json" }),
    async json() {
      return body;
    },
    async text() {
      return JSON.stringify(body);
    }
  };
}

function httpResponse(body: string, status: number): unknown {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers({ "Content-Type": "text/plain" }),
    async json() {
      return body;
    },
    async text() {
      return body;
    }
  };
}

function eventStreamResponse(chunks: string[]): unknown {
  const encoder = new TextEncoder();
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(encoder.encode(`data: ${JSON.stringify({ choices: [{ delta: { content: chunk } }] })}\n\n`));
      }
      controller.enqueue(encoder.encode("data: [DONE]\n\n"));
      controller.close();
    }
  });

  return new Response(stream, {
    status: 200,
    headers: { "Content-Type": "text/event-stream" }
  });
}

function getPath(value: unknown, path: Array<string | number>): unknown {
  let current = value;
  for (const segment of path) {
    if (typeof current !== "object" || current === null) return undefined;
    if (typeof segment === "number") {
      if (!Array.isArray(current)) return undefined;
      current = current[segment];
    } else {
      current = (current as Record<string, unknown>)[segment];
    }
  }
  return current;
}

async function rejectedBy(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (error) {
    return error;
  }
  throw new Error("Expected promise to reject.");
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
