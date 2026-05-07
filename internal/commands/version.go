package commands

import (
	"fmt"
	"io"

	"github.com/sheeki03/neoask/internal/version"
)

// RunVersion prints the neoask version followed by a newline.
func RunVersion(stdout io.Writer) error {
	fmt.Fprintln(stdout, version.Version)
	return nil
}
