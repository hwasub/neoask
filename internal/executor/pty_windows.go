package executor

import (
	"errors"
	"os"
)

func openPty(*os.File) (parent, child *os.File, err error) {
	return nil, nil, errors.ErrUnsupported
}

func followSize(_, _ *os.File) (stop func()) { return func() {} }
