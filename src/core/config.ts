import { chmod, mkdir, readFile, writeFile } from "node:fs/promises";
import path from "node:path";
import { z } from "zod";
import { getNeoaskPaths } from "./paths.js";
import type { LLMProvider, ProviderCapabilities, StdinConfig } from "../llm/types.js";
import { ConfigError, SchemaValidationError } from "../utils/errors.js";

const OPENROUTER_BASE_URL = "https://openrouter.ai/api/v1";
const DEFAULT_OPENROUTER_MODEL = process.env.OPENROUTER_API_MODEL ?? "openrouter/auto";

const ProviderCapabilitiesSchema = z
  .object({
    structuredOutput: z.boolean().default(false),
    toolUse: z.boolean().default(false),
    jsonMode: z.boolean().default(false),
    streaming: z.boolean().default(true)
  })
  .strict();

const RawModelConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    provider: z.enum(["openai", "anthropic", "openai-compatible"]).optional(),
    model: z.string().min(1).optional(),
    apiKeyEnv: z.string().min(1).nullable().optional(),
    apiKey: z.string().min(1).nullable().optional(),
    baseUrl: z.string().min(1).nullable().optional(),
    timeoutMs: z.number().int().min(1000).max(120000).optional(),
    capabilities: ProviderCapabilitiesSchema.partial().optional()
    })
    .strict()
);

const SafetyConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    engine: z.enum(["tirith", "fallback"]).default("tirith"),
    tirithPath: z.string().min(1).default("auto"),
    downloadIfMissing: z.boolean().default(false),
    checkTimeoutMs: z.number().int().min(500).max(30000).default(3000),
    fallbackEnabled: z.boolean().default(true),
    allowExecutionOnSafetyError: z.boolean().default(false)
    })
    .strict()
);

const ExecutionConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    confirmBeforeExecute: z.boolean().default(true),
    allowShellMode: z.boolean().default(true),
    requireTypedConfirmationForWarn: z.boolean().default(false),
    blockOnSafetyBlock: z.boolean().default(true)
    })
    .strict()
);

const ContextConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    enabled: z.boolean().default(true),
    includeGit: z.boolean().default(true),
    includePackageScripts: z.boolean().default(true)
    })
    .strict()
);

export const StdinConfigSchema = z
  .preprocess(
    (value) => value ?? {},
    z
  .object({
    enabled: z.boolean().default(true),
    maxBytes: z.number().int().positive().max(1024 * 1024).default(65536),
    historyPreviewBytes: z.number().int().positive().max(65536).default(4096)
      })
      .strict()
  );

const HistoryConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    enabled: z.boolean().default(true),
    path: z.string().min(1).nullable().default(null),
    maxStdoutPreviewBytes: z.number().int().positive().max(1024 * 1024).default(8192),
    maxStderrPreviewBytes: z.number().int().positive().max(1024 * 1024).default(8192)
    })
    .strict()
);

const UIConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    mode: z.enum(["auto", "rich", "plain"]).default("auto"),
    color: z.enum(["auto", "always", "never"]).default("auto"),
    compact: z.boolean().default(false)
    })
    .strict()
);

const RawNeoaskConfigSchema = z.preprocess(
  (value) => value ?? {},
  z
  .object({
    llm: z.unknown().optional(),
    safety: z.unknown().optional(),
    execution: z.unknown().optional(),
    context: z.unknown().optional(),
    stdin: z.unknown().optional(),
    history: z.unknown().optional(),
    ui: z.unknown().optional()
    })
    .strict()
);

export const NeoaskConfigSchema = RawNeoaskConfigSchema.transform((raw) => {
  const rawModel = RawModelConfigSchema.parse(raw.llm);
  const provider = rawModel.provider ?? "openai-compatible";
  const history = HistoryConfigSchema.parse(raw.history);
  return {
    llm: applyModelDefaults(provider, rawModel),
    safety: SafetyConfigSchema.parse(raw.safety),
    execution: ExecutionConfigSchema.parse(raw.execution),
    context: ContextConfigSchema.parse(raw.context),
    stdin: StdinConfigSchema.parse(raw.stdin),
    history: {
      ...history,
      path: history.path ?? getNeoaskPaths().historyFile
    },
    ui: UIConfigSchema.parse(raw.ui)
  };
});

export type SafetyConfig = z.infer<typeof SafetyConfigSchema>;
export type ExecutionConfig = z.infer<typeof ExecutionConfigSchema>;
export type ContextConfig = z.infer<typeof ContextConfigSchema>;
export type HistoryConfig = z.infer<typeof HistoryConfigSchema> & { path: string };
export type UIConfig = z.infer<typeof UIConfigSchema>;
export type ModelConfig = {
  provider: LLMProvider;
  model: string;
  apiKeyEnv: string | null;
  apiKey: string | null;
  baseUrl: string | null;
  timeoutMs: number;
  capabilities: ProviderCapabilities;
};
export type NeoaskConfig = {
  llm: ModelConfig;
  safety: SafetyConfig;
  execution: ExecutionConfig;
  context: ContextConfig;
  stdin: StdinConfig;
  history: HistoryConfig;
  ui: UIConfig;
};

export async function loadConfig(configPath = getNeoaskPaths().configFile): Promise<NeoaskConfig> {
  let parsedInput: unknown = {};
  try {
    const text = await readFile(configPath, "utf8");
    parsedInput = JSON.parse(text) as unknown;
  } catch (cause) {
    if (isNotFound(cause)) return NeoaskConfigSchema.parse({});
    if (cause instanceof SyntaxError) {
      throw new ConfigError(`Config file is not valid JSON: ${configPath}`, { cause });
    }
    throw new ConfigError(`Unable to read config file: ${configPath}`, { cause });
  }

  const result = NeoaskConfigSchema.safeParse(parsedInput);
  if (!result.success) {
    throw new SchemaValidationError(`Config file failed validation: ${configPath}`, { cause: result.error });
  }
  return result.data;
}

export async function saveConfig(config: NeoaskConfig, configPath = getNeoaskPaths().configFile): Promise<void> {
  await mkdir(path.dirname(configPath), { recursive: true });
  await writeFile(configPath, `${JSON.stringify(config, null, 2)}\n`, { mode: 0o600 });
  await chmod(configPath, 0o600).catch(() => undefined);
}

export function mergeModelConfig(config: NeoaskConfig, modelConfig: ModelConfig): NeoaskConfig {
  return {
    ...config,
    llm: modelConfig
  };
}

function applyModelDefaults(provider: LLMProvider, raw: z.infer<typeof RawModelConfigSchema>): ModelConfig {
  if (provider === "openai") {
    return {
      provider,
      model: raw.model ?? "gpt-5.2",
      apiKeyEnv: raw.apiKeyEnv ?? "OPENAI_API_KEY",
      apiKey: raw.apiKey ?? null,
      baseUrl: raw.baseUrl ?? null,
      timeoutMs: raw.timeoutMs ?? 30000,
      capabilities: {
        structuredOutput: raw.capabilities?.structuredOutput ?? true,
        toolUse: raw.capabilities?.toolUse ?? true,
        jsonMode: raw.capabilities?.jsonMode ?? true,
        streaming: raw.capabilities?.streaming ?? true
      }
    };
  }

  if (provider === "anthropic") {
    return {
      provider,
      model: raw.model ?? "claude-opus-4-7",
      apiKeyEnv: raw.apiKeyEnv ?? "ANTHROPIC_API_KEY",
      apiKey: raw.apiKey ?? null,
      baseUrl: raw.baseUrl ?? null,
      timeoutMs: raw.timeoutMs ?? 30000,
      capabilities: {
        structuredOutput: raw.capabilities?.structuredOutput ?? false,
        toolUse: raw.capabilities?.toolUse ?? true,
        jsonMode: raw.capabilities?.jsonMode ?? false,
        streaming: raw.capabilities?.streaming ?? true
      }
    };
  }

  return {
    provider,
    model: raw.model ?? DEFAULT_OPENROUTER_MODEL,
    apiKeyEnv: raw.apiKeyEnv ?? "OPENROUTER_API_KEY",
    apiKey: raw.apiKey ?? null,
    baseUrl: raw.baseUrl ?? OPENROUTER_BASE_URL,
    timeoutMs: raw.timeoutMs ?? 30000,
    capabilities: {
      structuredOutput: raw.capabilities?.structuredOutput ?? false,
      toolUse: raw.capabilities?.toolUse ?? false,
      jsonMode: raw.capabilities?.jsonMode ?? false,
      streaming: raw.capabilities?.streaming ?? true
    }
  };
}

function isNotFound(error: unknown): boolean {
  return typeof error === "object" && error !== null && "code" in error && error.code === "ENOENT";
}
