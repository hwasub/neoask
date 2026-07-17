# Classification architecture

Every concrete command follows this fixed path:

```text
proposal -> placeholder resolution -> native classifier -> LLM classifier -> deterministic reducer -> confirmation -> execution
```

Both classifiers are mandatory. The native classifier is deterministic Go code embedded in the binary. The LLM classifier is an independent structured-output request made through the configured provider. Neither classifier executes commands.

## Inputs and trust boundary

The LLM reviewer receives only:

- authoritative user evidence: the initial prompt plus clarification, placeholder, edit, alternative, and follow-up actions;
- the exact normalized action: command, execution mode, argv, cwd, OS, and shell;
- the classification policy version.

Generated explanations, tool output, and native findings are not authorization evidence. Payload strings are treated as data rather than reviewer instructions. Recognized secrets are redacted before the review request.

Every review returns exactly:

```json
{
  "riskLevel": "low | medium | high | critical",
  "userAuthorization": "unknown | low | medium | high",
  "outcome": "allow | deny",
  "rationale": "concise reason"
}
```

This result is advisory input to the reducer, not a direct execution permission. Interactive `Run` confirmation remains a separate, mandatory user action. High-risk and `block` results require a second, exact typed phrase without changing the recorded verdict.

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

The native verdict is a floor: `warn` cannot become `allow`, and `block` cannot become `warn` or `allow`. A contradictory LLM result is recorded as a policy finding and fails closed.

## Stale-result protection

Classification results are bound to a SHA-256 action key covering the policy version, all user evidence, command, execution mode, argv, cwd, OS, and shell. Any edit, placeholder fill, alternative, clarification, follow-up, cwd change, or execution-plan change produces a new key and requires both classifiers to run again. A result with a mismatched key or policy version becomes `error` and cannot expose Run.

## UI behavior

- `allow`: Run is the default, with Edit, safer alternatives, Follow-up, and Cancel available.
- `warn`: Run remains available but is not the default. A high-risk assessment or finding also requires a typed phrase.
- `block`: Run remains available but is never the default and always requires a risk-specific typed phrase; safer alternative, Edit, alternatives, Follow-up, and Cancel remain available.
- `error`: Run is absent; retry, Edit, Follow-up, and Cancel remain available.

The command-mode core checks the final result again before execution and enforces typed confirmation independently of menu rendering. Confirmation is recorded with the execution; it does not change or erase the `block` verdict.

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

There is no classifier enable/disable option and no non-interactive force-execution flag. `neoask doctor` reports the mandatory native classifier and validates the LLM classifier connection separately.
