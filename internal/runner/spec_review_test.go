package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

const (
	specReviewAlpha   = "docs/specs/a.md"
	specReviewBeta    = "docs/specs/b.md"
	specReviewDesign  = "docs/design/01_overview.md"
	specReviewChanged = "docs/design/revision.md"
)

func specReviewFixture(t *testing.T) SpecReviewOptions {
	t.Helper()
	base, _ := fixtureFromTemplate(t, "spec-review", func(dir string) error {
		for _, f := range []struct{ rel, body string }{
			{"prompts/phases/01_alpha.md", specReviewBeta + " " + specReviewAlpha + " " + specReviewAlpha + " docs/specs/README.md docs/specs/missing.md\n"},
			{"prompts/phases/02_beta.md", specReviewBeta + "\n"},
			{specReviewAlpha, "Alpha\n"},
			{specReviewBeta, "Beta\n"},
			{"docs/specs/README.md", "Index\n"},
			{specReviewDesign, "Design\n"},
		} {
			if err := writeTemplateFile(dir, f.rel, f.body); err != nil {
				return err
			}
		}
		if err := runTemplateGit(dir, "add", "."); err != nil {
			return err
		}
		return runTemplateGit(dir, "commit", "-m", "add specification fixtures")
	})
	for name, argv := range base.Config.Runner.Agents {
		base.Config.Runner.Agents[name] = []string{argv[0], "-test.run=^TestHelperSpecReviewAgent$", "--", "--env", "REIFU_SPEC_REVIEW_HELPER=1", name}
	}
	return SpecReviewOptions{Root: base.Root, Config: base.Config, Timeout: base.Timeout, Progress: io.Discard}
}

func specReviewLedger(t *testing.T, root string, names ...string) {
	t.Helper()
	ledger := &model.PhaseLedger{Version: 1, Phases: make(map[string]model.PhaseLedgerEntry)}
	for _, name := range names {
		ledger.Phases[name] = model.PhaseLedgerEntry{Status: model.LedgerCompleted, At: time.Now().UTC(), Source: model.LedgerSourceManual}
	}
	if err := writeLedger(root, ledger); err != nil {
		t.Fatal(err)
	}
}

func TestResolveSpecReviewTargets(t *testing.T) {
	t.Parallel()
	opts := specReviewFixture(t)
	root := opts.Root
	specReviewLedger(t, root, "02_beta")
	put(t, root, "docs/design/02_detail.md", "Details\n")
	put(t, root, "docs/design/ignored.txt", "Ignored\n")
	put(t, root, "docs/design/directory.md/nested.md", "Not a top-level file\n")

	plan, targets, err := resolveSpecReviewTargets(root, nil, nil)
	if err != nil || !slices.Equal(plan.Phases, []string{"01_alpha"}) ||
		!slices.Equal(plan.Specs, []string{specReviewAlpha, specReviewBeta}) ||
		!slices.Equal(plan.DesignDocs, []string{specReviewDesign, "docs/design/02_detail.md"}) {
		t.Fatalf("automatic targets = %+v (%v)", plan, err)
	}
	requireContains(t, targets, "prompts/phases/01_alpha.md", "(pending)")

	plan, targets, err = resolveSpecReviewTargets(root, []string{"02_BETA.MD", "02_beta"}, nil)
	if err != nil || !slices.Equal(plan.Phases, []string{"02_beta"}) || !slices.Equal(plan.Specs, []string{specReviewBeta}) {
		t.Fatalf("explicit completed phase = %+v (%v)", plan, err)
	}
	requireContains(t, targets, "(completed)")
	plan, _, err = resolveSpecReviewTargets(root, []string{"01_alpha"}, []string{specReviewBeta, "./" + specReviewBeta})
	if err != nil || !slices.Equal(plan.Specs, []string{specReviewBeta}) {
		t.Fatalf("explicit specs = %+v (%v)", plan.Specs, err)
	}

	specReviewLedger(t, root, "01_alpha", "02_beta")
	_, _, err = resolveSpecReviewTargets(root, nil, nil)
	if err == nil {
		t.Fatal("empty selection accepted")
	}
	requireContains(t, err.Error(), "未完了のフェーズがありません", "--phase", "--spec")
	plan, _, err = resolveSpecReviewTargets(root, nil, []string{specReviewAlpha})
	if err != nil || plan.Phases == nil || len(plan.Phases) != 0 {
		t.Fatalf("spec-only targets = %+v (%v)", plan, err)
	}

	put(t, root, "docs/specs/invalid.md", "\xff")
	for _, tc := range []struct{ phase, spec string }{
		{phase: "unknown"}, {phase: "../01_alpha"}, {phase: phasesDir + "/01_alpha.md"},
		{spec: "docs/specs/missing.md"}, {spec: "docs/specs/../specs/a.md"},
		{spec: filepath.Join(root, specReviewAlpha)}, {spec: "docs/specs/invalid.md"}, {spec: "docs/specs"},
	} {
		var phases, specs []string
		if tc.phase != "" {
			phases = []string{tc.phase}
		}
		if tc.spec != "" {
			specs = []string{tc.spec}
		}
		if _, _, err := resolveSpecReviewTargets(root, phases, specs); err == nil {
			t.Errorf("invalid selection accepted: %+v", tc)
		}
	}
	put(t, root, ledgerPath, "{")
	if _, _, err := resolveSpecReviewTargets(root, nil, []string{specReviewAlpha}); err == nil || !strings.Contains(err.Error(), "invalid phase ledger") {
		t.Fatalf("malformed ledger error = %v", err)
	}
}

func TestSpecReviewRejectsExternalLinks(t *testing.T) {
	opts := specReviewFixture(t)
	outside := t.TempDir()
	put(t, outside, "external.md", "Outside\n")
	external := filepath.Join(outside, "external.md")
	const link = "docs/specs/external.md"
	if err := os.Symlink(external, filepath.Join(opts.Root, link)); err != nil {
		if runtime.GOOS != "windows" {
			t.Skipf("cannot create symbolic links: %v", err)
		}
		testSpecReviewExternalJunctions(t, link)
		return
	}
	put(t, opts.Root, "prompts/phases/03_external_ref.md", link+"\n")
	plan, _, err := resolveSpecReviewTargets(opts.Root, nil, nil)
	if err != nil || slices.Contains(plan.Specs, link) {
		t.Fatalf("automatic resolution of external link = %+v (%v)", plan.Specs, err)
	}
	if _, _, err := resolveSpecReviewTargets(opts.Root, nil, []string{link}); err == nil {
		t.Fatal("explicit external specification link accepted")
	}
	if err := os.Symlink(external, filepath.Join(opts.Root, phasesDir, "04_external.md")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveSpecReviewTargets(opts.Root, []string{"04_external"}, nil); err == nil {
		t.Fatal("external phase link accepted")
	}
}

func testSpecReviewExternalJunctions(t *testing.T, specification string) {
	t.Helper()
	skipMedium(t) // junctions start cmd.exe
	// Junctions exercise the path guard on Windows without symlink privileges.
	parent := t.TempDir()
	put(t, parent, "outside/external.md", "Outside\n")
	put(t, parent, "project/prompts/phases/01_alpha.md", specification+"\n")
	linkDir := func(project, dir, link string) string {
		t.Helper()
		root := filepath.Join(parent, project)
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
		// Work with fixed relative names so cmd never interprets user paths.
		cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, "..\\outside")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create junction: %v (%s)", err, out)
		}
		return root
	}
	root := linkDir("project", "docs", "docs\\specs")
	plan, _, err := resolveSpecReviewTargets(root, nil, nil)
	if err != nil || len(plan.Specs) != 0 {
		t.Fatalf("automatic resolution across junction = %+v (%v)", plan.Specs, err)
	}
	if _, _, err := resolveSpecReviewTargets(root, nil, []string{specification}); err == nil {
		t.Fatal("explicit specification across junction accepted")
	}
	root = linkDir("phase-project", "prompts", "prompts\\phases")
	if _, _, err := resolveSpecReviewTargets(root, []string{"external"}, nil); err == nil {
		t.Fatal("external phase directory junction accepted")
	}
}

func TestHelperSpecReviewAgent(t *testing.T) {
	env, pos := parseHelperArgs()
	if helperEnv(env, "REIFU_SPEC_REVIEW_HELPER") != "1" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	prompt := string(input)
	requireContains(t, prompt, "prompts/phases/01_alpha.md", specReviewAlpha, specReviewDesign)
	mode := helperEnv(env, "REIFU_SPEC_REVIEW_MODE")
	if slices.Contains(pos, "builder") {
		requireContains(t, prompt, "## 差し戻し修正", "Clarify the design.", "Do not use wall-clock delays.", "テストの削除・緩和は禁止")
		put(t, ".", specReviewChanged, "Revised design\n")
		fmt.Println("REIFU_FEATURE: ready")
	} else {
		switch mode {
		case "retry", "exhaust":
			requireContains(t, prompt, "Project review guide", "Do not use wall-clock delays.", "## 指摘のみモード")
			if mode == "retry" && strings.Contains(prompt, specReviewChanged) {
				fmt.Println("REIFU_REVIEW: pass")
			} else {
				fmt.Println("Clarify the design.\nREIFU_REVIEW: fail")
			}
		case "direct", "secret":
			requireContains(t, prompt, "直接修正してください", "Do not use wall-clock delays.", "## 判定")
			if strings.Contains(prompt, "## 指摘のみモード") {
				t.Fatal("direct reviewer got read-only instructions")
			}
			if mode == "secret" {
				put(t, ".", "hidden-finding.md", "token = "+testFeatureSecret()+"\n")
			} else {
				put(t, ".", specReviewChanged, "Direct revision\n")
			}
			fmt.Println("REIFU_REVIEW: pass")
		case "unknown":
			fmt.Fprintln(os.Stderr, "REIFU_REVIEW: pass")
			fmt.Println("No explicit verdict")
		default:
			requireContains(t, prompt, "仕様・設計レビュー", "実時間待機", "## 指摘のみモード")
			fmt.Println("REIFU_REVIEW: pass")
		}
	}
	if t.Failed() {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestRunSpecReview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode             string
		fix, noCommit, noAgent bool
		attempts               int
		verdict                string
		commit                 bool
		failure                string
	}{
		{name: "read-only pass without changes", noAgent: true, verdict: "pass"},
		{name: "revision and commit", mode: "retry", attempts: 1, verdict: "pass", commit: true},
		{name: "exhausted revisions", mode: "exhaust", attempts: 1, verdict: "fail", failure: model.FailureReviewFailed},
		{name: "missing verdict", mode: "unknown", noAgent: true, verdict: "unknown", failure: model.FailureReviewFailed},
		{name: "direct revision", mode: "direct", fix: true, noAgent: true, verdict: "pass", commit: true},
		{name: "no commit", mode: "direct", fix: true, noCommit: true, verdict: "pass"},
		{name: "scan even without commit", mode: "secret", fix: true, noCommit: true, verdict: "pass", failure: "secret_scan_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			opts := specReviewFixture(t)
			opts.Specs = []string{specReviewAlpha}
			opts.ReviewFix, opts.NoCommit = tc.fix, tc.noCommit
			opts.ReviewRetries, opts.ReviewRetriesSet = 1, true
			if tc.noAgent {
				opts.Config.Runner.Implementer = ""
				opts.Config.Runner.Agents["builder"] = []string{"missing-builder"}
				if !tc.fix {
					opts.ReviewRetries = 0
				}
			}
			setAgentsEnv(&opts.Config, "REIFU_SPEC_REVIEW_MODE", tc.mode)
			if tc.mode == "retry" || tc.mode == "exhaust" {
				put(t, opts.Root, specReviewPrompt, "Project review guide\n")
			}
			if tc.mode != "" && tc.mode != "unknown" {
				put(t, opts.Root, SpecLessonsPath, "Do not use wall-clock delays.\n")
				gitOK(t, opts.Root, "add", "docs", "prompts")
				gitOK(t, opts.Root, "commit", "-m", "add review instructions")
			}
			head := gitOK(t, opts.Root, "rev-parse", "HEAD")
			var events []model.SpecReviewEvent
			opts.EventSink = func(ev model.SpecReviewEvent) { events = append(events, ev) }
			result, err := RunSpecReview(ctx, opts)
			wantCode, wantStatus, last := model.ExitOK, model.SpecReviewCompleted, model.EventSpecReviewCompleted
			if tc.failure != "" {
				wantCode, wantStatus, last = model.ExitDrift, model.SpecReviewFailed, model.EventSpecReviewFailed
			}
			r := result.Record
			if model.ExitCodeOf(err) != wantCode || r == nil || r.Status != wantStatus ||
				r.ReviewVerdict != tc.verdict || r.ReviewAttempts != tc.attempts ||
				r.FailureKind != tc.failure || (r.Commit != "") != tc.commit {
				t.Fatalf("review = %+v (%v)", r, err)
			}
			if tc.failure == model.FailureReviewFailed {
				var failed *ReviewFailedError
				if !errors.As(err, &failed) {
					t.Fatalf("expected ReviewFailedError, got %v", err)
				}
			}
			if model.ValidateRunID(r.ReviewID) != nil || len(events) < 2 || events[0].Type != model.EventSpecReviewStarted ||
				events[0].Record.Status != model.SpecReviewRunning || events[len(events)-1].Type != last {
				t.Fatalf("invalid review ID or event sequence: %+v", events)
			}
			data, readErr := readText(opts.Root, r.ReviewDir+"/review.json")
			var saved model.SpecReviewRecord
			if readErr != nil || json.Unmarshal(data, &saved) != nil || saved.Status != r.Status || saved.Commit != r.Commit {
				t.Fatalf("saved review = %s (%v)", data, readErr)
			}
			report, readErr := readText(opts.Root, r.ReviewReport)
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch tc.failure {
			case "secret_scan_failed":
				stream, _ := json.Marshal(events)
				for _, value := range []string{testFeatureSecret(), "hidden-finding.md"} {
					if strings.Contains(string(stream)+string(report)+string(data)+err.Error(), value) {
						t.Fatal("scan disclosed a finding's contents or path")
					}
				}
				if !slices.ContainsFunc(events, func(ev model.SpecReviewEvent) bool { return ev.Type == model.EventSpecReviewSecretScanFailed }) {
					t.Fatal("missing scan failure event")
				}
			default:
				requireContains(t, string(report), "Review 1", tc.verdict)
			}
			if tc.attempts > 0 {
				fixLog, err := readText(opts.Root, r.ReviewDir+"/fix_01.log")
				if err != nil {
					t.Fatal(err)
				}
				requireContains(t, string(fixLog), "REIFU_FEATURE: ready")
				requireContains(t, string(report), "Review 1 — fail", "Review 2", specReviewChanged)
			}
			if tc.commit {
				if got := gitOK(t, opts.Root, "log", "-1", "--format=%s"); got != "docs(spec): address review for a" {
					t.Fatal(got)
				}
				if got := gitOK(t, opts.Root, "show", "--format=", "--name-only", "HEAD"); got != specReviewChanged {
					t.Fatalf("commit files = %s", got)
				}
			} else if got := gitOK(t, opts.Root, "rev-parse", "HEAD"); got != head {
				t.Fatalf("unexpected commit %s", got)
			}
			if tc.noCommit && tc.failure == "" && !slices.Equal(r.ChangedFiles, []string{specReviewChanged}) {
				t.Fatalf("changed files = %v", r.ChangedFiles)
			}
		})
	}
}

func TestSpecReviewScanErrorPreservesReport(t *testing.T) {
	t.Parallel()
	opts := specReviewFixture(t)
	opts.ReviewFix = true
	setAgentsEnv(&opts.Config, "REIFU_SPEC_REVIEW_MODE", "direct")
	put(t, opts.Root, SpecLessonsPath, "Do not use wall-clock delays.\n")
	put(t, opts.Root, ".reifu.jsonc", "{\"scan\": []}\n")
	gitOK(t, opts.Root, "add", ".reifu.jsonc", SpecLessonsPath)
	gitOK(t, opts.Root, "commit", "-m", "add invalid scan configuration")
	head := gitOK(t, opts.Root, "rev-parse", "HEAD")

	var events []model.SpecReviewEvent
	opts.EventSink = func(ev model.SpecReviewEvent) { events = append(events, ev) }
	result, err := RunSpecReview(context.Background(), opts)
	if err == nil || result.Record == nil {
		t.Fatalf("expected a scan error and review record, got %+v (%v)", result, err)
	}
	requireContains(t, err.Error(), "scan before specification review commit: invalid scan section")
	r := result.Record
	if r.Status != model.SpecReviewFailed || r.FailureKind != "" || r.Commit != "" {
		t.Fatalf("unexpected review record: %+v", r)
	}
	for _, ev := range events {
		if ev.Type == model.EventSpecReviewSecretScanFailed || ev.FailureKind == "secret_scan_failed" {
			t.Fatalf("scan execution error reported as a finding: %+v", ev)
		}
	}
	report, err := readText(opts.Root, r.ReviewReport)
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(report), "Review 1", "REIFU_REVIEW: pass")
	if got := gitOK(t, opts.Root, "rev-parse", "HEAD"); got != head {
		t.Fatalf("unexpected commit %s", got)
	}
}

func TestSpecReviewDryRunAndPreflight(t *testing.T) {
	t.Parallel()
	opts := specReviewFixture(t)
	ctx := context.Background()
	opts.DryRun = true
	opts.Config.Runner.Agents["critic"] = []string{"missing-reviewer"}
	var events []model.SpecReviewEvent
	opts.EventSink = func(ev model.SpecReviewEvent) { events = append(events, ev) }
	result, err := RunSpecReview(ctx, opts)
	if err != nil || result.Plan == nil || result.Record != nil || len(events) != 1 ||
		events[0].Type != model.EventSpecReviewPlan || len(result.Plan.Specs) != 2 {
		t.Fatalf("dry run = %+v (%v), events = %+v", result, err, events)
	}
	if _, err := os.Stat(filepath.Join(opts.Root, ".reifu")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry run touched .reifu: %v", err)
	}

	put(t, opts.Root, "dirty.md", "Uncommitted\n")
	if _, err := RunSpecReview(ctx, opts); err == nil || !strings.Contains(err.Error(), "--allow-dirty") {
		t.Fatalf("dirty worktree error = %v", err)
	}
	opts.AllowDirty = true
	if _, err := RunSpecReview(ctx, opts); err != nil {
		t.Fatal(err)
	}
	put(t, opts.Root, blockedReport, "blocked\n")
	if _, err := RunSpecReview(ctx, opts); model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("blocked report error = %v", err)
	}
}
