package sysenv

import (
	"path/filepath"
	"runtime"
	"strings"
)

// NormalizeProjectPath uses the host's path spelling for project keys.
func NormalizeProjectPath(path string) string {
	path = filepath.Clean(filepath.FromSlash(path))
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
