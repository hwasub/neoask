// Package ask is the pure-logic command flow state machine.
//
// The state machine never prints, prompts, or exits. All side effects flow
// through the Runtime fields: PromptIO for human input, Execute for
// subprocess invocation, AppendHistory for history persistence.
package ask

// AskCliOptions are the parsed flag values for the ask command. Fields are
// plain bools (zero == not set); tristate semantics like --no-stdin
// overriding --stdin are normalized in internal/cli before this struct is
// built.
type AskCliOptions struct {
	Command bool
	Answer  bool
	Stdin   bool
	NoStdin bool
	DryRun  bool
	Verbose bool
	Plain   bool
	Rich    bool
}
