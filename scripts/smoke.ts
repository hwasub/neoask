import { execa } from "execa";
import { readdir } from "node:fs/promises";
import path from "node:path";
import { detectArch, detectOS } from "../src/utils/platform.js";

const commands = [
  ["--help"],
  ["version"],
  ["doctor", "--offline"],
  ["safety", "status"]
] as const;

if (import.meta.main) {
  await main(process.argv.slice(2));
}

export async function main(args: string[]): Promise<void> {
  const binaries = args.length > 0 ? args : await discoverSmokeBinaries("dist");
  if (binaries.length === 0) throw new Error("No compatible neoask binaries found to smoke test.");

  for (const binary of binaries) {
    await smokeBinary(binary);
  }
  console.log(`Smoke checks passed for ${binaries.join(", ")}`);
}

export async function smokeBinary(binary: string): Promise<void> {
  for (const args of commands) {
    const result = await execa(binary, args, { reject: false });
    if (result.exitCode !== 0) {
      console.error(`${binary} ${args.join(" ")} failed`);
      console.error(result.stderr);
      process.exit(1);
    }
  }
}

export async function discoverSmokeBinaries(distDir: string): Promise<string[]> {
  const os = detectOS();
  const arch = detectArch();
  const suffix = os === "windows" ? ".exe" : "";
  const names = new Set<string>(["neoask", `neoask-${os}-${arch}${suffix}`]);
  if (os === "linux" && arch === "x64") names.add("neoask-linux-x64-musl");
  const entries = await readdir(distDir).catch(() => []);
  return entries.filter((entry) => names.has(entry)).map((entry) => path.join(distDir, entry));
}
