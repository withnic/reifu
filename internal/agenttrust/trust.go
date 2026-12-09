// Package agenttrust reads and explicitly updates each agent's project trust
// (spec 018). Codex is handled by package codextrust.
package agenttrust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	Trusted     = codextrust.Trusted
	Untrusted   = codextrust.Untrusted
	Unknown     = codextrust.Unknown
	NotRequired = "not_required"

	Claude = "claude"
	Codex  = "codex"
	Gemini = "gemini"
	Agy    = "agy"
)

// Agents lists the built-in agents in output order.
var Agents = []string{Claude, Codex, Gemini, Agy}

// Store locates and edits the agents' per-user trust records. Tests point Home
// at a temporary directory.
type Store struct {
	Home      string
	Getenv    func(string) string
	ReadFile  func(string) ([]byte, error)
	WriteFile func(dir, name string, data []byte) error
	Codex     codextrust.Store
}

func DefaultStore(home string) Store {
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return Store{
		Home:      home,
		Getenv:    os.Getenv,
		ReadFile:  readFile,
		WriteFile: fsx.WriteFileAtomicPreservingBytes,
		Codex:     codextrust.DefaultStore(home),
	}
}

func readFile(path string) ([]byte, error) {
	file, err := fsx.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(file)
	return data, errors.Join(err, file.Close())
}

// Result is one agent's outcome of `reifu trust`.
type Result struct {
	Agent      string `json:"agent"`
	Trust      string `json:"trust"`
	Changed    bool   `json:"changed"`
	ConfigPath string `json:"config_path,omitempty"`
	BackupPath string `json:"backup_path,omitempty"`
	Addition   string `json:"addition,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Targets returns the agents whose trust matters for a project: the configured
// sync targets, plus Antigravity when its CLI settings folder exists.
func (s Store) Targets(configured []string) []string {
	var targets []string
	for _, agent := range Agents {
		switch {
		case agent == Agy:
			if info, err := os.Stat(filepath.Join(s.Home, ".gemini", "antigravity-cli")); err == nil && info.IsDir() {
				targets = append(targets, agent)
			}
		case slices.Contains(configured, agent):
			targets = append(targets, agent)
		}
	}
	return targets
}

// Check returns trusted, untrusted, unknown or not_required. Unreadable or
// unparsable records are unknown.
func (s Store) Check(agent, root string) string {
	if agent == Codex {
		return s.Codex.Check(root)
	}
	file, ok := s.file(agent)
	if !ok {
		return Unknown
	}
	key, err := resolve(root)
	if err != nil {
		return Unknown
	}
	if agent == Claude {
		if common := ClaudeWorktreeKey(key); common != "" {
			key = common
		}
	}
	if file.required != nil {
		required, err := file.required(s)
		if err != nil {
			return Unknown
		}
		if !required {
			return NotRequired
		}
	}
	data, err := s.ReadFile(file.path(s))
	if err != nil {
		return Unknown
	}
	members, err := objectMembers(data)
	if err != nil {
		return Unknown
	}
	return file.decide(members, key)
}

// Trust registers root for agent unless it is already trusted or trust is not
// required. Explicit distrust is never overwritten.
func (s Store) Trust(agent, root string, dryRun bool) (Result, error) {
	info, err := os.Stat(root)
	if err != nil {
		return Result{Agent: agent, Trust: Unknown}, fmt.Errorf("stat project directory %q: %w", root, err)
	}
	if !info.IsDir() {
		return Result{Agent: agent, Trust: Unknown}, fmt.Errorf("project path %q is not a directory", root)
	}
	if agent == Codex {
		r, err := s.Codex.Trust(root, dryRun)
		return Result{Agent: agent, Trust: r.Trust, Changed: r.Changed, ConfigPath: r.ConfigPath, BackupPath: r.BackupPath, Addition: r.Addition}, err
	}
	file, ok := s.file(agent)
	if !ok {
		return Result{Agent: agent, Trust: Unknown}, fmt.Errorf("unknown agent %q (use %s)", agent, strings.Join(Agents, ", "))
	}
	key, err := resolve(root)
	if err != nil {
		return Result{Agent: agent, Trust: Unknown}, fmt.Errorf("resolve project directory: %w", err)
	}
	keys := []string{key}
	if agent == Claude {
		if common := ClaudeWorktreeKey(key); common != "" && !samePath(key, common) {
			keys = append(keys, common)
		}
	}
	configPath := file.path(s)
	result := Result{Agent: agent, Trust: Unknown, ConfigPath: configPath}
	if file.required != nil {
		required, err := file.required(s)
		if err != nil {
			return result, err
		}
		if !required {
			result.Trust = NotRequired
			return result, nil
		}
	}
	// plan reads the current record and returns the rewritten file, or nil when trusted.
	plan := func() (original, updated []byte, err error) {
		data, err := s.ReadFile(configPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%s の設定（%s）を読めません: %w", file.label, configPath, err)
		}
		members, err := objectMembers(data)
		if err != nil {
			return nil, nil, fmt.Errorf("%s の設定（%s）を解析できません: %w", file.label, configPath, err)
		}
		var additions strings.Builder
		for _, key := range keys {
			switch result.Trust = file.decide(members, key); result.Trust {
			case Trusted:
				continue
			case Untrusted:
				return nil, nil, fmt.Errorf("%s の設定でこのプロジェクトは信頼しないことになっています（%s）。変えるときは自分で直してください", file.label, configPath)
			}
			var addition string
			members, addition, err = file.add(members, key)
			if err != nil {
				return nil, nil, fmt.Errorf("%s の設定（%s）: %w", file.label, configPath, err)
			}
			additions.WriteString(addition)
		}
		result.Addition = additions.String()
		if result.Addition == "" {
			return data, nil, nil
		}
		updated, err = render(members, data, file.newline)
		return data, updated, err
	}
	if _, updated, err := plan(); err != nil || dryRun || updated == nil {
		return result, err
	}
	result.Addition = ""
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return result, fmt.Errorf("create %s config directory %q: %w", file.label, dir, err)
	}
	name := filepath.Base(configPath)
	err = fsx.WithNamedFileLock(dir, name+".reifu-lock", func() error {
		// Claude Code rewrites ~/.claude.json while it runs, so the entry is
		// checked after writing and written once more if it was lost.
		for attempt := 0; attempt < 2; attempt++ {
			original, updated, err := plan()
			result.Addition = ""
			if err != nil || updated == nil {
				return err
			}
			if len(original) != 0 {
				if err := s.WriteFile(dir, name+".reifu-backup", original); err != nil {
					return err
				}
				result.BackupPath = filepath.Join(dir, name+".reifu-backup")
			}
			if err := s.WriteFile(dir, name, updated); err != nil {
				return err
			}
			current, readErr := s.ReadFile(configPath)
			members, parseErr := objectMembers(current)
			if readErr == nil && parseErr == nil && !slices.ContainsFunc(keys, func(key string) bool {
				return file.decide(members, key) != Trusted
			}) {
				result.Trust, result.Changed = Trusted, true
				return nil
			}
		}
		result.Trust = Unknown
		return fmt.Errorf("%s の設定（%s）に書いた信頼が、別のプロセスに消されました。%s を閉じてからやり直してください", file.label, configPath, file.label)
	})
	return result, err
}

type trustFile struct {
	label    string
	newline  bool
	path     func(Store) string
	required func(Store) (bool, error)
	decide   func(members []member, key string) string
	add      func(members []member, key string) ([]member, string, error)
}

func (s Store) file(agent string) (trustFile, bool) {
	switch agent {
	case Claude:
		return claudeFile, true
	case Gemini:
		return geminiFile, true
	case Agy:
		return agyFile, true
	}
	return trustFile{}, false
}

var claudeFile = trustFile{
	label: "Claude Code",
	path: func(s Store) string {
		if dir := s.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
			return filepath.Join(dir, ".claude.json")
		}
		return filepath.Join(s.Home, ".claude.json")
	},
	decide: func(members []member, key string) string {
		for _, m := range members {
			if m.key != "projects" {
				continue
			}
			projects, err := objectMembers(m.value)
			if err != nil {
				return Unknown
			}
			// Claude Code reads only the project's own key: a trusted parent
			// folder does not trust the folders inside it.
			for _, project := range projects {
				if !samePath(key, project.key) {
					continue
				}
				var entry struct {
					HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
				}
				if json.Unmarshal(project.value, &entry) == nil && entry.HasTrustDialogAccepted {
					return Trusted
				}
			}
		}
		return Unknown
	},
	add: func(members []member, key string) ([]member, string, error) {
		name := filepath.ToSlash(key)
		members, err := upsert(members, "projects", exact, func(old json.RawMessage, found bool) (json.RawMessage, error) {
			return updateObject(old, found, "projects", func(projects []member) ([]member, error) {
				return upsert(projects, name, samePath, func(old json.RawMessage, found bool) (json.RawMessage, error) {
					return updateObject(old, found, name, func(entry []member) ([]member, error) {
						return upsert(entry, "hasTrustDialogAccepted", exact, func(json.RawMessage, bool) (json.RawMessage, error) {
							return json.RawMessage("true"), nil
						})
					})
				})
			})
		})
		return members, fmt.Sprintf("projects[%q].hasTrustDialogAccepted = true\n", name), err
	},
}

var geminiFile = trustFile{
	label: "Gemini CLI",
	path: func(s Store) string {
		if file := s.Getenv("GEMINI_CLI_TRUSTED_FOLDERS_PATH"); file != "" {
			return file
		}
		return filepath.Join(s.Home, ".gemini", "trustedFolders.json")
	},
	required: func(s Store) (bool, error) {
		path := filepath.Join(s.Home, ".gemini", "settings.json")
		data, err := s.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("Gemini CLI の設定（%s）を読めません: %w", path, err)
		}
		var settings struct {
			Security struct {
				FolderTrust struct {
					Enabled bool `json:"enabled"`
				} `json:"folderTrust"`
			} `json:"security"`
		}
		if err := jsonc.Unmarshal(data, &settings); err != nil {
			return false, fmt.Errorf("Gemini CLI の設定（%s）を解析できません: %w", path, err)
		}
		return settings.Security.FolderTrust.Enabled, nil
	},
	decide: func(members []member, key string) string {
		// The most specific rule wins. TRUST_PARENT trusts the folder that contains the key.
		decision, best := Unknown, -1
		for _, m := range members {
			var level string
			if json.Unmarshal(m.value, &level) != nil {
				continue
			}
			scope, trust := m.key, ""
			switch level {
			case "TRUST_FOLDER":
				trust = Trusted
			case "TRUST_PARENT":
				scope, trust = path.Dir(filepath.ToSlash(m.key)), Trusted
			case "DO_NOT_TRUST":
				trust = Untrusted
			default:
				continue
			}
			if length := len(normalize(scope)); within(key, scope) && (length > best || (length == best && trust == Untrusted)) {
				decision, best = trust, length
			}
		}
		return decision
	},
	add: func(members []member, key string) ([]member, string, error) {
		name := filepath.ToSlash(key)
		if foldCase {
			name = strings.ToLower(name)
		}
		members, err := upsert(members, name, samePath, func(json.RawMessage, bool) (json.RawMessage, error) {
			return json.RawMessage(`"TRUST_FOLDER"`), nil
		})
		return members, fmt.Sprintf("%q: \"TRUST_FOLDER\"\n", name), err
	},
}

var agyFile = trustFile{
	label:   "Antigravity",
	newline: true,
	path: func(s Store) string {
		return filepath.Join(s.Home, ".gemini", "antigravity-cli", "settings.json")
	},
	decide: func(members []member, key string) string {
		for _, m := range members {
			var workspaces []string
			if m.key != "trustedWorkspaces" || json.Unmarshal(m.value, &workspaces) != nil {
				continue
			}
			for _, workspace := range workspaces {
				if within(key, workspace) {
					return Trusted
				}
			}
		}
		return Unknown
	},
	add: func(members []member, key string) ([]member, string, error) {
		members, err := upsert(members, "trustedWorkspaces", exact, func(old json.RawMessage, found bool) (json.RawMessage, error) {
			var workspaces []string
			if found {
				if err := json.Unmarshal(old, &workspaces); err != nil {
					return nil, errors.New("trustedWorkspaces is not a list of paths")
				}
			}
			return marshal(append(workspaces, key))
		})
		return members, fmt.Sprintf("trustedWorkspaces += %q\n", key), err
	},
}

var foldCase = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

func resolve(root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return sysenv.ResolvePath(root)
}

// ClaudeWorktreeKey returns the shared Claude trust key for a linked Git worktree.
func ClaudeWorktreeKey(root string) string {
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	gitDir, common, ok := strings.Cut(strings.TrimRight(string(out), "\r\n"), "\n")
	if !ok || strings.Contains(common, "\n") {
		return ""
	}
	local, localErr := resolve(strings.TrimSuffix(gitDir, "\r"))
	shared, sharedErr := resolve(common)
	if localErr != nil || sharedErr != nil || samePath(local, shared) {
		return ""
	}
	return shared
}

// normalize compares paths with "/" separators, without a trailing separator,
// and case-insensitively where the file system is.
func normalize(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if foldCase {
		p = strings.ToLower(p)
	}
	return p
}

func samePath(a, b string) bool { return normalize(a) == normalize(b) }

// within reports whether child is parent or inside it.
func within(child, parent string) bool {
	child, parent = normalize(child), normalize(parent)
	return parent != "" && (child == parent || strings.HasPrefix(child, parent+"/"))
}
