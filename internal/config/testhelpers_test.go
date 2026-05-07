package config

import "os"

func mkdirAll(dir string) error  { return os.MkdirAll(dir, 0o700) }
func writeAll(p string, b []byte) error {
	return os.WriteFile(p, b, 0o600)
}
