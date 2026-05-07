package paths

import (
	"os"
	"path/filepath"

	"github.com/sheeki03/neoask/internal/platform"
)

type Paths struct {
	ConfigDir          string
	ConfigFile         string
	DataDir            string
	HistoryFile        string
	TirithBinDir       string
	TirithPath         string
	TirithMetadataFile string
}

type Options struct {
	OS      platform.OS
	Env     platform.Env
	HomeDir string
}

type osEnv struct{}

func (osEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }

func Get(opts Options) Paths {
	o := opts.OS
	if o == "" {
		o = platform.DetectOS()
	}
	env := opts.Env
	if env == nil {
		env = osEnv{}
	}
	home := opts.HomeDir
	if home == "" {
		if v, ok := env.Lookup("HOME"); ok && v != "" {
			home = v
		} else {
			home, _ = os.UserHomeDir()
		}
	}

	join := joinFor(o)

	var configBase, dataBase string
	if o == platform.OSWindows {
		if v, ok := env.Lookup("APPDATA"); ok && v != "" {
			configBase = v
		} else {
			configBase = join(home, "AppData", "Roaming")
		}
		if v, ok := env.Lookup("LOCALAPPDATA"); ok && v != "" {
			dataBase = v
		} else {
			dataBase = join(home, "AppData", "Local")
		}
	} else {
		configBase = join(home, ".config")
		dataBase = join(home, ".local", "share")
	}

	configDir := join(configBase, "neoask")
	dataDir := join(dataBase, "neoask")
	tirithBinDir := join(dataDir, "bin")
	tirithExe := "tirith"
	if o == platform.OSWindows {
		tirithExe = "tirith.exe"
	}

	return Paths{
		ConfigDir:          configDir,
		ConfigFile:         join(configDir, "config.json"),
		DataDir:            dataDir,
		HistoryFile:        join(dataDir, "history.jsonl"),
		TirithBinDir:       tirithBinDir,
		TirithPath:         join(tirithBinDir, tirithExe),
		TirithMetadataFile: join(dataDir, "tirith", "metadata.json"),
	}
}

func Default() Paths { return Get(Options{}) }

func joinFor(o platform.OS) func(elem ...string) string {
	if o == platform.OSWindows {
		return func(elem ...string) string {
			return filepath.Join(elem...)
		}
	}
	return func(elem ...string) string {
		return filepath.ToSlash(filepath.Join(elem...))
	}
}
