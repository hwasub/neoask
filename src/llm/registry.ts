import type { ModelConfig } from "../core/config.js";
import { ConfigError } from "../utils/errors.js";
import type { LLMDebugLogger } from "./debug.js";
import type { LLMBackend } from "./types.js";
import { AnthropicAdapter, type AnthropicAdapterOptions } from "./adapters/anthropic.js";
import { OpenAIAdapter, type OpenAIAdapterOptions } from "./adapters/openai.js";
import { OpenAICompatibleAdapter, type OpenAICompatibleAdapterOptions } from "./adapters/openai-compatible.js";

export interface LLMRegistryOptions {
  openAI?: OpenAIAdapterOptions;
  openAICompatible?: OpenAICompatibleAdapterOptions;
  anthropic?: AnthropicAdapterOptions;
  debug?: LLMDebugLogger;
}

export function createLLMBackend(config: ModelConfig, options: LLMRegistryOptions = {}): LLMBackend {
  if (config.provider === "openai") {
    return new OpenAIAdapter(config, {
      ...options.openAI,
      ...(options.debug !== undefined && options.openAI?.debug === undefined ? { debug: options.debug } : {})
    });
  }
  if (config.provider === "openai-compatible") {
    return new OpenAICompatibleAdapter(config, {
      ...options.openAICompatible,
      ...(options.debug !== undefined && options.openAICompatible?.debug === undefined ? { debug: options.debug } : {})
    });
  }
  if (config.provider === "anthropic") {
    return new AnthropicAdapter(config, {
      ...options.anthropic,
      ...(options.debug !== undefined && options.anthropic?.debug === undefined ? { debug: options.debug } : {})
    });
  }

  const provider = (config as { provider?: string }).provider ?? "unknown";
  throw new ConfigError(`Unknown LLM provider: ${provider}`);
}
