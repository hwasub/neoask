import type { LLMProvider, ProviderCapabilities } from "./types.js";

export const DEFAULT_LLM_PROVIDER: LLMProvider = "openai-compatible";

export interface ProviderDefaultMetadata {
  model: string;
  modelEnv: string | null;
  apiKeyEnv: string;
  baseUrl: string | null;
  timeoutMs: number;
  capabilities: ProviderCapabilities;
  modelChoices: readonly string[];
}

export interface ProviderDefaults extends ProviderDefaultMetadata {
  provider: LLMProvider;
}

type Environment = Readonly<Record<string, string | undefined>>;

export const PROVIDER_DEFAULTS: Record<LLMProvider, ProviderDefaultMetadata> = {
  openai: {
    model: "gpt-5.2",
    modelEnv: null,
    apiKeyEnv: "OPENAI_API_KEY",
    baseUrl: null,
    timeoutMs: 30000,
    capabilities: {
      structuredOutput: true,
      toolUse: true,
      jsonMode: true,
      streaming: true
    },
    modelChoices: ["gpt-5.2", "gpt-5.2-mini"]
  },
  anthropic: {
    model: "claude-opus-4-7",
    modelEnv: null,
    apiKeyEnv: "ANTHROPIC_API_KEY",
    baseUrl: null,
    timeoutMs: 30000,
    capabilities: {
      structuredOutput: false,
      toolUse: true,
      jsonMode: false,
      streaming: true
    },
    modelChoices: ["claude-opus-4-7"]
  },
  "openai-compatible": {
    model: "openrouter/auto",
    modelEnv: "OPENROUTER_API_MODEL",
    apiKeyEnv: "OPENROUTER_API_KEY",
    baseUrl: "https://openrouter.ai/api/v1",
    timeoutMs: 30000,
    capabilities: {
      structuredOutput: false,
      toolUse: false,
      jsonMode: false,
      streaming: true
    },
    modelChoices: []
  }
};

export function getProviderDefaults(provider: LLMProvider, env: Environment = process.env): ProviderDefaults {
  const metadata = PROVIDER_DEFAULTS[provider];
  return {
    provider,
    model: metadata.modelEnv === null ? metadata.model : env[metadata.modelEnv] ?? metadata.model,
    modelEnv: metadata.modelEnv,
    apiKeyEnv: metadata.apiKeyEnv,
    baseUrl: metadata.baseUrl,
    timeoutMs: metadata.timeoutMs,
    capabilities: { ...metadata.capabilities },
    modelChoices: [...metadata.modelChoices]
  };
}

export function getProviderCapabilities(provider: LLMProvider): ProviderCapabilities {
  return { ...PROVIDER_DEFAULTS[provider].capabilities };
}
