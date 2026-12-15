package ask

import (
	"strings"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/llm"
	"github.com/hwasub/neoask/internal/platform"
	"github.com/hwasub/neoask/internal/shell"
)

// PlaceholdersForCommand returns one CommandPlaceholder per unresolved
// <UPPER_TOKEN> in the proposal's command, looking up known descriptors first
// and synthesizing a default ("Value for X") when the model didn't ship one.
func PlaceholdersForCommand(proposal *llm.CommandProposal) []llm.CommandPlaceholder {
	if proposal == nil {
		return nil
	}
	known := make(map[string]llm.CommandPlaceholder, len(proposal.Placeholders))
	for _, p := range proposal.Placeholders {
		known[p.Name] = p
	}
	names := shell.PlaceholderNamesInCommand(proposal.Command)
	out := make([]llm.CommandPlaceholder, 0, len(names))
	for _, name := range names {
		if p, ok := known[name]; ok {
			out = append(out, p)
			continue
		}
		out = append(out, llm.CommandPlaceholder{
			Name:   name,
			Prompt: i18n.T("shell.placeholder_prompt", name),
		})
	}
	return out
}

func ProposalFromPlaceholderValues(previous llm.CommandProposal, values map[string]string) llm.CommandProposal {
	command := shell.SubstitutePlaceholders(previous.Command, values)
	alternatives := make([]llm.CommandAlternative, len(previous.Alternatives))
	for i, a := range previous.Alternatives {
		alternatives[i] = llm.CommandAlternative{
			Label:   a.Label,
			Command: shell.SubstitutePlaceholders(a.Command, values),
		}
	}
	remaining := unionPlaceholderNames(command, alternatives)
	out := previous
	out.Command = command
	out.Alternatives = alternatives
	out.Placeholders = placeholdersForNames(previous.Placeholders, remaining)
	return NormalizeProposalExecution(out)
}

func ProposalFromEditedCommand(previous llm.CommandProposal, command string, sh platform.Shell) llm.CommandProposal {
	shellLabel := string(sh)
	if sh == platform.ShellUnknown {
		shellLabel = i18n.T("shell.proposal.detected_shell")
	}
	explanation := i18n.T("shell.proposal.edited_explanation", shellLabel)
	return proposalFromCommand(previous, command, explanation)
}

func ProposalFromSuggestedCommand(previous llm.CommandProposal, command string) llm.CommandProposal {
	return proposalFromCommand(previous, command, i18n.T("shell.proposal.alternative_explanation"))
}

func proposalFromCommand(previous llm.CommandProposal, command, explanation string) llm.CommandProposal {
	remaining := shell.PlaceholderNamesInCommand(command)
	out := previous
	out.Command = command
	out.Explanation = explanation
	out.Placeholders = placeholdersForNames(previous.Placeholders, remaining)
	return NormalizeProposalExecution(out)
}

func NormalizeProposalExecution(proposal llm.CommandProposal) llm.CommandProposal {
	if len(proposal.Alternatives) > 0 {
		seen := map[string]bool{strings.TrimSpace(proposal.Command): true}
		var alternatives []llm.CommandAlternative
		for _, alt := range proposal.Alternatives {
			key := strings.TrimSpace(alt.Command)
			if !seen[key] {
				seen[key] = true
				alternatives = append(alternatives, alt)
			}
		}
		proposal.Alternatives = alternatives
	}
	mode, argv, ok := shell.PlanExecution(proposal.Command)
	proposal.ExecutionMode = string(mode)
	proposal.Argv = nil
	if ok {
		proposal.Argv = &llm.CommandArgv{Program: argv.Program, Args: argv.Args}
	}
	return proposal
}

func unionPlaceholderNames(command string, alternatives []llm.CommandAlternative) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, n := range shell.PlaceholderNamesInCommand(command) {
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	for _, a := range alternatives {
		for _, n := range shell.PlaceholderNamesInCommand(a.Command) {
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			out = append(out, n)
		}
	}
	return out
}

func placeholdersForNames(previous []llm.CommandPlaceholder, names []string) []llm.CommandPlaceholder {
	known := make(map[string]llm.CommandPlaceholder, len(previous))
	for _, p := range previous {
		known[p.Name] = p
	}
	out := make([]llm.CommandPlaceholder, 0, len(names))
	for _, name := range names {
		if p, ok := known[name]; ok {
			out = append(out, p)
			continue
		}
		out = append(out, llm.CommandPlaceholder{
			Name:   name,
			Prompt: i18n.T("shell.placeholder_prompt", name),
		})
	}
	return out
}
