# neoask

neoask is a Bun/TypeScript terminal assistant that turns natural-language requests into shell commands, checks each proposed command with `tirith` plus a conservative fallback, asks for confirmation, then executes only after approval.

Current milestone: v0.5.

## Install

Download a release binary for your platform, or use the installer scripts:

```sh
curl -fsSLO https://raw.githubusercontent.com/sheeki03/neoask/main/install.sh
sh install.sh
```

Windows PowerShell:

```powershell
iwr https://raw.githubusercontent.com/sheeki03/neoask/main/install.ps1 -OutFile install.ps1
.\install.ps1
```

The installers download `checksums.txt` from the same GitHub release and refuse to install if the SHA256 checksum is missing or mismatched.

## Configure a Model

Run:

```sh
neoask model
```

Supported providers:

- OpenAI via `OPENAI_API_KEY`
- Anthropic via `ANTHROPIC_API_KEY`
- OpenAI-compatible providers, including OpenRouter via `OPENROUTER_API_KEY`

The development default is OpenRouter:

```json
{
  "llm": {
    "provider": "openai-compatible",
    "model": "openrouter/auto",
    "apiKeyEnv": "OPENROUTER_API_KEY",
    "baseUrl": "https://openrouter.ai/api/v1"
  }
}
```

## Use

```sh
neoask "show current git branch"
neoask ask "find files larger than 100MB here"
cat README.md | neoask "summarize this"
```

When a command needs a concrete value such as a repository URL or branch name, neoask renders placeholders like `<REPO_URL>`, asks for those values before the safety check, then confirms the resolved command. For true ambiguity, neoask can show recommended clarification choices plus `Other`.

Debug provider structured-output issues with:

```sh
neoask --verbose "how to commit git" 2> /tmp/neoask-debug.log
```

Verbose logs are redacted and truncated, but they can still contain prompts, commands, and runtime context. Treat them as sensitive.

## Safety

Every model-generated command follows the fixed loop:

```text
propose -> safety check -> confirm -> execute -> record
```

neoask never trusts the LLM for safety. Safety verdicts come from:

1. `tirith`, if installed.
2. The built-in fallback rules when `tirith` is unavailable or fails.

Install or update `tirith`:

```sh
neoask safety status
neoask safety install
neoask safety update
neoask safety check "rm -rf /"
```

Blocked commands cannot be run from neoask. Edited commands, follow-up commands, and safer alternatives are checked again before execution.

## Diagnostics

```sh
neoask doctor --offline
neoask version
neoask history list
neoask history show <id>
neoask history clear
```

`doctor --offline` runs local checks only. Without `--offline`, doctor also validates the configured model provider.

## Privacy

Context sent to the LLM may include your current directory, OS, shell, Git branch/status, selected project metadata, and bounded stdin content. neoask does not send environment variables, API keys, full shell history, or unbounded file contents. History is JSONL and stores only bounded previews.

## Development

```sh
bun install
bun x tsc --noEmit
bun test
bun run scripts/build.ts --all
```

Release artifacts are written to `dist/` with `checksums.txt`.
