package platform

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOSEnvReadsLiveEnvironment(t *testing.T) {
	t.Setenv("NEOASK_PLATFORM_TEST_VAR", "ok")
	env := OSEnv()
	v, ok := env.Lookup("NEOASK_PLATFORM_TEST_VAR")
	assert.True(t, ok)
	assert.Equal(t, "ok", v)
}

func TestDetectOSFor(t *testing.T) {
	assert.Equal(t, OSDarwin, DetectOSFor("darwin"))
	assert.Equal(t, OSLinux, DetectOSFor("linux"))
	assert.Equal(t, OSWindows, DetectOSFor("windows"))
	assert.Equal(t, OSUnknown, DetectOSFor("plan9"))
}

func TestDetectArchFor(t *testing.T) {
	assert.Equal(t, ArchX64, DetectArchFor("amd64"))
	assert.Equal(t, ArchARM64, DetectArchFor("arm64"))
	assert.Equal(t, ArchUnknown, DetectArchFor("riscv64"))
}

func TestDetectShellPosix(t *testing.T) {
	assert.Equal(t, ShellBash, DetectShell(MapEnv{"SHELL": "/bin/bash"}, OSLinux))
	assert.Equal(t, ShellZsh, DetectShell(MapEnv{"SHELL": "/usr/local/bin/zsh"}, OSDarwin))
	assert.Equal(t, ShellFish, DetectShell(MapEnv{"SHELL": "/usr/bin/fish"}, OSLinux))
	assert.Equal(t, ShellUnknown, DetectShell(MapEnv{"SHELL": "/usr/bin/exotic"}, OSLinux))
	assert.Equal(t, ShellUnknown, DetectShell(MapEnv{}, OSLinux))
}

func TestDetectShellWindows(t *testing.T) {
	assert.Equal(t, ShellPowerShell, DetectShell(MapEnv{"PSModulePath": "C:\\foo"}, OSWindows))
	assert.Equal(t, ShellCmd, DetectShell(MapEnv{"ComSpec": "C:\\Windows\\System32\\cmd.exe"}, OSWindows))
	assert.Equal(t, ShellCmd, DetectShell(MapEnv{}, OSWindows))
}

func TestDetectShellExecutablePosix(t *testing.T) {
	exec, ok := DetectShellExecutable(MapEnv{"SHELL": "/bin/zsh"}, OSLinux)
	assert.True(t, ok)
	assert.Equal(t, "/bin/zsh", exec)
}

func TestDetectShellExecutableWindowsFallback(t *testing.T) {
	exec, ok := DetectShellExecutable(MapEnv{}, OSWindows)
	assert.True(t, ok)
	assert.Equal(t, "cmd.exe", exec)
}
