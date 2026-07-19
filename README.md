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

When essential local facts are missing, the proposal model may return a `context_request`. neoask automatically runs it only in an interactive session and only when it is a single placeholder-free argv action whose native result, combined verdict, and LLM review are all `allow` with low risk. Probes are limited to three per request, five seconds, and 8 KB per output stream. Repeated, shell-mode, warning, blocked, or failed-review requests are not executed. Probe output is context only; it never becomes user-authorization evidence.

Before any prompt or probe output is sent to an LLM, neoask detects known credential forms, sensitive environment values, and high-entropy tokens. Suspected secrets are redacted by default. You may select individual values to send for one request, but doing so requires the same randomized numeric challenge. Raw approved values are still excluded from debug output and persisted history.

## Install

neoask ships as a single static binary — no runtime needed. Pre-built binaries
for Linux, macOS, and Windows are published on each GitHub release. The
`install.sh` / `install.ps1` scripts download and verify the SHA-256 against
`checksums.txt` before placing the binary in your PATH.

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
`ui.language=auto|en|ko|ja`; `auto` checks `LC_ALL`, `LC_MESSAGES`, then `LANG`.

## Build from source

neoask is written in Go (1.26+). Clone and run:

```sh
make build         # host binary at dist/neoask
make build-all     # all six release artifacts
make test          # go test ./... -race
```

## License

[Apache License 2.0](LICENSE)
