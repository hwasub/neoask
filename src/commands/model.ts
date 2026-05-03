import { modelSetupUnavailableMessage } from "../ui/modelSetup.js";

export async function runModelCommand(): Promise<void> {
  process.stdout.write(`${modelSetupUnavailableMessage()}\n`);
}
