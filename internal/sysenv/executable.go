package sysenv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ExecutableManager identifies install paths managed by Go, Homebrew or WinGet.
func ExecutableManager(path, resolved string) string {
	for _, candidate := range []string{path, resolved} {
		parts := strings.Split(filepath.ToSlash(candidate), "/")
		for i, part := range parts {
			if part == "Cellar" || (runtime.GOOS == "windows" && strings.EqualFold(part, "WindowsApps")) {
				return "package manager"
			}
			if runtime.GOOS == "windows" && strings.EqualFold(part, "WinGet") && i+1 < len(parts) &&
				(strings.EqualFold(parts[i+1], "Packages") || strings.EqualFold(parts[i+1], "Links")) {
				return "package manager"
			}
		}
	}

	goBin := goVariable("GOBIN")
	dirs := []string{goBin}
	goPath := goVariable("GOPATH")
	if goPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			goPath = filepath.Join(home, "go")
		}
	}
	for _, root := range filepath.SplitList(goPath) {
		dirs = append(dirs, filepath.Join(root, "bin"))
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if sameExecutableDir(filepath.Dir(path), dir) || sameExecutableDir(filepath.Dir(resolved), dir) {
			return "go"
		}
	}
	return ""
}

func sameExecutableDir(a, b string) bool {
	aInfo, err := os.Stat(a)
	if err != nil {
		return false
	}
	bInfo, err := os.Stat(b)
	return err == nil && os.SameFile(aInfo, bInfo)
}

func goVariable(name string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	config := os.Getenv("GOENV")
	if config == "off" {
		return ""
	}
	if config == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return ""
		}
		config = filepath.Join(dir, "go", "env")
	}
	data, err := os.ReadFile(config)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "="); ok && key == name {
			return value
		}
	}
	return ""
}
