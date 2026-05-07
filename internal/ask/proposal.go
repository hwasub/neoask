package ask

import (
	"github.com/sheeki03/neoask/internal/i18n"
	"github.com/sheeki03/neoask/internal/llm"
	"github.com/sheeki03/neoask/internal/platform"
	"github.com/sheeki03/neoask/internal/shell"
)

// PlaceholdersForCommand mirrors src/utils/shell.ts placeholdersForCommand.
//
// It returns one CommandPlaceholder per unresolved <UPPER_TOKEN> in the
// proposal's command, looking up known descriptors first and synthesizing a
// default ("Value for X") when the model didn't ship one.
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

// ProposalFromPlaceholderValues mirrors src/utils/shell.ts proposalFromPlaceholderValues.
func ProposalFromPlaceholderValues(previous llm.CommandProposal, values map[string]string) llm.CommandProposal {
	command := shell.SubstitutePlaceholders(previous.Command, values)
	alternatives := make([]llm.CommandAlternative, len(previous.Alternatives))
	for i, a := range previous.Alternatives {
		alternatives[i] = llm.CommandAlternative{
			Label:   a.Label,
			Command: shell.SubstitutePlaceholders(a.Command, values),
		}
	}
	mode := shell.DetectExecutionMode(command)
	var argv *llm.CommandArgv
	if mode == shell.ExecutionArgv {
		if a, ok := shell.ParseSimpleArgv(command); ok {
			argv = &llm.CommandArgv{Program: a.Program, Args: a.Args}
		}
	}
	remaining := unionPlaceholderNames(command, alternatives)
	out := previous
	out.Command = command
	out.ExecutionMode = string(mode)
	out.Argv = argv
	out.Alternatives = alternatives
	out.Placeholders = placeholdersForNames(previous.Placeholders, remaining)
	return out
}

// ProposalFromEditedCommand mirrors src/utils/shell.ts proposalFromEditedCommand.
func ProposalFromEditedCommand(previous llm.CommandProposal, command string, sh platform.Shell) llm.CommandProposal {
	shellLabel := string(sh)
	if sh == platform.ShellUnknown {
		shellLabel = i18n.T("shell.proposal.detected_shell")
	}
	explanation := i18n.T("shell.proposal.edited_explanation", shellLabel)
	return proposalFromCommand(previous, command, explanation)
}

// ProposalFromSuggestedCommand mirrors src/utils/shell.ts proposalFromSuggestedCommand.
func ProposalFromSuggestedCommand(previous llm.CommandProposal, command string) llm.CommandProposal {
	return proposalFromCommand(previous, command, i18n.T("shell.proposal.alternative_explanation"))
}

func proposalFromCommand(previous llm.CommandProposal, command, explanation string) llm.CommandProposal {
	mode := shell.DetectExecutionMode(command)
	var argv *llm.CommandArgv
	if mode == shell.ExecutionArgv {
		if a, ok := shell.ParseSimpleArgv(command); ok {
			argv = &llm.CommandArgv{Program: a.Program, Args: a.Args}
		}
	}
	remaining := shell.PlaceholderNamesInCommand(command)
	out := previous
	out.Command = command
	out.ExecutionMode = string(mode)
	out.Argv = argv
	out.Explanation = explanation
	out.Placeholders = placeholdersForNames(previous.Placeholders, remaining)
	return out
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
