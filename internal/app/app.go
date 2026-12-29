package app

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
	"github.com/withnic/reifu/internal/template"
)

type CLI struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Presets        template.Presets
	// WorkDir overrides the current working directory when nonempty (used in tests).
	WorkDir string
	// HomeDir overrides os.UserHomeDir when nonempty (used in tests).
	HomeDir string
	// CacheDir overrides the folder of agent-limits.json and
	// gate-approvals.json when nonempty (used in tests).
	CacheDir string
	updates  *updateOptions
	verify   *verifyOptions
	psWatch  *psWatchOptions
}

const usage = `Usage: reifu <command> [options]

Commands:
  new <dir>      Create a new project directory from a preset
  init [dir]     Initialize reifu in an existing directory
  link [dir]     Verify or rebuild skill links and links.targets (legacy AGENTS.md links)
  sync [dir]     Compile .reifu.jsonc to agent configs and detect drift
  sandbox        Show or change agent network access (network [on|off])
  codex          Register project trust in Codex (trust [dir])
  trust [dir]    Check and register project trust in every agent (--agent, --dry-run)
  worktree       Manage Git worktrees (add, list, remove, open, sync-root)
  limits         Show agents at their usage limit or clear one (clear <agent>)
  gate           Show the gate commands or approve them (approve)
  status [dir]   Show environment, link, and sync status (--json, --quiet)
  preset         List, export, or apply presets (apply <name> [dir] [--dry-run] [--json])
  subagent       Configure opt-in Antigravity subagent and delegation rules in CORE.md (AGENTS.md in older projects) (init [dir])
  hook           Run cross-platform agent hooks (verify)
  scan [dir]     Check changes or unpushed commits for secrets and personal information
  run [dir]      Execute phases (no-review by default; --review, --no-hooks, --verbose, --json, --stream-json, --on-finish)
  ps [dir]       List currently running reifu processes (--watch, --interval, --json)
  cancel [id]    Cancel a running reifu process ([id|pid|dir], --all, --force, --wait)
  feature        Design a feature, review its spec, and create implementation phases
  spec           Review specifications and designs for pending phases (review [dir])
  logs [dir]     Show phase run history, logs, and reviews
  lessons        Show review lessons or extract them from review history (show, extract; alias: lesson)
  phase          List project-wide phase status and commits or mark phases completed/pending (list, mark, unmark)
  version        Show version and build commit hash (--check, --json)
  update         Install the latest release (--dry-run, --json)
  help [cmd]     Show help for reifu or a specific command

JSON output is also available for new, init, link, sync, sandbox network, codex trust, trust, limits, gate, preset list, preset apply, subagent init, spec review, ps, cancel, and phase.`

func jsonEncoder(w io.Writer) *json.Encoder {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder
}

func writeJSON(w io.Writer, v any) error {
	if err := jsonEncoder(w).Encode(v); err != nil {
		return fmt.Errorf("write JSON: %w", err)
	}
	return nil
}

func (c CLI) Run(args []string) model.ExitCode {
	err := c.run(args)
	if errors.Is(err, flag.ErrHelp) {
		return model.ExitOK
	}
	if err != nil && err.Error() != "" {
		fmt.Fprintln(c.Stderr, err)
	}
	return model.ExitCodeOf(err)
}

func (c CLI) run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "-h", "--help":
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	case "-v", "--version", "version":
		return c.version(args[1:])
	case "update":
		return c.update(args[1:])
	case "help":
		return c.help(args[1:])
	case "new":
		return c.newProject(args[1:])
	case "init":
		return c.initProject(args[1:])
	case "link":
		return c.link(args[1:])
	case "sync":
		return c.sync(args[1:])
	case "sandbox":
		return c.sandbox(args[1:])
	case "codex":
		return c.codex(args[1:])
	case "trust":
		return c.trust(args[1:])
	case "worktree":
		return c.worktree(args[1:])
	case "limits":
		return c.limits(args[1:])
	case "gate":
		return c.gateCommand(args[1:])
	case "status":
		return c.status(args[1:])
	case "preset":
		return c.preset(args[1:])
	case "subagent":
		return c.subagent(args[1:])
	case "hook":
		return c.hook(args[1:])
	case "scan":
		return c.scanChanges(args[1:])
	case "run":
		return c.runPhases(args[1:])
	case "ps":
		return c.ps(args[1:])
	case "cancel":
		return c.cancel(args[1:])
	case "feature":
		return c.feature(args[1:])
	case "spec":
		return c.spec(args[1:])
	case "logs":
		return c.logs(args[1:])
	case "lessons", "lesson":
		return c.lessons(args[1:])
	case "phase":
		return c.phase(args[1:])
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func (c CLI) help(args []string) error {
	if len(args) == 0 {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	switch args[0] {
	case "lessons":
		if len(args) == 1 {
			return c.lessons([]string{"--help"})
		}
		switch args[1] {
		case "show", "extract":
			return c.lessons([]string{args[1], "--help"})
		default:
			return fmt.Errorf("unknown lessons command %q", args[1])
		}
	case "new", "init", "link", "sync", "status", "version", "update", "run", "ps", "cancel", "feature", "logs", "scan", "limits", "gate", "trust":
		return c.run([]string{args[0], "--help"})
	case "preset", "subagent", "hook", "phase", "sandbox", "codex", "spec", "worktree":
		if len(args) >= 2 {
			return c.run([]string{args[0], args[1], "--help"})
		}
		return c.run([]string{args[0], "--help"})
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func (c CLI) flags(command, operands string) *flag.FlagSet {
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	// Suppress automatic usage writes on parse errors so stdout stays clean (especially for --json).
	f.Usage = func() {}
	return f
}

func (c CLI) printUsage(f *flag.FlagSet, command, operands string) {
	if operands != "" {
		fmt.Fprintf(c.Stdout, "Usage: reifu %s [options] %s\n", command, operands)
	} else {
		fmt.Fprintf(c.Stdout, "Usage: reifu %s [options]\n", command)
	}
	f.SetOutput(c.Stdout)
	f.PrintDefaults()
	f.SetOutput(io.Discard)
}

// parseFlags accepts options on either side of positional operands.
func (c CLI) parseFlags(f *flag.FlagSet, command, operandsUsage string, args []string) ([]string, error) {
	var flags, operands []string
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			operands = append(operands, args...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			operands = append(operands, arg)
			continue
		}
		flags = append(flags, arg)
		name, _, inline := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if opt := f.Lookup(name); opt != nil && !inline {
			if b, ok := opt.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				continue
			}
			if len(args) > 0 {
				flags = append(flags, args[0])
				args = args[1:]
			}
		}
	}
	if err := f.Parse(flags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			c.printUsage(f, command, operandsUsage)
		}
		return nil, err
	}
	return operands, nil
}

func (c CLI) resolveDir(dir string) (string, error) {
	if dir == "" {
		if c.WorkDir != "" {
			return filepath.Abs(c.WorkDir)
		}
		return filepath.Abs(".")
	}
	if !filepath.IsAbs(dir) && c.WorkDir != "" {
		return filepath.Abs(filepath.Join(c.WorkDir, dir))
	}
	return filepath.Abs(dir)
}

func (c CLI) projectRoot(f *flag.FlagSet, command string, args []string) (string, error) {
	operands, err := c.parseFlags(f, command, "[dir]", args)
	if err != nil {
		return "", err
	}
	switch len(operands) {
	case 0:
		return c.resolveDir("")
	case 1:
		return c.resolveDir(operands[0])
	default:
		return "", errors.New("expected at most one project directory")
	}
}

// rejectHomeDir blocks operating directly on the user's home directory so global
// agent directories (~/.claude, ~/.codex, ~/.gemini) can never be touched.
func (c CLI) rejectHomeDir(root string) error {
	home := c.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
	}
	homeAbs, err := filepath.Abs(home)
	if err != nil {
		return nil
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	homeResolved := homeAbs
	if resolved, err := sysenv.ResolvePath(homeAbs); err == nil {
		homeResolved = resolved
	}
	rootResolved := rootAbs
	if resolved, err := sysenv.ResolvePath(rootAbs); err == nil {
		rootResolved = resolved
	}
	if sameDirPath(homeAbs, rootAbs) || sameDirPath(homeResolved, rootResolved) {
		return fmt.Errorf("refusing to operate directly in user home directory %q; global agent settings are out of scope", root)
	}
	return nil
}

func sameDirPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return false
}

func readRegular(root, target string) ([]byte, error) {
	if err := fsx.ValidateWithinRoot(root, target); err != nil {
		return nil, err
	}
	file := filepath.Join(root, filepath.FromSlash(target))
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", file, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	return data, nil
}
