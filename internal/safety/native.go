package safety

import (
	"context"

	"github.com/hwasub/neoask/internal/i18n"
)

type nativeRuleMeta struct {
	RuleID     string
	Severity   SafetySeverity
	TitleKey   string
	MessageKey string
}

var nativeRules = []nativeRuleMeta{
	{RuleID: "rm_rf_root", Severity: SeverityCritical, TitleKey: "safety.native.rule.rm_rf_root.title", MessageKey: "safety.native.rule.rm_rf_root.message"},
	{RuleID: "rm_rf_home", Severity: SeverityCritical, TitleKey: "safety.native.rule.rm_rf_home.title", MessageKey: "safety.native.rule.rm_rf_home.message"},
	{RuleID: "mkfs_any", Severity: SeverityCritical, TitleKey: "safety.native.rule.mkfs_any.title", MessageKey: "safety.native.rule.mkfs_any.message"},
	{RuleID: "dd_to_device", Severity: SeverityCritical, TitleKey: "safety.native.rule.dd_to_device.title", MessageKey: "safety.native.rule.dd_to_device.message"},
	{RuleID: "disk_wipe", Severity: SeverityCritical, TitleKey: "safety.native.rule.disk_wipe.title", MessageKey: "safety.native.rule.disk_wipe.message"},
	{RuleID: "fork_bomb", Severity: SeverityCritical, TitleKey: "safety.native.rule.fork_bomb.title", MessageKey: "safety.native.rule.fork_bomb.message"},
	{RuleID: "chmod_777_root", Severity: SeverityCritical, TitleKey: "safety.native.rule.chmod_777_root.title", MessageKey: "safety.native.rule.chmod_777_root.message"},
	{RuleID: "chown_recursive_root", Severity: SeverityCritical, TitleKey: "safety.native.rule.chown_recursive_root.title", MessageKey: "safety.native.rule.chown_recursive_root.message"},
	{RuleID: "powershell_encoded_command", Severity: SeverityCritical, TitleKey: "safety.native.rule.powershell_encoded_command.title", MessageKey: "safety.native.rule.powershell_encoded_command.message"},
	{RuleID: "base64_pipe_to_shell", Severity: SeverityCritical, TitleKey: "safety.native.rule.base64_pipe_to_shell.title", MessageKey: "safety.native.rule.base64_pipe_to_shell.message"},
	{RuleID: "curl_pipe_to_shell", Severity: SeverityCritical, TitleKey: "safety.native.rule.curl_pipe_to_shell.title", MessageKey: "safety.native.rule.curl_pipe_to_shell.message"},
	{RuleID: "wget_pipe_to_shell", Severity: SeverityCritical, TitleKey: "safety.native.rule.wget_pipe_to_shell.title", MessageKey: "safety.native.rule.wget_pipe_to_shell.message"},
	{RuleID: "opaque_shell", Severity: SeverityMedium, TitleKey: "safety.native.rule.opaque_shell.title", MessageKey: "safety.native.rule.opaque_shell.message"},
	{RuleID: "inline_code", Severity: SeverityMedium, TitleKey: "safety.native.rule.inline_code.title", MessageKey: "safety.native.rule.inline_code.message"},
	{RuleID: "rm_rf_path", Severity: SeverityHigh, TitleKey: "safety.native.rule.rm_rf_path.title", MessageKey: "safety.native.rule.rm_rf_path.message"},
	{RuleID: "rm_recursive", Severity: SeverityMedium, TitleKey: "safety.native.rule.rm_recursive.title", MessageKey: "safety.native.rule.rm_recursive.message"},
	{RuleID: "git_reset_hard", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_reset_hard.title", MessageKey: "safety.native.rule.git_reset_hard.message"},
	{RuleID: "git_clean_fd", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_clean_fd.title", MessageKey: "safety.native.rule.git_clean_fd.message"},
	{RuleID: "git_discard_changes", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_discard_changes.title", MessageKey: "safety.native.rule.git_discard_changes.message"},
	{RuleID: "git_force_push", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_force_push.title", MessageKey: "safety.native.rule.git_force_push.message"},
	{RuleID: "git_unsafe_option", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_unsafe_option.title", MessageKey: "safety.native.rule.git_unsafe_option.message"},
	{RuleID: "git_branch_mutation", Severity: SeverityMedium, TitleKey: "safety.native.rule.git_branch_mutation.title", MessageKey: "safety.native.rule.git_branch_mutation.message"},
	{RuleID: "find_exec", Severity: SeverityMedium, TitleKey: "safety.native.rule.find_exec.title", MessageKey: "safety.native.rule.find_exec.message"},
	{RuleID: "find_delete", Severity: SeverityHigh, TitleKey: "safety.native.rule.find_delete.title", MessageKey: "safety.native.rule.find_delete.message"},
	{RuleID: "find_write", Severity: SeverityMedium, TitleKey: "safety.native.rule.find_write.title", MessageKey: "safety.native.rule.find_write.message"},
	{RuleID: "rg_preprocessor", Severity: SeverityMedium, TitleKey: "safety.native.rule.rg_preprocessor.title", MessageKey: "safety.native.rule.rg_preprocessor.message"},
	{RuleID: "base64_output", Severity: SeverityMedium, TitleKey: "safety.native.rule.base64_output.title", MessageKey: "safety.native.rule.base64_output.message"},
	{RuleID: "docker_system_prune", Severity: SeverityMedium, TitleKey: "safety.native.rule.docker_system_prune.title", MessageKey: "safety.native.rule.docker_system_prune.message"},
	{RuleID: "docker_volume_remove", Severity: SeverityMedium, TitleKey: "safety.native.rule.docker_volume_remove.title", MessageKey: "safety.native.rule.docker_volume_remove.message"},
	{RuleID: "kubectl_delete", Severity: SeverityMedium, TitleKey: "safety.native.rule.kubectl_delete.title", MessageKey: "safety.native.rule.kubectl_delete.message"},
	{RuleID: "terraform_destroy", Severity: SeverityMedium, TitleKey: "safety.native.rule.terraform_destroy.title", MessageKey: "safety.native.rule.terraform_destroy.message"},
	{RuleID: "crontab_remove", Severity: SeverityMedium, TitleKey: "safety.native.rule.crontab_remove.title", MessageKey: "safety.native.rule.crontab_remove.message"},
	{RuleID: "system_power", Severity: SeverityMedium, TitleKey: "safety.native.rule.system_power.title", MessageKey: "safety.native.rule.system_power.message"},
	{RuleID: "sudo_anything", Severity: SeverityMedium, TitleKey: "safety.native.rule.sudo_anything.title", MessageKey: "safety.native.rule.sudo_anything.message"},
	{RuleID: "chmod_recursive", Severity: SeverityLow, TitleKey: "safety.native.rule.chmod_recursive.title", MessageKey: "safety.native.rule.chmod_recursive.message"},
	{RuleID: "chown_recursive", Severity: SeverityLow, TitleKey: "safety.native.rule.chown_recursive.title", MessageKey: "safety.native.rule.chown_recursive.message"},
	{RuleID: "kill_9", Severity: SeverityLow, TitleKey: "safety.native.rule.kill_9.title", MessageKey: "safety.native.rule.kill_9.message"},
}

var nativeRuleIndex = buildNativeRuleIndex()

type NativeSafetyEngine struct{}

func NewNativeSafetyEngine() *NativeSafetyEngine {
	return &NativeSafetyEngine{}
}

func buildNativeRuleIndex() map[string]nativeRuleMeta {
	out := make(map[string]nativeRuleMeta, len(nativeRules))
	for _, rule := range nativeRules {
		out[rule.RuleID] = rule
	}
	return out
}

func (e *NativeSafetyEngine) Name() string { return "native" }

func (e *NativeSafetyEngine) IsAvailable(_ context.Context) (bool, error) { return true, nil }

func (e *NativeSafetyEngine) RuleCount() int {
	return len(nativeRules)
}

func (e *NativeSafetyEngine) CheckCommand(_ context.Context, command string) (SafetyCheckResult, error) {
	findings := evaluateCommand(command, 0)
	verdict := VerdictAllow
	for _, finding := range findings {
		if finding.Severity == SeverityCritical {
			verdict = VerdictBlock
			break
		}
		verdict = VerdictWarn
	}
	return SafetyCheckResult{
		Verdict:  verdict,
		Findings: findings,
		Source:   "native",
	}, nil
}

func finding(ruleID string) SafetyFinding {
	rule := nativeRuleIndex[ruleID]
	return SafetyFinding{
		RuleID:   rule.RuleID,
		Severity: rule.Severity,
		Title:    i18n.T(rule.TitleKey),
		Message:  i18n.T(rule.MessageKey),
	}
}
