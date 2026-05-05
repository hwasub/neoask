import { confirm, input, password, select } from "@inquirer/prompts";
import type { ModelConfig } from "../core/config.js";
import type { LLMProvider, ProviderCapabilities } from "../llm/types.js";
import { getProviderCapabilities, getProviderDefaults } from "../llm/providerDefaults.js";

export interface ModelSetupResult {
  modelConfig: ModelConfig;
  validate: boolean;
}

type ApiKeyFields = Pick<ModelConfig, "apiKey" | "apiKeyEnv">;

export async function promptModelSetup(current: ModelConfig): Promise<ModelSetupResult> {
  const provider = await select<LLMProvider>({
    message: "Select LLM provider",
    choices: [
      { name: "OpenAI", value: "openai" },
      { name: "Anthropic", value: "anthropic" },
      { name: "OpenAI-compatible", value: "openai-compatible" }
    ],
    default: current.provider
  });

  if (provider === "openai" || provider === "anthropic") return promptOfficialProvider(current, provider);
  return promptOpenAICompatible(current);
}

export function openAICompatibleSafeDefaults(): ProviderCapabilities {
  return getProviderCapabilities("openai-compatible");
}

export function parseApiKeyInput(value: string, fallbackEnv: string | null): ApiKeyFields {
  const trimmed = value.trim();
  if (trimmed.length === 0 && fallbackEnv !== null) return { apiKey: null, apiKeyEnv: fallbackEnv };
  if (trimmed.toLowerCase().startsWith("env:")) {
    const envName = trimmed.slice(4).trim();
    return { apiKey: null, apiKeyEnv: envName.length === 0 ? fallbackEnv : envName };
  }
  return { apiKey: trimmed.length === 0 ? null : trimmed, apiKeyEnv: null };
}

async function promptOfficialProvider(
  current: ModelConfig,
  provider: Extract<LLMProvider, "openai" | "anthropic">
): Promise<ModelSetupResult> {
  const defaults = getProviderDefaults(provider);
  const modelChoices = defaults.modelChoices;
  const defaultApiKeyEnv = defaults.apiKeyEnv;
  const defaultModel = modelChoices[0] ?? current.model;
  const modelChoice = await select<string>({
    message: "Model",
    choices: [...modelChoices.map((model) => ({ name: model, value: model })), { name: "Type manually", value: "__manual__" }],
    default: provider === current.provider ? current.model : defaultModel
  });
  const model =
    modelChoice === "__manual__"
      ? await input({ message: "Model", required: true, default: provider === current.provider ? current.model : defaultModel })
      : modelChoice;

  const keyMode = await select<"env" | "inline">({
    message: "API key",
    choices: [
      { name: `Use ${defaultApiKeyEnv} environment variable`, value: "env" },
      { name: "Enter API key now", value: "inline" }
    ],
    default: "env"
  });
  const keyFields =
    keyMode === "env"
      ? { apiKey: null, apiKeyEnv: defaultApiKeyEnv }
      : {
          apiKey: await password({
            message: "API key",
            mask: "*",
            validate: (value) => (value.trim().length > 0 ? true : "Enter an API key.")
          }),
          apiKeyEnv: null
        };
  const validate = await confirm({ message: "Validate connection?", default: true });

  return {
    validate,
    modelConfig: {
      provider,
      model,
      baseUrl: provider === current.provider ? current.baseUrl : defaults.baseUrl,
      timeoutMs: provider === current.provider ? current.timeoutMs : defaults.timeoutMs,
      capabilities: defaults.capabilities,
      ...keyFields
    }
  };
}

async function promptOpenAICompatible(current: ModelConfig): Promise<ModelSetupResult> {
  const defaults = getProviderDefaults("openai-compatible");
  const defaultBaseUrl = defaults.baseUrl ?? "";
  const baseUrl = await input({
    message: "Base URL",
    required: true,
    default: current.provider === "openai-compatible" ? current.baseUrl ?? defaultBaseUrl : defaultBaseUrl
  });
  const model = await input({
    message: "Model",
    required: true,
    default: current.provider === "openai-compatible" ? current.model : defaults.model
  });
  const defaultApiKeyEnv = current.provider === "openai-compatible" ? current.apiKeyEnv ?? defaults.apiKeyEnv : defaults.apiKeyEnv;
  const keyMode = await select<"env" | "inline">({
    message: "API key",
    choices: [
      { name: `Use ${defaultApiKeyEnv} environment variable`, value: "env" },
      { name: "Enter API key now", value: "inline" }
    ],
    default: "env"
  });
  const keyFields =
    keyMode === "env"
      ? {
          apiKey: null,
          apiKeyEnv: await input({
            message: "Environment variable",
            required: true,
            default: defaultApiKeyEnv
          })
        }
      : {
          apiKey: await password({
            message: "API key",
            mask: "*",
            validate: (value) => (value.trim().length > 0 ? true : "Enter an API key.")
          }),
          apiKeyEnv: null
        };
  const capabilityMode = await select<"safe" | "manual">({
    message: "Capabilities",
    choices: [
      { name: "Use safe defaults", value: "safe" },
      { name: "Configure manually", value: "manual" }
    ],
    default: "safe"
  });
  const capabilities =
    capabilityMode === "safe" ? openAICompatibleSafeDefaults() : await promptCapabilities(current.capabilities ?? openAICompatibleSafeDefaults());
  const validate = await confirm({ message: "Validate connection?", default: true });

  return {
    validate,
    modelConfig: {
      provider: "openai-compatible",
      model,
      baseUrl,
      timeoutMs: current.provider === "openai-compatible" ? current.timeoutMs : defaults.timeoutMs,
      capabilities,
      ...keyFields
    }
  };
}

async function promptCapabilities(defaults: ProviderCapabilities): Promise<ProviderCapabilities> {
  return {
    structuredOutput: await confirm({ message: "Structured output?", default: defaults.structuredOutput }),
    toolUse: await confirm({ message: "Tool use?", default: defaults.toolUse }),
    jsonMode: await confirm({ message: "JSON mode?", default: defaults.jsonMode }),
    streaming: await confirm({ message: "Streaming?", default: defaults.streaming })
  };
}
