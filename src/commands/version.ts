export const VERSION = "0.5.0";

export async function runVersionCommand(): Promise<void> {
  process.stdout.write(`${VERSION}\n`);
}
