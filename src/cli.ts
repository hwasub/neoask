#!/usr/bin/env bun
import { Command } from "commander";
import { runAskCommand, type AskCliOptions } from "./commands/ask.js";
import { runChatCommand } from "./commands/chat.js";
import { runConfigCommand } from "./commands/config.js";
import { runDoctorCommand } from "./commands/doctor.js";
import { runHistoryCommand } from "./commands/history.js";
import { runModelCommand } from "./commands/model.js";
import { runSafetyCommand } from "./commands/safety.js";
import { VERSION, runVersionCommand } from "./commands/version.js";

const program = new Command();

program
  .name("neoask")
  .description("A terminal assistant that proposes, checks, confirms, executes, and records shell commands.")
  .version(VERSION)
  .argument("[request...]", "natural-language request")
  .option("--command", "force command proposal mode")
  .option("--answer", "force answer mode")
  .option("--stdin", "read piped stdin when available")
  .option("--no-stdin", "ignore piped stdin")
  .option("--dry-run", "render a local dry-run proposal without executing")
  .option("--verbose", "print redacted LLM provider debug details to stderr")
  .option("--plain", "force plain terminal UI")
  .option("--rich", "force rich terminal UI when attached to a TTY")
  .action(async (requestParts: string[] | undefined, options: AskCliOptions) => {
    const request = (requestParts ?? []).join(" ").trim();
    if (request.length === 0) {
      program.help();
      return;
    }
    await runAskCommand(request, options);
  });

program
  .command("ask")
  .description("Run the one-shot ask flow")
  .argument("<request...>", "natural-language request")
  .option("--command", "force command proposal mode")
  .option("--answer", "force answer mode")
  .option("--stdin", "read piped stdin when available")
  .option("--no-stdin", "ignore piped stdin")
  .option("--dry-run", "render a local dry-run proposal without executing")
  .option("--verbose", "print redacted LLM provider debug details to stderr")
  .option("--plain", "force plain terminal UI")
  .option("--rich", "force rich terminal UI when attached to a TTY")
  .action(async (requestParts: string[], options: AskCliOptions) => {
    await runAskCommand(requestParts.join(" "), options);
  });

program.command("chat").description("Start line-based chat mode").action(runChatCommand);
program.command("model").description("Configure LLM provider and model").action(runModelCommand);

const config = program.command("config").description("Show or manage config");
config.command("show").description("Show effective config").action(() => runConfigCommand("show"));
config.command("path").description("Print config path").action(() => runConfigCommand("path"));
config.command("edit").description("Print config edit guidance").action(() => runConfigCommand("edit"));
config.command("reset").description("Remove config file").action(() => runConfigCommand("reset"));
config.action(() => runConfigCommand("show"));

const history = program.command("history").description("Show or manage JSONL history");
history.command("list").description("List recent history").action(() => runHistoryCommand("list"));
history.command("show").description("Show a history entry").argument("<id>").action((id: string) => runHistoryCommand("show", id));
history.command("clear").description("Clear history").action(() => runHistoryCommand("clear"));
history.action(() => runHistoryCommand("list"));

const safety = program.command("safety").description("Inspect command safety");
safety.command("status").description("Show safety checker status").action(() => runSafetyCommand("status"));
safety.command("check").description("Check one command").argument("<command...>").action((command: string[]) => runSafetyCommand("check", command.join(" ")));
safety.command("path").description("Print tirith path").action(() => runSafetyCommand("path"));
safety.command("install").description("Install tirith with checksum verification").action(() => runSafetyCommand("install"));
safety.command("update").description("Update tirith with checksum verification").action(() => runSafetyCommand("update"));
safety.action(() => runSafetyCommand("status"));

program
  .command("doctor")
  .description("Run local diagnostics")
  .option("--offline", "skip network-touching checks")
  .action(runDoctorCommand);

program.command("version").description("Print version").action(runVersionCommand);

await program.parseAsync(process.argv);
