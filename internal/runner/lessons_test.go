package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
)

func TestLoadLessons(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, data, want string
		invalid          bool
	}{
		{name: "missing"},
		{name: "blank", data: " \t\n"},
		{name: "normalize", data: "\ufeff- One\r\n* Two\r", want: "- One\n* Two\n"},
		{name: "limit", data: strings.Repeat("x", MaxLessonsBytes+1), invalid: true},
		{name: "nul", data: "a\x00b", invalid: true},
		{name: "utf8", data: "\xff", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name != "missing" {
				put(t, root, CodeLessonsPath, tc.data)
			}
			got, err := LoadLessons(root, CodeLessonsPath)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("load returned length %d, %v", len(got), err)
			}
		})
	}
	t.Run("directory", func(t *testing.T) {
		if err := os.Mkdir(filepath.Join(root, SpecLessonsPath), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadLessons(root, SpecLessonsPath); err == nil {
			t.Fatal("accepted directory")
		}
	})
	for _, mode := range []string{"file", "parent"} {
		t.Run("symlink-"+mode, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, "other/code_review.md", "content")
			link, target := CodeLessonsPath, "other/code_review.md"
			if mode == "parent" {
				link, target = "docs/lessons", "other"
			}
			location := filepath.Join(root, link)
			if err := os.MkdirAll(filepath.Dir(location), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, target), location); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			if _, err := LoadLessons(root, CodeLessonsPath); err == nil {
				t.Fatal("accepted symlink")
			}
		})
	}
}

func TestCollectAndInspectReviewHistory(t *testing.T) {
	root := t.TempDir()
	for _, kind := range []lessonKind{codeLessons, specLessons} {
		source := kind.sources[0]
		name := func(id string) string { return strings.Replace(source.pattern, "*", id, 1) }
		first, second := name("01"), name("02")
		large := "prefix-" + strings.Repeat("日", maxReviewBytes/3+10) + "."
		put(t, root, source.dir+"/2026/"+second, "second")
		put(t, root, source.dir+"/2026/"+first, large)
		put(t, root, source.dir+"/2025/"+first, "old")
		put(t, root, source.dir+"/2026/review_01_review_prompt.md", "spilled prompt")
		reports, err := CollectReviewHistory(root, kind.name, 2)
		if err != nil || len(reports) != 2 || reports[0].Path != source.dir+"/2026/"+first ||
			reports[1].Content != "second" || len(reports[0].Content) > maxReviewBytes ||
			!strings.HasSuffix(large, reports[0].Content) || !utf8.ValidString(reports[0].Content) ||
			strings.Contains(reports[0].Content, "prefix") {
			t.Fatalf("%s history has wrong order or tail: %d reports, %v", kind.name, len(reports), err)
		}
		for i := range 20 {
			put(t, root, source.dir+"/2027/"+name(fmt.Sprintf("%02d", i)), strings.Repeat("a", maxReviewBytes))
		}
		reports, err = CollectReviewHistory(root, kind.name, 0)
		total := 0
		for _, report := range reports {
			total += len(report.Content)
		}
		if err != nil || len(reports) != 16 || total != maxHistoryBytes {
			t.Fatalf("%s budget: %d reports, %d bytes, %v", kind.name, len(reports), total, err)
		}
	}
	content := "- One\n  * Two\nparagraph\n"
	put(t, root, CodeLessonsPath, content)
	put(t, root, SpecLessonsPath, "")
	report, err := InspectLessons(root)
	if err != nil || !report.Code.Exists || report.Code.Items != 2 || report.Code.Bytes != len(content) ||
		report.Code.Content != content || report.Code.HistoryReports != 23 ||
		!report.Spec.Exists || report.Spec.Bytes != 0 || report.Spec.HistoryReports != 23 {
		t.Fatalf("inspect got %+v, %v", report, err)
	}
}

func TestCollectAndInspectSpecReviews(t *testing.T) {
	t.Run("spec-reviews-only", func(t *testing.T) {
		root := t.TempDir()
		put(t, root, specReviewsDir+"/20261206T035806Z-aaaa/review.md", "older")
		put(t, root, specReviewsDir+"/20261206T051320Z-bbbb/review.md", "newer")
		put(t, root, specReviewsDir+"/20261206T051320Z-bbbb/review.json", "{}")
		report, err := InspectLessons(root)
		if err != nil || report.Spec.HistoryReports != 2 {
			t.Fatalf("inspect spec-only got %+v, %v", report.Spec, err)
		}
		reports, err := CollectReviewHistory(root, "spec", 0)
		if err != nil || len(reports) != 2 ||
			reports[0].Path != specReviewsDir+"/20261206T051320Z-bbbb/review.md" ||
			reports[1].Path != specReviewsDir+"/20261206T035806Z-aaaa/review.md" {
			t.Fatalf("collect spec-only got %+v, %v", reports, err)
		}
	})

	t.Run("mixed-features-and-spec-reviews", func(t *testing.T) {
		root := t.TempDir()
		put(t, root, featureDir+"/20261206T034145Z-aaaa/review_01.md", "feat-old")
		put(t, root, specReviewsDir+"/20261206T045514Z-bbbb/review.md", "spec-mid")
		put(t, root, featureDir+"/20261206T050000Z-cccc/review_01.md", "feat-new")
		put(t, root, specReviewsDir+"/20261206T051320Z-dddd/review.md", "spec-newest")
		report, err := InspectLessons(root)
		if err != nil || report.Spec.HistoryReports != 4 {
			t.Fatalf("inspect mixed got %+v, %v", report.Spec, err)
		}
		reports, err := CollectReviewHistory(root, "spec", 3)
		if err != nil || len(reports) != 3 ||
			reports[0].Path != specReviewsDir+"/20261206T051320Z-dddd/review.md" ||
			reports[1].Path != featureDir+"/20261206T050000Z-cccc/review_01.md" ||
			reports[2].Path != specReviewsDir+"/20261206T045514Z-bbbb/review.md" {
			t.Fatalf("collect mixed got %+v, %v", reports, err)
		}
	})
}

func TestHelperLessonsAgent(t *testing.T) {
	env, _ := parseHelperArgs()
	mode := helperEnv(env, "REIFU_TEST_LESSONS")
	if mode == "" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	prompt := string(input)
	if strings.Contains(prompt, "REIFU_LESSONS: done") {
		requireContains(t, prompt, "対象・条件 → 守るルール（理由）", "秘密情報・個人情報・個人パス", "\n    Historical finding")
		if t.Failed() {
			os.Exit(1)
		}
		rel := CodeLessonsPath
		if strings.Contains(prompt, SpecLessonsPath) {
			rel = SpecLessonsPath
		}
		body := "- Example project rule\n"
		switch mode {
		case "secret":
			body = "token = " + testFeatureSecret() + "\n"
		case "unchanged":
			fmt.Println("REIFU_LESSONS: unchanged")
			os.Exit(0)
		case "oversize":
			body = strings.Repeat("a", MaxLessonsBytes+1)
		case "large":
			body = strings.Repeat("- Example project rule\n", 400)
		case "bad-marker":
			fmt.Println("REIFU_LESSONS: done")
			os.Exit(0)
		case "stray":
			put(t, ".", "stray.md", "unrelated edit")
		case "agent-fail":
			os.Exit(3)
		}
		put(t, ".", rel, body)
		fmt.Println("REIFU_LESSONS: done")
		os.Exit(0)
	}

	spec := strings.HasPrefix(mode, "feature")
	kind := codeLessons
	if spec {
		kind = specLessons
	}
	review := strings.Contains(prompt, "REIFU_REVIEW: pass")
	fix := strings.Contains(prompt, "## レビュー差し戻し（") || strings.Contains(prompt, "## 差し戻し修正（")
	heading := "## " + kind.heading + "（" + kind.file + "）"
	hasLessons := mode != "run-missing" && mode != "feature-blank"
	if strings.Contains(prompt, heading) != hasLessons {
		t.Errorf("unexpected lesson heading in %s", mode)
	}
	if hasLessons {
		want := "initial lesson"
		if review || fix {
			want = "latest lesson"
		}
		requireContains(t, prompt, want)
	}
	shouldAccumulate := fix || (review && strings.HasSuffix(mode, "-direct"))
	if strings.Contains(prompt, "## レビュー知見の蓄積") != shouldAccumulate {
		t.Errorf("unexpected accumulation instruction in %s", mode)
	}
	if shouldAccumulate {
		requireContains(t, prompt, kind.file, "対象・条件 → 守るルール（理由）", "今後も再現性のある具体的なルール", "既存の重複・類似項目を統合")
	}
	if t.Failed() {
		os.Exit(1)
	}
	switch {
	case fix:
		put(t, ".", "docs/design/fix.md", "fixed\n")
		fmt.Println("REIFU_FEATURE: ready")
	case review:
		if strings.HasSuffix(mode, "-return") {
			if _, err := os.Stat("docs/design/fix.md"); os.IsNotExist(err) {
				fmt.Println("Return this for revision.\nREIFU_REVIEW: fail")
				os.Exit(0)
			}
		}
		fmt.Println("REIFU_REVIEW: pass")
	default:
		if hasLessons {
			put(t, ".", kind.file, "- latest lesson\n")
		}
		if spec {
			put(t, ".", testFeatureSpec, "design\n")
			fmt.Println("REIFU_FEATURE: ready")
		} else {
			fmt.Println("Implemented.")
		}
	}
	os.Exit(0)
}

func useLessonsAgent(t *testing.T, cfg model.ReifuConfig, mode string) {
	t.Helper()
	for name, argv := range cfg.Runner.Agents {
		cfg.Runner.Agents[name] = []string{argv[0], "-test.run=^TestHelperLessonsAgent$", "--", "--env", "REIFU_TEST_LESSONS=" + mode}
	}
}

func TestLessonsWorkflowPrompts(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"run-return", "run-direct", "run-missing", "feature-return", "feature-direct", "feature-blank", "run-invalid", "feature-invalid"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			opts, _ := fixture(t, true)
			useLessonsAgent(t, opts.Config, scenario)
			spec := strings.HasPrefix(scenario, "feature")
			kind := codeLessons
			if spec {
				kind = specLessons
			}
			direct := strings.HasSuffix(scenario, "-direct")
			invalid := strings.HasSuffix(scenario, "-invalid")
			switch scenario {
			case "run-missing":
			case "feature-blank":
				put(t, opts.Root, kind.file, " \n")
			default:
				body := "- initial lesson\n"
				if invalid {
					body = "\x00"
				}
				put(t, opts.Root, kind.file, body)
			}
			opts.AllowDirty = true
			opts.Phase, opts.ReviewFix, opts.ReviewFixSet = "01_alpha", direct, direct
			want := model.ExitOK
			if invalid {
				want = model.ExitGeneral
			}
			var err error
			if spec {
				_, err = RunFeature(context.Background(), FeatureOptions{Root: opts.Root, Config: opts.Config,
					Request: "test design", AllowDirty: true, ReviewFix: direct, ReviewFixSet: direct, Progress: opts.Progress})
			} else {
				_, err = Run(context.Background(), opts)
			}
			if model.ExitCodeOf(err) != want {
				t.Fatalf("want exit %d, got %v\n%s", want, err, opts.Progress)
			}
		})
	}
}

func TestExtractLessons(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"commit", "empty", "secret", "dry", "no-commit", "no-git", "dirty", "allow-dirty", "unchanged", "oversize", "bad-marker", "stray", "agent-fail", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			withGit := mode != "no-git" && mode != "empty" && mode != "dry"
			base, progress := fixture(t, withGit)
			useLessonsAgent(t, base.Config, mode)
			opts := LessonsExtractOptions{Root: base.Root, Config: base.Config, Progress: progress,
				NoCommit: mode == "no-commit" || mode == "no-git", DryRun: mode == "dry", AllowDirty: mode == "allow-dirty"}
			if mode != "empty" {
				put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
			}
			if mode == "commit" || mode == "dry" {
				put(t, base.Root, ".reifu/features/2026/review_01.md", "Historical finding\n")
			}
			if mode == "dirty" || mode == "allow-dirty" {
				put(t, base.Root, "dirty.md", "existing change\n")
			}
			if mode == "blocked" {
				put(t, base.Root, blockedReport, "blocked")
			}
			start := ""
			if withGit {
				start = gitOK(t, base.Root, "rev-parse", "HEAD")
			}
			result, err := ExtractLessons(context.Background(), opts)
			wantExit, wantUpdates, wantCode, wantSpec := model.ExitOK, 1, 1, 0
			switch mode {
			case "commit":
				wantUpdates, wantSpec = 2, 1
			case "empty":
				wantUpdates, wantCode = 0, 0
			case "dry":
				wantUpdates, wantSpec = 0, 1
			case "secret", "stray":
				wantExit = model.ExitDrift
			case "agent-fail":
				wantExit, wantUpdates = model.ExitDrift, 0
			case "blocked":
				wantExit, wantUpdates, wantCode = model.ExitDrift, 0, 0
			case "dirty", "oversize", "bad-marker":
				wantExit, wantUpdates = model.ExitGeneral, 0
			case "unchanged":
				wantUpdates = 0
			}
			if model.ExitCodeOf(err) != wantExit || len(result.UpdatedFiles) != wantUpdates ||
				result.CodeReports != wantCode || result.SpecReports != wantSpec {
				t.Fatalf("result %+v, err %v\n%s", result, err, progress)
			}
			if mode == "commit" || mode == "allow-dirty" {
				if result.Commit == "" || gitOK(t, base.Root, "log", "-1", "--format=%s") != "docs(lessons): update review lessons" {
					t.Fatalf("missing lessons commit: %+v", result)
				}
				if mode == "commit" {
					requireContains(t, gitOK(t, base.Root, "show", "--format=", "--name-only", "HEAD"), CodeLessonsPath, SpecLessonsPath)
				}
			} else if result.Commit != "" || (withGit && gitOK(t, base.Root, "rev-parse", "HEAD") != start) {
				t.Fatal("unexpected commit")
			}
			if mode == "empty" || mode == "dirty" || mode == "dry" {
				if _, err := os.Stat(filepath.Join(base.Root, CodeLessonsPath)); !os.IsNotExist(err) {
					t.Fatalf("unexpected lessons file: %v", err)
				}
			}
			if mode == "dry" {
				if _, err := os.Stat(filepath.Join(base.Root, runLock)); !os.IsNotExist(err) {
					t.Fatalf("dry run touched the lock: %v", err)
				}
			}
		})
	}
}

func TestExtractLessonsRejectsInvalidOptions(t *testing.T) {
	base, progress := fixture(t, false)
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding")
	valid := LessonsExtractOptions{Root: base.Root, Config: base.Config, Progress: progress, DryRun: true}
	if _, err := ExtractLessons(context.Background(), valid); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for name, change := range map[string]func(*LessonsExtractOptions){
		"kind":     func(o *LessonsExtractOptions) { o.Kind = "other" },
		"negative": func(o *LessonsExtractOptions) { o.Limit = -1 },
		"limit":    func(o *LessonsExtractOptions) { o.Limit = 101 },
		"timeout":  func(o *LessonsExtractOptions) { o.Timeout = -1 },
		"agent":    func(o *LessonsExtractOptions) { o.Agent = "missing-agent" },
		"home":     func(o *LessonsExtractOptions) { o.Root = home },
	} {
		t.Run(name, func(t *testing.T) {
			opts := valid
			change(&opts)
			if _, err := ExtractLessons(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral {
				t.Fatalf("want exit 1, got %v", err)
			}
		})
	}
}

func TestExtractLessonsRefusesActiveLimit(t *testing.T) {
	t.Parallel()
	base, progress := fixture(t, true)
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding")
	dir := t.TempDir()
	if err := (limits.Store{Dir: dir}).Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	_, err := ExtractLessons(context.Background(), LessonsExtractOptions{Root: base.Root, Config: base.Config,
		Agent: "codex", LimitsDir: dir, Progress: progress,
		CodexTrust: func(string) string { return "" }, AgentTrust: func(string, string) string { return "" }})
	var active *ActiveLimitError
	if !errors.As(err, &active) {
		t.Fatalf("active limit was not refused: %v", err)
	}
}

func TestExtractLessonsNoCommitInSubdirectory(t *testing.T) {
	t.Parallel()
	base, progress := fixture(t, true)
	useLessonsAgent(t, base.Config, "no-commit")
	root := filepath.Join(base.Root, "sub")
	put(t, root, ".reifu/runs/2026/01_review.md", "Historical finding")
	opts := LessonsExtractOptions{Root: root, Config: base.Config, Progress: progress}
	if _, err := ExtractLessons(context.Background(), opts); err == nil {
		t.Fatal("automatic commit accepted a worktree subdirectory")
	}
	opts.NoCommit = true
	result, err := ExtractLessons(context.Background(), opts)
	if err != nil || len(result.UpdatedFiles) != 1 || result.Commit != "" {
		t.Fatalf("result %+v, err %v", result, err)
	}
}

// A validation error raised inside a step other than loading lessons must
// remain a safe stop.
func TestInvalidScanConfigRemainsSafeStop(t *testing.T) {
	opts, progress := fixture(t, true)
	put(t, opts.Root, ".reifu.jsonc", `{"scan":{"allow":[{"rule":"unknown"}]}}`)
	gitOK(t, opts.Root, "add", ".")
	gitOK(t, opts.Root, "commit", "-m", "invalid scan config")
	if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("want exit 2, got %v\n%s", err, progress)
	}
}

// T4: lessons extract --dry-run with history never probes or starts Codex.
func TestLessonsExtractDryRunDoesNotProbeCodex(t *testing.T) {
	base, progress := fixture(t, true)
	dir := fakeCodexOnPath(t)
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
	result, err := ExtractLessons(context.Background(), LessonsExtractOptions{Root: base.Root, Config: base.Config,
		Agent: "codex", DryRun: true, Progress: progress})
	if err != nil || result.CodeReports != 1 || result.Agent != "codex" || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v (%v)", result, err)
	}
	if probes, argv := fakeCodexCalls(t, dir); len(probes) != 0 || len(argv) != 0 {
		t.Fatalf("probes = %q, agent calls = %q", probes, argv)
	}
	if strings.Contains(progress.String(), "could not inspect codex") {
		t.Fatalf("dry run warned:\n%s", progress)
	}
}

// T4: a failed probe is reported in the lessons report's warnings (--json).
func TestLessonsExtractCodexProbeWarning(t *testing.T) {
	base, _ := fixture(t, true)
	dir := fakeCodexOnPath(t)
	t.Setenv("REIFU_FAKE_CODEX_PROBE_FAIL", "1")
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
	result, _ := ExtractLessons(context.Background(), LessonsExtractOptions{Root: base.Root, Config: base.Config,
		Agent: "codex", NoCommit: true, Progress: io.Discard})
	want := "warning: could not inspect codex features: exit status 1: boom"
	if !slices.Contains(result.Warnings, want) {
		t.Fatalf("warnings = %q, want %q", result.Warnings, want)
	}
	probes, argv := fakeCodexCalls(t, dir)
	if !slices.Equal(probes, []string{"features", "mcp"}) || len(argv) == 0 {
		t.Fatalf("probes = %q, agent calls = %q", probes, argv)
	}
	for _, line := range argv {
		if strings.Contains(line, "--disable") || !strings.HasSuffix(strings.TrimSpace(line), "-c mcp_servers.global_srv.enabled=false -") {
			t.Fatalf("agent args = %q", line)
		}
	}
}

// T6 (spec 042 §2.4): lessons extract starts only the workspace-write
// implementer, so even on a non-Windows OS it warns nothing about read-only Codex.
func TestCodexReadOnlyCacheWarningOnlyWhenLaunched(t *testing.T) {
	base, _ := fixture(t, true)
	codexDir := fakeCodexOnPath(t)
	fakeGoOnPath(t)
	replace(t, &codexReadOnlyProfileOS, func() bool { return false })
	base.Config.Workflow.CacheDirs = []string{"GOCACHE", "GOMODCACHE"}
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
	var progress bytes.Buffer
	result, _ := ExtractLessons(context.Background(), LessonsExtractOptions{Root: base.Root, Config: base.Config,
		Agent: "codex", NoCommit: true, Progress: &progress})
	if _, argv := fakeCodexCalls(t, codexDir); len(argv) == 0 {
		t.Fatal("the fake codex agent was not started")
	}
	for _, w := range result.Warnings {
		if strings.Contains(w, "does not use cache dirs on this OS") {
			t.Fatalf("warnings = %q", result.Warnings)
		}
	}
	if strings.Contains(progress.String(), "does not use cache dirs on this OS") {
		t.Fatalf("progress warned:\n%s", progress.String())
	}
}

// TestLessonsSizeWarning checks T2 of spec 046: lessonQuality mentions the
// 8 KiB recommendation while keeping existing guidance, and execution.withLessons
// warns once when the lessons file exceeds RecommendedLessonsBytes.
func TestLessonsSizeWarning(t *testing.T) {
	t.Parallel()

	quality := lessonQuality(codeLessons)
	requireContains(t, quality,
		"8 KiB（目安）",
		"64 KiB 以下",
		"対象・条件 → 守るルール（理由）",
		"秘密情報・個人情報・個人パス",
		"今後も再現性のある具体的なルール",
		"既存の重複・類似項目を統合",
	)

	t.Run("at_recommended_limit_no_warning", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		put(t, root, CodeLessonsPath, strings.Repeat("a", RecommendedLessonsBytes))
		var diag bytes.Buffer
		e := execution{Options: Options{Root: root, Diagnostics: &diag}}
		if _, err := e.withLessons(codeLessons, []byte("base"), false); err != nil {
			t.Fatal(err)
		}
		if diag.Len() != 0 {
			t.Fatalf("unexpected warning at exact limit: %q", diag.String())
		}
	})

	t.Run("over_recommended_limit_warns_once", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		size := RecommendedLessonsBytes + 1
		put(t, root, CodeLessonsPath, strings.Repeat("a", size))
		var diag bytes.Buffer
		e := execution{Options: Options{Root: root, Diagnostics: &diag}}
		for range 2 {
			if _, err := e.withLessons(codeLessons, []byte("base"), false); err != nil {
				t.Fatal(err)
			}
		}
		want := fmt.Sprintf("warning: %s is %d bytes (recommended <= %d bytes); consolidate or prune old entries to reduce prompt tokens\n",
			CodeLessonsPath, size, RecommendedLessonsBytes)
		if diag.String() != want {
			t.Fatalf("diag = %q, want %q", diag.String(), want)
		}
	})

	t.Run("nil_diagnostics_does_not_panic", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		put(t, root, CodeLessonsPath, strings.Repeat("a", RecommendedLessonsBytes+1))
		e := execution{Options: Options{Root: root}}
		if _, err := e.withLessons(codeLessons, []byte("base"), false); err != nil {
			t.Fatal(err)
		}
	})
}

// TestRunWarnsOnceForLargeLessons checks T3 of spec 046: a multi-phase run
// emits the large-lessons warning once and still completes normally.
func TestRunWarnsOnceForLargeLessons(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	body := strings.Repeat("- keep rules short\n", 500)
	if len(body) <= RecommendedLessonsBytes || len(body) > MaxLessonsBytes {
		t.Fatalf("unexpected body size %d", len(body))
	}
	put(t, opts.Root, CodeLessonsPath, body)
	var diag bytes.Buffer
	opts.AllowDirty = true
	opts.Diagnostics = &diag
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run failed: %v\n%s", err, progress)
	}
	if len(res.State.Phases) != 2 || res.State.Phases[0].Status != model.PhaseCompleted || res.State.Phases[1].Status != model.PhaseCompleted {
		t.Fatalf("phases = %+v, want 2 completed phases", res.State.Phases)
	}
	wantPrefix := fmt.Sprintf("warning: %s is %d bytes (recommended <= %d bytes)",
		CodeLessonsPath, len(body), RecommendedLessonsBytes)
	if count := strings.Count(diag.String(), wantPrefix); count != 1 {
		t.Fatalf("warning count = %d, diag = %q", count, diag.String())
	}
}

// TestExtractLessonsWarnsWhenLarge checks T4 of spec 046: lessons extract warns
// and records the warning in result.Warnings when the updated file exceeds
// RecommendedLessonsBytes, without failing the extraction.
func TestExtractLessonsWarnsWhenLarge(t *testing.T) {
	t.Parallel()
	base, progress := fixture(t, true)
	useLessonsAgent(t, base.Config, "large")
	put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
	var diag bytes.Buffer
	result, err := ExtractLessons(context.Background(), LessonsExtractOptions{
		Root:        base.Root,
		Config:      base.Config,
		NoCommit:    true,
		Progress:    progress,
		Diagnostics: &diag,
	})
	if err != nil {
		t.Fatalf("ExtractLessons failed: %v\n%s", err, progress)
	}
	if !slices.Equal(result.UpdatedFiles, []string{CodeLessonsPath}) {
		t.Fatalf("UpdatedFiles = %q, want [%s]", result.UpdatedFiles, CodeLessonsPath)
	}
	wantSize := len(strings.Repeat("- Example project rule\n", 400))
	wantLine := fmt.Sprintf("warning: %s is %d bytes (recommended <= %d bytes); consolidate or prune old entries to reduce prompt tokens",
		CodeLessonsPath, wantSize, RecommendedLessonsBytes)
	if !strings.Contains(diag.String(), wantLine) {
		t.Fatalf("diag = %q, want %q", diag.String(), wantLine)
	}
	if !slices.Contains(result.Warnings, wantLine) {
		t.Fatalf("Warnings = %q, want %q", result.Warnings, wantLine)
	}
}
