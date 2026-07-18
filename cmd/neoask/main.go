package main

import (
	"fmt"
	"os"

	"github.com/hwasub/neoask/internal/cli"
	apperrors "github.com/hwasub/neoask/internal/errors"
)

func main() {
	if err := cli.Execute(); err != nil {
		if cli.IsSafetyVerdictBlocking(err) || cli.IsDoctorFailure(err) {
			// `safety check` / `doctor` already rendered their result to
			// stdout; we just need a non-zero exit.
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, apperrors.FormatUserFacing(err))
		os.Exit(1)
	}
}
