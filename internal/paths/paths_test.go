package paths

import (
	"strings"
	"testing"

	"github.com/sheeki03/neoask/internal/platform"
	"github.com/stretchr/testify/assert"
)

func TestPosixDefaults(t *testing.T) {
	p := Get(Options{
		OS:      platform.OSLinux,
		Env:     platform.MapEnv{},
		HomeDir: "/home/alice",
	})
	assert.Equal(t, "/home/alice/.config/neoask", p.ConfigDir)
	assert.Equal(t, "/home/alice/.config/neoask/config.json", p.ConfigFile)
	assert.Equal(t, "/home/alice/.local/share/neoask", p.DataDir)
	assert.Equal(t, "/home/alice/.local/share/neoask/history.jsonl", p.HistoryFile)
	assert.Equal(t, "/home/alice/.local/share/neoask/bin/tirith", p.TirithPath)
	assert.Equal(t, "/home/alice/.local/share/neoask/tirith/metadata.json", p.TirithMetadataFile)
}

func TestPosixHomeFromEnv(t *testing.T) {
	p := Get(Options{
		OS:  platform.OSLinux,
		Env: platform.MapEnv{"HOME": "/home/bob"},
	})
	assert.True(t, strings.HasPrefix(p.ConfigDir, "/home/bob/"))
}

func TestWindowsAppData(t *testing.T) {
	p := Get(Options{
		OS: platform.OSWindows,
		Env: platform.MapEnv{
			"APPDATA":      `C:\Users\alice\AppData\Roaming`,
			"LOCALAPPDATA": `C:\Users\alice\AppData\Local`,
		},
		HomeDir: `C:\Users\alice`,
	})
	assert.Contains(t, p.ConfigDir, "neoask")
	assert.Contains(t, p.DataDir, "neoask")
	assert.True(t, strings.HasSuffix(p.TirithPath, "tirith.exe"))
}

func TestWindowsFallbackWhenAppDataMissing(t *testing.T) {
	p := Get(Options{
		OS:      platform.OSWindows,
		Env:     platform.MapEnv{},
		HomeDir: `C:\Users\alice`,
	})
	assert.Contains(t, p.ConfigDir, "AppData")
	assert.Contains(t, p.ConfigDir, "Roaming")
}
