package main

import (
	"fmt"
	"os"

	"github.com/sheeki03/neoask/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		if cli.IsSafetyVerdictBlocking(err) {
			// `safety check` already rendered the verdict to stdout; we just
			// need a non-zero exit.
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
