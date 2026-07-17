package classifier

import "testing"

func TestActionKey(t *testing.T) {
	t.Parallel()

	base := ReviewInput{
		UserEvidence: []UserEvidence{{Source: EvidencePrompt, Content: "find large files"}},
		Action: Action{
			Command:       "find . -size +100M",
			ExecutionMode: "argv",
			Program:       "find",
			Args:          []string{".", "-size", "+100M"},
			CWD:           "/tmp/work",
			OS:            "darwin",
			Shell:         "zsh",
		},
	}

	if got, want := ActionKey(base), ActionKey(base); got != want {
		t.Fatalf("ActionKey() was not stable: %q != %q", got, want)
	}

	tests := map[string]func(ReviewInput) ReviewInput{
		"command": func(input ReviewInput) ReviewInput {
			input.Action.Command = "find / -size +100M"
			return input
		},
		"execution mode": func(input ReviewInput) ReviewInput {
			input.Action.ExecutionMode = "shell"
			return input
		},
		"argv": func(input ReviewInput) ReviewInput {
			input.Action.Args = []string{"/", "-size", "+100M"}
			return input
		},
		"cwd": func(input ReviewInput) ReviewInput {
			input.Action.CWD = "/"
			return input
		},
		"user evidence": func(input ReviewInput) ReviewInput {
			input.UserEvidence = append(input.UserEvidence, UserEvidence{Source: EvidenceClarification, Content: "search from root"})
			return input
		},
	}

	for name, mutate := range tests {
		name, mutate := name, mutate
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, wantNot := ActionKey(mutate(base)), ActionKey(base); got == wantNot {
				t.Fatalf("ActionKey() did not change: %q", got)
			}
		})
	}
}
