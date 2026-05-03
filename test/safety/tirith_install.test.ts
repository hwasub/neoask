import { describe, expect, test } from "bun:test";
import { gzipSync } from "node:zlib";
import { mkdir, mkdtemp, readFile, stat, writeFile } from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { getNeoaskPaths } from "../../src/core/paths.js";
import { sha256Hex } from "../../src/safety/checksum.js";
import { installTirithBinary, updateTirithBinary } from "../../src/safety/tirithBinary.js";
import { SafetyError } from "../../src/utils/errors.js";

const apiUrl = "https://api.github.com/repos/sheeki03/tirith/releases/latest";
const assetUrl = "https://github.com/sheeki03/tirith/releases/download/v0.3.0/tirith-aarch64-apple-darwin.tar.gz";
const checksumUrl = "https://github.com/sheeki03/tirith/releases/download/v0.3.0/checksums.txt";
const assetName = "tirith-aarch64-apple-darwin.tar.gz";

describe("tirith install/update", () => {
  test("happy path writes binary and metadata after checksum and smoke test", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-tirith-install-"));
    const paths = getNeoaskPaths({ platform: "darwin", homeDir: dir });
    const binary = "#!/bin/sh\necho tirith 0.3.0\n";
    const archive = makeTarGz("tirith-package/tirith", binary);
    const checksum = sha256Hex(archive);

    const result = await installTirithBinary({
      paths,
      platform: "darwin",
      arch: "arm64",
      fetchFn: fakeFetch(checksum, archive),
      execaFn: smokeOk(),
      now: () => new Date("2026-05-03T00:00:00Z")
    });

    expect(result.assetName).toBe(assetName);
    expect(await readFile(paths.tirithPath, "utf8")).toBe(binary);
    expect((await stat(paths.tirithPath)).mode & 0o111).toBeGreaterThan(0);
    const metadata = JSON.parse(await readFile(paths.tirithMetadataFile, "utf8")) as Record<string, string>;
    expect(metadata.version).toBe("0.3.0");
    expect(metadata.license).toBe("AGPL-3.0-only");
    expect(metadata.sha256).toBe(checksum);
  });

  test("mismatched checksum refuses install and leaves no partial binary", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-tirith-mismatch-"));
    const paths = getNeoaskPaths({ platform: "darwin", homeDir: dir });
    const archive = makeTarGz("tirith", "new");

    await expect(
      installTirithBinary({
        paths,
        platform: "darwin",
        arch: "arm64",
        fetchFn: fakeFetch("0".repeat(64), archive),
        execaFn: smokeOk()
      })
    ).rejects.toBeInstanceOf(SafetyError);
    await expect(readFile(paths.tirithPath)).rejects.toThrow();
  });

  test("non-HTTPS asset URL is refused before binary download", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-tirith-http-"));
    const paths = getNeoaskPaths({ platform: "darwin", homeDir: dir });
    const fetched: string[] = [];
    const archive = makeTarGz("tirith", "new");
    const checksum = sha256Hex(archive);

    await expect(
      installTirithBinary({
        paths,
        platform: "darwin",
        arch: "arm64",
        fetchFn: fakeFetch(checksum, archive, { assetUrl: "http://example.test/tirith.tar.gz", fetched }),
        execaFn: smokeOk()
      })
    ).rejects.toThrow(/non-HTTPS/);
    expect(fetched).toEqual([apiUrl]);
  });

  test("missing checksum refuses with clear error", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-tirith-no-checksum-"));
    const paths = getNeoaskPaths({ platform: "darwin", homeDir: dir });
    const archive = makeTarGz("tirith", "new");

    await expect(
      installTirithBinary({
        paths,
        platform: "darwin",
        arch: "arm64",
        fetchFn: fakeFetch(sha256Hex(archive), archive, { checksumText: "" }),
        execaFn: smokeOk()
      })
    ).rejects.toThrow(/checksum unavailable/);
  });

  test("update restores previous binary when smoke test fails", async () => {
    const dir = await mkdtemp(path.join(os.tmpdir(), "neoask-tirith-rollback-"));
    const paths = getNeoaskPaths({ platform: "darwin", homeDir: dir });
    await mkdir(path.dirname(paths.tirithPath), { recursive: true });
    await writeFile(paths.tirithPath, "old", { mode: 0o755 });
    const archive = makeTarGz("tirith", "new");

    await expect(
      updateTirithBinary({
        paths,
        platform: "darwin",
        arch: "arm64",
        fetchFn: fakeFetch(sha256Hex(archive), archive),
        execaFn: smokeFail()
      })
    ).rejects.toBeInstanceOf(SafetyError);
    expect(await readFile(paths.tirithPath, "utf8")).toBe("old");
  });
});

function fakeFetch(
  checksum: string,
  archive: Uint8Array,
  options: { assetUrl?: string; checksumText?: string; fetched?: string[] } = {}
): (url: string) => Promise<Response> {
  const selectedAssetUrl = options.assetUrl ?? assetUrl;
  const checksumText = options.checksumText ?? `${checksum}  ${assetName}\n`;
  return async (url: string) => {
    options.fetched?.push(url);
    if (url === apiUrl) {
      return jsonResponse({
        tag_name: "v0.3.0",
        assets: [
          { name: "checksums.txt", browser_download_url: checksumUrl },
          { name: assetName, browser_download_url: selectedAssetUrl }
        ]
      });
    }
    if (url === checksumUrl) return new Response(checksumText, { status: 200 });
    if (url === selectedAssetUrl) return new Response(arrayBufferBody(archive), { status: 200 });
    return new Response("not found", { status: 404 });
  };
}

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" }
  });
}

function makeTarGz(fileName: string, content: string): Uint8Array {
  const payload = Buffer.from(content);
  const header = Buffer.alloc(512);
  header.write(fileName, 0, "utf8");
  header.write(payload.length.toString(8).padStart(11, "0") + "\0", 124, "ascii");
  header[156] = "0".charCodeAt(0);
  const padding = Buffer.alloc((512 - (payload.length % 512)) % 512);
  return gzipSync(Buffer.concat([header, payload, padding, Buffer.alloc(1024)]));
}

function arrayBufferBody(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer;
}

function smokeOk(): typeof import("execa").execa {
  return (async () => ({ stdout: "tirith 0.3.0", stderr: "", exitCode: 0 })) as unknown as typeof import("execa").execa;
}

function smokeFail(): typeof import("execa").execa {
  return (async () => ({ stdout: "", stderr: "no", exitCode: 1 })) as unknown as typeof import("execa").execa;
}
