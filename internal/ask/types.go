// Package ask is the pure-logic command flow state machine.
//
// The state machine never prints, prompts, or exits. All side effects flow
// through the Runtime fields: PromptIO for human input, Execute for
// subprocess invocation, AppendHistory for history persistence.
package ask

// AskCliOptions mirrors src/commands/askTypes.ts AskCliOptions.
//
// Fields are plain bools (zero == not set). Where the TS side has tristate
// semantics (--no-stdin overriding --stdin etc.), the CLI layer in
// internal/cli normalizes those flags before constructing this struct.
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
