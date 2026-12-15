//go:build !linux && !darwin && !windows && !freebsd && !openbsd && !netbsd && !dragonfly

package decision

import "errors"

func flushInput(fd uintptr) error { return errors.ErrUnsupported }
