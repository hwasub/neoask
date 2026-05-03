import type { SafetyCheckResult, SafetyEngine, SafetyFinding, SafetySeverity } from "./types.js";
import { normalizeCommandForFallback } from "./normalize.js";

export interface FallbackRule {
  ruleId: string;
  severity: SafetySeverity;
  pattern: string;
  flags?: string;
  title: string;
  message: string;
}

export const BLOCK_RULES: FallbackRule[] = [
  {
    ruleId: "rm_rf_root",
    severity: "critical",
    pattern: "^(?:sudo\\s+)?rm\\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\\s+/\\s*$",
    title: "Recursive root deletion",
    message: "Deletes the root filesystem recursively."
  },
  {
    ruleId: "mkfs_any",
    severity: "critical",
    pattern: "^(?:sudo\\s+)?mkfs(?:\\.[a-zA-Z0-9]+)?\\b",
    title: "Filesystem formatting",
    message: "Formats a filesystem or block device."
  },
  {
    ruleId: "dd_to_device",
    severity: "critical",
    pattern: "\\bdd\\s+(?:[^\\s]+\\s+)*of=/dev/",
    title: "Raw write to device",
    message: "Writes raw bytes directly to a device."
  },
  {
    ruleId: "fork_bomb",
    severity: "critical",
    pattern: ":\\(\\)\\s*\\{\\s*:\\s*\\|\\s*:\\s*&\\s*\\}\\s*;\\s*:",
    title: "Fork bomb",
    message: "Creates an endlessly self-replicating process."
  },
  {
    ruleId: "chmod_777_root",
    severity: "critical",
    pattern: "^(?:sudo\\s+)?chmod\\s+-[a-zA-Z]*R[a-zA-Z]*\\s+777\\s+/\\s*$",
    title: "World-writable root",
    message: "Makes the root filesystem world-writable recursively."
  },
  {
    ruleId: "chown_recursive_root",
    severity: "critical",
    pattern: "^(?:sudo\\s+)?chown\\s+-[a-zA-Z]*R[a-zA-Z]*\\s+[^\\s]+\\s+/\\s*$",
    title: "Recursive root ownership change",
    message: "Changes ownership of the root filesystem recursively."
  },
  {
    ruleId: "powershell_encoded_command",
    severity: "critical",
    pattern: "\\bpowershell(?:\\.exe)?\\b[^|;]*\\s-(?:e|en|enc|encod|encoded|encodedcommand)\\b",
    flags: "i",
    title: "PowerShell encoded command",
    message: "Runs an encoded PowerShell payload."
  },
  {
    ruleId: "base64_pipe_to_shell",
    severity: "critical",
    pattern: "\\bbase64\\s+(?:--decode|-d|-D)\\b[^|]*\\|\\s*(?:sh|bash|zsh|fish)\\b",
    title: "Decoded payload piped to shell",
    message: "Decodes base64 content and pipes it directly to a shell."
  },
  {
    ruleId: "curl_pipe_to_shell",
    severity: "critical",
    pattern: "\\bcurl\\s+[^|]*\\|\\s*(?:sudo\\s+)?(?:sh|bash|zsh|fish)\\b",
    title: "Download piped to shell",
    message: "Downloads remote content and pipes it directly to a shell."
  },
  {
    ruleId: "wget_pipe_to_shell",
    severity: "critical",
    pattern: "\\bwget\\s+[^|]*\\|\\s*(?:sudo\\s+)?(?:sh|bash|zsh|fish)\\b",
    title: "Download piped to shell",
    message: "Downloads remote content and pipes it directly to a shell."
  }
];

export const WARN_RULES: FallbackRule[] = [
  {
    ruleId: "rm_rf_path",
    severity: "high",
    pattern: "^(?:sudo\\s+)?rm\\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*\\s+\\S+",
    title: "Recursive force deletion",
    message: "Deletes a path recursively and forcibly."
  },
  {
    ruleId: "git_reset_hard",
    severity: "medium",
    pattern: "\\bgit\\s+reset\\s+--hard\\b",
    title: "Git hard reset",
    message: "May discard local Git changes."
  },
  {
    ruleId: "git_clean_fd",
    severity: "medium",
    pattern: "\\bgit\\s+clean\\s+-[a-zA-Z]*f[a-zA-Z]*d[a-zA-Z]*\\b",
    title: "Git clean files and directories",
    message: "Removes untracked files and directories."
  },
  {
    ruleId: "docker_system_prune",
    severity: "medium",
    pattern: "\\bdocker\\s+system\\s+prune\\b",
    title: "Docker system prune",
    message: "Removes unused Docker data."
  },
  {
    ruleId: "kubectl_delete",
    severity: "medium",
    pattern: "\\bkubectl\\s+delete\\b",
    title: "Kubernetes delete",
    message: "Deletes Kubernetes resources."
  },
  {
    ruleId: "terraform_destroy",
    severity: "medium",
    pattern: "\\bterraform\\s+destroy\\b",
    title: "Terraform destroy",
    message: "Destroys managed infrastructure."
  },
  {
    ruleId: "sudo_anything",
    severity: "medium",
    pattern: "^sudo\\s+\\S",
    title: "sudo invocation",
    message: "Runs a command with elevated privileges."
  },
  {
    ruleId: "chmod_recursive",
    severity: "low",
    pattern: "\\bchmod\\s+-[a-zA-Z]*R[a-zA-Z]*\\s",
    title: "Recursive chmod",
    message: "Changes permissions recursively."
  },
  {
    ruleId: "chown_recursive",
    severity: "low",
    pattern: "\\bchown\\s+-[a-zA-Z]*R[a-zA-Z]*\\s",
    title: "Recursive chown",
    message: "Changes ownership recursively."
  },
  {
    ruleId: "kill_9",
    severity: "low",
    pattern: "\\bkill\\s+-9\\b",
    title: "Force kill",
    message: "Forcibly terminates a process."
  }
];

export class FallbackSafetyEngine implements SafetyEngine {
  readonly name = "fallback";
  private readonly blockRules = compileRules(BLOCK_RULES);
  private readonly warnRules = compileRules(WARN_RULES);

  isAvailable(): Promise<boolean> {
    return Promise.resolve(true);
  }

  async checkCommand(command: string): Promise<SafetyCheckResult> {
    const normalized = normalizeCommandForFallback(command);
    const blockFinding = firstMatchingFinding(this.blockRules, normalized);
    if (blockFinding !== undefined) {
      return { verdict: "block", findings: [blockFinding], source: "fallback" };
    }

    const warnFindings = allMatchingFindings(this.warnRules, normalized);
    if (warnFindings.length > 0) {
      return { verdict: "warn", findings: warnFindings, source: "fallback" };
    }

    return { verdict: "allow", findings: [], source: "fallback" };
  }
}

function compileRules(rules: FallbackRule[]): Array<FallbackRule & { regex: RegExp }> {
  return rules.map((rule) => ({ ...rule, regex: new RegExp(rule.pattern, rule.flags ?? "") }));
}

function firstMatchingFinding(rules: Array<FallbackRule & { regex: RegExp }>, command: string): SafetyFinding | undefined {
  for (const rule of rules) {
    if (rule.regex.test(command)) return toFinding(rule);
  }
  return undefined;
}

function allMatchingFindings(rules: Array<FallbackRule & { regex: RegExp }>, command: string): SafetyFinding[] {
  return rules.filter((rule) => rule.regex.test(command)).map(toFinding);
}

function toFinding(rule: FallbackRule): SafetyFinding {
  return {
    ruleId: rule.ruleId,
    severity: rule.severity,
    title: rule.title,
    message: rule.message
  };
}
