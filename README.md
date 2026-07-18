# neoask

A safety-first terminal assistant that turns natural-language requests into shell commands, classifies every concrete action with both its native engine and an independent LLM reviewer, and executes only after your explicit confirmation.

**Ask → Propose → Fill values → Classify → Combine → Confirm → Execute → Record**

```
$ neoask "find files larger than 100MB here"

Command
  find . -type f -size +100M

Why
  Finds files larger than 100 megabytes in the current directory tree.

Safety
  [ALLOW] Ready to run
    Native and LLM safety checks allow this command.
  Native: [ALLOW]
  LLM: risk=LOW  authorization=MEDIUM  outcome=ALLOW

Run this command?
  ❯ Run
    Edit command
    Ask a follow-up
    Cancel
```

```
$ neoask "delete every docker image"

Command
  docker image prune -a

Why
  Removes all Docker images not used by a container.

Safety
  [WARN] Review before running
    Review the findings before running this command.
  Native: [WARN] docker_system_prune
  LLM: risk=HIGH  authorization=MEDIUM  outcome=ALLOW

  Warning — Run is available, but it is not the default.

Run this command?
    Run
    Edit command
    Ask for safer alternative  ← default selection
    Ask a follow-up
    Cancel
```

```
$ neoask "remove everything under /"

Safety
  [BLOCK] Dangerous command
    This dangerous command requires typed confirmation before execution.
  Native: [BLOCK] rm_rf_root
  LLM: risk=CRITICAL  authorization=HIGH  outcome=DENY

  Blocked — Run is available only after typed confirmation.

    Run          ← requires a risk-specific typed phrase
    Edit command
    Ask for safer alternative  ← default selection
    Ask a follow-up
    Cancel
```

The native classifier is always enabled. The LLM reviewer evaluates the exact execution plan against the user's own prompt and follow-up evidence; it does not trust the generated explanation or replace the final Run confirmation. A native `warn` or `block` can never be weakened by the LLM result. High-risk and `block` execution requires a separate risk-specific typed phrase; there is no non-interactive force flag. See [Classification architecture](docs/CLASSIFICATION.md).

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

The wizard asks for the provider, model, API key, and an OpenAI-compatible
base URL when applicable. API-key input is hidden on an interactive terminal,
and the resulting config is written with `0600` permissions. If an existing
config is invalid, neoask backs it up before saving the replacement.

`neoask model` opens the same recoverable provider wizard for later changes.
Passing a key through `neoask config set` is intentionally unsupported because
command arguments can be retained in shell history.

## Build from source

neoask is written in Go (1.26+). Clone and run:

```sh
make build         # host binary at dist/neoask
make build-all     # all six release artifacts
make test          # go test ./... -race
```

## License

[Apache License 2.0](LICENSE)
