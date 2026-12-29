package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
)

const lessonText = "## Output\n- Preserve the JSON contract.\n* Keep diagnostics on stderr.\n"

func (s cliTest) writeLessonFixture(path, contents string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(s.root, path)), 0755); err != nil {
		s.t.Fatal(err)
	}
	s.write(path, contents)
}

func (s cliTest) addLessonHistory() {
	s.writeLessonFixture(".reifu/runs/202601/01_review.md", "older code review\n")
	s.writeLessonFixture(".reifu/runs/202602/01_review.md", "latest code review\n")
	s.writeLessonFixture(".reifu/features/202602/review_01.md", "latest spec review\n")
	s.writeLessonFixture(".reifu/features/202602/review_01_prompt.md", "excluded prompt\n")
}

func TestLessonsShowCLI(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root}
	for _, args := range [][]string{{"help", "lessons"}, {"help", "lessons", "show"}, {"help", "lessons", "extract"}} {
		out, _ := s.run(model.ExitOK, args...)
		contains(t, out, "Usage: reifu lessons")
		contains(t, out, "json")
	}
	out, _ := s.run(model.ExitOK, "lessons")
	contains(t, out, runner.CodeLessonsPath+" (missing, 0 items, 0 bytes)")
	contains(t, out, runner.SpecLessonsPath+" (missing, 0 items, 0 bytes)")
	aliasOut, _ := s.run(model.ExitOK, "lesson")
	if aliasOut != out {
		t.Fatalf("reifu lesson output differs from reifu lessons: %q vs %q", aliasOut, out)
	}
	aliasShowOut, _ := s.run(model.ExitOK, "lesson", "show")
	if aliasShowOut != out {
		t.Fatalf("reifu lesson show output differs: %q vs %q", aliasShowOut, out)
	}
	out, _ = s.run(model.ExitOK, "lessons", "--json")
	var empty model.LessonsReport
	parseCLIJSON(t, out, &empty)
	if empty.Code != (model.LessonFileReport{Path: runner.CodeLessonsPath}) ||
		empty.Spec != (model.LessonFileReport{Path: runner.SpecLessonsPath}) {
		t.Fatalf("unexpected empty report: %+v", empty)
	}
	s.addLessonHistory()
	s.writeLessonFixture(runner.CodeLessonsPath, lessonText)
	s.writeLessonFixture(runner.SpecLessonsPath, "")
	relative := s
	relative.workDir = filepath.Dir(root)
	out, _ = relative.run(model.ExitOK, "lessons", "./"+filepath.Base(root))
	contains(t, out, lessonText)
	contains(t, out, ".reifu/runs/: 2 reports")
	contains(t, out, ".reifu/features/, .reifu/spec-reviews/: 1 reports")
	contains(t, out, fmt.Sprintf("%s (present, 2 items, %d bytes)", runner.CodeLessonsPath, len(lessonText)))
	contains(t, out, runner.SpecLessonsPath+" (present, 0 items, 0 bytes)")
	explicit, _ := s.run(model.ExitOK, "lessons", "show")
	if explicit != out {
		t.Fatalf("explicit show differs: %q vs %q", explicit, out)
	}
	out, _ = s.run(model.ExitOK, "lessons", "show", root, "--json")
	var report model.LessonsReport
	parseCLIJSON(t, out, &report)
	wantCode := model.LessonFileReport{Path: runner.CodeLessonsPath, Exists: true, Items: 2, Bytes: len(lessonText), HistoryReports: 2, Content: lessonText}
	wantSpec := model.LessonFileReport{Path: runner.SpecLessonsPath, Exists: true, HistoryReports: 1}
	if !strings.EqualFold(report.Root, root) || report.Code != wantCode || report.Spec != wantSpec {
		t.Fatalf("unexpected lessons report: %+v", report)
	}
	missing(t, filepath.Join(root, ".reifu", "run.lock"))
}

func TestLessonsAgentProcess(t *testing.T) {
	if os.Getenv("REIFU_CLI_TEST_AGENT") != "1" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	target, history := runner.CodeLessonsPath, "latest code review"
	if strings.Contains(string(input), runner.SpecLessonsPath) {
		target, history = runner.SpecLessonsPath, "latest spec review"
	}
	contains(t, string(input), history)
	if strings.Contains(string(input), "excluded prompt") ||
		(os.Args[len(os.Args)-1] == "recent" && strings.Contains(string(input), "older code review")) {
		t.Fatal("prompt includes excluded review history")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(lessonText), 0644); err != nil {
		t.Fatal(err)
	}
	fmt.Println("REIFU_LESSONS: done")
	os.Exit(0)
}

func lessonsCLI(t *testing.T, withGit bool) cliTest {
	t.Helper()
	skipMedium(t)
	t.Setenv("REIFU_CLI_TEST_AGENT", "1")
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, homeDir: t.TempDir(), cacheDir: t.TempDir()}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := model.ReifuConfig{Version: 1, Project: model.ProjectMeta{Preset: "minimal"}, Runner: model.RunnerConfig{
		Implementer: "lesson-writer",
		Agents: map[string][]string{
			"lesson-writer": {exe, "-test.run=^TestLessonsAgentProcess$", "--"},
			"recent-writer": {exe, "-test.run=^TestLessonsAgentProcess$", "--", "recent"},
		},
	}}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(data)+"\n")
	if withGit {
		s.write(".gitignore", ".reifu/\n")
		s.git("init", "-q")
		s.git("config", "user.name", "Reifu Test")
		s.git("config", "user.email", "reifu@example.invalid")
		s.git("add", ".")
		s.git("commit", "-qm", "initial")
	}
	s.addLessonHistory()
	return s
}

func TestLessonsExtractCLI(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		withGit     bool
		kind, agent string
		code, spec  int
		files       []string
	}{
		{"all with commit", nil, true, "all", "lesson-writer", 2, 1, []string{runner.CodeLessonsPath, runner.SpecLessonsPath}},
		{"code without Git", []string{"--kind", "code", "--agent", "recent-writer", "--limit", "1", "--no-commit", "--timeout", "0"}, false, "code", "recent-writer", 1, 0, []string{runner.CodeLessonsPath}},
		{"spec with dirty tree", []string{"--kind=spec", "--allow-dirty", "--no-commit", "--timeout=30m"}, true, "spec", "lesson-writer", 0, 1, []string{runner.SpecLessonsPath}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := lessonsCLI(t, tc.withGit)
			var head string
			if tc.withGit {
				head = s.git("rev-parse", "HEAD")
			}
			if tc.kind == "spec" {
				s.write("local.txt", "existing local edit\n")
			}
			out, _ := s.run(model.ExitOK, append([]string{"lessons", "extract", s.root, "--json"}, tc.args...)...)
			var report model.LessonsExtractReport
			parseCLIJSON(t, out, &report)
			if report.Kind != tc.kind || report.Agent != tc.agent || report.DryRun ||
				report.CodeReports != tc.code || report.SpecReports != tc.spec || !slices.Equal(report.UpdatedFiles, tc.files) {
				t.Fatalf("unexpected extract report: %+v", report)
			}
			for _, file := range []string{runner.CodeLessonsPath, runner.SpecLessonsPath} {
				if slices.Contains(tc.files, file) {
					if got := s.read(file); got != lessonText {
						t.Fatalf("%s contains %q", file, got)
					}
				} else {
					missing(t, filepath.Join(s.root, file))
				}
			}
			if tc.kind == "all" {
				if report.Commit == "" || s.git("rev-parse", report.Commit) != s.git("rev-parse", "HEAD") ||
					s.git("log", "-1", "--format=%s") != "docs(lessons): update review lessons" ||
					!slices.Equal(strings.Fields(s.git("diff", "--name-only", head, "HEAD")), tc.files) {
					t.Fatalf("unexpected lessons commit: %+v", report)
				}
			} else if report.Commit != "" || (tc.withGit && s.git("rev-parse", "HEAD") != head) {
				t.Fatalf("unexpected commit: %+v", report)
			}
		})
	}
}

func TestLessonsExtractDryRunCLI(t *testing.T) {
	s := lessonsCLI(t, false)
	s.write("BLOCKED_REPORT.md", "blocked\n")
	if err := (limits.Store{Dir: s.cacheDir}).Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	out, _ := s.run(model.ExitOK, "lessons", "extract", "--dry-run", "--agent", "codex", "--limit", "1", "--json")
	var report model.LessonsExtractReport
	parseCLIJSON(t, out, &report)
	if !report.DryRun || report.Agent != "codex" || report.Kind != "all" || report.CodeReports != 1 ||
		report.SpecReports != 1 || report.UpdatedFiles == nil || len(report.UpdatedFiles) != 0 || report.Commit != "" {
		t.Fatalf("unexpected dry-run report: %+v", report)
	}
	out, _ = s.run(model.ExitOK, "lessons", "extract", "--dry-run")
	contains(t, out, "Would extract lessons with lesson-writer from 2 code and 1 spec review reports")
	missing(t, filepath.Join(s.root, ".reifu", "run.lock"))
	missing(t, filepath.Join(s.root, "docs"))
}

func TestLessonsExtractGuardsCLI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		exit    model.ExitCode
		message string
	}{
		{"unknown kind", []string{"--kind", "other"}, model.ExitGeneral, "unknown lessons kind"},
		{"zero limit", []string{"--limit", "0"}, model.ExitGeneral, "between 1 and 100"},
		{"limit too high", []string{"--limit", "101"}, model.ExitGeneral, "between 1 and 100"},
		{"home", nil, model.ExitGeneral, "user home directory"},
		{"dirty", nil, model.ExitGeneral, "uncommitted changes"},
		{"blocked", nil, model.ExitDrift, "BLOCKED_REPORT.md"},
		{"active limit", []string{"--agent", "codex"}, model.ExitGeneral, "usage limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := lessonsCLI(t, tc.name == "dirty")
			switch tc.name {
			case "home":
				s.homeDir = s.root
				_, stderr := s.run(model.ExitGeneral, "lessons", "show")
				contains(t, stderr, tc.message)
			case "dirty":
				s.write("local.txt", "existing local edit\n")
			case "blocked":
				s.write("BLOCKED_REPORT.md", "blocked\n")
			case "active limit":
				if err := (limits.Store{Dir: s.cacheDir}).Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			_, stderr := s.run(tc.exit, append([]string{"lessons", "extract"}, tc.args...)...)
			contains(t, stderr, tc.message)
			missing(t, filepath.Join(s.root, "docs"))
		})
	}
}

func TestLessonsExtractWithoutAgentCLI(t *testing.T) {
	for _, mode := range []string{"normal", "--dry-run"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			s := cliTest{t: t, root: root, workDir: root, homeDir: t.TempDir(), cacheDir: t.TempDir()}
			s.addLessonHistory()
			args := []string{"lessons", "extract"}
			if mode == "--dry-run" {
				args = append(args, mode)
			}
			_, stderr := s.run(model.ExitGeneral, args...)
			contains(t, stderr, "missing lessons agent")
			contains(t, stderr, "--agent")
			contains(t, stderr, "runner.agent")
			missing(t, filepath.Join(root, "docs"))
		})
	}
}

func TestLessonsExtractWithoutHistoryCLI(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root}
	out, _ := s.run(model.ExitOK, "lessons", "extract")
	contains(t, out, "抽出対象のレビュー履歴がありません\n")
	out, _ = s.run(model.ExitOK, "lessons", "extract", "--json")
	var report model.LessonsExtractReport
	parseCLIJSON(t, out, &report)
	if report.CodeReports != 0 || report.SpecReports != 0 || report.Agent != "" || len(report.UpdatedFiles) != 0 {
		t.Fatalf("unexpected empty extract report: %+v", report)
	}
	missing(t, filepath.Join(root, "docs"))
}
