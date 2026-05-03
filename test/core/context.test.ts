import { describe, expect, test } from "bun:test";
import { mkdtemp, writeFile } from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { Readable } from "node:stream";
import { collectRuntimeContext, readStdin } from "../../src/core/context.js";
import type { ContextConfig } from "../../src/core/config.js";

const stdinConfig = { enabled: true, maxBytes: 5, historyPreviewBytes: 10 };
const contextConfig: ContextConfig = { enabled: true, includeGit: true, includePackageScripts: true };

describe("readStdin", () => {
  test("TTY stdin returns absent without reading", async () => {
    const stream = Readable.from(["hello"]) as Readable & { isTTY?: boolean };
    stream.isTTY = true;
    const result = await readStdin(stdinConfig, { stream });
    expect(result.present).toBe(false);
    expect(result.contentPreview).toBe("");
  });

  test("piped stdin below cap is read", async () => {
    const stream = Readable.from([Buffer.from("hey")]) as Readable & { isTTY?: boolean };
    stream.isTTY = false;
    const result = await readStdin(stdinConfig, { stream });
    expect(result.present).toBe(true);
    expect(result.content).toBe("hey");
    expect(result.truncated).toBe(false);
  });

  test("piped stdin above cap is truncated", async () => {
    const stream = Readable.from([Buffer.from("hello world")]) as Readable & { isTTY?: boolean };
    stream.isTTY = false;
    const result = await readStdin(stdinConfig, { stream });
    expect(result.content).toBe("hello");
    expect(result.truncated).toBe(true);
    expect(result.notice).toContain("truncated");
  });

  test("invalid UTF-8 is replaced safely", async () => {
    const stream = Readable.from([Buffer.from([0xff, 0xfe, 0x61])]) as Readable & { isTTY?: boolean };
    stream.isTTY = false;
    const result = await readStdin({ ...stdinConfig, maxBytes: 10 }, { stream });
    expect(result.content).toContain("\uFFFD");
    expect(result.content).toContain("a");
  });
});

describe("collectRuntimeContext", () => {
  test("project markers and bounded package scripts are detected", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-context-"));
    await writeFile(path.join(dir, "package.json"), JSON.stringify({ scripts: { test: "bun test", build: "bun run scripts/build.ts" } }));
    await writeFile(path.join(dir, "Dockerfile"), "FROM scratch\n");
    const context = await collectRuntimeContext(contextConfig, {
      cwd: dir,
      userPrompt: "run package tests",
      execaFn: fakeGit(false) as never
    });
    expect(context.project.markers).toContain("package.json");
    expect(context.project.markers).toContain("Dockerfile");
    expect(context.project.packageScripts?.test).toBe("bun test");
    expect(context.git.isRepository).toBe(false);
  });

  test("git and non-git cwd behavior uses git probe result", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-git-"));
    const gitContext = await collectRuntimeContext(contextConfig, {
      cwd: dir,
      userPrompt: "git status",
      execaFn: fakeGit(true) as never
    });
    expect(gitContext.git.isRepository).toBe(true);
    expect(gitContext.git.branch).toBe("main");
    expect(gitContext.git.branchVerbose).toContain("[origin/main]");

    const nonGit = await collectRuntimeContext(contextConfig, {
      cwd: dir,
      userPrompt: "git status",
      execaFn: fakeGit(false) as never
    });
    expect(nonGit.git.isRepository).toBe(false);
  });
});

function fakeGit(isRepository: boolean) {
  return async (_file: string, args: string[]) => {
    const joined = args.join(" ");
    if (joined === "rev-parse --is-inside-work-tree") {
      return { exitCode: isRepository ? 0 : 1, stdout: isRepository ? "true" : "", stderr: "" };
    }
    if (joined === "branch --show-current") return { exitCode: 0, stdout: "main", stderr: "" };
    if (joined === "status --short") return { exitCode: 0, stdout: " M src/index.ts", stderr: "" };
    if (joined === "remote -v") return { exitCode: 0, stdout: "origin\tgit@example.com:repo.git (fetch)", stderr: "" };
    if (joined === "branch -vv") return { exitCode: 0, stdout: "* main abc123 [origin/main] msg", stderr: "" };
    return { exitCode: 1, stdout: "", stderr: "" };
  };
}
