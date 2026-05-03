import type { ModelConfig } from "../core/config.js";
import { ConfigError } from "../utils/errors.js";
import type { LLMBackend } from "./types.js";
import { AnthropicAdapter } from "./adapters/anthropic.js";
import { OpenAIAdapter, type OpenAIAdapterOptions } from "./adapters/openai.js";
import { OpenAICompatibleAdapter, type OpenAICompatibleAdapterOptions } from "./adapters/openai-compatible.js";

export interface LLMRegistryOptions {
  openAI?: OpenAIAdapterOptions;
  openAICompatible?: OpenAICompatibleAdapterOptions;
}

export function createLLMBackend(config: ModelConfig, options: LLMRegistryOptions = {}): LLMBackend {
  if (config.provider === "openai") return new OpenAIAdapter(config, options.openAI);
  if (config.provider === "openai-compatible") {
    return new OpenAICompatibleAdapter(config, options.openAICompatible);
  }
  if (config.provider === "anthropic") return new AnthropicAdapter(config);

  const provider = (config as { provider?: string }).provider ?? "unknown";
  throw new ConfigError(`Unknown LLM provider: ${provider}`);
}
