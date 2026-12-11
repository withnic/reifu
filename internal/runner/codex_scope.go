package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const (
	// codexProbeOutputLimit caps the stdout read from each probe (spec 041 §2.2).
	codexProbeOutputLimit = 1 << 20
	// codexConfigLimit caps how much of .codex/config.toml is read.
	codexConfigLimit = 1 << 20
	// codexProbeStderrLimit keeps only the head of stderr for the warning.
	codexProbeStderrLimit = 4 << 10
	// codexProbeReasonLimit is the maximum length of the warning's reason.
	codexProbeReasonLimit = 200
)

var (
	// codexProbeTimeout bounds each probe; tests replace it or the runner.
	codexProbeTimeout = 10 * time.Second
	// codexProbeRunner starts the probes; tests replace it to avoid processes.
	codexProbeRunner codexProbeFunc = runCodexProbe

	codexFeaturesArgs = []string{"features", "list"}
	codexMCPListArgs  = []string{"mcp", "list", "--json"}

	codexServerNamePattern  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	codexProjectServerTable = regexp.MustCompile(`^\[mcp_servers\.([A-Za-z0-9_-]+)\]$`)
)

// codexProbeRequest is one fixed Codex invocation used to inspect its features
// or MCP servers. Dir is the project root and Env is agentEnvironment's result.
type codexProbeRequest struct {
	Executable string
	Args       []string
	Dir        string
	Env        []string
}

// codexProbeFunc runs a probe and returns its stdout. It must honour ctx.
type codexProbeFunc func(ctx context.Context, req codexProbeRequest) ([]byte, error)

// codexScope holds what is needed to build the Codex scope arguments.
type codexScope struct {
	Root        string
	Executable  string
	Config      model.RunnerConfig
	Run         codexProbeFunc
	Timeout     time.Duration
	Diagnostics io.Writer
}

// codexScopeArgs inspects the resolved Codex executable and returns the
// arguments that go before "-": --disable for known features in
// runner.tools.codex_disable, then -c mcp_servers.<name>.enabled=false for
// enabled servers unless global_mcp is set (spec 041 §2.2). A failed probe adds
// nothing for its part and writes one warning line.
func codexScopeArgs(ctx context.Context, s codexScope) []string {
	if s.Run == nil {
		s.Run = runCodexProbe
	}
	if s.Diagnostics == nil {
		s.Diagnostics = io.Discard
	}
	env := codexProbeEnvironment(s.Executable, s.Root)
	var args []string
	if disable := s.Config.EffectiveCodexDisable(); len(disable) > 0 {
		out, err := s.probe(ctx, codexFeaturesArgs, env)
		if err != nil {
			s.warn("features", err)
		} else {
			known := codexFeatureNames(out)
			for _, name := range disable {
				if known[name] {
					args = append(args, "--disable", name)
				}
			}
		}
	}
	if s.Config.EffectiveGlobalMCP() {
		return args
	}
	out, err := s.probe(ctx, codexMCPListArgs, env)
	if err != nil {
		s.warn("mcp servers", err)
		return args
	}
	var servers []struct {
		Name    string `json:"name"`
		Enabled *bool  `json:"enabled"`
	}
	if err := json.Unmarshal(out, &servers); err != nil {
		s.warn("mcp servers", fmt.Errorf("parse JSON: %w", err))
		return args
	}
	var project map[string]bool
	if s.Config.EffectiveProjectMCP() {
		project, err = codexProjectServers(s.Root)
		if err != nil {
			s.warn("mcp servers", err)
		}
	}
	for _, server := range servers {
		if server.Enabled != nil && !*server.Enabled {
			continue
		}
		if !codexServerNamePattern.MatchString(server.Name) {
			fmt.Fprintf(s.Diagnostics, "warning: codex MCP server %q has an unsupported name; it was not disabled\n", truncateReason(server.Name))
			continue
		}
		if project[server.Name] {
			continue
		}
		args = append(args, "-c", "mcp_servers."+server.Name+".enabled=false")
	}
	return args
}

func (s codexScope) probe(ctx context.Context, args []string, env []string) ([]byte, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = codexProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := s.Run(probeCtx, codexProbeRequest{Executable: s.Executable, Args: slices.Clone(args), Dir: s.Root, Env: slices.Clone(env)})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("timed out after %s", timeout)
		}
		return nil, err
	}
	if len(out) > codexProbeOutputLimit {
		return nil, fmt.Errorf("output exceeds %d bytes", codexProbeOutputLimit)
	}
	return out, nil
}

func (s codexScope) warn(part string, err error) {
	fmt.Fprintf(s.Diagnostics, "warning: could not inspect codex %s: %s\n", part, truncateReason(err.Error()))
}

// codexProbeEnvironment is the environment the agent itself gets.
func codexProbeEnvironment(executable, root string) []string {
	cmd := exec.Command(executable)
	cmd.Dir = root
	return agentEnvironment(cmd)
}

// runCodexProbe starts the probe without a shell, with empty stdin, reading at
// most codexProbeOutputLimit+1 bytes of stdout.
func runCodexProbe(ctx context.Context, req codexProbeRequest) ([]byte, error) {
	cmd := exec.CommandContext(ctx, req.Executable, req.Args...)
	cmd.Dir = req.Dir
	cmd.Env = req.Env
	cmd.Stdin = nil
	// Do not wait for grandchildren holding the pipes after the deadline.
	cmd.WaitDelay = time.Second
	stdout := &limitedBuffer{limit: codexProbeOutputLimit + 1}
	stderr := &limitedBuffer{limit: codexProbeStderrLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		if detail := strings.TrimSpace(stderr.buf.String()); detail != "" {
			return nil, fmt.Errorf("%w: %s", err, detail)
		}
		return nil, err
	}
	if stdout.overflow {
		return nil, fmt.Errorf("output exceeds %d bytes", codexProbeOutputLimit)
	}
	return stdout.buf.Bytes(), nil
}

// limitedBuffer keeps the first limit bytes and drops the rest so the child
// never blocks on a full pipe.
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
			b.overflow = true
		} else {
			b.buf.Write(p)
		}
	} else if len(p) > 0 {
		b.overflow = true
	}
	return len(p), nil
}

// codexFeatureNames takes the first whitespace-separated column of each line
// of `codex features list`.
func codexFeatureNames(out []byte) map[string]bool {
	names := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if fields := strings.Fields(line); len(fields) > 0 {
			names[fields[0]] = true
		}
	}
	return names
}

// codexProjectServers returns the servers declared as [mcp_servers.<name>] in
// <root>/.codex/config.toml. A missing file, a link, a directory or a .codex
// outside the root means no project servers; only an oversized or unreadable
// file is an error (the caller warns and stops every server).
func codexProjectServers(root string) (map[string]bool, error) {
	if err := fsx.ValidateWithinRoot(root, ".codex"); err != nil {
		return nil, nil
	}
	path := filepath.Join(root, ".codex", "config.toml")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open .codex/config.toml: %w", err)
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !opened.Mode().IsRegular() {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, codexConfigLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read .codex/config.toml: %w", err)
	}
	if len(data) > codexConfigLimit {
		return nil, fmt.Errorf(".codex/config.toml exceeds %d bytes", codexConfigLimit)
	}
	servers := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if m := codexProjectServerTable.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			servers[m[1]] = true
		}
	}
	return servers, nil
}

// truncateReason keeps the first line, cut to codexProbeReasonLimit bytes.
func truncateReason(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i]) + " ..."
	}
	if len(s) > codexProbeReasonLimit {
		cut := codexProbeReasonLimit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "..."
	}
	return s
}

// isBuiltinCodex reports whether a is the built-in codex command.
func isBuiltinCodex(a AgentCommand) bool {
	return !a.IsCustom && a.Name == "codex"
}

// withCodexScope inserts args before the trailing "-" of the built-in codex
// command; custom and other agents are returned unchanged.
func withCodexScope(a AgentCommand, args []string) AgentCommand {
	if len(args) == 0 || !isBuiltinCodex(a) {
		return a
	}
	at := len(a.Argv)
	if i := slices.Index(a.Argv, "-"); i > 0 {
		at = i
	}
	argv := make([]string, 0, len(a.Argv)+len(args))
	argv = append(argv, a.Argv[:at]...)
	argv = append(argv, args...)
	argv = append(argv, a.Argv[at:]...)
	a.Argv = argv
	return a
}

// probeCodexScope inspects Codex once with the resolved executable and applies
// the result to the built-in codex implementer and reviewer of this execution.
func (e *execution) probeCodexScope(ctx context.Context, executable string) {
	e.codexScope = codexScopeArgs(ctx, codexScope{Root: e.Root, Executable: executable, Config: e.Config.Runner,
		Run: codexProbeRunner, Timeout: codexProbeTimeout, Diagnostics: e.Diagnostics})
	e.implementer = withCodexScope(e.implementer, e.codexScope)
	e.reviewer = withCodexScope(e.reviewer, e.codexScope)
}

// probeCodexFor probes with the first resolved built-in codex path among the
// agents this execution needs; it does nothing when none uses Codex.
func (e *execution) probeCodexFor(ctx context.Context, needImplementer, needReviewer bool) {
	switch {
	case needImplementer && isBuiltinCodex(e.implementer) && e.implementPath != "":
		e.probeCodexScope(ctx, e.implementPath)
	case needReviewer && isBuiltinCodex(e.reviewer) && e.reviewPath != "":
		e.probeCodexScope(ctx, e.reviewPath)
	}
}
