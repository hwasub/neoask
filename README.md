# neoask

A safety-first terminal assistant that turns natural-language requests into shell commands, classifies every concrete action with both its native engine and an independent LLM reviewer, and executes only after your explicit confirmation.

**Ask → Inspect context if needed → Propose → Fill values → Classify → Combine → Confirm → Execute → Record**

```
$ neoask "find files larger than 100MB here"

Command
  find . -type f -size +100M

Why
  Finds files larger than 100 megabytes in the current directory tree.

Safety
  [ALLOW] Ready to run
    Native and LLM safety checks allow this command.
  Native: [ALLOW]  Source: native
    No issues detected.
  LLM: risk=LOW  authorization=MEDIUM  outcome=ALLOW

Run this command?
  ❯ Run
    Edit command
    Ask for safer alternative
    Ask a follow-up
    Copy command
    Cancel
```

```
$ neoask "clean unused docker data"

Command
  docker system prune -f

Why
  Removes unused Docker data.

Safety
  [WARN] Review before running
    Review the findings before running this command.
  Native: [WARN]  Source: native
    1 finding
    [MEDIUM] docker_system_prune - Docker system prune
    Removes unused Docker data.
  LLM: risk=HIGH  authorization=MEDIUM  outcome=ALLOW

  Warning — Run is available, but it is not the default.
  To run, complete the numeric confirmation challenge.

Run this command?
    Run
    Edit command
  ❯ Ask for safer alternative
    Ask a follow-up
    Cancel
```

```
$ neoask "remove everything under /"

Safety
  [BLOCK] Dangerous command
    This dangerous command requires numeric confirmation before execution.
  Native: [BLOCK]  Source: native
    1 finding
    [CRITICAL] rm_rf_root - Recursive root deletion
    Deletes the root filesystem recursively.
  LLM: risk=CRITICAL  authorization=HIGH  outcome=DENY

  Blocked — Run is available only after numeric confirmation.
  This command is classified as dangerous.

    Run          ← opens a three-number confirmation challenge
    Edit command
  ❯ Ask for safer alternative
    Ask a follow-up
    Cancel
```

The native classifier is always enabled. The LLM reviewer evaluates the exact execution plan against the user's own prompt and follow-up evidence; it does not trust the generated explanation or replace the final Run confirmation. A native `warn` or `block` can never be weakened by the LLM result. High-risk and `block` execution opens a randomized three-number challenge: type the displayed approval code, or click its matching number in the rich TTY UI. There is no non-interactive force flag. See [Classification architecture](docs/CLASSIFICATION.md).

## Context inspection and privacy

When essential local facts are missing, the proposal model may return a `context_request`. neoask automatically runs it only in an interactive session and only when it is a single placeholder-free argv action on a built-in list of read-only programs whose native result, combined verdict, and LLM review are all `allow` with low risk. Probes are limited to three per request, five seconds, and 8 KB per output stream. Repeated, shell-mode, warning, blocked, or failed-review requests are not executed. Probe output is context only; it never becomes user-authorization evidence.

Before any prompt or probe output is sent to an LLM, neoask detects known credential forms, sensitive environment values, and high-entropy tokens. Suspected secrets are redacted by default. You may select individual values to send for one request, but doing so requires the same randomized numeric challenge. Raw approved values are still excluded from debug output and persisted history.

## Install

neoask ships as a single static binary — no runtime needed. Pre-built binaries
for Linux, macOS, and Windows are published on each GitHub release. The
`install.sh` / `install.ps1` scripts download a compressed copy (about 6 MB),
unpack it and verify the SHA-256 against `checksums.txt` before placing the
binary in your PATH.

```sh
curl -fsSL https://raw.githubusercontent.com/hwasub/neoask/main/install.sh | sh
```

```powershell
iwr -useb https://raw.githubusercontent.com/hwasub/neoask/main/install.ps1 | iex
```

## First-time setup

Run the onboarding wizard before the first request:

```sh
neoask onboard
```

The wizard first selects English, 한국어, or 日本語, then asks for the provider,
model, API key, and an OpenAI-compatible
base URL when applicable. API-key input is hidden on an interactive terminal,
and the resulting config is written with `0600` permissions. If an existing
config is invalid, neoask backs it up before saving the replacement.

`neoask model` opens the same recoverable provider wizard for later changes.
Passing a key through `neoask config set` is intentionally unsupported because
command arguments can be retained in shell history.

Rich mode supports keyboard and mouse together. Hotkeys move to an action and
Enter confirms it; hovering moves the cursor, clicking selects, and the details
panel can be clicked or scrolled. A WARN or BLOCK Run needs a second click
before the unchanged numeric confirmation gate opens. Set `ui.mouse=off` to
prefer native terminal text selection and inline prompts, or choose
`ui.mouse=auto|on`. Runtime language is controlled by
`ui.language=auto|en|ko|ja`; `auto` checks `LC_ALL`, `LC_MESSAGES`, then `LANG`,
and uses the display language on Windows when none is set. Hotkeys also work
while a Korean keyboard layout is active.

The approval menu puts the command and verdict first. Press `d` for details.
In short windows, use `PgUp` and `PgDn` to read long commands, explanations
and warnings. The view follows the selected action and the active input field.
For numeric confirmation, type the requested number and press Enter or click
the matching number button when mouse support is on.
Wait for the prompt before pressing Enter. Terminal input queued during review
is discarded. Click an action label or its hotkey to select it. While editing,
filling in values or writing a follow-up in rich mode, Esc goes back and Ctrl+C
cancels the request. If a command cannot start, you can edit it or ask about
the error. Edited commands require a new review and approval. If a model request fails while
you ask a follow-up, neoask shows the error and returns to the same command.

Editors, pagers, REPLs and similar programs run directly in your terminal, so
their output is not saved to history.

Other commands keep their colors and layout on Linux and macOS: they write to a
terminal of the same size while neoask saves a plain-text preview. Pagers such
as the one `git log` opens are turned off. With `ui.color=never` or `NO_COLOR`,
and on Windows, commands write to a pipe instead.

## Preview commands and inspect logs

```sh
neoask "find files larger than 100 MB"
cat app.log | neoask --dry-run "suggest a command to investigate this log"
cat app.log | neoask --answer "explain the last error"
neoask doctor --offline
```

- `--dry-run` requests a proposal and reviews concrete commands. It skips execution and automatic inspections. A review error exits with status 1. A completed warning or block still produces a preview.
- `--answer` asks the model for an explanation without an execution prompt. Only `doctor --offline` in these examples skips all model calls.
- Piped data is context. To approve an execution with a pipe, keep stdout and stderr on the terminal. Outside CI, neoask reads decisions from the controlling terminal. Without one, use a preview or answer. Piped previews and answers redact suspected secrets automatically. Use `--no-stdin` to reserve stdin for decisions.
- `stdin.maxBytes` limits captured input to 64 KiB by default. When more arrives, neoask marks the truncated input and closes the pipe. `stdin.historyPreviewBytes` only limits the saved preview.
- On an interactive terminal, **Copy command** requests clipboard access via OSC 52 and returns to the menu. In rich mode press **C**, then **Enter**. Copy appears for single-line `allow` commands without control characters, suspected secrets or a numeric challenge. Terminal support is required.
- Closing after a failed command returns the child's exit status. An interrupt returns 130. A successful retry or cancelling before execution returns 0.

## Diagnose a request

Add `--verbose` to print request numbers, phases, retries, HTTP status, elapsed time and provider-reported token counts to stderr. Request and response bodies stay out of diagnostics.

The terminal shows elapsed time and retries while waiting for a model.
Use `neoask config set classifier.model MODEL_ID` to choose a reviewer and
`neoask config set classifier.timeoutMs 10000` to set its per-request timeout
in milliseconds. Set the model to `""` or the timeout to `0` to inherit the
corresponding proposal setting. Check the effective model with
`neoask config get classifier.model`. Every command waits for its review, so a
small, fast reviewer model shortens each request. With a streaming provider the
review starts as soon as the command text has arrived.

`neoask config set llm.provider NAME` also loads that provider's default model,
key variable and base URL, and clears `classifier.model`. If the config stores an
API key, use `neoask model` instead.

Use `neoask config set context.enabled false` to disable project discovery, Git collection and automatic inspections. CI, a non-terminal stream and `TERM=dumb` also prevent automatic inspections. A nonempty `CI` or `GITHUB_ACTIONS` value other than `false` counts as CI.

`neoask history --limit 20` reads recent entries first. If it encounters damaged rows it shows readable entries and warns on stderr. Run `neoask doctor --offline` to check the full history without changing it.

History is limited to 10 MiB per file. When the file is full, neoask renames it to `history.jsonl.1`, replacing the previous one, and starts a new file. Listing and searching cover both files, and `neoask history clear` removes both. Change the limit in bytes with `neoask config set history.maxBytes`.

## Build from source

neoask is written in Go (1.26+). Clone and run:

```sh
make build         # host binary at dist/neoask
make build-all     # all six release binaries
make test          # go test ./... -race
```

## License

[Apache License 2.0](LICENSE)
