# AGENTS.md

Coding guide for any agent (human or AI) working on **neoask**. This file is self-contained — it is the single source of truth for how to write code in this repository. Read it end-to-end before touching code.

`CLAUDE.md` at the project root defers to this document.

---

## 1. What this project is

neoask is a Go terminal assistant that turns a natural-language request into one shell command, runs that command through an external safety checker (`tirith`) plus a built-in fallback, and executes it only after the user explicitly confirms.

The product loop is fixed:

```
propose → fill missing values if needed → safety check → confirm → execute → record
```

If a change doesn't serve that loop, it is out of scope.

### Product principles (do not violate)

1. **Command first.** The primary output is one executable command, not a tutorial.
2. **No silent execution.** Every model-generated command needs an explicit user confirmation.
3. **The LLM is not trusted for safety.** The model proposes; the safety layer judges. The proposal schema does not contain risk fields, and the system prompt forbids the model from emitting them.
4. **Safety blocks execution.** A `block` verdict removes `Run` from the UI. There is no `--force` flag.
5. **Ambiguity is resolved with one question.** If the user's intent is under-specified, ask one clarifying question (with likely choices when possible). If only a concrete value is missing, use a `<PLACEHOLDER>` token instead of a clarification.
6. **One-shot stays fast.** `ask "..."` may use a rich TTY UI but must not open a persistent agent workspace. Non-TTY / CI / `TERM=dumb` always falls back to plain output.
7. **Minimal dependencies.** Go stdlib first. New third-party modules need a real reason.
8. **External safety is a binary dependency.** tirith is discovered on `PATH` or downloaded as an external executable; it is never linked in or bundled.

---

## 2. Tech stack

| Area | Decision |
|---|---|
| Language | Go 1.26+, `CGO_ENABLED=0` |
| Build | `go build -trimpath -ldflags '-s -w -X .../version.Version=…'` |
| Test | `go test ./... -race` (race detector is mandatory) |
| Vet | `go vet ./...` |
| CLI parsing | `github.com/spf13/cobra` |
| Plain prompts | `bufio.Scanner` (model setup, plain UI fallback) |
| Rich TTY UI | `charmbracelet/bubbletea` + `bubbles` + `lipgloss` |
| JSON Schema validation | `github.com/santhosh-tekuri/jsonschema/v6` |
| Subprocess | `os/exec` behind an `Exec` interface (mocked in tests) |
| LLM HTTP | hand-rolled `net/http` (no `openai-go`, no `anthropic-sdk-go`) |
| IDs | `github.com/google/uuid` |
| Test helpers | `github.com/stretchr/testify` (the only mocking helper) |
| Distribution | `make build-all` cross-compiles six static binaries |

**Do not introduce new dependencies casually.** Go stdlib first; if you genuinely need a new module, justify it in the PR description and run `go mod tidy`.

The Charm libraries (`bubbletea`, `bubbles`, `lipgloss`) are the only approved exception for TTY-only rich UI. Keep a plain fallback for non-TTY/CI/dumb terminals. Do not add `huh` or other higher-level form libraries — the form behavior we need is small and lives in `internal/ui/rich/screens/`.

LLM HTTP is hand-rolled because OpenAI-compatible servers (OpenRouter, vLLM, llama.cpp) routinely diverge from official-SDK assumptions about streaming and structured output. Never reach for an SDK as a shortcut.

---

## 3. Resolved decisions

These are locked. Do not relitigate without maintainer approval.

- **Default LLM provider:** `openai-compatible` pointed at OpenRouter. Read `OPENROUTER_API_KEY` and (optionally) `OPENROUTER_API_MODEL` from the environment / `.env`. `BaseURL = https://openrouter.ai/api/v1`.
- **tirith release source:** `https://github.com/sheeki03/tirith/releases/latest`. Refuse to install without a verified SHA-256.
- **License:** Apache-2.0 for neoask. tirith's AGPL stays attributed in `THIRD_PARTY_NOTICES.md`.
- **Distribution names:** the six release binaries (`neoask-darwin-arm64`, `neoask-darwin-x64`, `neoask-linux-x64`, `neoask-linux-arm64`, `neoask-linux-x64-musl`, `neoask-windows-x64.exe`) are pinned because `install.sh` / `install.ps1` resolve them by exact filename.

---

## 4. Architecture

### 4.1 Package layout

```
cmd/neoask/                        # process entry; wires cli.Execute()
internal/
  cli/        commands/            # cobra wiring + command implementations (side-effectful)
  ask/                             # the propose → safety → confirm → execute flow
  llm/        llm/adapters/        # provider-agnostic contract + per-provider HTTP adapters
  safety/                          # tirith + fallback engines
  executor/                        # subprocess execution
  config/     paths/               # config load/save/validate, OS-specific paths
  history/                         # JSONL history
  runctx/     platform/  shell/    # runtime context collection
  redact/     errors/   i18n/      # secrets redaction, typed errors, locale bundles
  session/    version/             # in-memory session state, build-time version
  ui/                              # selection, plain renderer, rich (bubbletea) renderer
    plain/    rich/   rich/screens/
```

### 4.2 Layering rules (non-negotiable)

- `internal/{ask, llm, safety, executor, config, history, runctx, paths, redact, session, errors, i18n, platform, shell, version}` are **pure**: no `os.Exit`, no `fmt.Println` to stdout, no interactive prompts. Side effects live in `cmd/neoask/main.go`, `internal/cli/*`, `internal/commands/*`, `internal/ui/*`.
- `internal/llm` must not import `internal/cli`, `internal/ask`, or `internal/ui`.
- `internal/safety` must not import an LLM adapter; the safety contract is independent of the provider.
- LLM provider details stay behind the `LLMBackend` interface. Core flow code never imports an `adapters/*` package directly; it goes through `internal/llm.NewBackend` / the registry.
- Safety provider details stay behind the `SafetyEngine` interface. Core flow code does not call `tirith` directly.
- All OS-specific path resolution lives in `internal/paths`. Don't hardcode `~/.config/...` or `%APPDATA%\...` elsewhere.
- All config reads go through `internal/config.Load`, which validates JSON and applies defaults.

### 4.3 Side-effect boundaries

- **Env vars.** Adapters take an `llm.Env` interface in their constructor. Never call `os.Getenv`/`os.LookupEnv` inside an adapter — pass `llm.OSEnv()` from `cmd/neoask`.
- **Time.** Use `time.Now().UTC()` formatted as `time.RFC3339Nano` for any persisted timestamp.
- **Filesystem writes.** Persisted files (config, history, tirith binary metadata) are written `0o600` and then `os.Chmod`'d to `0o600` again to handle umask-stripping.
- **Subprocess.** `os/exec` is wrapped behind the `Exec` interface in `internal/safety` and `internal/executor`. Tests inject a fake.

---

## 5. The safety contract

This is the most important section. Every change must satisfy all of it.

- **Every** model-generated command goes through `safety.SafetyEngine.CheckCommand` before execution. There is no allowlist or shortcut.
- **Edited, alternative, follow-up, and placeholder-resolved commands are re-checked.** Previous safety results are not reused.
- A `block` verdict removes the `Run` option from the UI. There is no override flag.
- A `warn` verdict keeps `Run` available but it is **not** the default selection.
- The LLM is never the source of truth for safety. The `CommandProposal` struct (and its JSON Schema) does not contain risk fields, and the system prompt forbids the model from emitting them.
- `safety.allowExecutionOnSafetyError` only affects the **double-error** case (both tirith and fallback fail). Default `false` → `Run` is not offered.
- Decision policy when tirith and the fallback engine both run:
  - tirith `block` → final `block` (fallback cannot relax).
  - tirith `warn` → final `warn`; fallback may escalate to `block`, never to `allow`.
  - tirith `allow` → final `allow`; fallback may escalate to `warn` or `block`, never relax.
  - tirith `error` → run fallback. `block`/`warn` propagate as-is. fallback `allow` becomes a `warn` with a synthetic `primary_checker_unavailable` finding. Both error → final `error`, no `Run`.
- All values that flow into history or stderr logs go through `internal/redact` first.

---

## 6. Schema-first discipline

The `CommandProposal` and `AnswerResponse` shapes are wire contracts with the LLM. Touching them is a deliberate, paired change.

- Define / update the Go struct **and** the JSON Schema **and** the validator before writing the adapter or UI that consumes the new field.
- All LLM responses are validated by `santhosh-tekuri/jsonschema/v6` *even when the SDK already enforces a schema* — provider-side schemas drift, and OpenAI-compatible servers may not honor them.
- Validators are compiled once at startup (`sync.Once`) and reused; treat them as immutable.
- Placeholder rules: `<PLACEHOLDER>` tokens never get safety-checked or executed until they're filled. Don't quote tokens in the proposed command — neoask quotes the entered values.
- Conversion rules at the union boundary: `GenerateCommandProposal` returns a bare `CommandProposal` (no `Kind`); the orchestrator wraps it as `LLMResponse{Kind: KindCommand, Command: &p}` only when storing it in a session slot. The model never has to emit `"kind": "command"`.

---

## 7. Errors and i18n

- Use the typed helpers in `internal/errors` (`apperrors.Config`, `apperrors.LLM`, `apperrors.Schema`, `apperrors.Safety`, `apperrors.Execution`, `apperrors.UserCancelled`). Never return a bare `errors.New` for user-facing failures.
- Attach causes with `.WithCause(err)`.
- User-facing copy lives in `internal/i18n/bundles/<locale>/*.json`. Reference strings by key (`apperrors.LLM("error.llm.timeout", provider, model)`); don't hardcode English strings inside flow code.
- `cmd/neoask/main.go` formats errors via `apperrors.FormatUserFacing(err)` and chooses the exit code; flow code returns errors and never calls `os.Exit`.
- Retry policy:
  - LLM: retry once on transient network error; retry once on invalid structured output with a schema-repair instruction; never retry on auth errors.
  - Safety: retry once on a transient tirith failure; do not retry on `block` / `warn`.
  - Execution: never auto-retry.

---

## 8. Subprocess execution

- argv mode is the default. shell mode is reserved for proposals that contain shell operators (`|`, `>`, `>>`, `<`, `&&`, `||`, `;`, `$()`).
- Stream stdio for executions (`cmd.Stdout = os.Stdout`, etc.); only persist bounded previews to history (default 8 KB each, configurable in `history`).
- If the rich TTY UI is active, `tea.Quit` must release the alternate screen before the child process starts. No bubbletea frame may remain live while the child owns stdin/stdout/stderr.
- Use `exec.CommandContext` so timeouts cancel cleanly.
- After execution returns, print `Executed command : <command>` so the completed command stays visible.
- Forward `Ctrl+C` to the child during execution; record the interruption as `decision: "ran"` with `execution.signal: "SIGINT"` and a typically-`nil` exit code. Never invent an `"interrupted"` decision — that conflates user intent with process state.

---

## 9. Configuration and paths

- Defaults are produced by `config.Default()`; `config.Load(path)` returns `Default()` when the file is missing.
- Decode user JSON with `json.Decoder.DisallowUnknownFields()` so typos surface as errors. Validate ranges (timeouts, sizes) and return typed errors from `internal/errors` on failure.
- `StdinConfig` is a **top-level** key in the config file (sibling to `context`, not nested). The two have different size limits and different privacy rules.
- All path resolution lives in `internal/paths`:
  - macOS/Linux: `~/.config/neoask/config.json`, `~/.local/share/neoask/history.jsonl`, `~/.local/share/neoask/bin/tirith`.
  - Windows: `%APPDATA%\neoask\config.json`, `%LOCALAPPDATA%\neoask\history.jsonl`, `%LOCALAPPDATA%\neoask\bin\tirith.exe`.

---

## 10. UI (plain vs rich)

The selector lives in `internal/ui/runtime.go`. Plain mode is forced by **any** of:

- `--plain` flag.
- `--verbose` (debug output is line-oriented).
- `ui.mode = "plain"` in config.
- `CI=true` or `GITHUB_ACTIONS=true`.
- `TERM=dumb`.
- stdin / stdout / stderr is not a TTY.

Otherwise rich mode runs (bubbletea). The rich UI must:

- Show visible progress immediately after `ask` starts, before any LLM response is available.
- Render request, command, explanation, unresolved placeholders, alternatives, safety verdict, and findings in stable panels that adapt to terminal width.
- Visually distinguish `<PLACEHOLDER>` tokens from ordinary command text.
- Keep `Run` as the default only for `allow`; non-default for `warn`; absent for `block`.
- Render answer mode without execution prompts.
- Fall back to plain output if rich UI initialization fails.

Plain renderers live in `internal/ui/plain/`; rich renderers in `internal/ui/rich/` and `internal/ui/rich/screens/`. The rich code never duplicates business logic from `internal/ask` — it consumes the same flow.

---

## 11. Tests

- Pure logic, schemas, parsers, and adapters must have unit tests. Tests live alongside the source (`foo.go` / `foo_test.go`).
- Race detector is mandatory: `go test ./... -race`.
- LLM and tirith integrations are tested with hand-written mocks/fixtures. `stretchr/testify` is the only mocking helper; do not introduce another.
- Fixtures live under `internal/<pkg>/testdata/`.
- Every fallback safety rule must have at least one positive fixture and one near-miss negative fixture under `internal/safety/testdata/fallback/`. The fallback test suite must verify that the normalization pipeline preserves quoted strings, leaves `#` characters intact, and joins `\\\n` line continuations.
- Hermetic tests: any test that reads env vars uses `llm.MapEnv{...}`; any test that writes files uses `t.TempDir()`. Don't mutate `$HOME` or the real config.
- Use `teatest` (from `charmbracelet/x/exp/teatest`) for bubbletea screen tests where snapshotting is useful, but the snapshot is not the contract — the assertion is.

---

## 12. Code style and discipline

- Default to **no comments**. Only add a comment when the *why* is non-obvious (a hidden constraint, a workaround for a known bug, a subtle invariant). Don't restate the code.
- Don't write multi-paragraph docstrings on top of every exported symbol; a one-line `// Foo does X.` is enough when it's needed at all.
- Don't reference current tasks, fixes, or callers in comments ("used by X", "added for the Y flow"). Those rot.
- Don't introduce backward-compat shims for code that hasn't shipped yet.
- Don't add error handling, fallbacks, or validation for scenarios that can't happen. Trust internal invariants. Validate at system boundaries (user input, external APIs, subprocess output) only.
- Don't add `// removed` or `// TODO` placeholders for deleted code. Just delete it.
- One slice = one bounded set of files with a verification. No "while I'm here" cleanups in feature work — file a follow-up instead.
- Schemas before adapters; types before UI; tests before declaring done.

### Cross-cutting "don'ts"

- Don't bypass pre-commit hooks (no `--no-verify`, no `--no-gpg-sign`).
- Don't commit `dist/`, `*.log`, or anything under `_nogit_*`.
- Don't auto-merge dependency PRs.
- Don't introduce backwards-compat aliases for renamed identifiers — rename in the same change.
- Don't `git add -A` blindly; stage by name so secrets and stray binaries don't slip in.

---

## 13. Verification

Run what the change needs, but never less than `go vet ./...`.

```bash
# Always
go vet ./...

# When you touched any package under internal/ or cmd/
go test ./... -race

# When you touched a single package
go test ./internal/<area>/... -race

# When you touched the CLI surface or built artifacts
make build                       # produces dist/neoask for the host
make build-all                   # all six release binaries
HOME=/tmp/neoask-smoke ./scripts/smoke.sh dist/neoask-linux-x64

# Working-tree state before reporting done
git status --short --branch
git diff --stat
```

If a verification fails, fix the cause. Don't skip hooks. Don't declare a slice complete on an unfixed failure.

---

## 14. Completion standard

A change is complete when **all** of:

1. The behavior required by this guide and the relevant spec section exists.
2. The diff has been read by you and is understandable in isolation.
3. `go vet ./...` and the relevant `go test` pass with `-race`.
4. No new lint issues, no skipped hooks, no stray files.
5. Known important issues are either fixed in this change or filed as follow-ups.

If any of these is missing, the change is partial — say so in the PR description.
