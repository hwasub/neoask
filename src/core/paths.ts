import os from "node:os";
import path from "node:path";
import type { RuntimeOS } from "../utils/platform.js";
import { detectOS } from "../utils/platform.js";

export interface PathEnvironment {
  HOME?: string;
  APPDATA?: string;
  LOCALAPPDATA?: string;
}

export interface PathOptions {
  platform?: RuntimeOS;
  env?: PathEnvironment;
  homeDir?: string;
}

export interface NeoaskPaths {
  configDir: string;
  configFile: string;
  dataDir: string;
  historyFile: string;
  tirithBinDir: string;
  tirithPath: string;
  tirithMetadataFile: string;
}

export function getNeoaskPaths(options: PathOptions = {}): NeoaskPaths {
  const runtimeOS = options.platform ?? detectOS();
  const env = options.env ?? process.env;
  const homeDir = options.homeDir ?? env.HOME ?? os.homedir();
  const pathApi = runtimeOS === "windows" ? path.win32 : path.posix;

  const configBase =
    runtimeOS === "windows" ? env.APPDATA ?? pathApi.join(homeDir, "AppData", "Roaming") : pathApi.join(homeDir, ".config");
  const dataBase =
    runtimeOS === "windows"
      ? env.LOCALAPPDATA ?? pathApi.join(homeDir, "AppData", "Local")
      : pathApi.join(homeDir, ".local", "share");

  const configDir = pathApi.join(configBase, "neoask");
  const dataDir = pathApi.join(dataBase, "neoask");
  const tirithBinDir = pathApi.join(dataDir, "bin");
  const tirithExecutable = runtimeOS === "windows" ? "tirith.exe" : "tirith";

  return {
    configDir,
    configFile: pathApi.join(configDir, "config.json"),
    dataDir,
    historyFile: pathApi.join(dataDir, "history.jsonl"),
    tirithBinDir,
    tirithPath: pathApi.join(tirithBinDir, tirithExecutable),
    tirithMetadataFile: pathApi.join(dataDir, "tirith", "metadata.json")
  };
}
