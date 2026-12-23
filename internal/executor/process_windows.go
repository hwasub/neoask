package executor

import (
	"os/exec"
	"syscall"
)

// terminalInterruptsChildren is always true: the console sends Ctrl+C to every
// process attached to it.
func terminalInterruptsChildren() bool { return true }

func isolateProcess(*exec.Cmd) {}

// passCmdLine hands the command to cmd.exe unchanged, because cmd.exe does not
// understand the quoting that os/exec applies to arguments.
func passCmdLine(cmd *exec.Cmd, command string) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(cmd.Path) + ` /S /C "` + command + `"`}
}
