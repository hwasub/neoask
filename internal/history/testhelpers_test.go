package history

import (
	"io/fs"
	"os"
)

func osStat(path string) (fs.FileInfo, error) { return os.Stat(path) }
