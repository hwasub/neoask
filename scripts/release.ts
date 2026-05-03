import { access, copyFile, readFile, stat } from "node:fs/promises";
import path from "node:path";
import { execa } from "execa";
import { BUILD_TARGETS } from "./build.js";

const RELEASE_DOCS = ["LICENSE", "THIRD_PARTY_NOTICES.md"] as const;

if (import.meta.main) {
  await main(process.argv.slice(2));
}

export async function main(args: string[]): Promise<void> {
  const dryRun = args.includes("--dry-run");
  await assertCleanGitTree();
  const version = await packageVersion();
  const artifacts = releaseArtifactNames();

  if (dryRun) {
    console.log(`Release ${version} would build: ${artifacts.concat([...RELEASE_DOCS, "checksums.txt"]).join(", ")}`);
    return;
  }

  await execa("bun", ["run", "scripts/build.ts", "--all"], { stdio: "inherit" });
  await copyReleaseDocs("dist");
  await assertReleaseArtifacts("dist");
  console.log(`Release ${version} prepared in dist/`);
}

export async function assertCleanGitTree(execaFn: typeof execa = execa): Promise<void> {
  const result = await execaFn("git", ["status", "--porcelain"], { reject: false });
  if (result.exitCode !== 0) throw new Error("Unable to inspect git status; refusing release.");
  if (result.stdout.trim().length > 0) throw new Error("Working tree is dirty; refusing release.");
}

export function releaseArtifactNames(): string[] {
  return BUILD_TARGETS.map((target) => target.artifactName);
}

export async function copyReleaseDocs(distDir: string): Promise<void> {
  for (const file of RELEASE_DOCS) {
    await copyFile(file, path.join(distDir, file));
  }
}

export async function assertReleaseArtifacts(distDir: string): Promise<void> {
  for (const artifact of [...releaseArtifactNames(), "checksums.txt", ...RELEASE_DOCS]) {
    const target = path.join(distDir, artifact);
    await access(target);
    const info = await stat(target);
    if (!info.isFile() || info.size === 0) throw new Error(`Release artifact is empty or missing: ${artifact}`);
  }
}

async function packageVersion(): Promise<string> {
  const parsed = JSON.parse(await readFile("package.json", "utf8")) as { version?: unknown };
  if (typeof parsed.version !== "string" || parsed.version.length === 0) throw new Error("package.json version is missing.");
  return parsed.version;
}
