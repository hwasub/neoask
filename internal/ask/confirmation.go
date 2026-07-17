package ask

import (
	"strings"

	"github.com/hwasub/neoask/internal/classifier"
	"github.com/hwasub/neoask/internal/safety"
)

func RequiresHighRiskConfirmation(result *classifier.Result) bool {
	if result == nil {
		return false
	}
	if result.Verdict == classifier.VerdictBlock {
		return true
	}
	if result.LLM != nil && (result.LLM.RiskLevel == classifier.RiskHigh || result.LLM.RiskLevel == classifier.RiskCritical) {
		return true
	}
	for _, finding := range result.Native.Findings {
		if finding.Severity == safety.SeverityHigh || finding.Severity == safety.SeverityCritical {
			return true
		}
	}
	return false
}

func HighRiskConfirmationPhrase(result *classifier.Result) string {
	if result != nil {
		for _, finding := range result.Native.Findings {
			switch {
			case strings.HasPrefix(finding.RuleID, "rm_rf_"):
				return "rm-rf"
			case strings.HasPrefix(finding.RuleID, "mkfs_"):
				return "mkfs"
			case strings.HasPrefix(finding.RuleID, "dd_"):
				return "dd-device"
			case finding.RuleID == "fork_bomb":
				return "fork-bomb"
			case strings.HasPrefix(finding.RuleID, "find_delete"):
				return "find-delete"
			case strings.HasPrefix(finding.RuleID, "chmod_"):
				return "chmod"
			case strings.HasPrefix(finding.RuleID, "chown_"):
				return "chown"
			case strings.Contains(finding.RuleID, "pipe_to_shell"):
				return "pipe-to-shell"
			case finding.RuleID == "docker_system_prune":
				return "docker-prune"
			case finding.RuleID == "kubectl_delete":
				return "kubectl-delete"
			case finding.RuleID == "terraform_destroy":
				return "terraform-destroy"
			case finding.RuleID == "git_reset_hard":
				return "git-reset-hard"
			case finding.RuleID == "git_clean_fd":
				return "git-clean"
			case finding.RuleID == "git_branch_mutation":
				return "git-branch-change"
			case finding.RuleID == "powershell_encoded_command":
				return "powershell-encoded"
			case finding.RuleID == "opaque_shell":
				return "opaque-shell"
			case finding.RuleID == "sudo_anything":
				return "sudo"
			case finding.RuleID == "kill_9":
				return "kill-9"
			}
		}
	}
	return "run-high-risk"
}
