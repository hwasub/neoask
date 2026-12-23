//go:build !windows

package executor

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/hwasub/neoask/internal/paths"
)

// terminalInterruptsChildren reports whether neoask is in the foreground, where
// the terminal delivers Ctrl+C to the whole process group.
func terminalInterruptsChildren() bool {
	fd, err := unix.Open(paths.ControlTerminal(), unix.O_RDONLY|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp()
}

func isolateProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func passCmdLine(*exec.Cmd, string) {}
