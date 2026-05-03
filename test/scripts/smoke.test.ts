import { describe, expect, test } from "bun:test";
import { mkdtemp, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { discoverSmokeBinaries } from "../../scripts/smoke.js";
import { detectArch, detectOS } from "../../src/utils/platform.js";

describe("smoke script", () => {
  test("discovers only host-compatible dist binaries by default", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-smoke-"));
    const host = `neoask-${detectOS()}-${detectArch()}${detectOS() === "windows" ? ".exe" : ""}`;
    await writeFile(path.join(dir, host), "x");
    await writeFile(path.join(dir, "neoask-windows-x64.exe"), "x");

    const found = await discoverSmokeBinaries(dir);
    expect(found.map((file) => path.basename(file))).toContain(host);
    if (detectOS() !== "windows") expect(found.map((file) => path.basename(file))).not.toContain("neoask-windows-x64.exe");
  });
});
