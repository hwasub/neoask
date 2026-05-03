import { createHash } from "node:crypto";

export function sha256Hex(bytes: Buffer | Uint8Array | string): string {
  return createHash("sha256").update(bytes).digest("hex");
}

export function verifySha256(bytes: Buffer | Uint8Array | string, expectedHex: string): boolean {
  return sha256Hex(bytes).toLowerCase() === expectedHex.toLowerCase();
}
