import { access } from "node:fs/promises";
import { constants } from "node:fs";
import path from "node:path";
import { getNeoaskPaths } from "../core/paths.js";
import { detectOS } from "../utils/platform.js";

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

async function isExecutable(filePath: string): Promise<boolean> {
  try {
    await access(filePath, constants.X_OK);
    return true;
  } catch {
    return false;
  }
}
