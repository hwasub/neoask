import { loadConfig, mergeModelConfig, saveConfig } from "../core/config.js";
import { createLLMBackend } from "../llm/registry.js";
import { promptModelSetup } from "../ui/modelSetup.js";
import { ConfigError, formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";

export async function runModelCommand(): Promise<void> {
  try {
    const config = await loadConfig();
    const setup = await promptModelSetup(config.llm);
    const nextConfig = mergeModelConfig(config, setup.modelConfig);

    if (setup.validate) {
      const validation = await createLLMBackend(nextConfig.llm).validateConfig(nextConfig.llm);
      if (!validation.ok) throw new ConfigError(validation.message, { provider: nextConfig.llm.provider, model: nextConfig.llm.model });
      process.stdout.write(`${validation.message}\n`);
    }

    await saveConfig(nextConfig);
    process.stdout.write(`Saved ${nextConfig.llm.provider} model configuration.\n`);
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}
