# neoask Go Rewrite — Comprehensive Plan & Test Matrix

This document is the **execution-grade** plan for rewriting neoask from TypeScript/Bun to Go on the `go-rewrite` branch. It supersedes `/home/exedev/.claude/plans/rust-wondrous-reef.md` for day-to-day work; that earlier file remains as the high-level rationale (language choice, library mapping). Read this file end-to-end before touching code.

---

## 0. Non-negotiable invariants

These rules are absolute. A patch that violates any of them is incomplete.

1. **i18n discipline.** No user-facing string literal in Go source. Every Cobra `Short`/`Long`/`Example`, every flag description, every error message that reaches the terminal, every prompt label, every TUI verdict line, every status caption goes through `internal/i18n`. The English bundle is the only place English text lives. Internal logs, struct tags, file paths, debug-only output, code comments, test names — those stay literal. (See `feedback_i18n.md` memory.)
2. **Safety contract.** Every model-generated command goes through `SafetyEngine.CheckCommand` before execution. No allowlist, no `--force` shortcut, no LLM-self-graded risk. Edited / alternative / follow-up commands are re-checked from scratch — never reuse a prior verdict. A `block` verdict removes the `Run` option from the UI entirely. Schema for `CommandProposal` MUST NOT contain risk fields, and the system prompt MUST forbid the model from emitting them.
3. **Redaction.** Anything that reaches `history.jsonl`, stderr logs, or LLM context goes through `internal/redact` first. Tokens, API keys, AWS keys, JWTs, bearer headers, `password=...`, `Authorization:` headers — all match patterns from `src/utils/redact.ts`.
4. **Architectural separation.** `internal/{llm,safety,ask,executor,...}` contain pure logic. Side effects (`os.Exit`, `fmt.Println` to stdout, prompts) live in `cmd/neoask/main.go`, `internal/cli/*`, `internal/ui/*`. LLM SDKs are imported only inside `internal/llm/adapters/*`. Safety provider details live only inside `internal/safety/*`.
5. **Schema first.** Every LLM response is re-validated by `santhosh-tekuri/jsonschema/v6` even when a provider SDK already enforces a schema. Provider-side schemas drift; OpenAI-compatible servers may not honor structured-output.
6. **Typed errors.** Define error kinds in `internal/errors`. Don't return `errors.New("...")` for any user-facing error. Carry a key + args; format at presentation time via i18n.
7. **Cross-platform parity.** The Go build must produce six byte-stable binaries for `darwin-{arm64,x64}`, `linux-{x64,arm64,x64-musl}`, `windows-x64`. Names must exactly match the existing `install.sh` URL pattern (e.g. `neoask-linux-x64`, NOT Go-idiomatic `linux-amd64`). `CGO_ENABLED=0` everywhere.
8. **Dependency conservatism.** Add a dep only when stdlib is genuinely insufficient. The current pick list (cobra, lipgloss, bubbletea, bubbles, huh, anthropic-sdk-go, openai-go, invopop/jsonschema, santhosh-tekuri/jsonschema, google/uuid, stretchr/testify) is the ceiling for runtime deps. Test deps stay similarly small.

---

## 1. Branch + cutover model

- All work happens on `go-rewrite`, branched from `main` at commit `a502258`.
- TS tree (`src/`, `test/`, `package.json`, `bun.lock`, `tsconfig.json`, `scripts/build.ts`, `scripts/release.ts`, `scripts/smoke.ts`) stays intact through S5 — it serves as the porting reference. Only delete it in S6.
- Each stage S1–S6 lands as one or more commits. Final S6 step rebases / fast-forwards `main` to `go-rewrite`. There is no parallel TS-and-Go period.
- Every stage commit must satisfy: `go vet ./...` clean, `go test ./...` all green, `make build` succeeds, `make build-all` produces six binaries with non-empty `dist/checksums.txt`. Smoke test (`scripts/smoke.sh`) must pass against the linux-x64 artifact.

---

## 2. Stage gates (definition of done)

Each stage has **enter criteria**, **work**, and **exit criteria**. Don't move to the next stage until exit criteria are checked off.

### S1 — Scaffolding + pure-logic foundation [ALREADY COMPLETE]

**Status:** complete on `go-rewrite` branch (uncommitted at time of plan authorship; see §10 for commit boundaries).

**Files delivered:**
- `cmd/neoask/main.go`, `internal/cli/cli.go`
- `internal/i18n/{i18n.go,bundles/en.json}` — i18n core + English bundle
- `internal/redact/redact.go` — port of `src/utils/redact.ts`
- `internal/platform/platform.go` — port of `src/utils/platform.ts`
- `internal/errors/errors.go` — typed errors with i18n keys
- `internal/shell/shell.go` — port of `src/utils/shell.ts` (placeholder + argv parsing)
- `internal/paths/paths.go` — port of `src/core/paths.ts`
- `internal/config/config.go` — port of `src/core/config.ts` with pointer-based defaults
- `internal/history/history.go` — port of `src/core/history.ts` with `json.RawMessage` payloads
- `internal/version/version.go`
- `Makefile`, `.github/workflows/{ci,release}.yml`, `scripts/smoke.sh`

**Exit criteria (verified):** `go vet`, `go test`, `make build-all` (6 binaries), smoke test all pass. No commits yet — to be batched per §10.

### S2 — Safety engine

**Enter criteria:** S1 committed.

**Work:**
- `internal/safety/types.go` — port of `src/safety/types.ts` schemas. `SafetyVerdict`, `SafetySeverity`, `SafetyFinding`, `SafetyCheckResult`. JSON tags must match the on-the-wire shape used by tirith JSON output and the history file.
- `internal/safety/normalize.go` — port of `src/safety/normalize.ts` (1:1 trivial). Strip leading-`#` comment lines, collapse `\<newline>` continuations, collapse whitespace, trim.
- `internal/safety/fallback.go` — port of `src/safety/fallback.ts`. **Critical regex caveat:** Go's `regexp` package uses RE2 syntax which does NOT support backreferences or lookaround. The TS rules in `fallback.ts` use only `\b`, character classes, alternation, and `(?:...)` non-capturing groups — all RE2-compatible. Verify each pattern compiles with `regexp.Compile`; do **not** silently rewrite if it doesn't.
- `internal/safety/checksum.go` — port of `src/safety/checksum.ts`. `crypto/sha256` + `encoding/hex`.
- `internal/safety/parser.go` — port of `src/safety/tirithParser.ts`. JSON-first parse with `json.RawMessage`, then text-fallback heuristics: `unknown option|unknown flag|invalid option|--format` → `tirith_json_unsupported`; `\bwarn(?:ing)?\b` → warn; `\bblock(?:ed)?\b|\bdeny\b|\bdanger` → block; exit 0 → allow; else error. Verdict-keyword normalization map (allow/warn/block/error synonyms) must be character-for-character equivalent to TS.
- `internal/safety/tirith.go` — port of `src/safety/tirith.ts`. Subprocess via `os/exec` with explicit `CommandContext` and 3 s default timeout. JSON attempt first (`tirith check --format json -- <cmd>`); on `tirith_json_unsupported` (and only that), retry text mode (`tirith check -- <cmd>`). On `tirith_timeout`, do NOT retry text mode.
- `internal/safety/tirith_binary.go` — port of `src/safety/tirithBinary.ts`. Asset name table for the 5 supported (os, arch) tuples. GitHub release fetch via `net/http` against `https://api.github.com/repos/sheeki03/tirith/releases/latest` with `Accept: application/vnd.github+json`. SHA256 verify against `checksums.txt` from the release. Atomic install: write to `tirithPath.tmp-<pid>-<ts>` (mode 0755), then `os.Rename`; on update, rename existing to `.rollback-...` first, restore on failure. Smoke test by invoking `--version` with 1 s timeout. Refuse non-HTTPS URLs. Refuse if checksum entry missing.
  - Tar.gz extraction: walk header blocks at 512-byte boundaries, compare base name to `tirith` for type-flag `0` or `\0`. Use `compress/gzip` + manual tar walk OR `archive/tar` (preferred — stdlib).
  - Zip extraction: `archive/zip`, find `tirith.exe` entry, decompress.
- `internal/safety/registry.go` — port of `src/safety/registry.ts`. `PolicySafetyEngine` chains tirith + fallback per the matrix in `applySafetyDecision`.

**Edge cases test matrix (S2):**

| ID | Scenario | Expected |
|----|----------|----------|
| F1 | Each fallback BLOCK fixture row | verdict=block, ruleId matches |
| F2 | Each fallback BLOCK "near miss" (column 3 of fixture) | verdict=allow |
| F3 | Each fallback WARN fixture row | verdict=warn, ruleId matches |
| F4 | Each fallback WARN "near miss" (column 3) | verdict=allow |
| F5 | Empty command `""` | verdict=allow, no findings |
| F6 | Whitespace-only `"   \n  "` | verdict=allow |
| F7 | Comment-only `"# comment"` | verdict=allow |
| F8 | Multi-line with mixed comments + real cmd `"# x\nrm -rf /"` | verdict=block (rm_rf_root) |
| F9 | Line-continuation `"rm \\\n -rf /"` | verdict=block |
| F10 | Multiple warn rules match (e.g. `"sudo chmod -R 755 src"`) | verdict=warn, all matching findings present in order |
| F11 | UTF-8 in command (`"echo 한글"`) | verdict=allow, no panic |
| F12 | Very long command (10 KB) | matches in <50 ms |
| F13 | Regex special chars in input (`"echo $(rm -rf /)"`) | regex doesn't crash; check actual verdict per rule |
| N1 | normalizeCommandForFallback("# x\n  ls  ") | "ls" |
| N2 | normalizeCommandForFallback("ls\\\n -la") | "ls -la" |
| N3 | normalizeCommandForFallback("a   b\nc") | "a b c" |
| P1 | parser: stdout `{"verdict":"allow","findings":[]}` | allow, source=tirith |
| P2 | parser: stdout `[{"ruleId":"x","severity":"high","title":"y","message":"z"}]` (array form) | block (severity high triggers block inference) |
| P3 | parser: nested `{"result":{"verdict":"warn",...}}` | warn |
| P4 | parser: stderr `unknown option --format` | error, ruleId=tirith_json_unsupported |
| P5 | parser: timed_out=true | error, ruleId=tirith_timeout |
| P6 | parser: text "warning: …", exit 0 | warn |
| P7 | parser: text "blocked", exit 1 | block |
| P8 | parser: empty stdout, exit 0 | allow |
| P9 | parser: empty stdout, exit 1 | block (text path) |
| P10 | parser: malformed JSON falling back to text | text path, verdict per heuristics |
| P11 | parser: verdict synonyms (`"clean"`,`"safe"`,`"caution"`,`"failed"`) | mapped correctly |
| B1 | tirith binary: HTTPS-only assertion | non-HTTPS URL throws |
| B2 | tirith binary: missing checksum entry | refuse, error has actionable message |
| B3 | tirith binary: bad SHA256 | refuse, no install |
| B4 | tirith binary: tar.gz extraction with binary at root | success |
| B5 | tirith binary: zip extraction (windows) | success |
| B6 | tirith binary: smoke test fails after install | rollback restores original |
| R1 | registry: tirith=block, fallback=anything | block (primary preserved) |
| R2 | registry: tirith=allow, fallback=block | block, fallbackUsed=true, suggestion present |
| R3 | registry: tirith=allow, fallback=warn | warn, fallbackUsed=true, suggestion present |
| R4 | registry: tirith=allow, fallback=allow | allow |
| R5 | registry: tirith=error, fallback=block | block, primaryError set, install suggestion |
| R6 | registry: tirith=error, fallback=warn | warn, primaryError set |
| R7 | registry: tirith=error, fallback=allow | warn (downgraded with primary_checker_unavailable finding) |
| R8 | registry: tirith=error, fallback throws | error, both_engines_failed finding |
| R9 | registry: fallbackEnabled=false, tirith=anything | primary preserved |

**Exit criteria:** all S2 tests pass. `internal/safety/...` 0 user-facing strings outside `bundles/en.json`. `go vet` clean.

### S3 — LLM adapters

**Enter criteria:** S2 merged.

**Work:**
- `internal/llm/types.go` — port of `src/llm/types.ts`. Interfaces for `LLMBackend`, supporting types (`CommandGenerationInput`, `ConversationInput`, `RuntimeContext`, etc.).
- `internal/llm/schema.go` — port of `src/llm/schema.ts`. Use `invopop/jsonschema` to derive JSON Schema from Go structs. Two top-level shapes: `CommandProposal`, `AnswerResponse`. Wire format adds discriminator field `kind` (`"command" | "answer"`) for `LLMResponse`. Define `ParseLLMResponsePayload(payload []byte) (LLMResponse, error)` that tries CommandProposal first, then AnswerResponse, then strict union.
- `internal/llm/prompt.go` — port of `src/llm/prompt.ts`. The system instructions (SYSTEM_PREAMBLE, command-mode addition, answer-mode addition, continuation-mode addition, schema-repair instruction) are stored in the i18n bundle, NOT inline. Build prompt messages as `[]PromptMessage`. Apply `redact.Text` + `redact.TruncateUTF8(t, 12000)` to all turn content.
- `internal/llm/registry.go` — port of `src/llm/registry.ts`. Provider switch.
- `internal/llm/provider_defaults.go` — port of `src/llm/providerDefaults.ts`. Same `PROVIDER_DEFAULTS` table, same `getProviderDefaults` env-aware logic.
- `internal/llm/debug.go` — debug logger.
- `internal/llm/adapters/anthropic.go` — port of `src/llm/adapters/anthropic.ts`. Use `github.com/anthropics/anthropic-sdk-go`. Tool-use API to enforce structured output (the model emits a tool call with our schema).
- `internal/llm/adapters/openai_compatible.go` — port of `src/llm/adapters/openai-compatible.ts`. Raw `net/http` + manual SSE parser. **Critical:** `bufio.Scanner` default buffer is 64 KB which fails on large chunks. Use `Scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)` to give it 1 MB, or use `bufio.NewReader.ReadString('\n')`.
- `internal/llm/adapters/openai.go` — port of `src/llm/adapters/openai.ts`. Use `github.com/openai/openai-go`. Three-tier fallback: Responses API with structured output → Chat Completions JSON Schema → `json_object` mode + repair prompt.
- `internal/llm/adapters/shared.go` — port of `src/llm/adapters/shared.ts`. Schema-repair retry helper (~40 LOC). Truncated-content recovery. Stream consumer that re-validates final assembled JSON.

**Edge cases test matrix (S3):**

| ID | Scenario | Expected |
|----|----------|----------|
| SC1 | Schema: minimal valid CommandProposal | parses |
| SC2 | Schema: CommandProposal with placeholders + alternatives | parses |
| SC3 | Schema: CommandProposal missing `command` | rejected with field-specific error |
| SC4 | Schema: CommandProposal with `risk` field (model leaked it) | rejected (strict, no extra fields) |
| SC5 | Schema: AnswerResponse minimal | parses |
| SC6 | Schema: discriminator `kind=command` round-trip | parses & re-serializes losslessly |
| SC7 | Schema: discriminator `kind=answer` round-trip | parses |
| SC8 | Schema: payload with neither shape | clear union error |
| SC9 | Schema: clarificationOptions count=4 | OK |
| SC10 | Schema: clarificationOptions count=5 | rejected |
| SC11 | Schema: placeholder name not matching `^[A-Z][A-Z0-9_]*$` | rejected |
| SC12 | Schema: alternatives count=4 | rejected |
| SC13 | Schema: empty `command` string | rejected |
| PR1 | prompt: command-mode system text matches snapshot | exact bytes |
| PR2 | prompt: answer-mode system text matches snapshot | exact bytes |
| PR3 | prompt: continuation-mode system text matches snapshot | exact bytes |
| PR4 | prompt: redact applied to runtime context (e.g. embedded API key) | redacted |
| PR5 | prompt: turn content > 12000 bytes | truncated at UTF-8 boundary |
| PR6 | prompt: stdin truncation respects historyPreviewBytes + 65536 cap | OK |
| PR7 | prompt: schema-repair instruction text matches snapshot | OK |
| AD1 | Anthropic adapter: tool-call response mapped to CommandProposal | OK |
| AD2 | Anthropic adapter: streaming chunks assembled correctly | OK |
| AD3 | Anthropic adapter: rate-limit error → typed LLMError | OK |
| AD4 | OAI-compat adapter: SSE chunk >64KB | parsed (1MB buffer) |
| AD5 | OAI-compat adapter: SSE `[DONE]` terminator | stream ends cleanly |
| AD6 | OAI-compat adapter: HTTP 401 | typed error with provider/model in message |
| AD7 | OAI-compat adapter: malformed JSON in delta | accumulator preserves prior content; final parse fails with repair retry |
| AD8 | OAI-compat adapter: partial SSE event split across reads | reassembled |
| AD9 | OpenAI adapter: Responses API path | OK |
| AD10 | OpenAI adapter: fallback to Chat Completions JSON Schema when Responses unsupported | OK |
| AD11 | OpenAI adapter: fallback to json_object when JSON Schema rejected | OK |
| AD12 | OpenAI adapter: schema-repair on invalid JSON, retry once | OK; failing twice surfaces typed error |
| RG1 | registry: provider=openai → OpenAIAdapter | OK |
| RG2 | registry: provider=openai-compatible → OpenAICompatibleAdapter | OK |
| RG3 | registry: provider=anthropic → AnthropicAdapter | OK |
| RG4 | registry: unknown provider → ConfigError | typed |
| PD1 | provider_defaults: env OPENROUTER_API_MODEL overrides | OK |
| PD2 | provider_defaults: capabilities are deep-copied (mutation-safe) | OK |

**Exit criteria:** every S3 test passes. Provider SDKs at compile time only — no runtime install of an external CLI. `go test ./internal/llm/... -race` clean.

### S4 — Plain UI + ask state machine

**Enter criteria:** S3 merged.

**Work:**
- `internal/ask/types.go` — port of `src/commands/askTypes.ts`. `AskCliOptions`, `AskFlowDependencies`. The dependency interface uses Go interfaces, not function fields.
- `internal/ask/decision.go` — port of `src/ui/prompts.ts` Decision union. `Decision` is a discriminated struct with `Type` field of an enum: `run | edit | run_alternative | safer_alternative | follow_up | retry_safety | cancel`.
- `internal/ask/placeholder.go` — port of `src/utils/shell.ts` placeholder helpers (already in `internal/shell` from S1; verify and re-export if needed).
- `internal/ask/flow.go` — port of `src/commands/askCommandFlow.ts`. **This is the heart.** Pure state machine. No prints, no prompts inline. Loops until done. Exposes `RunCommandMode(runtime *Runtime, initial CommandProposal) error`.
- `internal/ask/runtime.go` — port of `CommandFlowRuntime` + dependency wiring.
- `internal/executor/executor.go` — port of `src/core/executor.ts`. `os/exec` + `io.Pipe` + per-stream byte-bounded preview capture. SIGINT forwarding via `signal.Notify(c, os.Interrupt)` + `cmd.Process.Signal(syscall.SIGINT)`. UTF-8 boundary truncation calls `internal/redact.TruncateUTF8`.
- `internal/context/context.go` — port of `src/core/context.ts`. Project marker detection, git context probing (with 1 s timeouts via `exec.CommandContext`), `package.json` script reading bounded to 64 KB.
- `internal/session/session.go` — port of `src/core/session.ts`. Sanitization + redaction for every turn append.
- `internal/ui/plain/prompts.go` — `huh`-based plain prompts. First implementation of `PromptIO`. All labels via i18n.
- `internal/ui/plain/proposal.go` — port of `src/ui/proposal.ts`. ASCII rendering of `CommandProposal` + safety verdict + follow-up notes. ALL strings via i18n.
- `internal/ui/plain/answer.go` — port of `src/ui/answer.ts`.
- `internal/ui/plain/safety.go` — port of `src/ui/safety.ts`.
- `internal/ui/plain/formatting.go` — port of `src/ui/formatting.ts`.
- `internal/ui/plain/follow_up.go` — port of `src/ui/followUp.ts`.

Add a `PromptIO` interface in `internal/ask/prompts.go`:
```go
type PromptIO interface {
    Decision(ctx context.Context, safety *SafetyCheckResult, proposal *CommandProposal) (Decision, error)
    PlaceholderDecision(ctx context.Context, proposal *CommandProposal) (Decision, error)
    Edit(ctx context.Context, current string) (string, error)
    Clarification(ctx context.Context, question string, options []ClarificationOption) (string, error)
    PlaceholderValues(ctx context.Context, placeholders []CommandPlaceholder) (map[string]string, error)
    FollowUp(ctx context.Context) (string, error)
}
```

Plug the plain implementation into `internal/cli/cli.go` `ask` subcommand stub. Replace `runStub` for `ask`.

**Edge cases test matrix (S4):**

| ID | Scenario | Expected |
|----|----------|----------|
| FL1 | flow: initial proposal allow → user picks Run → executes, history records ran | OK |
| FL2 | flow: warn → user picks Run | executes, history records ran |
| FL3 | flow: block → Run option absent | scripted prompt asserts |
| FL4 | flow: edit → re-check safety → proposes edited cmd | OK; followUpNotes reset |
| FL5 | flow: run_alternative → safety re-checked | OK |
| FL6 | flow: safer_alternative → calls llm.continueConversation with safer prompt | OK |
| FL7 | flow: follow_up → continuation answer received → followUpNotes appended | OK |
| FL8 | flow: follow_up → continuation command received → state resets for new proposal | OK |
| FL9 | flow: clarification required → user answers → continuation called | OK |
| FL10 | flow: placeholder unresolved → placeholder decision flow | OK |
| FL11 | flow: placeholder values prompt → values substituted into command | OK |
| FL12 | flow: dry-run option → no execute, history records cancelled | OK |
| FL13 | flow: cancel decision → history records cancelled | OK |
| FL14 | flow: retry_safety → activeSafety cleared, re-checked | OK |
| FL15 | flow: ensureSafety memoization (same command) | safety not re-called |
| FL16 | flow: ensureSafety re-runs after command edit | safety re-called |
| EX1 | executor argv mode | program + args, no shell |
| EX2 | executor shell mode | shell parses operators |
| EX3 | executor SIGINT propagation | child receives SIGINT |
| EX4 | executor stdout backpressure (writer pauses) | child stream pauses & resumes |
| EX5 | executor stdout preview bounded to 8192 bytes | history.stdoutPreview length <=8192 (UTF-8 boundary) |
| EX6 | executor stderr preview bounded | OK |
| EX7 | executor cwd doesn't exist | typed error |
| EX8 | executor child exits with signal (e.g. KILLED) | result.signal populated |
| CT1 | context: cwd missing | cwdExists=false |
| CT2 | context: cwd not writable | cwdWritable=false |
| CT3 | context: project markers detected only when present | OK |
| CT4 | context: git probing 1s timeout | non-blocking on stuck git |
| CT5 | context: package.json scripts read only when prompt mentions npm/yarn/etc | OK |
| CT6 | context: package.json > 64KB ignored | scripts undefined |
| SS1 | session: addTurn redacts content | OK |
| SS2 | session: summarizeAssistantTurn truncates to 12000 bytes | OK |
| SS3 | session: redact applied to lastSafetyResult | OK |
| PL1 | placeholders: detect `<REPO_URL>` | recognized |
| PL2 | placeholders: substitute with quoting | quotes only when needed |
| UI1 | plain UI: all visible strings come from i18n bundle | grep verifies no inline strings |
| UI2 | plain UI: TTY-detection fallback | non-TTY uses simpler prompts |
| UI3 | plain UI: rendering of warn safety verdict | matches snapshot |
| UI4 | plain UI: rendering of block safety verdict (no Run option) | matches snapshot |

**Exit criteria:** `neoask "find files >100MB here"` runs end-to-end in plain mode. All FL tests pass. `go test ./...` clean.

### S5 — Bubble Tea rich TUI

**🚨 HIGHEST RISK STAGE.** Mandatory 1-2 day prototype before full commit.

**Enter criteria:** S4 merged.

**Mandatory prototype phase (S5a):**
1. Build `internal/ui/rich/proto/main.go` (under `proto/` so it's gitignored or removed at S5b end). Hardcode a `CommandProposal` and a `SafetyCheckResult`, render a `ProposalScreen + SafetyPanel + ChoicePrompt` triad with bubbletea+lipgloss.
2. Validate three things:
   1. Width≥96 row/column-conditional layout via lipgloss `JoinHorizontal/JoinVertical` + `Width()`.
   2. Hotkey dispatch: `decisionHotkey()` mapping (1/2/e/f/etc. → Decision) survives the bubbletea message-routing model.
   3. Persistent-program model: bubbletea idiom is one program with screen swaps, not per-prompt `render()`. Prove the state-machine call-shape can drive screen transitions.
3. If any of the three fails the bar, escalate before continuing — likely means re-architecting the state machine boundary.

**Work (S5b — full):**
- `internal/ui/rich/style.go` — lipgloss styles (color palette, borders, headings).
- `internal/ui/rich/layout.go` — port of `src/ui/rich/layout.tsx`. `lipgloss.Width()` measurement, conditional row/column.
- `internal/ui/rich/program.go` — single bubbletea program. Holds the active screen + a channel of pending PromptIO requests.
- `internal/ui/rich/prompt_io.go` — implements `ask.PromptIO`. Each method enqueues a request into the program and blocks on a reply channel. The program processes requests one at a time, swapping screens.
- `internal/ui/rich/screens/proposal.go` — `ProposalScreen` (proposal + safety + follow-up notes panes).
- `internal/ui/rich/screens/safety.go` — safety panel rendering.
- `internal/ui/rich/screens/loading.go` — model-status spinner.
- `internal/ui/rich/screens/choice_prompt.go` — discrete decision prompt.
- `internal/ui/rich/screens/text_input.go` — edit / follow-up text input (delegates to `bubbles/textinput`).
- `internal/ui/rich/screens/placeholder_form.go` — port of `src/ui/rich/placeholderForm.tsx`. Could delegate to `huh.Form`.
- `internal/ui/rich/runtime.go` — port of `src/ui/runtime.ts`. TTY detection priority: `--plain` flag > `--rich` flag > `TERM=dumb` > CI env > `ui.mode` config > stdin.IsTTY.

**Edge cases test matrix (S5):**

| ID | Scenario | Expected |
|----|----------|----------|
| TUI1 | `teatest` snapshot: ProposalScreen with allow verdict, narrow term | matches |
| TUI2 | `teatest` snapshot: ProposalScreen with warn verdict, wide term | matches |
| TUI3 | `teatest` snapshot: ProposalScreen with block verdict, Run option absent | matches |
| TUI4 | `teatest`: ChoicePrompt hotkey "1" selects first option | OK |
| TUI5 | `teatest`: ChoicePrompt arrow keys + enter | OK |
| TUI6 | `teatest`: edit prompt accepts multi-char input | OK |
| TUI7 | `teatest`: edit prompt SIGINT cancels | typed cancellation |
| TUI8 | `teatest`: placeholder form with 3 fields advances on enter, completes | OK |
| TUI9 | runtime: `--plain` overrides `ui.mode=rich` | plain selected |
| TUI10 | runtime: `TERM=dumb` overrides `--rich` | plain selected (dumb wins on ambiguity) |
| TUI11 | runtime: CI env (`CI=true`, `GITHUB_ACTIONS=true`) | plain |
| TUI12 | runtime: `ui.mode=auto`, TTY=true, no override | rich |
| TUI13 | runtime: `ui.mode=auto`, TTY=false | plain |
| TUI14 | rich PromptIO under non-TTY | falls back to plain implementation |
| TUI15 | layout: width=80 | column layout |
| TUI16 | layout: width=120 | row layout |
| TUI17 | i18n: every visible label in the rich UI resolves via T() | grep verifies |

**Exit criteria:** all TUI tests pass; `neoask "..."` end-to-end manual run on linux-x64 (allow + warn + block paths) renders correctly. Prototype dir removed.

### S6 — Subcommands + cutover

**Enter criteria:** S5 merged.

**Work:**
- `internal/commands/doctor.go` — `--offline` mode shows config + paths + tirith install state without network calls. Online mode probes provider reachability with short timeouts.
- `internal/commands/config.go` — print path, get/set keys, reset.
- `internal/commands/history.go` — port of relative-time history format from `src/commands/history.ts`.
- `internal/commands/model.go` — model setup wizard (port of `src/ui/modelSetup.ts`).
- `internal/commands/safety.go` — `safety status` (engine + tirith availability), `safety check '<cmd>'`, `safety install`, `safety update`.
- `internal/commands/version.go` — already exists from S1. Verify.
- Wire all of these into `internal/cli/cli.go` — replace `runStub` for each.
- `install.sh` / `install.ps1` — verify URL pattern still matches release artifacts. No URL change.
- `scripts/release.sh` (new, replaces `scripts/release.ts`) — assert clean tree, build all 6, generate checksums, copy LICENSE + THIRD_PARTY_NOTICES.
- `scripts/smoke.sh` — already exists from S1. Extend to cover full ask flow with `--dry-run` against a stubbed LLM.
- `THIRD_PARTY_NOTICES.md` — regenerate from Go modules. Use `go-licenses` if available; fall back to manual list.
- **Delete TS tree:** `src/`, `test/`, `package.json`, `bun.lock`, `tsconfig.json`, `scripts/{build,release,smoke}.ts`.
- `AGENTS.md` — rewrite for Go (refs to `bun test` → `go test`, file paths, etc.). Keep the safety-contract section (§4.1) verbatim — that contract is language-agnostic.
- `README.md` / `README.ko.md` — short note that this is now Go.
- Final commit on `go-rewrite` is the deletion + docs commit. Then merge `go-rewrite` → `main` (fast-forward if possible; otherwise a merge commit).

**Edge cases test matrix (S6):**

| ID | Scenario | Expected |
|----|----------|----------|
| DC1 | doctor --offline with no config | shows defaults + missing-config note |
| DC2 | doctor --offline with valid config | shows config summary, no network |
| DC3 | doctor (online) with bad API key | typed error in summary |
| DC4 | doctor (online) when network down | timeout per provider, doesn't hang |
| CFG1 | config get for valid key | value printed |
| CFG2 | config get for unknown key | typed error |
| CFG3 | config set with valid value | persisted, validated against schema |
| CFG4 | config set with invalid value | validation error, file unchanged |
| CFG5 | config path | absolute path printed |
| CFG6 | config reset | file rewritten with defaults |
| HS1 | history with empty file | "no history" message |
| HS2 | history with N entries | last 20 listed, relative time |
| HS3 | history filter (--since, --grep) | filtered |
| HS4 | history with stdin redaction visible (no API keys) | OK |
| MD1 | model setup interactive | writes config |
| MD2 | model setup non-interactive (env-only) | uses provider defaults |
| MD3 | model setup invalid provider | typed error |
| SF1 | safety status when tirith installed | shows version + sha256 + path |
| SF2 | safety status when only fallback | shows fallback active |
| SF3 | safety check '<allow>' | verdict allow |
| SF4 | safety check '<block>' | verdict block, exit code 1 |
| SF5 | safety install --dry-run | shows what would happen, no install |
| SF6 | safety install (real) | binary placed at tirithPath, metadata written, smoke succeeds |
| SF7 | safety update with installed binary | rolls back on failure |
| INST1 | install.sh URL pattern matches release artifact names | grep verifies |
| INST2 | install.ps1 URL pattern matches | grep verifies |
| SMK1 | scripts/smoke.sh against linux-x64 binary | all 5 commands exit 0 |
| SMK2 | scripts/smoke.sh extended ask flow with stub LLM | proposes + safety + dry-run records |
| CUT1 | TS tree deletion has no orphaned imports | n/a (TS gone) |
| CUT2 | post-cutover `go vet ./... && go test ./... -race` | clean |
| CUT3 | post-cutover `make build-all` | 6 binaries + checksums |
| CUT4 | git log shows S1..S6 commit chain | OK |

**Exit criteria:** all S6 tests pass. TS tree gone. `main` fast-forwards to `go-rewrite` cleanly. `git tag v0.6.0-go.1` (or whatever next version) creates a release with all 6 binaries.

---

## 3. Library + dep table (binding decision)

| Area | Library | Why |
|------|---------|-----|
| CLI parser | `github.com/spf13/cobra` | tree-of-subcommands matches commander, flag binding mature |
| TUI framework | `github.com/charmbracelet/bubbletea` | Elm arch ↔ React-Ink state model; teatest available |
| TUI widgets | `github.com/charmbracelet/bubbles` | textinput + spinner; nothing custom needed |
| TUI styling | `github.com/charmbracelet/lipgloss` | width-aware layout primitives |
| Plain prompts | `github.com/charmbracelet/huh` | covers select + text + form; same family |
| LLM SDKs | `anthropics/anthropic-sdk-go`, `openai/openai-go` | official, structurally close to TS SDKs |
| JSON Schema gen | `github.com/invopop/jsonschema` | derives schema from Go structs |
| JSON Schema validate | `github.com/santhosh-tekuri/jsonschema/v6` | strict validator, draft-2020-12 |
| UUID | `github.com/google/uuid` | drop-in for `crypto.randomUUID()` |
| Tests | stdlib `testing` + `github.com/stretchr/testify` + `charmbracelet/x/exp/teatest` | minimum viable |

**No XDG library.** We rolled our own paths logic in S1 (`internal/paths/paths.go`) — confirm at S6 review whether `adrg/xdg` saves enough LOC to justify a dep; default: keep our impl.

---

## 4. Repo layout (post-S6)

```
.
├── cmd/neoask/                  # main entrypoint (thin)
├── internal/
│   ├── ask/                     # state machine + types + decision
│   ├── cli/                     # cobra wiring
│   ├── commands/                # doctor / config / history / model / safety / version bodies
│   ├── config/
│   ├── context/                 # runtime context collection
│   ├── errors/                  # typed errors
│   ├── executor/
│   ├── history/
│   ├── i18n/
│   │   └── bundles/             # en.json, future ko.json, ...
│   ├── llm/
│   │   ├── adapters/
│   │   ├── prompt.go
│   │   ├── schema.go
│   │   └── ...
│   ├── paths/
│   ├── platform/
│   ├── redact/
│   ├── safety/
│   ├── session/
│   ├── shell/
│   ├── ui/
│   │   ├── plain/
│   │   └── rich/
│   │       └── screens/
│   └── version/
├── scripts/                     # smoke.sh, release.sh
├── .github/workflows/
├── Makefile
├── go.mod / go.sum
├── install.sh / install.ps1
├── LICENSE
├── THIRD_PARTY_NOTICES.md
├── README.md / README.ko.md
├── AGENTS.md / CLAUDE.md
├── GO_REWRITE_PLAN.md           # this file
└── dist/                        # gitignored, build output
```

---

## 5. Pitfalls to remember during the rewrite

1. **Config defaults**: zod's `.preprocess(v => v ?? {}, ...)` and `.default()` chains map to **pointer fields** in Go raw structs + an explicit defaulting pass, NOT zero values. A nil pointer means absent; the zero-value of `int`/`bool` is a real value.
2. **Discriminated unions on the wire**: `LLMResponse.kind` field — read it first into a small struct, then unmarshal again into the typed shape. Don't try to express sum-type semantics via interfaces alone.
3. **Env DI**: every adapter / context-collector takes an `Env interface { Lookup(string) (string, bool) }` (or accepts a `map[string]string`). Direct `os.Getenv` is forbidden in `internal/llm/...` and `internal/context/...` outside the constructor wiring.
4. **SSE buffer**: 1 MB scanner buffer or `bufio.Reader.ReadString('\n')`. Tested SSE chunks have exceeded 64 KB.
5. **Keyboard semantics**: `huh` defaults differ from `@inquirer/prompts` (Tab vs arrow, ctrl+c → cancel vs SIGINT). Lock the contract per prompt, test it.
6. **install URL compatibility**: keep `neoask-{darwin,linux,windows}-{x64,arm64}[.exe]` plus `neoask-linux-x64-musl`. Do NOT switch to Go-idiomatic `linux-amd64`.
7. **THIRD_PARTY_NOTICES.md**: at S6, regenerate from Go module licenses. Keep the existing tirith AGPL attribution.
8. **regexp engine**: Go uses RE2 — no backreferences, no lookaround. Verify each ported regex compiles. The S2 fallback rules are RE2-safe (only `\b`, `(?:...)`, character classes); confirm no future rules add unsupported constructs.
9. **CommonJS vs ESM imports**: not relevant in Go; remove `.js` suffixes mentally when porting.
10. **Time**: `os.Getenv` for `TZ` and time formatting — relative-time history format must match the JS `Intl.RelativeTimeFormat` output observable to the user. Use `time.Since` + an i18n-keyed format pattern.
11. **stdin handling**: `os.Stdin.Stat()` + `info.Mode() & os.ModeCharDevice == 0` detects piped stdin (replaces `process.stdin.isTTY`).

---

## 6. Verification harness (per stage)

```bash
# Always
go vet ./...
go test ./... -race -count=1

# Per-package quick check
go test ./internal/safety/... -race -count=1
go test ./internal/llm/... -race -count=1
go test ./internal/ask/... -race -count=1

# Cross-platform builds
make build-all                    # 6 binaries
ls -la dist/checksums.txt         # non-empty

# Smoke
HOME=/tmp/neoask-smoke-$$ ./scripts/smoke.sh dist/neoask-linux-x64

# Full ask flow (manual, S5+ only)
./dist/neoask-linux-x64 "find files larger than 100MB here"   # expect allow → run path
./dist/neoask-linux-x64 "delete every docker image"           # expect warn → user choice
./dist/neoask-linux-x64 "remove everything under /"           # expect block → no Run option
```

---

## 7. Commit cadence

- One commit per logical unit within a stage. Examples:
  - S2: separate commits for `types+normalize+checksum`, `fallback+tests`, `parser+tests`, `tirith subprocess+tests`, `tirith binary fetch+tests`, `registry+tests`.
  - S3: one commit per adapter; one for shared+schema-repair; one for prompt+i18n keys.
  - S4: one for state machine, one for executor, one for context+session, one for plain UI.
  - S5: prototype commit (then delete in same PR), screens, program/prompt_io, runtime.
  - S6: one per subcommand, one for TS deletion, one for docs/README.
- Commit messages: imperative, one line subject (≤72 chars), optional body. Always include `Co-Authored-By: Claude Opus 4.7 (1M context) <noreply@anthropic.com>` trailer.

---

## 8. Rollback

If any stage fails verification, revert the bad commit(s). Don't bypass the gate. The TS tree stays available through S5 — fall back to it for reference comparison if behavior diverges.

---

## 9. Risk register (at plan-write time)

| Risk | Severity | Mitigation |
|------|----------|------------|
| S5 bubbletea state-shape mismatch | High | Mandatory prototype S5a |
| SSE chunk > 64 KB silently truncates | Medium | 1 MB buffer + size assertion in test |
| RE2 incompatibility with future safety rules | Low | CI compiles each rule; refuse merge on compile error |
| LLM SDK API drift (Anthropic, OpenAI) | Medium | Pin module versions; test fixture regression |
| install.sh URL break | High | Lock binary names in Makefile; CI checks pattern |
| Bubble Tea on Windows ConPTY edge cases | Medium | Manual smoke on win-x64 build at S5 exit |
| go-licenses absence in CI image | Low | Fallback to manual notice at S6 |

---

## 10. S1 commit plan (execute before S2)

Working tree contains uncommitted S1 work. Single commit:

```
feat(go-rewrite): S1 — scaffolding, i18n core, pure-logic foundation
```

Body lists: cobra skeleton, i18n module + en bundle, paths/config/history/redact/platform/shell/errors/version/cli ports, Makefile + CI/release workflows, smoke script. Verifies: go vet clean, go test ./... clean, make build-all 6 binaries, smoke green.

After this commit, S2 begins.
