import { rm } from "node:fs/promises";
import { execa } from "execa";
import { loadConfig, saveConfig, type NeoaskConfig } from "../core/config.js";
import { getNeoaskPaths } from "../core/paths.js";
import { formatUserFacingError } from "../utils/errors.js";
import { redactText } from "../utils/redact.js";
import { parseSimpleArgv } from "../utils/shell.js";

export async function runConfigCommand(action = "show"): Promise<void> {
  const paths = getNeoaskPaths();
  try {
    if (action === "path") {
      process.stdout.write(`${paths.configFile}\n`);
      return;
    }
    if (action === "reset") {
      await rm(paths.configFile, { force: true });
      process.stdout.write(`Removed ${paths.configFile}\n`);
      return;
    }
    if (action === "edit") {
      await saveConfig(await loadConfig(paths.configFile), paths.configFile);
      const editor = resolveConfigEditor(paths.configFile);
      await execa(editor.file, editor.args, { stdio: "inherit" });
      await loadConfig(paths.configFile);
      process.stdout.write(`Validated ${paths.configFile}\n`);
      return;
    }
    process.stdout.write(`${redactText(JSON.stringify(redactConfigForDisplay(await loadConfig()), null, 2))}\n`);
  } catch (error) {
    process.stderr.write(`${redactText(formatUserFacingError(error))}\n`);
    process.exitCode = 1;
  }
}

export interface ConfigEditorCommand {
  file: string;
  args: string[];
}

export function resolveConfigEditor(
  configFile: string,
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform
): ConfigEditorCommand {
  const editor = (env.VISUAL ?? env.EDITOR)?.trim();
  if (editor !== undefined && editor.length > 0) {
    const parsed = parseSimpleArgv(editor);
    if (parsed !== null) return { file: parsed.program, args: [...parsed.args, configFile] };
  }

  if (platform === "darwin") return { file: "open", args: ["-W", configFile] };
  if (platform === "win32") return { file: "notepad", args: [configFile] };
  return { file: "xdg-open", args: [configFile] };
}

export function redactConfigForDisplay(config: NeoaskConfig): NeoaskConfig {
  return {
    ...config,
    llm: {
      ...config.llm,
      apiKey: config.llm.apiKey === null ? null : "[REDACTED]"
    }
  };
}
