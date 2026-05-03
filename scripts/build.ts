import { mkdir, readFile, rm, writeFile } from "node:fs/promises";
import path from "node:path";
import { sha256Hex } from "../src/safety/checksum.js";
import { detectArch, detectOS, type RuntimeArch, type RuntimeOS } from "../src/utils/platform.js";

export interface NeoaskBuildTarget {
  os: Exclude<RuntimeOS, "unknown">;
  arch: Exclude<RuntimeArch, "unknown">;
  target: Bun.Build.CompileTarget;
  artifactName: string;
}

export const BUILD_TARGETS: NeoaskBuildTarget[] = [
  { os: "darwin", arch: "arm64", target: "bun-darwin-arm64", artifactName: "neoask-darwin-arm64" },
  { os: "darwin", arch: "x64", target: "bun-darwin-x64", artifactName: "neoask-darwin-x64" },
  { os: "linux", arch: "x64", target: "bun-linux-x64", artifactName: "neoask-linux-x64" },
  { os: "linux", arch: "arm64", target: "bun-linux-arm64", artifactName: "neoask-linux-arm64" },
  { os: "linux", arch: "x64", target: "bun-linux-x64-musl", artifactName: "neoask-linux-x64-musl" },
  { os: "windows", arch: "x64", target: "bun-windows-x64", artifactName: "neoask-windows-x64.exe" }
];

if (import.meta.main) {
  await main(process.argv.slice(2));
}

export async function main(args: string[]): Promise<void> {
  const buildAll = args.includes("--all");
  const targets = selectBuildTargets(args, detectOS(), detectArch());
  await rm("dist", { recursive: true, force: true });
  await mkdir("dist", { recursive: true });

  const builtFiles: string[] = [];
  for (const target of targets) {
    const artifactName = buildAll ? target.artifactName : "neoask";
    const outfile = path.resolve("dist", artifactName);
    await compileTarget(target, outfile);
    builtFiles.push(outfile);
    console.log(`Built ${path.relative(process.cwd(), outfile)} for ${target.target}`);
  }

  if (buildAll) {
    const checksums = await checksumLines(builtFiles);
    await writeFile(path.resolve("dist", "checksums.txt"), `${checksums.join("\n")}\n`);
    console.log("Wrote dist/checksums.txt");
  }
}

export function selectBuildTargets(args: string[], os: RuntimeOS, arch: RuntimeArch): NeoaskBuildTarget[] {
  if (args.includes("--all")) return BUILD_TARGETS;
  const target = BUILD_TARGETS.find((candidate) => candidate.os === os && candidate.arch === arch && !candidate.target.endsWith("-musl"));
  if (target === undefined) throw new Error(`Unsupported build host: ${os}/${arch}`);
  return [target];
}

export async function checksumLines(files: string[]): Promise<string[]> {
  const lines: string[] = [];
  for (const file of files) {
    lines.push(`${sha256Hex(await readFile(file))}  ${path.basename(file)}`);
  }
  return lines;
}

async function compileTarget(target: NeoaskBuildTarget, outfile: string): Promise<void> {
  const result = await Bun.build({
    entrypoints: ["./src/cli.ts"],
    target: "bun",
    compile: {
      target: target.target,
      outfile
    }
  });

  if (!result.success) {
    for (const log of result.logs) {
      console.error(log);
    }
    process.exit(1);
  }
}
