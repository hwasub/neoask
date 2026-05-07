# AGENTS.md

Operating manual for any coding agent (Claude, GPT-driven copilots, human-driven scripts) working on **neoask**.

`CLAUDE.md` (also at the project root) defers to this file. Read this end-to-end before touching code.

## 0. File layout for coordination docs

This file (`AGENTS.md`) and `CLAUDE.md` live at the **project root**. The detailed coordination docs live under `_nogit_docs/` (the `_nogit*` prefix means they are git-ignored — they are working notes for agents, not part of the shipped product). All relative links below resolve against `_nogit_docs/`.

Authoritative documents (read in this order):

1. [`_nogit_docs/neoask_functional_specification.md`](./_nogit_docs/neoask_functional_specification.md) — spec; the source of truth.
2. [`_nogit_docs/00.GOAL.md`](./_nogit_docs/00.GOAL.md) — what "done" means and how to verify it.
3. [`_nogit_docs/01.PLAN.md`](./_nogit_docs/01.PLAN.md) — staged implementation plan, task IDs, file ownership.
4. [`_nogit_docs/AGENT_LOGS.md`](./_nogit_docs/AGENT_LOGS.md) — what has actually been done; latest entry on top.

If the spec and another doc disagree, the spec wins — and you should fix the other doc in the same session.

---

## 1. What this project is

neoask is a Go terminal assistant that turns natural-language requests into shell commands, runs them through an external safety checker (`tirith`) plus a fallback, and executes them only after explicit user confirmation. Distribution is OS-specific single-file binaries built with `go build` (CGO disabled).

The product loop is fixed: **propose → safety check → confirm → execute → record**. If your change does not serve that loop, justify it in your handoff.

---

## 2. Tech stack reminders

| Area | Decision |
|---|---|
| Language | Go 1.26 (`CGO_ENABLED=0`) |
| Build / test | `go build`, `go test ./... -race` |
| Vet / type check | `go vet ./...` |
| CLI parsing | `github.com/spf13/cobra` |
| Prompts | `bufio.Scanner` for plain fallback/model setup; `charmbracelet/bubbletea` + `bubbles` + `huh` for rich TTY flows |
| Schema validation | `github.com/santhosh-tekuri/jsonschema/v6` (parsing) and `github.com/invopop/jsonschema` (struct→schema) |
| Subprocess | `os/exec` behind an `Exec` interface (mocked in tests) |
| LLM SDKs | `openai/openai-go`, `anthropics/anthropic-sdk-go` |
| Distribution | `make build-all`, six targets cross-compiled (matches §6.1 of the spec) |

**Do not introduce new dependencies casually.** Spec §5.3 sets a conservative dependency policy. Go stdlib first. If you genuinely need a new dep, justify it in the agent log.

**Rich terminal UI exception:** the Charm libraries (bubbletea, bubbles, lipgloss, huh) are approved for TTY-only rich UI work. Keep a plain fallback for non-TTY/CI/dumb terminals, and do not introduce other broad frameworks excluded by spec §5.4 without maintainer approval.

### 2.1 Resolved decisions agents must follow

These are locked in `_nogit_docs/00.GOAL.md` §6.1. Do not relitigate without maintainer approval.

- **Dev default LLM:** OpenRouter via `OpenAICompatibleAdapter`. Read `OPENROUTER_API_KEY` and `OPENROUTER_API_MODEL` from `.env`. `baseUrl = https://openrouter.ai/api/v1`. (R-1)
- **tirith release source:** `https://github.com/sheeki03/tirith/releases/latest`. Refuse to install without a verified SHA256. (R-2)
- **License:** Apache-2.0 for neoask. tirith's AGPL stays attributed in `THIRD_PARTY_NOTICES.md`. (R-3)

Provisional defaults agents should implement (overridable by maintainer): see `_nogit_docs/00.GOAL.md` §6.2 — `doctor --offline` semantics, Windows shell selection, and Go module / dependency policy.

---

## 3. Workflow for an agent session

Follow this loop. It is short on purpose.

1. **Orient.**
   - Read the latest entry in `_nogit_docs/AGENT_LOGS.md`.
   - Skim `_nogit_docs/01.PLAN.md` for the lowest-numbered stage with open tasks.
   - Check `git status` and `git log --oneline -n 10` for the current state.
2. **Pick exactly one task.**
   - One row from a stage table in `_nogit_docs/01.PLAN.md`.
   - If unsure which to pick, prefer the lowest-numbered unblocked task.
   - **Exception — in-task documentation fixes.** If, while doing a task, you discover an inconsistency between the spec and `_nogit_docs/00.GOAL.md` / `_nogit_docs/01.PLAN.md` / `AGENTS.md`, you may fix the docs in the same slice. This is not a scope violation — it prevents the inconsistency from compounding. Note the doc fix in your handoff. Do NOT use this exception to bundle unrelated doc rewrites or new features.
3. **Read the spec section the task cites.** Do not implement from memory.
4. **Implement incrementally.**
   - One slice = one bounded set of files with a verification method.
   - No "while I'm here" cleanups in feature work. File a follow-up instead.
   - Schemas before adapters; types before UI; tests before declaring done.
5. **Verify.**
   - Run the verification listed for the task plus the stage's verification commands.
   - At minimum: `go vet ./...` and `go test` for the touched package(s).
   - Inspect `git status` and `git diff` yourself before reporting completion.
6. **Update [`_nogit_docs/AGENT_LOGS.md`](./_nogit_docs/AGENT_LOGS.md).** Use the entry template defined there. New entry on top.
7. **Hand off** using the format in §7 below.

If you are blocked, do not invent behavior. Record the blocker under "Open Questions" in `_nogit_docs/00.GOAL.md` §6, log it in `_nogit_docs/AGENT_LOGS.md`, and pick a different task or stop.

---

## 4. Implementation discipline

These rules are non-negotiable; they exist because violating them breaks the safety contract or the architecture.

### 4.1 Safety contract
- **Every** model-generated command goes through `SafetyEngine.CheckCommand` before execution. There is no allowlist or shortcut.
- Edited, alternative, and follow-up commands are **re-checked**; previous safety results are not reused.
- A `block` verdict removes the `Run` option from the UI. There is no `--force` flag.
- The LLM is never the source of truth for safety. The `CommandProposal` struct (and its JSON schema) does not contain risk fields, and the system prompt forbids the model from emitting them.
- Redact through `internal/redact` before anything reaches `history.jsonl` or stderr logs.

### 4.2 Architectural separation
- `internal/{ask,llm,safety,executor,config,history,...}` are pure: no `os.Exit`, no `fmt.Println` to stdout, no interactive prompts. Side effects live in `cmd/neoask/main.go`, `internal/cli/*`, `internal/commands/*`, `internal/ui/*`.
- LLM provider details stay behind the `LLMBackend` interface. Core flow code does not import OpenAI/Anthropic SDKs.
- Safety provider details stay behind the `SafetyEngine` interface. Core flow code does not call `tirith` directly.
- File ownership is in `_nogit_docs/01.PLAN.md` "File / module ownership map". Don't put code in the wrong file because it's convenient.

### 4.3 Schema first
- Define / update the Go struct + JSON-schema for an LLM response before writing the adapter or UI that consumes it.
- All LLM responses are validated by `santhosh-tekuri/jsonschema/v6` *even when the SDK already enforces a schema* (provider-side schemas can drift, and OpenAI-compatible servers may not honor them).

### 4.4 Errors
- Use the typed error helpers in `internal/errors`; never return bare `errors.New` for user-facing errors.
- User-facing error messages name the provider/model/cause and an actionable next step (spec §19.2).
- Retry policy is in spec §19.3 — follow it exactly. No silent retries.

### 4.5 Subprocess execution
- Use `os/exec` behind the `Exec` interface in `internal/safety` and `internal/executor`. Tests inject a fake.
- argv mode is the default; shell mode is reserved for proposals that contain shell operators (spec §14.1).
- Stream stdio for executions; only persist bounded previews to history (spec §14.2, §16).

### 4.6 Configuration & paths
- Config and data paths come from `internal/paths`. Do not hardcode `~/.config/...` or `%APPDATA%\...` elsewhere.
- All config reads go through `internal/config.Load`, which validates JSON and applies defaults.

### 4.7 Tests
- Pure logic, schemas, and parsers must have unit tests.
- LLM and tirith integrations are tested with hand-written mocks/fixtures (`stretchr/testify` is the only mocking helper).
- Spec §24 enumerates required tests; treat that list as a floor, not a ceiling.

### 4.8 Cross-cutting "don'ts"
- Don't add comments that restate the code; comment only non-obvious *why*.
- Don't introduce backward-compat shims for code that hasn't shipped yet.
- Don't commit `dist/`, `*.log`, or anything under `_nogit_*`.
- Don't bypass `--no-verify`, `--no-gpg-sign`, or pre-commit hooks.
- Don't auto-merge dependency updates (spec §5.3).

---

## 5. Verification commands

Run what the task needs, not the entire suite, but never less than `go vet`.

```bash
# Always
go vet ./...

# When you touched any package under internal/ or cmd/
go test ./... -race

# When you touched a specific package
go test ./internal/<area>/... -race

# When you touched the CLI surface or built artifacts
make build                       # produces dist/neoask for the host
make build-all                   # all six release binaries
HOME=/tmp/neoask-smoke ./scripts/smoke.sh dist/neoask-linux-x64

# Working-tree state before reporting done
git status --short --branch
git diff --stat
```

If a verification fails, fix the cause. Do not skip hooks. Do not declare a slice complete on an unfixed failure.

---

## 6. Coordination

- Work on the intended branch. Never push to `main` directly without explicit instruction.
- Keep slices small enough that a reviewer (human or another agent) can read the full diff in under 30 minutes.
- If two agents are queued for overlapping files, the second one waits or coordinates explicitly. The agent log is the coordination point.
- Trust nothing about prior work that isn't in the log, the diff, or the tests. "An earlier agent said it's done" is not evidence.

---

## 7. Required handoff format

After every session — completed task, partial task, or research dive — produce a handoff.

**Canonical record vs. handoff message.** `_nogit_docs/AGENT_LOGS.md` is the canonical record. Use the full template in `_nogit_docs/AGENT_LOGS.md` (with reasoning, tests-run table, follow-ups). The handoff below is a *strict subset* meant for the chat / PR description: it omits the "Reasoning for non-obvious decisions" and "Results / evidence" sections and keeps the tests-run table compact. If the two ever disagree, `_nogit_docs/AGENT_LOGS.md` wins.

```markdown
## Handoff — <YYYY-MM-DD HH:MM TZ>

**Agent / model:** <name + version>
**Task:** <plan ID + one-line description>
**Status:** complete | partial | blocked | research-only

### Summary of completed work
- <bullet — what now exists or behaves differently>
- <bullet>

### Files modified
- `path/to/file.go` — <one line>
- `path/to/other.go` — <one line>

### Tests / checks run
| Command | Result |
|---|---|
| `go vet ./...` | clean |
| `go test ./internal/safety/... -race` | 12 passed |
| <other> | <result> |

### Remaining work
- [ ] <next plan item or known gap>
- [ ] <follow-up cleanup>

### Known risks or assumptions
- <assumption that must remain true; or risk to watch>
- <spec ambiguity, with link to `_nogit_docs/00.GOAL.md` Open Questions if relevant>

### Recommended next task
<Plan ID + one-sentence rationale. If blocked, name the blocker and suggest the smallest unblock.>
```

A handoff that omits any section is incomplete. Reviewers should reject it.

---

## 8. Completion standard

A task is complete only when **all** of:

1. The behavior required by the linked spec section exists.
2. The diff has been read by the agent and is understandable.
3. Relevant tests / typecheck pass.
4. `_nogit_docs/AGENT_LOGS.md` has a new entry.
5. Handoff (§7) has been produced.
6. Known important issues are either fixed or filed as follow-ups in `_nogit_docs/01.PLAN.md` / `_nogit_docs/00.GOAL.md` Open Questions.

If any of these is missing, report `partial` — never `complete`.
