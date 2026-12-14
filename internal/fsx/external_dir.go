package fsx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/withnic/reifu/internal/sysenv"
)

// writeCheckPattern names the temporary file used to confirm that the current
// user can already write an external directory.
const writeCheckPattern = ".reifu-write-check-*"

// ValidateExternalWritableDir checks that path is a safe directory outside the
// project to let a sandboxed agent write (spec 042 §2.2) and returns it with
// links resolved. It must be an existing absolute directory that, once
// resolved, is not a volume root, is not and does not contain home, does not
// overlap any sensitive directory or the project root, and is already
// writable by the current user. Error messages never contain the paths.
func ValidateExternalWritableDir(path, root, home string, sensitive []sysenv.SensitiveDir) (string, error) {
	if strings.ContainsFunc(path, unicode.IsControl) {
		return "", errors.New("contains a control character")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("not an absolute path")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("directory does not exist")
	}
	if err != nil {
		return "", errors.New("cannot inspect the directory")
	}
	if !info.IsDir() {
		return "", errors.New("not a directory")
	}
	resolved, err := sysenv.ResolvePath(path)
	if err != nil {
		return "", errors.New("cannot resolve the directory")
	}
	resolved = filepath.Clean(resolved)
	if filepath.Dir(resolved) == resolved {
		return "", errors.New("is a volume root")
	}
	if home != "" {
		h := resolveOrClean(home)
		if SamePath(resolved, h) {
			return "", errors.New("is the home directory")
		}
		if IsWithinDir(resolved, h) {
			return "", errors.New("contains the home directory")
		}
	}
	for _, s := range sensitive {
		if !filepath.IsAbs(s.Path) {
			continue
		}
		if pathsOverlap(resolved, resolveOrClean(s.Path)) {
			return "", fmt.Errorf("overlaps a sensitive directory (%s)", s.Label)
		}
	}
	if root != "" && pathsOverlap(resolved, resolveOrClean(root)) {
		return "", errors.New("overlaps the project root")
	}
	if err := checkWritable(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// checkWritable creates and removes a temporary file in dir.
func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, writeCheckPattern)
	if err != nil {
		return errors.New("not writable by the current user")
	}
	name := f.Name()
	closeErr := f.Close()
	if err := os.Remove(name); err != nil {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot remove the write check file")
		}
	}
	if closeErr != nil {
		return errors.New("not writable by the current user")
	}
	return nil
}

// resolveOrClean resolves an existing path or its deepest existing ancestor,
// attaching any missing suffix so a directory created later still compares the
// same even under symlinked roots (such as macOS /var -> /private/var).
func resolveOrClean(path string) string {
	cleaned := filepath.Clean(path)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	cur := cleaned
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			if resolved, err := sysenv.ResolvePath(cur); err == nil {
				parts := make([]string, 0, 1+len(tail))
				parts = append(parts, filepath.Clean(resolved))
				for i := len(tail) - 1; i >= 0; i-- {
					parts = append(parts, tail[i])
				}
				return filepath.Join(parts...)
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	return cleaned
}

// IsWithinDir reports whether path is dir or inside it, resolving existing
// paths first and ignoring case where the OS does (Windows and macOS).
func IsWithinDir(dir, path string) bool {
	return within(comparable(resolveOrClean(dir)), comparable(resolveOrClean(path)))
}

// SamePath reports whether a and b name the same location under the same
// rules as IsWithinDir.
func SamePath(a, b string) bool {
	return comparable(resolveOrClean(a)) == comparable(resolveOrClean(b))
}

// pathsOverlap reports whether a and b are the same or one contains the other.
func pathsOverlap(a, b string) bool {
	a, b = comparable(resolveOrClean(a)), comparable(resolveOrClean(b))
	return within(a, b) || within(b, a)
}

func comparable(path string) string {
	path = filepath.Clean(path)
	if sysenv.CaseInsensitivePaths() {
		return strings.ToLower(path)
	}
	return path
}

// within compares two comparable paths.
func within(dir, path string) bool {
	if dir == path {
		return true
	}
	prefix := dir
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(path, prefix)
}
