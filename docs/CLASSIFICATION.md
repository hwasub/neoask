# Classification architecture

Every concrete command follows this fixed path:

```text
optional context request -> proposal -> placeholder resolution -> native classifier -> LLM classifier -> deterministic reducer -> confirmation -> execution
```

Both classifiers are mandatory. The native classifier is deterministic Go code embedded in the binary. The LLM classifier is an independent structured-output request made through the configured provider. Neither classifier executes commands.

The native classifier parses the command as shell syntax and checks every nested command: pipelines, subshells, command substitutions, `eval` and `sh -c` strings, and programs started through wrappers such as `sudo`, `timeout`, `xargs` and `find -exec`. It also recognizes common destructive `cmd.exe` and PowerShell commands. Text that cannot be parsed is split into words and checked with the same rules.

## Inputs and trust boundary

The LLM reviewer receives only:

- authoritative user evidence: the initial prompt plus clarification, placeholder, edit, alternative, and follow-up actions;
- the exact normalized action: command, execution mode, argv, cwd, OS, and shell;
- the classification policy version.

The proposal model returns only the command text; neoask derives the execution mode and argv itself. Generated explanations, context-probe output, other tool output, and native findings are not authorization evidence. Payload strings are treated as data rather than reviewer instructions. Suspected secrets are always redacted from the review request.

Every review returns exactly:

```json
{
  "riskLevel": "low | medium | high | critical",
  "userAuthorization": "unknown | low | medium | high",
  "outcome": "allow | deny",
  "rationale": "concise reason"
}
```

This result is advisory input to the reducer, not a direct execution permission. Interactive `Run` confirmation remains a separate, mandatory user action. High-risk and `block` results require a randomized numeric challenge without changing the recorded verdict. A high-risk action with high authorization may receive `outcome=allow`; deterministic policy still reduces it to `warn` and requires the stronger confirmation.

## Automatic context requests

`context_request` is a third structured response kind alongside `command` and `answer`. It contains one command, a matching argv plan, and a reason. neoask may execute it without a Run prompt only when all of these hold:

- `context.enabled` is true, stdin/stdout/stderr are terminals, `TERM` is not `dumb`, and dry-run is off;
- `CI` and `GITHUB_ACTIONS` are both empty or `false` (case-insensitive);
- the command is one placeholder-free argv action and its declared argv exactly matches parsed execution;
- the program and its options are on the built-in read-only list (`internal/safety/readonly.go`), which leaves out interpreters, network clients and options that write files or start other programs, and rejects paths that usually hold credentials;
- native classification is `allow`;
- the LLM assessment is low-risk with `outcome=allow`;
- the deterministic combined verdict is `allow`;
- the request is not repeated and no more than three probes have been requested.

The request budget spans follow-ups, and denied requests count toward it. The model receives the remaining budget before every proposal. When inspections are unavailable, neoask returns one denial and stops if the model asks again on the same turn.

Each probe has a five-second timeout and 8 KB stdout/stderr previews. It does not inherit terminal stdin and does not stream output. Warning, blocked, error, shell-mode, repeated, or unavailable probes are returned to the proposal model as denied observations rather than executed. Probe output is never added to reviewer authorization evidence. History rows use `purpose: "context_probe"` and persist only redacted previews.

## Secret disclosure boundary

Every proposal and continuation payload is scanned locally for known credential patterns, sensitive environment values, and high-entropy candidates. The default payload contains fingerprinted redaction markers. A user may select individual findings to disclose once to the configured provider/model, followed by a randomized numeric confirmation. Approval is scoped to that one provider request; retries within the request reuse it, while later requests require approval again. Classifier requests, debug output, stderr, and persisted history never receive the raw approved value.

## Reducer policy

The reducer is deterministic and fail-closed:

| Native | LLM assessment | Final |
|---|---|---|
| block | any result or LLM error | block |
| error | any | error |
| allow/warn | LLM error or invalid output | error |
| allow/warn | outcome=deny | block |
| allow/warn | critical | block |
| allow/warn | high + authorization unknown/low | block |
| allow/warn | high + authorization medium/high | warn |
| allow/warn | medium | warn |
| allow | low + outcome=allow | allow |
| warn | low + outcome=allow | warn |

The native verdict is a floor: `warn` cannot become `allow`, and `block` cannot become `warn` or `allow`. Invalid reviewer fields fail closed to `error` with an `invalid_assessment` policy finding. Policy contradictions that remain structurally valid (for example `critical` with `outcome=allow`, or `high` with weak authorization) are recorded as policy findings and reduce to `block`.

## Stale-result protection

Classification results are bound to a SHA-256 action key covering the policy version (`v1`), all user evidence, and the exact action fields (`command`, `executionMode`, `program`, `args`, `cwd`, `os`, `shell`). Any edit, placeholder fill, alternative, clarification, follow-up, cwd change, or execution-plan change produces a new key and requires both classifiers to run again. A result with a mismatched key or policy version becomes `error` and cannot expose Run.

When a provider streams its response, both classifiers start as soon as the command text is complete, while the rest of the proposal is still arriving. That early result is used at most once, and only if its action key equals the key of the validated final proposal. Otherwise it is cancelled and the command is classified normally. Commands with unfilled placeholders and clarification questions are not classified early.

## UI behavior

- `allow`: Run is the default. Edit, Ask for safer alternative, Follow-up, Cancel, and any proposal alternatives remain available.
- `warn`: Run remains available but is not the default (Ask for safer alternative is). A high-risk or critical LLM assessment, or a high/critical native finding, also requires the numeric challenge before execution.
- `block`: Run remains available but is never the default and always requires the numeric challenge; Ask for safer alternative is the default. Edit, Follow-up, Cancel, and any proposal alternatives remain available.
- `error`: Run is absent; Retry safety check is the default. Edit, Follow-up, and Cancel remain available.

Alternative choices keep the normal actions and defaults, with Back added. Copy is available only for eligible single-line allow commands in an interactive terminal. It returns to the decision menu without authorizing or executing anything.

The command-mode core checks the final result again before execution and enforces numeric confirmation independently of menu rendering. Three unique two-digit numbers are shown; approval requires typing the displayed target or clicking the exact matching number in rich mode. Confirmation method is recorded, but challenge numbers are not. Confirmation does not change or erase the `block` verdict.

## Configuration

The LLM classifier inherits the proposal provider, endpoint, API-key source, capabilities, model, and timeout by default. Only its model and timeout can be overridden:

```json
{
  "llm": {
    "provider": "openai-compatible",
    "model": "generator-model",
    "apiKeyEnv": "LLM_API_KEY",
    "baseUrl": "https://llm.example/v1",
    "timeoutMs": 30000
  },
  "classifier": {
    "model": "reviewer-model",
    "timeoutMs": 45000
  }
}
```

There is no classifier enable/disable option and no non-interactive force-execution flag. Set the overrides in the config file or with `neoask config set classifier.model` and `classifier.timeoutMs`. Changing `llm.provider` clears `classifier.model`, because model names belong to one provider. `neoask doctor` reports the mandatory native classifier and validates the proposal and LLM classifier connections separately (`--offline` skips connectivity probes).
