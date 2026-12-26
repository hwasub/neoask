# AGENTS.md

Coding guide for any agent (human or AI) working on **neoask**. This file is self-contained — it is the single source of truth for how to write code in this repository. Read it end-to-end before touching code.

`CLAUDE.md` at the project root defers to this document.

---

## 1. What this project is

neoask is a Go terminal assistant that turns a natural-language request into one shell command, classifies the exact action with both the built-in native engine and a prompt-aware LLM reviewer, and executes it only after the user explicitly confirms at the level required by the final verdict.

The product loop is fixed:

```
propose or request context → safely inspect if allowed → fill missing values if needed → classify → combine → confirm → execute → record
```

If a change doesn't serve that loop, it is out of scope.

### Product principles (do not violate)

1. **Command first.** The primary output is one executable command, not a tutorial.
2. **No silent user-command execution.** Every proposed user command needs explicit confirmation. The only exception is a `context_request`: one read-only argv inspection may run automatically after both classifiers and deterministic policy all return `allow`, subject to the bounded context-probe contract below.
3. **Proposal and review are separate LLM roles.** The proposal schema does not contain risk fields. A separate prompt-aware reviewer may assess risk and user authorization, but deterministic Go policy produces the final verdict and never lets an LLM weaken a native finding.
4. **Classification controls confirmation strength.** `allow` needs the normal Run confirmation, `warn` is never the default, and high-risk or `block` execution additionally requires the randomized three-number challenge. A `block` verdict remains visible and is never weakened, but it does not remove user agency. There is no non-interactive `--force` flag.
5. **Ambiguity is resolved with one question.** If the user's intent is under-specified, ask one clarifying question (with likely choices when possible). If only a concrete value is missing, use a `<PLACEHOLDER>` token instead of a clarification.
6. **One-shot stays fast.** `ask "..."` may use a rich TTY UI but must not open a persistent agent workspace. Non-TTY / CI / `TERM=dumb` always falls back to plain output.
7. **Minimal dependencies.** Go stdlib first. New third-party modules need a real reason.
8. **Native safety is embedded and mandatory.** Safety rules are deterministic Go code with fixtures under `internal/safety`; no external safety binary is downloaded, linked, or invoked, and configuration cannot disable the native check.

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
| Rich TTY UI | `charm.land/bubbletea/v2` + `bubbles/v2` + `lipgloss/v2`, colors downsampled by `charmbracelet/colorprofile` |
| JSON Schema validation | `github.com/santhosh-tekuri/jsonschema/v6` |
| Subprocess | `os/exec` (injected via `ask.Runtime.Execute` / `ExecuteContextProbe` and `runctx.ExecFunc` in tests) |
| Command output | `github.com/creack/pty` on Unix, so captured commands keep their colors |
| LLM HTTP | hand-rolled `net/http` (no `openai-go`, no `anthropic-sdk-go`) |
| IDs | `github.com/google/uuid` |
| Test helpers | `github.com/stretchr/testify` (the only mocking helper) |
| Distribution | `make build-all` cross-compiles six static binaries; `make release` adds a `.gz` of each |

**Do not introduce new dependencies casually.** Go stdlib first; if you genuinely need a new module, justify it in the PR description and run `go mod tidy`.

The Charm libraries (`bubbletea`, `bubbles`, `lipgloss`) are the only approved exception for TTY-only rich UI. Keep a plain fallback for non-TTY/CI/dumb terminals. Do not add `huh` or other higher-level form libraries — the form behavior we need is small and lives in `internal/ui/rich/screens/`.

LLM HTTP is hand-rolled because OpenAI-compatible servers (OpenRouter, vLLM, llama.cpp) routinely diverge from official-SDK assumptions about streaming and structured output. Never reach for an SDK as a shortcut.

---

## 3. Resolved decisions

These are locked. Do not relitigate without maintainer approval.

- **Default LLM provider:** `openai-compatible` pointed at OpenRouter. Environment-based setup reads `OPENROUTER_API_KEY` and (optionally) `OPENROUTER_API_MODEL`. Interactive `onboard` / `model` setup accepts a hidden API-key prompt and may persist the key in the 0600 config file. `BaseURL = https://openrouter.ai/api/v1`.
- **License:** Apache-2.0 for neoask.
- **Distribution names:** the six release binaries (`neoask-darwin-arm64`, `neoask-darwin-x64`, `neoask-linux-x64`, `neoask-linux-arm64`, `neoask-linux-x64-musl`, `neoask-windows-x64.exe`) are pinned because `install.sh` / `install.ps1` resolve them by exact filename. Each has a compressed `<name>.gz` that the installers prefer; keep publishing the plain binaries too.

---

## 4. Architecture

### 4.1 Package layout

```
cmd/neoask/                        # process entry; wires cli.Execute()
internal/
  cli/        commands/            # cobra wiring + command implementations (side-effectful)
  ask/                             # the propose → classify → confirm → execute flow
  classifier/                      # LLM assessment schema + deterministic result reducer
  llm/        llm/adapters/        # provider-agnostic contract + per-provider HTTP adapters
  safety/                          # native command safety engine
  executor/                        # subprocess execution
  config/     paths/               # config load/save/validate, OS-specific paths
  history/                         # JSONL history
  runctx/     platform/  shell/    # runtime context collection
  redact/     errors/   i18n/      # secrets redaction, typed errors, locale bundles
  session/    version/             # in-memory session state, build-time version
  ui/                              # runtime selector, reports, history table
    decision/ plain/ rich/ rich/screens/  # decision policy, plain UI, rich (bubbletea) UI
```

### 4.2 Layering rules (non-negotiable)

- `internal/{ask, classifier, llm, safety, executor, config, history, runctx, paths, redact, session, errors, i18n, platform, shell, version}` are **pure**: no `os.Exit`, no `fmt.Println` to stdout, no interactive prompts. Side effects live in `cmd/neoask/main.go`, `internal/cli/*`, `internal/commands/*`, `internal/ui/*`.
- `internal/llm` must not import `internal/cli`, `internal/ask`, or `internal/ui`.
- `internal/safety` must not import an LLM adapter; the safety contract is independent of the provider.
- `internal/classifier` may depend on the provider-neutral native safety contract but must not import `internal/llm/adapters`.
- LLM provider details stay behind the `LLMBackend` interface. Core flow code never imports an `adapters/*` package directly; it goes through `internal/llm.CreateLLMBackend` / the registry.
- Safety details stay behind the `SafetyEngine` interface. Core flow code does not inspect native rules directly.
- All OS-specific path resolution lives in `internal/paths`. Don't hardcode `~/.config/...` or `%APPDATA%\...` elsewhere.
- All config reads go through `internal/config.Load`, which validates JSON and applies defaults.
- `neoask onboard` is the first-run and config-recovery path. It accepts API keys through a no-echo TTY prompt, never through command arguments, and backs up a readable invalid config before replacement.

### 4.3 Side-effect boundaries

- **Env vars.** Adapters take an `llm.Env` interface in their constructor. Never call `os.Getenv`/`os.LookupEnv` inside an adapter — pass `llm.OSEnv()` from `cmd/neoask`.
- **Time.** Use `time.Now().UTC()` formatted as `time.RFC3339Nano` for any persisted timestamp.
- **Filesystem writes.** Persisted files (config, history) are written `0o600` and then `os.Chmod`'d to `0o600` again to handle umask-stripping.
- **Subprocess.** Production execution uses `os/exec` in `internal/executor` and `internal/runctx`. Tests inject fakes through `ask.Runtime.Execute` / `ExecuteContextProbe` and `runctx.ExecFunc`.

---

## 5. The classification and safety contract

This is the most important section. Every change must satisfy all of it.

- **Every** concrete model-generated command goes through both `safety.SafetyEngine.CheckCommand` and the prompt-aware LLM reviewer before execution. There is no allowlist or shortcut.
- **Edited, alternative, follow-up, placeholder-resolved, cwd-changed, and execution-plan-changed commands are re-classified.** Previous results are only reusable when the exact action fingerprint and user-evidence fingerprint still match. `classifier.Prefetcher` relies on this: it reviews a streamed command early and hands the result out once, for the same `ActionKey` only.
- A `block` verdict keeps `Run` available but never as the default. Selecting it requires a randomized three-number challenge before execution. Typing the target or clicking its exact button in rich mode approves; challenge values are never persisted. There is no flag or non-interactive shortcut.
- A `warn` verdict keeps `Run` available but it is **not** the default selection.
- The proposal LLM is never the source of truth for safety. The `CommandProposal` struct (and its JSON Schema) does not contain risk fields, and the proposal system prompt forbids the model from emitting them.
- The LLM reviewer returns `riskLevel`, `userAuthorization`, `outcome`, and `rationale` under a separately compiled schema. Its `allow` result is advisory; its `deny` result may only make the combined result stricter.
- Deterministic Go policy combines the native and LLM results. Native `block` is final as a classification, native `warn` is a floor, invalid or contradictory reviewer output fails closed to `error` or a stricter verdict (see `docs/CLASSIFICATION.md`). Numeric confirmation authorizes execution without changing that verdict. High risk plus high user authorization may be reviewer-allowed, but the reducer still produces at least `warn`.
- `userAuthorization` describes evidence in the user's prompt or follow-up turns. It never replaces the explicit `Run` confirmation.
- A required LLM review error (when native is not already `block`) fails closed to combined `error`: `Run` is not offered. A completed native `block` remains `block` even if the LLM review also errors; `Run` stays available but never as the default and still requires numeric confirmation if execution is chosen.
- All values that flow into history or stderr logs go through `internal/redact` first.
- A secret rule in `internal/redact/rules.go` lists literals that every match contains, so most of the input can be skipped. This may only change speed: `rules_test.go` compares each rule with its plain pattern. Add new literals to its fragments.
- A `context_request` auto-runs only in an interactive, non-CI, non-dry-run session when it is one placeholder-free argv action, declared argv matches parsed argv, `safety.IsReadOnlyInspection` accepts the program and its options, native and combined verdicts are `allow`, and the LLM review is low-risk `allow`. Limit to three unique probes, five seconds each, and 8 KB per output stream. Probe output is context, never user evidence. The read-only list is an extra gate for probes only; it never shortens review of a user command.
- LLM-bound payloads are scanned for known secrets, sensitive environment values, and high-entropy candidates. Redaction is the default. Selected raw values require explicit numeric confirmation and are approved for one provider/model request only; classifier prompts, debug output, stderr, and history remain redacted.

---

## 6. Schema-first discipline

The `CommandProposal`, `AnswerResponse`, and `ContextRequest` shapes are wire contracts with the LLM. Touching them is a deliberate, paired change.

- Define / update the Go struct **and** the JSON Schema **and** the validator before writing the adapter or UI that consumes the new field.
- Never ask the model for a value neoask computes or ignores. `ExecutionMode` and `Argv` on `CommandProposal` are local fields outside the schema; show a proposal to the model only through `llm.ProposalForPrompt`.
- Encode prompt payloads with `llm.EncodePromptJSON`. It drops indentation but keeps one field per line, because some secret patterns run to the end of a line.
- All LLM responses are validated by `santhosh-tekuri/jsonschema/v6` *even when a provider claims to enforce a schema* — provider-side schemas drift, and OpenAI-compatible servers may not honor them.
- Validators are compiled once, on first use (`sync.OnceValue`), and reused; treat them as immutable. Package initialization stays cheap because it runs on every start, even for `neoask version`.
- Placeholder rules: `<PLACEHOLDER>` tokens never get safety-checked or executed until they're filled. Don't quote tokens in the proposed command — neoask quotes the entered values.
- Classification rules: the LLM reviewer receives authoritative user turns plus the exact action. Model-generated explanations, tool output, and native findings are not authorization evidence.
- Conversion rules at the union boundary: bare `CommandProposal` and `AnswerResponse` payloads remain accepted and are normalized to their response kinds. `ContextRequest` uses `kind: "context_request"` in JSON-mode unions or the dedicated Anthropic tool. The command-session orchestrator must consume the union before entering the proposal flow.

---

## 7. Errors and i18n

- Use the typed helpers in `internal/errors` (`apperrors.Config`, `apperrors.LLM`, `apperrors.Schema`, `apperrors.Safety`, `apperrors.Execution`, `apperrors.UserCancelled`). Never return a bare `errors.New` for user-facing failures.
- Attach causes with `.WithCause(err)`.
- User-facing copy lives in `internal/i18n/bundles/<locale>/*.json`. Reference strings by key (`apperrors.LLM("error.llm.timeout", provider, model)`); don't hardcode English strings inside flow code.
- `cmd/neoask/main.go` formats errors via `apperrors.FormatUserFacing(err)` and chooses the exit code; flow code returns errors and never calls `os.Exit`.
- Retry policy:
  - LLM: retry once on transient network error; retry once on invalid structured output with a schema-repair instruction; never retry on auth errors.
  - A failed model call during a clarification, follow-up or safer-alternative request returns to the command under review. Cancellation and local failures still end the flow.
  - Native safety: deterministic native checks return one result or error; do not retry on `block` / `warn`.
  - LLM review: use the LLM retry policy, including one schema-repair attempt; invalid output after repair fails closed.
  - Execution: never auto-retry.
  - Context probes: never auto-retry; return their exit status and bounded output as observation.

---

## 8. Subprocess execution

- `shell.PlanExecution` parses the command with `mvdan.cc/sh`. It picks argv mode only for a single simple command whose words need no expansion and whose program is not a shell builtin. Everything else (operators, globs, `~`, variables, assignments, several lines, `cd`) runs in the user's shell. The text that was classified is always the text that runs.
- Stream stdio for executions and persist only bounded previews to history (default 8 KB each, configurable in `history`). Programs that `shell.NeedsTerminal` recognizes (editors, pagers, REPLs, `ssh`, `docker run -it`) get the real terminal and have no preview. Other commands write to a pseudo-terminal of the same size when the output is a terminal and color is enabled; `*PAGER` is then set to `cat`. Windows, redirected output and probes use pipes.
- Context probes are the exception to streaming: attach empty stdin, discard live stdout/stderr, retain at most 8 KB per stream in memory for the next prompt, and redact before history or logs.
- If the rich TTY UI is active, `tea.Quit` must release the alternate screen before the child process starts. No bubbletea frame may remain live while the child owns stdin/stdout/stderr.
- Use `exec.CommandContext` so timeouts cancel cleanly. Probes run in their own process group, which is killed as a whole on timeout. A background process that keeps the output pipe open must not hold up a finished command.
- After execution returns, leave the command and raw subprocess output visible, then print one compact completion or failure line with exit code and duration. Do not repeat an `Executed command` line.
- `Ctrl+C` must reach the child exactly once. The terminal already signals the foreground process group, so forward it only when the child is outside that group. Record the interruption as `decision: "ran"` with `execution.signal: "SIGINT"` and a typically-`nil` exit code. Never invent an `"interrupted"` decision — that conflates user intent with process state.

---

## 9. Configuration and paths

- Defaults are produced by `config.Default()`; `config.Load(path)` returns `Default()` when the file is missing.
- Decode user JSON with `json.Decoder.DisallowUnknownFields()` so typos surface as errors. Validate ranges (timeouts, sizes) and return typed errors from `internal/errors` on failure.
- `StdinConfig` is a **top-level** key in the config file (sibling to `context`, not nested). The two have different size limits and different privacy rules.
- `classifier` is a **top-level** config section. It inherits the proposal LLM provider, endpoint, API-key source, capabilities, model, and timeout; only `model` and `timeoutMs` may be overridden. It has no `enabled` field.
- `config.ProviderDefaultsFor` is the only table of provider defaults. Changing `llm.provider` loads the new provider's defaults and clears `classifier.model`; `config set` refuses the change while a literal API key is stored.
- `history.Append` moves the file to `history.jsonl.1` before a write would exceed `history.maxBytes` (default 10 MiB). Readers cover both files and `history clear` removes both.
- All path resolution lives in `internal/paths`:
  - macOS/Linux: `~/.config/neoask/config.json`, `~/.local/share/neoask/history.jsonl`.
  - Windows: `%APPDATA%\neoask\config.json`, `%LOCALAPPDATA%\neoask\history.jsonl`.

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
- Render request, command, explanation, unresolved placeholders, alternatives, native findings, LLM risk/authorization/rationale, and the combined verdict in stable panels that adapt to terminal width.
- Visually distinguish `<PLACEHOLDER>` tokens from ordinary command text.
- Keep `Run` as the default only for `allow`; non-default for `warn` and `block` (default is `Ask for safer alternative`); absent for `error` (default is `Retry safety check`). High-risk and `block` runs require the three-number challenge, with exact-number mouse clicks supported in rich mode. Keep `Edit`, `Ask for safer alternative` (except on `error`), and `Ask a follow-up` available for every nonterminal classification result.
- Render answer mode without execution prompts.
- Fall back to plain output if rich UI initialization fails.
- Resolve `ui.language = auto|en|ko|ja` before Cobra command construction; `auto` checks `LC_ALL`, then `LC_MESSAGES`, then `LANG`, then the Windows display language, and falls back to English.
- Treat `ui.mouse = auto|on|off` as presentation only. `off` disables mouse reporting and AltScreen prompts but never changes available decisions or confirmation strength.
- Take colors only from `internal/ui/rich/theme`. They must stay readable on dark and light backgrounds; a contrast test enforces this. Write styled text through `ui.ColorWriter`.
- Measure and cut text by display width (`x/ansi`), never by bytes or runes, and wrap instead of clipping a command or a warning.
- Text inputs use the real terminal cursor, so an input method composes Korean and Japanese in the right place. Resolve hotkeys through `decision.LatinKeys` so they work in a Hangul layout.
- Keep keyboard operation complete when mouse input is enabled or disabled. Action hotkeys move the cursor; Enter selects. Mouse hover moves the cursor, and WARN/BLOCK Run needs a second click before the unchanged numeric gate.

Plain renderers live in `internal/ui/plain/`; rich renderers in `internal/ui/rich/` and `internal/ui/rich/screens/`. The rich code never duplicates business logic from `internal/ask` — it consumes the same flow.

---

## 11. Tests

- Pure logic, schemas, parsers, and adapters must have unit tests. Tests live alongside the source (`foo.go` / `foo_test.go`).
- Race detector is mandatory: `go test ./... -race`.
- LLM integrations and safety boundaries are tested with hand-written mocks/fixtures. `stretchr/testify` is the only mocking helper; do not introduce another.
- The deterministic combination policy must have a complete native × risk × authorization × outcome truth-table test, including LLM errors and contradictory output.
- Fixtures live under `internal/<pkg>/testdata/`.
- Every native safety rule must have at least one positive fixture and one near-miss negative fixture under `internal/safety/testdata/native/`. The native safety test suite must verify that the normalization pipeline preserves quoted strings, leaves `#` characters intact, and joins `\\\n` line continuations.
- Hermetic tests: any test that reads env vars uses `llm.MapEnv{...}`; any test that writes files uses `t.TempDir()`. Don't mutate `$HOME` or the real config.
- CI runs the suite on Linux, macOS and Windows. Use commands that plan the same way everywhere (`git status`, not `ls`) unless the test is about one platform.
- Use `teatest` (from `charmbracelet/x/exp/teatest/v2`) for bubbletea screen tests where snapshotting is useful, but the snapshot is not the contract — the assertion is.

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
gofmt -l .                       # must print nothing; CI also runs staticcheck

# When you touched any package under internal/ or cmd/
go test ./... -race

# When you touched a single package
go test ./internal/<area>/... -race

# When you touched the CLI surface or built artifacts
make build                       # produces dist/neoask for the host
HOME=/tmp/neoask-smoke ./scripts/smoke.sh dist/neoask
make build-all                   # all six release binaries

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

---

## Cursor Cloud specific instructions

- **Go toolchain.** `go.mod` pins `go 1.26`. Cloud VMs must have Go 1.26+ as the active `go` (installed at `/usr/local/go`, symlinked into `/usr/local/bin`). Do **not** rely on `GOTOOLCHAIN=auto` bootstrapping from an older Go: an old bootstrap (e.g. go1.22) fails to resolve the bare `go1.26` toolchain name with `toolchain not available`, even though the network is reachable. If you must fetch on the fly, use a fully-qualified version, e.g. `GOTOOLCHAIN=go1.26.0 go build ...`.
- **Standard commands** live in the `Makefile` and §13: `make build` (host binary → `dist/neoask`), `make test` (`go test ./... -race`), `make vet`, `make smoke`, and `./scripts/smoke.sh dist/neoask` for a fuller offline smoke.
- **No services/DB/network needed for dev.** neoask is a single static CLI binary; the native safety engine is embedded. `go test`, `go vet`, `make build`, `make smoke`, `neoask safety check ...`, and `neoask doctor --offline` all run fully offline (LLM calls are mocked in tests).
- **Full `ask` flow needs an LLM key.** A true end-to-end `neoask ask "..."` (proposal + reviewer) requires a reachable provider and API key — default is OpenRouter via `OPENROUTER_API_KEY` (optionally `OPENROUTER_API_MODEL`). Without a key, exercise the core offline: `neoask safety check '<cmd>'` (a `block`/`error` verdict exits 1) and `neoask doctor --offline`.
- **Cloud LLM secrets.** The cloud environment provides `LLM_TOKEN` (API key), `LLM_MODEL`, and `LLM_ENDPOINT` (OpenAI-compatible base URL) as env vars. Configure neoask to use them with:

  ```bash
  ./dist/neoask config set llm.provider openai-compatible
  ./dist/neoask config set llm.baseUrl "$LLM_ENDPOINT"
  ./dist/neoask config set llm.model "$LLM_MODEL"
  ./dist/neoask config set llm.apiKeyEnv LLM_TOKEN
  ```

  The config persists at `~/.config/neoask/config.json` (0600); if it is already present from a previous session, `neoask doctor` should report `LLM network validation: ok` without reconfiguring. The API key is never written to the config — it is read from the `LLM_TOKEN` env var at runtime via `apiKeyEnv`.
- **Desktop terminal does not inherit secrets.** GUI terminal sessions on the VM desktop do not receive the injected secret env vars (`LLM_TOKEN` etc.); agent shell sessions do. For GUI-based testing, export the secrets into that terminal first.
- **Non-TTY testing gotchas.** When stdin is not a TTY, `ask` waits to read piped stdin as context and appears to hang; pass `--no-stdin` or redirect `< /dev/null`. In plain (non-TTY) mode the confirmation menu reads a number from stdin, so `echo 1 | ./dist/neoask --no-stdin "..."` selects Run and executes, `echo 5 | ...` cancels. Answer mode: `./dist/neoask --answer --no-stdin "..."`.
