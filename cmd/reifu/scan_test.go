package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
)

func testScanKey() string { return "gh" + "p_" + strings.Repeat("a", 32) + "3f9a" }

func scanTestRepository(t *testing.T) cliTest {
	s := phaseCLI(t)
	s.homeDir = "C:/" + "Users/test-resident"
	t.Setenv("USERPROFILE", s.homeDir)
	t.Setenv("HOME", "/home/"+"test-resident")
	t.Setenv("USERNAME", "test-resident")
	t.Setenv("USER", "test-resident")
	return s
}

func TestScanWorktreeCLI(t *testing.T) {
	s := scanTestRepository(t)
	key := testScanKey()
	s.write(".gitignore", "ignored.txt\n")
	s.write("tracked.txt", key+"\nkeep\n"+key+"\n")
	s.write("modified.txt", "one\n")
	s.write("renamed.txt", key+"\n")
	s.git("add", ".")
	s.git("commit", "-qm", "baseline")

	s.write("tracked.txt", key+"\nkeep\nadded\n")
	s.git("add", "tracked.txt")
	s.write("modified.txt", "one\nnew\n"+key+"\n")
	s.write("ignored.txt", key+"\n")
	s.write("証拠 file.txt", "a\n"+key+"\n")
	s.git("add", "証拠 file.txt")
	s.git("mv", "renamed.txt", "moved.txt")
	s.write("home.txt", s.homeDir+"\n")
	s.write("binary.png", "\x00"+key)
	s.write("binary.pfx", "\x00"+key)
	s.write(".env.example", "safe example\n")
	s.write("mail.txt", "name"+"@mail.project.dev\n")
	s.write("suppressed.txt", "name"+"@mail.project.dev reifu:allow-secret\n")
	if err := os.MkdirAll(filepath.Join(s.root, ".reifu", "runs"), 0755); err != nil {
		t.Fatal(err)
	}
	s.write(".reifu/runs/log.txt", key+"\n")

	index := s.git("diff", "--cached", "--raw", "-z")
	out, stderr := s.run(model.ExitDrift, "scan", "--json")
	var result scan.Result
	parseCLIJSON(t, out, &result)
	if result.Target != "worktree" || result.Commits != 0 || result.Errors != 4 || result.Warnings != 1 || stderr != "" {
		t.Fatalf("unexpected result: %+v, stderr=%q", result, stderr)
	}
	want := map[string]int{"modified.txt": 3, "証拠 file.txt": 2, "home.txt": 1, "binary.pfx": 0, "mail.txt": 1}
	for _, f := range result.Findings {
		if n, ok := want[f.Path]; !ok || f.Line != n {
			t.Errorf("unexpected finding: %+v", f)
		}
		delete(want, f.Path)
	}
	if len(want) != 0 || strings.Contains(out, key) || strings.Contains(out, s.homeDir) || index != s.git("diff", "--cached", "--raw", "-z") {
		t.Fatal("missing findings, exposed values, or modified Git index")
	}
	out, _ = s.run(model.ExitDrift, "scan")
	contains(t, out, "ghp_****…3f9a")
	contains(t, out, "4 error, 1 warning")
	s.run(model.ExitGeneral, "scan", "--range", "HEAD..HEAD", "--unpushed")
	s.run(model.ExitGeneral, "scan", "--range=")
	s.run(model.ExitGeneral, "scan", t.TempDir())
	out, _ = s.run(model.ExitOK, "help", "scan")
	contains(t, out, "-unpushed")
}

func TestScanCommitHistoryCLI(t *testing.T) {
	s := scanTestRepository(t)
	s.git("branch", "-M", "main")
	s.git("switch", "-qc", "feature")
	s.write("temporary.txt", testScanKey()+"\n")
	s.git("add", "temporary.txt")
	s.git("commit", "-qm", "introduce a value")
	introduced := s.git("rev-parse", "--short", "HEAD")
	s.remove("temporary.txt")
	s.git("add", "-u")
	s.git("commit", "-qm", "remove the value")
	for _, args := range [][]string{{"--unpushed"}, {"--range", "main..HEAD"}} {
		out, _ := s.run(model.ExitDrift, append([]string{"scan", "--json"}, args...)...)
		var result scan.Result
		parseCLIJSON(t, out, &result)
		if result.Range != "main..HEAD" || result.Commits != 2 || result.Errors != 1 || result.Warnings != 0 ||
			result.Findings[0].Commit != introduced || strings.Contains(out, testScanKey()) {
			t.Fatalf("unexpected history: %+v", result)
		}
	}
	s.git("update-ref", "refs/remotes/origin/trunk", "HEAD^")
	s.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	out, _ := s.run(model.ExitOK, "scan", "--unpushed", "--json")
	contains(t, out, "origin/trunk..HEAD")
	s.git("config", "branch.feature.remote", ".")
	s.git("config", "branch.feature.merge", "refs/heads/main")
	out, _ = s.run(model.ExitDrift, "scan", "--unpushed", "--json")
	contains(t, out, "main..HEAD")
	contains(t, out, `"commits":2`)
	s.git("branch", "-m", "main", "base")
	s.git("config", "--remove-section", "branch.feature")
	s.git("symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	s.run(model.ExitGeneral, "scan", "--unpushed", "--json")
}

func TestScanSkipsRuntimePathsWithoutGitignoreCLI(t *testing.T) {
	s := scanTestRepository(t)
	if _, err := os.Stat(filepath.Join(s.root, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("test repository must not ignore runtime paths: %v", err)
	}
	key := testScanKey()
	for _, dir := range []string{".reifu/go-cache", "docs"} {
		if err := os.MkdirAll(filepath.Join(s.root, filepath.FromSlash(dir)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	// The runner never stages these paths, so they must not block its commits.
	for _, name := range []string{".reifu/go-cache/x.txt", ".reifu.run.json", ".reifu.state.json", ".reifu.tmp.1", "BLOCKED_REPORT.md"} {
		s.write(name, key+"\n")
	}
	s.write("docs/BLOCKED_REPORT.md", key+"\n")
	out, _ := s.run(model.ExitDrift, "scan", "--json")
	var result scan.Result
	parseCLIJSON(t, out, &result)
	if result.Errors != 1 || result.Findings[0].Path != "docs/BLOCKED_REPORT.md" {
		t.Fatalf("unexpected runtime path result: %+v", result)
	}
	// A runtime file that was committed anyway is still reported in history.
	s.git("add", ".reifu.state.json")
	s.git("commit", "-qm", "commit runtime state")
	out, _ = s.run(model.ExitDrift, "scan", "--json", "--range", "HEAD^..HEAD")
	result = scan.Result{}
	parseCLIJSON(t, out, &result)
	if result.Errors != 1 || result.Findings[0].Path != ".reifu.state.json" {
		t.Fatalf("unexpected committed runtime path result: %+v", result)
	}
}

func TestScanUnbornAndMissingGitCLI(t *testing.T) {
	s := cliTest{t: t, root: t.TempDir()}
	s.workDir = s.root
	s.git("init", "-q")
	s.write("staged.txt", "first\n"+testScanKey()+"\n")
	s.git("add", "staged.txt")
	s.write("untracked.txt", testScanKey()+"\n")
	out, _ := s.run(model.ExitDrift, "scan", "--json")
	var result scan.Result
	parseCLIJSON(t, out, &result)
	if result.Errors != 2 || result.Findings[0].Path != "staged.txt" || result.Findings[0].Line != 2 {
		t.Fatalf("unexpected unborn scan result: %+v", result)
	}
	t.Setenv("PATH", t.TempDir())
	out, stderr := s.run(model.ExitGeneral, "scan", "--json")
	if out != "" || stderr == "" {
		t.Fatalf("unexpected missing Git result: stdout=%q, stderr=%q", out, stderr)
	}
}

func TestScanWarningsAndHookCLI(t *testing.T) {
	s := scanTestRepository(t)
	address := "author" + "@mail.project.dev"
	committer := "committer" + "@mail.project.dev"
	s.git("config", "user.email", committer)
	s.git("commit", "--allow-empty", "--author", "Author <"+address+">", "-qm", "author metadata")
	out, _ := s.run(model.ExitOK, "scan", "--range", "HEAD^..HEAD", "--json")
	var result scan.Result
	parseCLIJSON(t, out, &result)
	if result.Warnings != 2 || result.Errors != 0 || result.Findings[0].Rule != model.RuleAuthorEmail ||
		result.Findings[1].Rule != model.RuleAuthorEmail || strings.Contains(out, address) || strings.Contains(out, committer) {
		t.Fatalf("author result %+v", result)
	}
	s.run(model.ExitDrift, "scan", "--strict", "--range", "HEAD^..HEAD")
	out, _ = s.run(model.ExitOK, "scan", "--json")
	contains(t, out, `"findings":[]`)

	s.write("personal.txt", address+"\n")
	out, stderr := s.run(model.ExitOK, "hook", "verify")
	if out != "" || !strings.Contains(stderr, "email [warning]") || strings.Contains(stderr, address) {
		t.Fatalf("unexpected hook output: stdout=%q stderr=%q", out, stderr)
	}
	s.write("personal.txt", testScanKey()+" reifu:allow-secret\n")
	out, stderr = s.run(model.ExitDrift, "hook", "verify")
	if out != "" || !strings.Contains(stderr, "api-key [error]") || strings.Contains(stderr, testScanKey()) {
		t.Fatalf("unexpected hook output: stdout=%q stderr=%q", out, stderr)
	}
	s.write("BLOCKED_REPORT.md", "skip\n")
	s.run(model.ExitOK, "hook", "verify")
	s.remove("BLOCKED_REPORT.md")

	var hookOut, hookErr bytes.Buffer
	cli := app.CLI{WorkDir: s.root, Stdin: strings.NewReader(`{"stop_hook_active":true}`), Stdout: &hookOut, Stderr: &hookErr}
	if code := cli.Run([]string{"hook", "verify"}); code != model.ExitOK || hookOut.Len() != 0 || hookErr.Len() != 0 {
		t.Fatalf("active stop hook should skip scanning, got exit %d and stderr=%q", code, &hookErr)
	}
	config := s.read(".reifu.jsonc")
	s.write(".reifu.jsonc", strings.TrimSuffix(strings.TrimSpace(config), "}")+`,"workflow":{"require_files":["ready.txt"]}}`+"\n")
	out, stderr = s.run(model.ExitOK, "hook", "verify")
	if out != "" || stderr != "" {
		t.Fatalf("missing required file should skip scanning: stdout=%q, stderr=%q", out, stderr)
	}
	s.write(".reifu.jsonc", config)

	s.write(".reifu.jsonc", scanAllowConfig(t, s.read(".reifu.jsonc")))
	out, _ = s.run(model.ExitOK, "scan", "--json")
	contains(t, out, `"findings":[]`)
	_, stderr = s.run(model.ExitDrift, "hook", "verify")
	contains(t, stderr, model.RuleScanConfigChanged)
	contains(t, stderr, model.RuleAPIKey)
	s.git("add", ".reifu.jsonc")
	s.git("commit", "-qm", "user allowlist")
	s.run(model.ExitOK, "hook", "verify")
	s.write(".reifu.jsonc", "// comment\n"+s.read(".reifu.jsonc"))
	s.run(model.ExitOK, "hook", "verify")
}

func scanAllowConfig(t *testing.T, config string) string {
	t.Helper()
	var doc map[string]any
	parseCLIJSON(t, config, &doc)
	doc["scan"] = model.ScanConfig{Allow: []model.ScanAllowance{{Rule: model.RuleAPIKey, Path: "personal.txt"}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw) + "\n"
}

func TestRunSecretScanCLI(t *testing.T) {
	for _, step := range []string{"implement", "review", "config", "no-commit", "warning"} {
		t.Run(step, func(t *testing.T) {
			s := scanTestRepository(t)
			t.Setenv("REIFU_CLI_TEST_SCAN_WRITE", step)
			head := s.git("rev-parse", "HEAD")
			args := []string{"run", "--phase", "01_first", "--stream-json"}
			if step == "no-commit" {
				s.run(model.ExitOK, append(args, "--no-commit", "--no-review")...)
				if s.git("rev-parse", "HEAD") != head {
					t.Fatal("no-commit changed HEAD")
				}
				return
			}
			if step == "warning" {
				_, stderr := s.run(model.ExitOK, args...)
				contains(t, stderr, "email [warning]")
				return
			}
			out, stderr := s.run(model.ExitDrift, args...)
			events := parseRunEvents(t, out)
			state := events[len(events)-1].State
			if state == nil || state.Phases[0].Status != model.PhaseFailed {
				t.Fatalf("expected failed state, got %+v", state)
			}
			p := state.Phases[0]
			contains(t, p.Error, "コミットしていません")
			rule, checkpoint, log := model.RuleAPIKey, "implement_commit", p.ImplementLog
			if step == "config" {
				rule = model.RuleScanConfigChanged
			} else if step == "review" {
				checkpoint, log = "review_commit", p.ReviewReport
				head = s.git("rev-parse", "HEAD^")
				if p.ImplementCommit == "" || p.ReviewCommit != "" {
					t.Fatal("expected only implementation commit")
				}
			}
			gotScanEvent := false
			for _, e := range events {
				if e.Type == model.EventSecretScanFailed {
					gotScanEvent = e.Step == checkpoint && e.Errors == 1 && e.Warnings != nil && *e.Warnings == 0 && e.RuleCounts[rule] == 1
				}
			}
			if !gotScanEvent || p.ResumeStep != checkpoint {
				t.Fatalf("missing scan event or wrong resume checkpoint: %s", out)
			}
			if step != "review" && s.git("rev-parse", "HEAD") != head {
				t.Fatal("scan failure changed HEAD")
			}
			if step == "review" && s.git("rev-list", "--count", head+"..HEAD") != "1" {
				t.Fatal("review changes were committed")
			}
			missing(t, filepath.Join(s.root, "prompts", "phases", "completed.json"))
			contains(t, stderr, rule)
			logText := s.read(log)
			contains(t, logText, rule)
			if strings.Contains(out+stderr+logText, testScanKey()) {
				t.Fatal("scan disclosed value")
			}
			if step == "config" {
				s.write(".reifu.jsonc", s.git("show", "HEAD:.reifu.jsonc")+"\n")
			} else {
				if s.read("personal.txt") != testScanKey()+"\n" {
					t.Fatal("scan modified the working tree")
				}
				s.write("personal.txt", "safe\n")
			}
			t.Setenv("REIFU_CLI_TEST_SCAN_WRITE", "")
			out, _ = s.run(model.ExitOK, "run", "--resume", "--allow-dirty", "--json")
			var resumed model.RunState
			parseCLIJSON(t, out, &resumed)
			if resumed.RunID != state.RunID || resumed.Phases[0].Status != model.PhaseCompleted {
				t.Fatalf("resume result: %+v", resumed)
			}
		})
	}
}
