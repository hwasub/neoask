import { describe, expect, test } from "bun:test";
import { mkdtemp, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { assertCleanGitTree, assertReleaseArtifacts, releaseArtifactNames } from "../../scripts/release.js";

describe("release script", () => {
  test("release artifact list includes the six binaries", () => {
    expect(releaseArtifactNames()).toEqual([
      "neoask-darwin-arm64",
      "neoask-darwin-x64",
      "neoask-linux-x64",
      "neoask-linux-arm64",
      "neoask-linux-x64-musl",
      "neoask-windows-x64.exe"
    ]);
  });

  test("dirty git tree is refused", async () => {
    await expect(
      assertCleanGitTree((async () => ({ stdout: " M src/cli.ts", stderr: "", exitCode: 0 })) as never)
    ).rejects.toThrow(/dirty/);
  });

  test("release artifact assertion requires binaries checksums and notices", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-release-"));
    for (const artifact of [...releaseArtifactNames(), "checksums.txt", "LICENSE", "THIRD_PARTY_NOTICES.md"]) {
      await writeFile(path.join(dir, artifact), "x");
    }

    await expect(assertReleaseArtifacts(dir)).resolves.toBeUndefined();
  });
});
