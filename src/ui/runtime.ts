import type { UIConfig } from "../core/config.js";

export interface RichUIRuntimeOptions {
  ui: UIConfig;
  stdin?: { isTTY?: boolean };
  stdout?: { isTTY?: boolean };
  stderr?: { isTTY?: boolean };
  env?: NodeJS.ProcessEnv | undefined;
  verbose?: boolean | undefined;
}

export function shouldUseRichUI(options: RichUIRuntimeOptions): boolean {
  if (options.verbose === true) return false;
  if (options.ui.mode === "plain") return false;

  const env = options.env ?? process.env;
  if (env.CI !== undefined && env.CI !== "false") return false;
  if (env.TERM === "dumb") return false;

  const tty =
    options.stdin?.isTTY === true &&
    options.stdout?.isTTY === true &&
    options.stderr?.isTTY === true;
  if (options.ui.mode === "rich") return tty;
  return tty;
}
