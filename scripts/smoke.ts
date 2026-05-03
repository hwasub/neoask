import { execa } from "execa";

const binary = process.argv[2] ?? "./dist/neoask";
const commands = [
  [binary, ["--help"]],
  [binary, ["version"]],
  [binary, ["doctor", "--offline"]],
  [binary, ["safety", "status"]]
] as const;

for (const [file, args] of commands) {
  const result = await execa(file, args, { reject: false });
  if (result.exitCode !== 0) {
    console.error(`${file} ${args.join(" ")} failed`);
    console.error(result.stderr);
    process.exit(1);
  }
}

console.log(`Smoke checks passed for ${binary}`);
