package paths

import "github.com/hwasub/neoask/internal/platform"

func ControlTerminal() string {
	if platform.DetectOS() == platform.OSWindows {
		return "CONIN$"
	}
	return "/dev/tty"
}
