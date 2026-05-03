import nodePath from "node:path";
import os from "node:os";

export type RuntimeOS = "darwin" | "linux" | "windows" | "unknown";
export type RuntimeArch = "x64" | "arm64" | "unknown";
export type RuntimeShell = "bash" | "zsh" | "fish" | "powershell" | "cmd" | "unknown";

export function detectOS(platform: NodeJS.Platform = process.platform): RuntimeOS {
  if (platform === "darwin") return "darwin";
  if (platform === "linux") return "linux";
  if (platform === "win32") return "windows";
  return "unknown";
}

export function detectArch(arch: string = process.arch): RuntimeArch {
  if (arch === "x64") return "x64";
  if (arch === "arm64") return "arm64";
  return "unknown";
}

export function detectShell(
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform
): RuntimeShell {
  if (platform === "win32") {
    if (env.PSModulePath !== undefined && env.PSModulePath.length > 0) return "powershell";
    const comspec = env.ComSpec ?? env.COMSPEC;
    if (comspec !== undefined && /powershell(?:\.exe)?$/i.test(comspec)) return "powershell";
    if (comspec !== undefined && comspec.length > 0) return "cmd";
    return "cmd";
  }

  const shellPath = env.SHELL;
  if (shellPath === undefined) return "unknown";
  const shell = nodePath.basename(shellPath);
  if (shell === "bash" || shell === "zsh" || shell === "fish") return shell;
  return "unknown";
}

export function detectShellExecutable(
  env: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform
): string | undefined {
  if (platform === "win32") {
    if (env.PSModulePath !== undefined && env.PSModulePath.length > 0) return "powershell.exe";
    return env.ComSpec ?? env.COMSPEC ?? "cmd.exe";
  }

  return env.SHELL ?? undefined;
}

export function platformSummary(): string {
  return `${detectOS(os.platform())}/${detectArch(os.arch())}`;
}
