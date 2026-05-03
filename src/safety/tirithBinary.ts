import { gunzipSync, inflateRawSync } from "node:zlib";
import { access, mkdir, rename, rm, writeFile } from "node:fs/promises";
import { constants } from "node:fs";
import path from "node:path";
import { execa } from "execa";
import { z, type ZodType } from "zod";
import { getNeoaskPaths, type NeoaskPaths } from "../core/paths.js";
import { SafetyError } from "../utils/errors.js";
import { detectArch, detectOS, type RuntimeArch, type RuntimeOS } from "../utils/platform.js";
import { verifySha256 } from "./checksum.js";

export const TIRITH_RELEASE_SOURCE = "https://github.com/sheeki03/tirith";
export const TIRITH_LATEST_RELEASE_URL = "https://github.com/sheeki03/tirith/releases/latest";
const TIRITH_LATEST_RELEASE_API_URL = "https://api.github.com/repos/sheeki03/tirith/releases/latest";

type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

export interface TirithInstallOptions {
  fetchFn?: FetchLike;
  execaFn?: typeof execa;
  paths?: NeoaskPaths;
  platform?: RuntimeOS;
  arch?: RuntimeArch;
  now?: () => Date;
}

export interface TirithInstallResult {
  path: string;
  version: string;
  sha256: string;
  assetName: string;
  sourceUrl: string;
}

const GitHubReleaseAssetSchema = z
  .object({
    name: z.string().min(1),
    browser_download_url: z.string().url()
  })
  .passthrough();

const GitHubReleaseSchema = z
  .object({
    tag_name: z.string().min(1),
    assets: z.array(GitHubReleaseAssetSchema)
  })
  .passthrough();

type GitHubReleaseAsset = z.infer<typeof GitHubReleaseAssetSchema>;
type GitHubRelease = z.infer<typeof GitHubReleaseSchema>;

export async function findTirithExecutable(tirithPath = "auto", env: NodeJS.ProcessEnv = process.env): Promise<string | null> {
  if (tirithPath !== "auto") return (await isExecutable(tirithPath)) ? tirithPath : null;

  const local = getNeoaskPaths().tirithPath;
  if (await isExecutable(local)) return local;

  const executableName = detectOS() === "windows" ? "tirith.exe" : "tirith";
  for (const directory of (env.PATH ?? "").split(path.delimiter)) {
    if (directory.length === 0) continue;
    const candidate = path.join(directory, executableName);
    if (await isExecutable(candidate)) return candidate;
  }

  return null;
}

export async function installTirithBinary(options: TirithInstallOptions = {}): Promise<TirithInstallResult> {
  return installOrUpdateTirithBinary("install", options);
}

export async function updateTirithBinary(options: TirithInstallOptions = {}): Promise<TirithInstallResult> {
  return installOrUpdateTirithBinary("update", options);
}

async function installOrUpdateTirithBinary(mode: "install" | "update", options: TirithInstallOptions): Promise<TirithInstallResult> {
  assertHttps(TIRITH_LATEST_RELEASE_URL);
  assertHttps(TIRITH_LATEST_RELEASE_API_URL);

  const fetchFn = options.fetchFn ?? fetch;
  const release = await fetchJson(fetchFn, TIRITH_LATEST_RELEASE_API_URL, GitHubReleaseSchema);
  const platform = options.platform ?? detectOS();
  const arch = options.arch ?? detectArch();
  const assetName = assetNameForPlatform(platform, arch);
  const asset = findAsset(release, assetName);
  const checksums = findAsset(release, "checksums.txt");
  assertHttps(asset.browser_download_url);
  assertHttps(checksums.browser_download_url);

  const checksumText = await fetchText(fetchFn, checksums.browser_download_url);
  const expectedSha256 = parseChecksum(checksumText, asset.name);
  if (expectedSha256 === null) {
    throw new SafetyError(
      `checksum unavailable — refusing to install tirith.\n\nAsset: ${asset.name}\nSource: ${TIRITH_LATEST_RELEASE_URL}\n\nInstall tirith manually or retry after the release publishes checksums.txt.`
    );
  }

  const archiveBytes = await fetchBytes(fetchFn, asset.browser_download_url);
  if (!verifySha256(archiveBytes, expectedSha256)) {
    throw new SafetyError(`tirith checksum mismatch — refusing to install.\n\nAsset: ${asset.name}\nExpected: ${expectedSha256}`);
  }

  const paths = options.paths ?? getNeoaskPaths();
  const binaryBytes = extractBinaryBytes(asset.name, archiveBytes, platform);
  const version = release.tag_name.replace(/^v/, "");
  await writeBinaryWithSmoke(mode, paths, binaryBytes, options.execaFn ?? execa);
  await writeMetadata(paths, {
    name: "tirith",
    version,
    license: "AGPL-3.0-only",
    source: TIRITH_RELEASE_SOURCE,
    sha256: expectedSha256,
    installedAt: (options.now ?? (() => new Date()))().toISOString()
  });

  return {
    path: paths.tirithPath,
    version,
    sha256: expectedSha256,
    assetName: asset.name,
    sourceUrl: TIRITH_LATEST_RELEASE_URL
  };
}

function assetNameForPlatform(platform: RuntimeOS, arch: RuntimeArch): string {
  if (platform === "darwin" && arch === "arm64") return "tirith-aarch64-apple-darwin.tar.gz";
  if (platform === "darwin" && arch === "x64") return "tirith-x86_64-apple-darwin.tar.gz";
  if (platform === "linux" && arch === "arm64") return "tirith-aarch64-unknown-linux-gnu.tar.gz";
  if (platform === "linux" && arch === "x64") return "tirith-x86_64-unknown-linux-gnu.tar.gz";
  if (platform === "windows" && arch === "x64") return "tirith-x86_64-pc-windows-msvc.zip";
  throw new SafetyError(`tirith does not publish a supported binary for ${platform}/${arch}.`);
}

function findAsset(release: GitHubRelease, name: string): GitHubReleaseAsset {
  const asset = release.assets.find((candidate) => candidate.name === name);
  if (asset === undefined) {
    throw new SafetyError(`tirith release asset missing — refusing to install.\n\nMissing: ${name}\nSource: ${TIRITH_LATEST_RELEASE_URL}`);
  }
  return asset;
}

async function fetchJson<T>(fetchFn: FetchLike, url: string, schema: ZodType<T>): Promise<T> {
  const response = await fetchFn(url, { headers: { Accept: "application/vnd.github+json" } });
  if (!response.ok) throw new SafetyError(`Unable to fetch tirith release metadata: HTTP ${response.status}`);
  const payload = await response.json();
  const result = schema.safeParse(payload);
  if (!result.success) {
    throw new SafetyError(
      `tirith release metadata did not match expected schema.\n\nSource: ${url}\nReason: ${result.error.message}`
    );
  }
  return result.data;
}

async function fetchText(fetchFn: FetchLike, url: string): Promise<string> {
  const response = await fetchFn(url);
  if (!response.ok) throw new SafetyError(`Unable to fetch tirith checksum file: HTTP ${response.status}`);
  return response.text();
}

async function fetchBytes(fetchFn: FetchLike, url: string): Promise<Uint8Array> {
  const response = await fetchFn(url);
  if (!response.ok) throw new SafetyError(`Unable to fetch tirith binary: HTTP ${response.status}`);
  return new Uint8Array(await response.arrayBuffer());
}

function parseChecksum(text: string, assetName: string): string | null {
  for (const line of text.split(/\r?\n/)) {
    const match = /^([a-f0-9]{64})\s+\*?(.+)$/i.exec(line.trim());
    if (match?.[1] !== undefined && match[2] === assetName) return match[1];
  }
  return null;
}

function extractBinaryBytes(assetName: string, archiveBytes: Uint8Array, platform: RuntimeOS): Uint8Array {
  if (assetName.endsWith(".tar.gz")) return extractFromTarGz(archiveBytes, "tirith");
  if (assetName.endsWith(".zip")) return extractFromZip(archiveBytes, platform === "windows" ? "tirith.exe" : "tirith");
  return archiveBytes;
}

function extractFromTarGz(archiveBytes: Uint8Array, binaryName: string): Uint8Array {
  const tar = gunzipSync(archiveBytes);
  let offset = 0;
  while (offset + 512 <= tar.length) {
    const name = readNullTerminated(tar, offset, 100);
    if (name.length === 0) break;
    const sizeText = readNullTerminated(tar, offset + 124, 12).trim();
    const size = Number.parseInt(sizeText, 8);
    if (!Number.isFinite(size)) throw new SafetyError("Unable to extract tirith archive: invalid tar size.");
    const typeFlag = String.fromCharCode(tar[offset + 156] ?? 0);
    const dataStart = offset + 512;
    const dataEnd = dataStart + size;
    if ((typeFlag === "0" || typeFlag === "\0") && path.posix.basename(name) === binaryName) {
      return tar.subarray(dataStart, dataEnd);
    }
    offset = dataStart + Math.ceil(size / 512) * 512;
  }
  throw new SafetyError("Unable to extract tirith archive: binary not found.");
}

function extractFromZip(archiveBytes: Uint8Array, binaryName: string): Uint8Array {
  const zip = Buffer.from(archiveBytes);
  let offset = 0;
  while (offset + 30 <= zip.length) {
    const signature = zip.readUInt32LE(offset);
    if (signature !== 0x04034b50) break;
    const method = zip.readUInt16LE(offset + 8);
    const compressedSize = zip.readUInt32LE(offset + 18);
    const fileNameLength = zip.readUInt16LE(offset + 26);
    const extraLength = zip.readUInt16LE(offset + 28);
    const nameStart = offset + 30;
    const dataStart = nameStart + fileNameLength + extraLength;
    const dataEnd = dataStart + compressedSize;
    const name = zip.subarray(nameStart, nameStart + fileNameLength).toString("utf8");
    const compressed = zip.subarray(dataStart, dataEnd);
    if (path.win32.basename(name) === binaryName || path.posix.basename(name) === binaryName) {
      if (method === 0) return compressed;
      if (method === 8) return inflateRawSync(compressed);
      throw new SafetyError(`Unable to extract tirith archive: unsupported zip compression method ${method}.`);
    }
    offset = dataEnd;
  }
  throw new SafetyError("Unable to extract tirith archive: binary not found.");
}

async function writeBinaryWithSmoke(mode: "install" | "update", paths: NeoaskPaths, binaryBytes: Uint8Array, execaFn: typeof execa): Promise<void> {
  await mkdir(paths.tirithBinDir, { recursive: true });
  const tempPath = `${paths.tirithPath}.tmp-${process.pid}-${Date.now()}`;
  const backupPath = `${paths.tirithPath}.rollback-${process.pid}-${Date.now()}`;
  let backupCreated = false;

  await writeFile(tempPath, binaryBytes, { mode: 0o755 });

  try {
    if (mode === "update" && (await fileExists(paths.tirithPath))) {
      await rename(paths.tirithPath, backupPath);
      backupCreated = true;
    }

    await rename(tempPath, paths.tirithPath);
    await smokeTest(paths.tirithPath, execaFn);

    if (backupCreated) await rm(backupPath, { force: true });
  } catch (error) {
    await rm(tempPath, { force: true });
    await rm(paths.tirithPath, { force: true });
    if (backupCreated) await rename(backupPath, paths.tirithPath);
    throw error instanceof SafetyError ? error : new SafetyError("tirith install failed; previous binary was restored if present.", { cause: error });
  }
}

async function smokeTest(executable: string, execaFn: typeof execa): Promise<void> {
  try {
    const result = await execaFn(executable, ["--version"], { reject: false, timeout: 1000 });
    if (result.exitCode !== 0 || ("timedOut" in result && result.timedOut === true)) {
      throw new SafetyError("tirith smoke test failed after install.");
    }
  } catch (error) {
    if (error instanceof SafetyError) throw error;
    throw new SafetyError("tirith smoke test failed after install.", { cause: error });
  }
}

async function writeMetadata(paths: NeoaskPaths, metadata: Record<string, string>): Promise<void> {
  await mkdir(path.dirname(paths.tirithMetadataFile), { recursive: true });
  await writeFile(paths.tirithMetadataFile, `${JSON.stringify(metadata, null, 2)}\n`, { mode: 0o600 });
}

function readNullTerminated(buffer: Uint8Array, offset: number, length: number): string {
  const end = buffer.indexOf(0, offset);
  const safeEnd = end === -1 || end > offset + length ? offset + length : end;
  return Buffer.from(buffer.subarray(offset, safeEnd)).toString("utf8");
}

async function fileExists(filePath: string): Promise<boolean> {
  try {
    await access(filePath, constants.F_OK);
    return true;
  } catch {
    return false;
  }
}

function assertHttps(url: string): void {
  if (!url.startsWith("https://")) {
    throw new SafetyError(`Refusing to download tirith over non-HTTPS URL: ${url}`);
  }
}

async function isExecutable(filePath: string): Promise<boolean> {
  try {
    await access(filePath, constants.X_OK);
    return true;
  } catch {
    return false;
  }
}
