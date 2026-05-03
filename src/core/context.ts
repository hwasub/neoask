import { access, readFile, readdir, stat } from "node:fs/promises";
import { constants } from "node:fs";
import os from "node:os";
import path from "node:path";
import type { Readable } from "node:stream";
import { execa } from "execa";
import type { ContextConfig } from "./config.js";
import type { RuntimeContext, StdinConfig, StdinContext } from "../llm/types.js";
import { detectArch, detectOS, detectShell } from "../utils/platform.js";
import { redactText, truncateUtf8 } from "../utils/redact.js";

const PROJECT_MARKERS = [
  "package.json",
  "bun.lock",
  "pnpm-lock.yaml",
  "package-lock.json",
  "yarn.lock",
  "Dockerfile",
  "docker-compose.yml",
  "compose.yml",
  "pyproject.toml",
  "requirements.txt",
  "Cargo.toml",
  "go.mod",
  "Makefile"
] as const;

export interface ReadStdinOptions {
  stream?: Readable & { isTTY?: boolean };
}

export interface CollectRuntimeContextOptions {
  cwd?: string;
  env?: NodeJS.ProcessEnv;
  userPrompt?: string;
  execaFn?: typeof execa;
}

export async function readStdin(config: StdinConfig, options: ReadStdinOptions = {}): Promise<StdinContext> {
  const stream = options.stream ?? (process.stdin as Readable & { isTTY?: boolean });
  if (!config.enabled || stream.isTTY !== false) {
    return { present: false, bytes: 0, truncated: false, contentPreview: "" };
  }

  const chunks: Buffer[] = [];
  let bytes = 0;
  let truncated = false;

  for await (const chunk of stream) {
    const buffer = Buffer.isBuffer(chunk) ? chunk : Buffer.from(String(chunk));
    bytes += buffer.byteLength;
    if (!truncated) {
      const current = chunks.reduce((sum, item) => sum + item.byteLength, 0);
      const remaining = config.maxBytes - current;
      if (remaining > 0) chunks.push(buffer.subarray(0, remaining));
      if (buffer.byteLength > remaining) truncated = true;
    }
  }

  const capped = Buffer.concat(chunks);
  const decoded = new TextDecoder("utf-8", { fatal: false }).decode(capped);
  const content = redactText(decoded);
  const contentPreview = truncateUtf8(content, config.historyPreviewBytes);
  const result: StdinContext = {
    present: bytes > 0,
    bytes,
    truncated,
    contentPreview
  };

  if (bytes > 0) result.content = content;
  if (truncated) result.notice = `stdin exceeded ${config.maxBytes} bytes and was truncated.`;
  return result;
}

export async function collectRuntimeContext(
  config: ContextConfig,
  options: CollectRuntimeContextOptions = {}
): Promise<RuntimeContext> {
  const cwd = options.cwd ?? process.cwd();
  const env = options.env ?? process.env;
  const execaFn = options.execaFn ?? execa;
  const cwdExists = await exists(cwd);
  const cwdWritable = cwdExists ? await writable(cwd) : false;
  const markers = config.enabled ? await detectProjectMarkers(cwd) : [];
  const isRepository = config.enabled && config.includeGit ? await isGitRepository(cwd, execaFn) : false;

  const packageScripts = shouldReadPackageScripts(config, options.userPrompt, markers)
    ? await readBoundedPackageScripts(path.join(cwd, "package.json"))
    : undefined;

  return {
    cwd,
    os: detectOS(),
    osVersion: await collectOSVersion(execaFn),
    arch: detectArch(),
    shell: detectShell(env),
    cwdExists,
    cwdWritable,
    git: {
      isRepository,
      ...(isRepository ? await collectGitContext(cwd, execaFn) : {})
    },
    project: {
      markers,
      ...(packageScripts !== undefined ? { packageScripts } : {})
    }
  };
}

async function collectOSVersion(execaFn: typeof execa): Promise<string> {
  if (process.platform === "darwin") {
    try {
      const result = await execaFn("sw_vers", ["-productVersion"], { reject: false });
      const version = result.stdout.trim();
      if (result.exitCode === 0 && version.length > 0) return version;
    } catch {
      // Fall back to the kernel release when the macOS product version probe is unavailable.
    }
  }

  return os.release();
}

async function exists(filePath: string): Promise<boolean> {
  try {
    await access(filePath, constants.F_OK);
    return true;
  } catch {
    return false;
  }
}

async function writable(filePath: string): Promise<boolean> {
  try {
    await access(filePath, constants.W_OK);
    return true;
  } catch {
    return false;
  }
}

async function detectProjectMarkers(cwd: string): Promise<string[]> {
  const entries = new Set(await readdir(cwd).catch(() => []));
  return PROJECT_MARKERS.filter((marker) => entries.has(marker));
}

async function isGitRepository(cwd: string, execaFn: typeof execa): Promise<boolean> {
  const result = await execaFn("git", ["rev-parse", "--is-inside-work-tree"], {
    cwd,
    reject: false,
    timeout: 1000
  });
  return result.exitCode === 0 && result.stdout.trim() === "true";
}

async function collectGitContext(cwd: string, execaFn: typeof execa) {
  const [branch, status, remotes, branchVerbose] = await Promise.all([
    execaFn("git", ["branch", "--show-current"], { cwd, reject: false, timeout: 1000 }),
    execaFn("git", ["status", "--short"], { cwd, reject: false, timeout: 1000 }),
    execaFn("git", ["remote", "-v"], { cwd, reject: false, timeout: 1000 }),
    execaFn("git", ["branch", "-vv"], { cwd, reject: false, timeout: 1000 })
  ]);

  return {
    ...(branch.exitCode === 0 && branch.stdout.trim().length > 0 ? { branch: branch.stdout.trim() } : {}),
    ...(status.exitCode === 0 ? { statusShort: truncateUtf8(status.stdout, 4096) } : {}),
    ...(remotes.exitCode === 0
      ? { remotes: remotes.stdout.split("\n").filter((line) => line.trim().length > 0).slice(0, 20) }
      : {}),
    ...(branchVerbose.exitCode === 0 ? { branchVerbose: truncateUtf8(branchVerbose.stdout, 4096) } : {})
  };
}

function shouldReadPackageScripts(config: ContextConfig, userPrompt: string | undefined, markers: string[]): boolean {
  if (!config.enabled || !config.includePackageScripts || !markers.includes("package.json")) return false;
  if (userPrompt === undefined) return false;
  return /\b(?:npm|pnpm|yarn|bun|package|script|test|build|lint)\b/i.test(userPrompt);
}

async function readBoundedPackageScripts(packageJsonPath: string): Promise<Record<string, string> | undefined> {
  try {
    const file = await stat(packageJsonPath);
    if (file.size > 64 * 1024) return undefined;
    const parsed = JSON.parse(await readFile(packageJsonPath, "utf8")) as unknown;
    if (typeof parsed !== "object" || parsed === null || !("scripts" in parsed)) return undefined;
    const scripts = (parsed as { scripts?: unknown }).scripts;
    if (typeof scripts !== "object" || scripts === null || Array.isArray(scripts)) return undefined;
    return Object.fromEntries(
      Object.entries(scripts)
        .filter((entry): entry is [string, string] => typeof entry[1] === "string")
        .slice(0, 20)
        .map(([key, value]) => [key, truncateUtf8(value, 200)])
    );
  } catch {
    return undefined;
  }
}
