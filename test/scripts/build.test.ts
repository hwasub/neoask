import { describe, expect, test } from "bun:test";
import { mkdtemp, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { sha256Hex } from "../../src/safety/checksum.js";
import { BUILD_TARGETS, checksumLines, selectBuildTargets } from "../../scripts/build.js";

describe("build script target matrix", () => {
  test("--all selects the six spec artifacts", () => {
    expect(BUILD_TARGETS.map((target) => target.artifactName)).toEqual([
      "neoask-darwin-arm64",
      "neoask-darwin-x64",
      "neoask-linux-x64",
      "neoask-linux-arm64",
      "neoask-linux-x64-musl",
      "neoask-windows-x64.exe"
    ]);
    expect(selectBuildTargets(["--all"], "darwin", "arm64")).toHaveLength(6);
  });

  test("host build selects one non-musl target", () => {
    expect(selectBuildTargets([], "linux", "x64").map((target) => target.target)).toEqual(["bun-linux-x64"]);
    expect(() => selectBuildTargets([], "unknown", "unknown")).toThrow(/Unsupported build host/);
  });

  test("checksumLines formats sha256 with artifact basename", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-build-test-"));
    const file = path.join(dir, "neoask-test");
    await writeFile(file, "hello");
    expect(await checksumLines([file])).toEqual([`${sha256Hex("hello")}  neoask-test`]);
  });
});
