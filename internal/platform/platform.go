package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type OS string

const (
	OSDarwin  OS = "darwin"
	OSLinux   OS = "linux"
	OSWindows OS = "windows"
	OSUnknown OS = "unknown"
)

type Arch string

const (
	ArchX64     Arch = "x64"
	ArchARM64   Arch = "arm64"
	ArchUnknown Arch = "unknown"
)

type Shell string

const (
	ShellBash       Shell = "bash"
	ShellZsh        Shell = "zsh"
	ShellFish       Shell = "fish"
	ShellPowerShell Shell = "powershell"
	ShellCmd        Shell = "cmd"
	ShellUnknown    Shell = "unknown"
)

type Env interface {
	Lookup(key string) (string, bool)
}

type MapEnv map[string]string

func (m MapEnv) Lookup(key string) (string, bool) { v, ok := m[key]; return v, ok }

// OSEnv returns a MapEnv populated from os.Environ(). Wiring code should
// prefer to pass one snapshot through a request instead of re-reading it.
func OSEnv() MapEnv {
	envs := os.Environ()
	out := make(MapEnv, len(envs))
	for _, kv := range envs {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		out[kv[:eq]] = kv[eq+1:]
	}
	return out
}

func IsCI(env map[string]string) bool {
	for _, key := range []string{"CI", "GITHUB_ACTIONS"} {
		if value := strings.TrimSpace(env[key]); value != "" && !strings.EqualFold(value, "false") {
			return true
		}
	}
	return false
}

func DetectOS() OS { return DetectOSFor(runtime.GOOS) }

func DetectOSFor(goos string) OS {
	switch goos {
	case "darwin":
		return OSDarwin
	case "linux":
		return OSLinux
	case "windows":
		return OSWindows
	default:
		return OSUnknown
	}
}

func DetectArch() Arch { return DetectArchFor(runtime.GOARCH) }

func DetectArchFor(goarch string) Arch {
	switch goarch {
	case "amd64":
		return ArchX64
	case "arm64":
		return ArchARM64
	default:
		return ArchUnknown
	}
}

func DetectShell(env Env, os OS) Shell {
	if env == nil {
		return ShellUnknown
	}
	if os == OSWindows {
		if v, ok := env.Lookup("PSModulePath"); ok && len(v) > 0 {
			return ShellPowerShell
		}
		if v, ok := env.Lookup("ComSpec"); ok && len(v) > 0 {
			if strings.HasSuffix(strings.ToLower(v), "powershell.exe") || strings.HasSuffix(strings.ToLower(v), "powershell") {
				return ShellPowerShell
			}
			return ShellCmd
		}
		if v, ok := env.Lookup("COMSPEC"); ok && len(v) > 0 {
			if strings.HasSuffix(strings.ToLower(v), "powershell.exe") || strings.HasSuffix(strings.ToLower(v), "powershell") {
				return ShellPowerShell
			}
			return ShellCmd
		}
		return ShellCmd
	}
	v, ok := env.Lookup("SHELL")
	if !ok || v == "" {
		return ShellUnknown
	}
	base := filepath.Base(v)
	switch base {
	case "bash":
		return ShellBash
	case "zsh":
		return ShellZsh
	case "fish":
		return ShellFish
	default:
		return ShellUnknown
	}
}

func DetectShellExecutable(env Env, os OS) (string, bool) {
	if env == nil {
		return "", false
	}
	if os == OSWindows {
		if v, ok := env.Lookup("PSModulePath"); ok && len(v) > 0 {
			return "powershell.exe", true
		}
		if v, ok := env.Lookup("ComSpec"); ok && v != "" {
			return v, true
		}
		if v, ok := env.Lookup("COMSPEC"); ok && v != "" {
			return v, true
		}
		return "cmd.exe", true
	}
	if v, ok := env.Lookup("SHELL"); ok && v != "" {
		return v, true
	}
	return "", false
}

func Summary() string {
	return string(DetectOS()) + "/" + string(DetectArch())
}
