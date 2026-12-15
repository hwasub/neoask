//go:build darwin || freebsd || openbsd || netbsd || dragonfly

package decision

import "golang.org/x/sys/unix"

func flushInput(fd uintptr) error {
	return unix.IoctlSetPointerInt(int(fd), unix.TIOCFLUSH, unix.TCIFLUSH)
}
