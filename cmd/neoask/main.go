package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/hwasub/neoask/internal/cli"
	apperrors "github.com/hwasub/neoask/internal/errors"
	"github.com/hwasub/neoask/internal/redact"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(reportFailure(os.Stderr, err))
	}
}

func reportFailure(stderr io.Writer, err error) int {
	var status apperrors.ReportedExit
	if errors.As(err, &status) {
		return int(status)
	}
	if !cli.IsSafetyVerdictBlocking(err) && !cli.IsDoctorFailure(err) {
		fmt.Fprintln(stderr, redact.Text(apperrors.FormatUserFacing(err)))
	}
	return 1
}
