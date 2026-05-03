import { mkdir } from "node:fs/promises";
import { detectArch, detectOS } from "../src/utils/platform.js";

const os = detectOS();
const arch = detectArch();

const target = targetForHost(os, arch);
if (target === null) {
  throw new Error(`Unsupported build host: ${os}/${arch}`);
}

await mkdir("dist", { recursive: true });
const result = await Bun.build({
  entrypoints: ["./src/cli.ts"],
  target: "bun",
  compile: {
    target,
    outfile: "dist/neoask"
  }
});

if (!result.success) {
  for (const log of result.logs) {
    console.error(log);
  }
  process.exit(1);
}

console.log(`Built dist/neoask for ${target}`);

function targetForHost(os: string, arch: string): Bun.Build.CompileTarget | null {
  if (os === "darwin" && arch === "arm64") return "bun-darwin-arm64";
  if (os === "darwin" && arch === "x64") return "bun-darwin-x64";
  if (os === "linux" && arch === "arm64") return "bun-linux-arm64";
  if (os === "linux" && arch === "x64") return "bun-linux-x64";
  if (os === "windows" && arch === "x64") return "bun-windows-x64";
  return null;
}
