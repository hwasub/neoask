package commands

import (
	"fmt"
	"io"

	"github.com/hwasub/neoask/internal/i18n"
	"github.com/hwasub/neoask/internal/version"
)

// RunVersion prints the neoask version followed by a newline.
func RunVersion(stdout io.Writer) error {
	fmt.Fprintln(stdout, i18n.T("version.line", version.Version))
	return nil
}
