// Package codextrust reads and explicitly updates Codex project trust.
package codextrust

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	Trusted    = "trusted"
	Untrusted  = "untrusted"
	Unknown    = "unknown"
	configName = "config.toml"
	backupName = configName + ".reifu-backup"
)

type Store struct {
	ConfigPath func() (string, error)
	ReadFile   func(string) ([]byte, error)
	WriteFile  func(string, string, []byte) error
	RemoveFile func(string) error
}

func DefaultStore(home string) Store {
	return Store{
		ConfigPath: func() (string, error) {
			if dir := os.Getenv("CODEX_HOME"); dir != "" {
				return filepath.Abs(filepath.Join(dir, configName))
			}
			if home == "" {
				userHome, err := os.UserHomeDir()
				if err != nil {
					return "", fmt.Errorf("locate Codex home: %w", err)
				}
				return filepath.Abs(filepath.Join(userHome, ".codex", configName))
			}
			return filepath.Abs(filepath.Join(home, ".codex", configName))
		},
		ReadFile:   readConfig,
		WriteFile:  fsx.WriteFileAtomicPreservingBytes,
		RemoveFile: os.Remove,
	}
}

func readConfig(path string) ([]byte, error) {
	file, err := fsx.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(file)
	return data, errors.Join(err, file.Close())
}

func (s Store) Check(root string) string {
	path, err := s.ConfigPath()
	if err != nil {
		return Unknown
	}
	data, err := s.ReadFile(path)
	if err != nil {
		return Unknown
	}
	root, err = projectKey(root)
	if err != nil {
		return Unknown
	}
	tables, complete := projectTables(data)
	if !complete {
		return Unknown
	}
	return lookup(root, tables)
}

type Result struct {
	Trust      string `json:"trust"`
	Changed    bool   `json:"changed"`
	ConfigPath string `json:"config_path"`
	BackupPath string `json:"backup_path,omitempty"`
	Addition   string `json:"addition,omitempty"`
}

func (s Store) Trust(root string, dryRun bool) (Result, error) {
	info, err := os.Stat(root)
	if err != nil {
		return Result{}, fmt.Errorf("stat project directory %q: %w", root, err)
	}
	if !info.IsDir() {
		return Result{}, fmt.Errorf("project path %q is not a directory", root)
	}
	root, err = projectKey(root)
	if err != nil {
		return Result{}, fmt.Errorf("resolve project directory: %w", err)
	}
	path, err := s.ConfigPath()
	if err != nil {
		return Result{}, err
	}
	result := Result{Trust: Unknown, ConfigPath: path}
	dir := filepath.Dir(path)
	update := func(write bool) error {
		data, err := s.ReadFile(path)
		exists := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("Codex の設定（%s）を読めません: %w", path, err)
		}
		tables, complete := projectTables(data)
		if !complete || !utf8.Valid(data) {
			return fmt.Errorf("Codex の設定（%s）を解析できません", path)
		}
		result.Trust = lookup(root, tables)
		switch result.Trust {
		case Trusted:
			return nil
		case Untrusted:
			return fmt.Errorf("Codex の設定でこのプロジェクトは信頼しないことになっています（%s）。変えるときは自分で直してください", path)
		}
		const trustLine = "trust_level = \"trusted\"\n"
		addition := "\n[projects." + quoteKey(root) + "]\n" + trustLine
		if len(data) != 0 && data[len(data)-1] != '\n' {
			addition = "\n" + addition
		}
		offset := len(data)
		if table, ok := tables[root]; ok {
			if table.hasTrust {
				return fmt.Errorf("Codex の設定（%s）の trust_level を確認してください", path)
			}
			// A TOML table cannot be declared twice. Add the key to the existing table.
			addition = trustLine
			offset = table.body
			if table.body == len(data) && data[table.body-1] != '\n' {
				addition = "\n" + trustLine
			}
		}
		if !write {
			result.Addition = addition
			return nil
		}
		updated := append(append(bytes.Clone(data[:offset]), addition...), data[offset:]...)
		backupPath := filepath.Join(dir, backupName)
		var oldBackup []byte
		var hadBackup bool
		if exists {
			oldBackup, err = s.ReadFile(backupPath)
			hadBackup = err == nil
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("read Codex config backup %q: %w", backupPath, err)
			}
			if err := s.WriteFile(dir, backupName, data); err != nil {
				return err
			}
		}
		if err := s.WriteFile(dir, filepath.Base(path), updated); err != nil {
			if exists {
				var restoreErr error
				if hadBackup {
					restoreErr = s.WriteFile(dir, backupName, oldBackup)
				} else {
					restoreErr = s.RemoveFile(backupPath)
				}
				if restoreErr != nil {
					result.BackupPath = backupPath
					return errors.Join(err, fmt.Errorf("restore previous backup %q: %w", backupPath, restoreErr))
				}
			}
			return err
		}
		if exists {
			result.BackupPath = backupPath
		}
		result.Trust, result.Changed = Trusted, true
		return nil
	}
	if err := update(false); err != nil || dryRun || result.Trust == Trusted {
		return result, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return result, fmt.Errorf("create Codex config directory %q: %w", dir, err)
	}
	result.Addition = ""
	err = fsx.WithNamedFileLock(dir, configName+".reifu-lock", func() error { return update(true) })
	return result, err
}

func projectKey(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path, err = sysenv.ResolvePath(path)
	if err != nil {
		return "", err
	}
	return sysenv.NormalizeProjectPath(path), nil
}

func quoteKey(path string) string {
	needsBasic := strings.ContainsFunc(path, func(r rune) bool {
		return r == '\'' || r < 0x20 || r == 0x7f
	})
	if !needsBasic {
		return "'" + path + "'"
	}
	// Go's quoted string uses some short escapes that TOML spells as Unicode.
	quoted := strconv.Quote(path)
	return goOnlyEscape.ReplaceAllStringFunc(quoted, func(escape string) string {
		switch escape {
		case `\a`:
			return `\u0007`
		case `\v`:
			return `\u000b`
		}
		if strings.HasPrefix(escape, `\x`) {
			return `\u00` + escape[2:]
		}
		return escape
	})
}

var goOnlyEscape = regexp.MustCompile(`\\\\|\\(?:[av]|x[0-9a-f]{2})`)

type table struct {
	trust    string
	hasTrust bool
	body     int
}

var header = regexp.MustCompile(`^\[\s*projects\s*\.\s*('([^']*)'|("(?:[^"\\]|\\.)*"))\s*\]\s*(?:#.*)?$`)
var trustLine = regexp.MustCompile(`^\s*(?:trust_level|"trust_level"|'trust_level')\s*=\s*(.*)$`)
var trustValue = regexp.MustCompile(`^('([^']*)'|("(?:[^"\\]|\\.)*"))\s*(?:#.*)?$`)

// Both project keys and trust values use TOML quoted strings.
func quotedValue(literal, basic string) (string, error) {
	if basic == "" {
		return literal, nil
	}
	return strconv.Unquote(basic)
}

func projectTables(data []byte) (map[string]table, bool) {
	tables := make(map[string]table)
	var key, multiline string
	offset := 0
	for _, raw := range strings.Split(string(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})), "\n") {
		if offset == 0 && bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
			offset = 3
		}
		offset = min(len(data), offset+len(raw)+1)
		line := strings.TrimSpace(raw)
		inMultiline := multiline != ""
		multiline = multilineDelimiter(line, multiline)
		if inMultiline {
			continue
		}
		if strings.HasPrefix(line, "[") {
			key = ""
			if m := header.FindStringSubmatch(line); m != nil {
				path, err := quotedValue(m[2], m[3])
				if err != nil {
					continue
				}
				if filepath.IsAbs(path) {
					key = sysenv.NormalizeProjectPath(path)
					if resolved, err := projectKey(path); err == nil {
						key = resolved
					}
					entry := tables[key]
					entry.body = offset
					tables[key] = entry
				}
			}
		} else if key != "" {
			if m := trustLine.FindStringSubmatch(line); m != nil {
				entry := tables[key]
				entry.hasTrust = true
				if value := trustValue.FindStringSubmatch(m[1]); value != nil {
					parsed, err := quotedValue(value[2], value[3])
					if err == nil && (parsed == Untrusted || parsed == Trusted && entry.trust != Untrusted) {
						entry.trust = parsed
					}
				}
				tables[key] = entry
			}
		}
	}
	return tables, multiline == ""
}

// Skip multiline strings so example tables in Codex instructions cannot grant trust.
func multilineDelimiter(line, delimiter string) string {
	for i := 0; i < len(line); i++ {
		if delimiter != "" {
			if delimiter == `"""` && line[i] == '\\' {
				i++
			} else if strings.HasPrefix(line[i:], delimiter) {
				i += len(delimiter) - 1
				delimiter = ""
			}
			continue
		}
		switch line[i] {
		case '#':
			return ""
		case '\'', '"':
			quote := line[i]
			triple := strings.Repeat(string(quote), 3)
			if strings.HasPrefix(line[i:], triple) {
				delimiter = triple
				i += 2
				continue
			}
			for i++; i < len(line) && line[i] != quote; i++ {
				if quote == '"' && line[i] == '\\' {
					i++
				}
			}
		}
	}
	return delimiter
}

func lookup(root string, tables map[string]table) string {
	for path := root; ; path = filepath.Dir(path) {
		if entry := tables[path]; entry.hasTrust {
			if entry.trust != "" {
				return entry.trust
			}
			return Unknown
		}
		if filepath.Dir(path) == path {
			return Unknown
		}
	}
}
