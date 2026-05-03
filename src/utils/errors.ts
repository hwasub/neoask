export interface ErrorDetails {
  cause?: unknown;
  provider?: string;
  model?: string;
}

abstract class NeoaskError extends Error {
  readonly provider?: string;
  readonly model?: string;

  protected constructor(name: string, message: string, details: ErrorDetails = {}) {
    super(message, details.cause === undefined ? undefined : { cause: details.cause });
    this.name = name;
    if (details.provider !== undefined) this.provider = details.provider;
    if (details.model !== undefined) this.model = details.model;
  }
}

export class ConfigError extends NeoaskError {
  constructor(message: string, details: ErrorDetails = {}) {
    super("ConfigError", message, details);
  }
}

export class LLMError extends NeoaskError {
  constructor(message: string, details: ErrorDetails = {}) {
    super("LLMError", message, details);
  }
}

export class SchemaValidationError extends NeoaskError {
  constructor(message: string, details: ErrorDetails = {}) {
    super("SchemaValidationError", message, details);
  }
}

export class SafetyError extends NeoaskError {
  constructor(message: string, details: ErrorDetails = {}) {
    super("SafetyError", message, details);
  }
}

export class ExecutionError extends NeoaskError {
  constructor(message: string, details: ErrorDetails = {}) {
    super("ExecutionError", message, details);
  }
}

export class UserCancelledError extends NeoaskError {
  constructor(message = "User cancelled the operation.", details: ErrorDetails = {}) {
    super("UserCancelledError", message, details);
  }
}

export function formatUserFacingError(error: unknown): string {
  if (error instanceof NeoaskError) {
    const lines = [error.message];
    if (error.provider !== undefined) lines.push("", `Provider: ${error.provider}`);
    if (error.model !== undefined) lines.push(`Model: ${error.model}`);
    const nextStep = nextStepForError(error);
    if (nextStep !== null && !hasActionableStep(error.message)) lines.push("", nextStep);
    return lines.join("\n");
  }

  if (error instanceof Error) {
    return error.message;
  }

  return String(error);
}

function nextStepForError(error: NeoaskError): string | null {
  if (error instanceof ConfigError || error instanceof LLMError) return "Run `neoask model` to configure a provider.";
  if (error instanceof SchemaValidationError) return "Run `neoask --verbose` to inspect the provider response, or `neoask model` to reconfigure.";
  if (error instanceof SafetyError) return "Run `neoask safety status` and `neoask safety install` to repair tirith.";
  if (error instanceof ExecutionError) return "Inspect the command output above and adjust the proposal with `Edit command`.";
  if (error instanceof UserCancelledError) return null;
  return null;
}

function hasActionableStep(message: string): boolean {
  return /\b(?:Run|Inspect)\s+`?neoask\b|Inspect the command output/i.test(message);
}
