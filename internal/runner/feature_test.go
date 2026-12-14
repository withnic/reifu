package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
)

const testFeatureSpec = "docs/specs/007_feature.md"

func TestHelperFeatureAgent(t *testing.T) {
	env, _ := parseHelperArgs()
	if helperEnv(env, "REIFU_FEATURE_HELPER") != "1" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	prompt := string(input)
	if helperEnv(env, sizeLogEnv) != "" {
		appendSizeLog(t, env, "feature", "-", testSizeSection(prompt))
	}
	mode := helperEnv(env, "REIFU_FEATURE_MODE")
	if mode == "qa" {
		// Like codex exec: the prompt and tool output go to stderr.
		fmt.Fprintf(os.Stderr, "user\n%s\nexec\n- tool output\n", prompt)
	}
	if mode == "hang" {
		time.Sleep(time.Minute)
	}
	switch {
	case strings.Contains(prompt, "## 差し戻し修正"):
		if !strings.Contains(prompt, "Please revise the spec.") {
			t.Fatal("review feedback missing")
		}
		if strings.Contains(prompt, "need_input") || !strings.HasSuffix(strings.TrimSpace(prompt), "REIFU_FEATURE: incomplete と書いてください。") {
			t.Fatalf("fix prompt must end with its own instructions: %s", prompt)
		}
		put(t, ".", "docs/design/updated.md", "Revised design\n")
		fmt.Println("REIFU_FEATURE: ready")
	case strings.Contains(prompt, "REIFU_REVIEW: pass"):
		if !strings.Contains(prompt, "test feature request") || !strings.Contains(prompt, testFeatureSpec) {
			t.Fatalf("review context missing: %s", prompt)
		}
		switch mode {
		case "review-crash":
			os.Exit(3)
		case "always-fail":
			fmt.Println("Please revise the spec.\nREIFU_REVIEW: fail")
		case "return":
			if !strings.Contains(prompt, "docs/design/updated.md") {
				fmt.Println("Please revise the spec.\nREIFU_REVIEW: fail")
			} else {
				fmt.Println("REIFU_REVIEW: pass")
			}
		case "direct":
			if strings.Contains(prompt, "今回は指摘のみ") || strings.Contains(prompt, "## 指摘のみモード") {
				t.Fatal("direct reviewer got read-only instructions")
			}
			put(t, ".", "docs/design/updated.md", "Direct design revision\n")
			fmt.Println("REIFU_REVIEW: pass")
		case "qa":
			requireContains(t, prompt, "Custom specification criterion", "first reply", "First question?", "## 指摘のみモード")
			if t.Failed() || strings.Contains(prompt, "review instructions") {
				t.Fatal("incorrect review guide or context")
			}
			fmt.Println("REIFU_REVIEW: pass")
		default:
			requireContains(t, prompt, "仕様・設計レビュー", "実時間待機", "## 指摘のみモード")
			if t.Failed() || strings.Contains(prompt, "review instructions") {
				t.Fatal("incorrect fallback guide")
			}
			fmt.Println("REIFU_REVIEW: pass")
		}
	default:
		if !strings.Contains(prompt, "test feature request") || !strings.HasSuffix(strings.TrimSpace(prompt), "REIFU_FEATURE: incomplete と書いてください。") {
			t.Fatalf("design prompt is missing requirements or final instructions: %s", prompt)
		}
		if mode == "qa" {
			requireContains(t, prompt, "Custom design guide", "006_existing.md", "次の連番: 007", "次の連番: 03")
			if t.Failed() {
				t.Fatal("design guide or inventory is missing")
			}
		}
		switch {
		case (mode == "qa" || mode == "interactive") && !strings.Contains(prompt, "first reply"):
			fmt.Println("Please choose.\n- First question?\n2. Second question?\nREIFU_FEATURE: need_input")
		case mode == "interactive" && !strings.Contains(prompt, "second reply"):
			fmt.Println("Can you clarify?\n\nWhat else matters?\nREIFU_FEATURE: need_input")
		case mode == "repeat":
			fmt.Println("- Another question?\nREIFU_FEATURE: need_input")
		case mode == "empty":
			fmt.Println("REIFU_FEATURE: ready")
		case mode == "incomplete":
			fmt.Println("REIFU_FEATURE: incomplete")
		case mode == "missing":
			fmt.Println("No marker")
		default:
			body := "Feature specification\n"
			if mode == "secret" {
				body = "token = " + testFeatureSecret() + "\n"
			}
			put(t, ".", testFeatureSpec, body)
			put(t, ".", "prompts/phases/03_feature.md", "Feature phase\n")
			fmt.Println("REIFU_FEATURE: ready")
		}
	}
	os.Exit(0)
}

func testFeatureSecret() string { return "ghp_" + strings.Repeat("A1", 18) }

func featureFixture(t *testing.T, mode string) FeatureOptions {
	t.Helper()
	var base Options
	if mode == "qa" {
		base, _ = fixtureFromTemplate(t, "feature-qa", func(dir string) error {
			for _, f := range []struct{ rel, body string }{
				{addFeaturePrompt, "Custom design guide\n"},
				{specReviewPrompt, "Custom specification criterion\n"},
				{"docs/specs/006_existing.md", "Existing spec\n"},
			} {
				if err := writeTemplateFile(dir, f.rel, f.body); err != nil {
					return err
				}
			}
			if err := runTemplateGit(dir, "add", "docs", "prompts"); err != nil {
				return err
			}
			return runTemplateGit(dir, "commit", "-m", "add feature fixtures")
		})
	} else {
		base, _ = fixture(t, true)
	}
	for name, argv := range base.Config.Runner.Agents {
		base.Config.Runner.Agents[name] = []string{argv[0], "-test.run=^TestHelperFeatureAgent$", "--", "--env", "REIFU_FEATURE_HELPER=1", "--env", "REIFU_FEATURE_MODE=" + mode}
	}
	return FeatureOptions{Root: base.Root, Config: base.Config, Request: "test feature request", Timeout: base.Timeout, Progress: io.Discard}
}

func runTestFeature(t *testing.T, opts FeatureOptions, status model.FeatureStatus, exit model.ExitCode) *model.FeatureSession {
	t.Helper()
	res, err := RunFeature(context.Background(), opts)
	if model.ExitCodeOf(err) != exit || res.Session == nil || res.Session.Status != status {
		t.Fatalf("want %s, exit %v; got %+v (%v)", status, exit, res.Session, err)
	}
	saved, err := loadFeatureSession(opts.Root, res.Session.SessionID)
	if err != nil || saved.Status != status {
		t.Fatalf("saved state: %+v (%v)", saved, err)
	}
	return res.Session
}

func TestFeatureResumeAndCommit(t *testing.T) {
	t.Parallel()
	opts := featureFixture(t, "qa")
	opts.SingleTurn = true
	var events []model.FeatureEvent
	opts.EventSink = func(e model.FeatureEvent) { events = append(events, e) }
	wait := runTestFeature(t, opts, model.FeatureWaitingInput, model.ExitOK)
	if events[len(events)-1].Type != model.EventFeatureWaitingInput || !slices.Equal(wait.PendingQuestions, []string{"First question?", "Second question?"}) ||
		wait.PendingMessage != "Please choose.\n- First question?\n2. Second question?" {
		t.Fatalf("pending session: %+v", wait)
	}
	log, err := readText(opts.Root, wait.Turns[0].Log)
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(log), "- tool output", "First question?")
	latest, err := readText(opts.Root, featureLatest)
	var checkpoint model.FeatureSession
	if err != nil || json.Unmarshal(latest, &checkpoint) != nil || checkpoint.SessionID != wait.SessionID {
		t.Fatalf("latest = %s (%v)", latest, err)
	}
	opts.Request, opts.Reply, opts.SessionID = "", "first reply", wait.SessionID
	done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
	if done.SessionID != wait.SessionID || len(done.Turns) != 3 || done.ReviewVerdict != VerdictPass || done.Commit == "" ||
		!slices.Equal(done.SpecFiles, []string{testFeatureSpec}) || !slices.Equal(done.PhaseFiles, []string{"prompts/phases/03_feature.md"}) {
		t.Fatalf("completed session: %+v", done)
	}
	if got := gitOK(t, opts.Root, "log", "-1", "--format=%s"); got != "docs(feature): add 007_feature" {
		t.Fatal(got)
	}
	if got := gitOK(t, opts.Root, "ls-files", ".reifu"); got != "" {
		t.Fatal(got)
	}
	if events[len(events)-1].Type != model.EventFeatureCompleted {
		t.Fatal("missing completion event")
	}
}

func TestFeatureInteractive(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"complete", "empty", "EOF", "limit"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			helperMode := "interactive"
			if mode == "limit" {
				helperMode = "repeat"
			}
			opts := featureFixture(t, helperMode)
			opts.NoReview, opts.NoCommit = true, true
			calls := 0
			opts.PromptUser = func(_ context.Context, questions []string, message string) (string, error) {
				calls++
				if len(questions) == 0 || message == "" {
					t.Fatal("missing questions or message")
				}
				switch mode {
				case "empty":
					return "  ", nil
				case "EOF":
					return "", io.EOF
				case "limit":
					return "continue", nil
				}
				if calls == 1 {
					return "first reply", nil
				}
				if !slices.Equal(questions, []string{"Can you clarify?", "What else matters?"}) {
					t.Fatal(questions)
				}
				return "second reply", nil
			}
			if mode == "complete" {
				state := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
				if calls != 2 || len(state.Turns) != 5 || state.Commit != "" || state.ReviewReport != "" {
					t.Fatalf("calls %d; %+v", calls, state)
				}
			} else {
				state := runTestFeature(t, opts, model.FeatureWaitingInput, model.ExitOK)
				want := 1
				if mode == "limit" {
					want = maxFeatureQuestions
				}
				if len(state.Turns) != 2*want-1 {
					t.Fatalf("turn count: %d", len(state.Turns))
				}
			}
		})
	}
}

func TestFeatureReview(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode              string
		retries, attempts int
		direct, fails     bool
	}{
		{mode: "fallback"}, {mode: "return", retries: 3, attempts: 1}, {mode: "always-fail", retries: 1, attempts: 1, fails: true},
		{mode: "always-fail", fails: true}, {mode: "direct", direct: true},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.mode, tc.retries), func(t *testing.T) {
			t.Parallel()
			opts := featureFixture(t, tc.mode)
			opts.ReviewRetries, opts.ReviewRetriesSet, opts.ReviewFix = tc.retries, true, tc.direct
			if tc.fails {
				state := runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
				if state.FailureKind != model.FailureReviewFailed || state.ReviewAttempts != tc.attempts || state.Commit != "" {
					t.Fatalf("%+v", state)
				}
				opts.Request, opts.Resume, opts.AllowDirty, opts.ReviewRetriesSet = "", true, true, false
				opts.ReviewRetries = 0
				setAgentsEnv(&opts.Config, "REIFU_FEATURE_MODE", "fallback")
				done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
				if done.ReviewRetries != tc.retries || done.ReviewAttempts != tc.attempts || done.ReviewReport == state.ReviewReport {
					t.Fatalf("%+v", done)
				}
			} else {
				done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
				if done.ReviewAttempts != tc.attempts || done.ReviewVerdict != VerdictPass {
					t.Fatalf("%+v", done)
				}
				if tc.direct || tc.attempts > 0 {
					requireContains(t, gitOK(t, opts.Root, "show", "HEAD:docs/design/updated.md"), "design")
				}
			}
		})
	}
}

func TestFeatureFailureAndSecretScan(t *testing.T) {
	t.Parallel()
	for mode, kind := range map[string]string{"empty": "feature_empty", "incomplete": "feature_incomplete", "missing": "feature_failed", "secret": "secret_scan_failed"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			opts := featureFixture(t, mode)
			opts.NoReview = true
			var scanEvent model.FeatureEvent
			opts.EventSink = func(ev model.FeatureEvent) {
				if ev.Type == model.EventFeatureSecretScanFailed {
					scanEvent = ev
				}
			}
			head := gitOK(t, opts.Root, "rev-parse", "HEAD")
			state := runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
			if state.FailureKind != kind || gitOK(t, opts.Root, "rev-parse", "HEAD") != head {
				t.Fatalf("%+v", state)
			}
			if mode == "secret" {
				payload, err := json.Marshal(scanEvent)
				if err != nil || scanEvent.Errors == 0 || strings.Contains(string(payload), testFeatureSecret()) || strings.Contains(string(payload), testFeatureSpec) {
					t.Fatalf("scan event: %s (%v)", payload, err)
				}
			}
		})
	}
}

func TestFeaturePreflight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("dirty and no commit", func(t *testing.T) {
		t.Parallel()
		opts := featureFixture(t, "fallback")
		put(t, opts.Root, "dirty.txt", "dirty\n")
		if _, err := RunFeature(ctx, opts); model.ExitCodeOf(err) != model.ExitGeneral {
			t.Fatal(err)
		}
		opts.AllowDirty, opts.NoCommit, opts.NoReview = true, true, true
		state := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
		if state.Commit != "" || !slices.Contains(state.ChangedFiles, "dirty.txt") {
			t.Fatalf("%+v", state)
		}
	})
	t.Run("dry run", func(t *testing.T) {
		opts := featureFixture(t, "fallback")
		opts.DryRun, opts.Request = true, ""
		opts.Agent, opts.Reviewer = "codex", "gemini"
		opts.CodexTrust = func(string) string { return "untrusted" }
		opts.AgentTrust = func(agent, root string) string {
			if root != opts.Root {
				t.Fatalf("unexpected trust root %q", root)
			}
			return "untrusted"
		}
		res, err := RunFeature(ctx, opts)
		if err != nil || res.Plan == nil || res.Session != nil || res.Plan.StepTimeout != "5s" ||
			res.Plan.CodexTrust != "untrusted" || res.Plan.Trust["gemini"] != "untrusted" {
			t.Fatalf("%+v (%v)", res, err)
		}
		if _, err := os.Stat(filepath.Join(opts.Root, ".reifu")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry run created runtime files: %v", err)
		}
	})
	t.Run("blocked", func(t *testing.T) {
		opts := featureFixture(t, "fallback")
		put(t, opts.Root, blockedReport, "blocked\n")
		if _, err := RunFeature(ctx, opts); model.ExitCodeOf(err) != model.ExitDrift {
			t.Fatal(err)
		}
	})
	t.Run("session traversal", func(t *testing.T) {
		opts := featureFixture(t, "fallback")
		opts.SessionID = "../bad"
		if _, err := RunFeature(ctx, opts); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "invalid run ID") {
			t.Fatal(err)
		}
	})
	t.Run("active limit", func(t *testing.T) {
		opts := featureFixture(t, "fallback")
		opts.Agent, opts.LimitsDir = "codex", t.TempDir()
		until := time.Now().Add(time.Hour)
		if err := (limits.Store{Dir: opts.LimitsDir}).Record("codex", model.AgentLimit{DetectedAt: time.Now(), Until: &until}); err != nil {
			t.Fatal(err)
		}
		if _, err := RunFeature(ctx, opts); !errors.As(err, new(*ActiveLimitError)) || model.ExitCodeOf(err) != model.ExitGeneral {
			t.Fatal(err)
		}
	})
	t.Run("shared lock", func(t *testing.T) {
		opts := featureFixture(t, "fallback")
		opts.NoReview, opts.NoCommit = true, true
		opts.EventSink = func(e model.FeatureEvent) {
			if e.Type == model.EventFeatureStarted {
				ran := false
				err := fsx.WithNamedFileLockTimeout(opts.Root, runLock, 0, func() error { ran = true; return nil })
				if err == nil || ran {
					t.Fatalf("feature did not hold run lock: %v", err)
				}
			}
		}
		runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
	})
}

func TestFeatureInputFile(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"request", "仕様を追加\n", true},
		{"max", strings.Repeat("a", MaxFeatureInput), true},
		{"too-large", strings.Repeat("a", MaxFeatureInput+1), false},
		{"empty", " \n", false},
		{"nul", "text\x00", false},
		{"invalid-utf8", "\xff", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, root, tc.name, tc.body)
			got, err := readFeatureInput(root, tc.name)
			if tc.valid && (err != nil || got != tc.body) || !tc.valid && err == nil {
				t.Fatalf("read %s returned %d bytes (%v)", tc.name, len(got), err)
			}
		})
	}
	if _, err := readFeatureInput(root, "."); err == nil {
		t.Fatal("accepted directory as input file")
	}
}

func TestFeatureProtocolNormalization(t *testing.T) {
	marker, message, questions := parseFeatureOutput("Intro\r\n * First?\r\n  2) Second?\r\n> **REIFU_feature: NEED_INPUT.**\r\nfooter")
	if marker != "need_input" || message != "Intro\n * First?\n  2) Second?" || !slices.Equal(questions, []string{"First?", "Second?"}) {
		t.Fatalf("got %q, %q, %q", marker, message, questions)
	}
	marker, _, _ = parseFeatureOutput("REIFU_FEATURE: ready\nREIFU_FEATURE: typo")
	if marker != "" {
		t.Fatalf("accepted older marker %q", marker)
	}
}

func TestFeatureAnswer(t *testing.T) {
	var progress agentAnswer
	fmt.Fprint(&progress.text, "I will read the code.\n- step one\n[tool] Bash: ls (ok)\n- Which one?\nREIFU_FEATURE: need_input\n")
	progress.response = "- Which one?\nREIFU_FEATURE: need_input"
	if marker, message, questions := parseFeatureAnswer(&progress); marker != "need_input" || message != "- Which one?" ||
		!slices.Equal(questions, []string{"Which one?"}) {
		t.Fatalf("got %q, %q, %q", marker, message, questions)
	}
	// The reply after a hook has no marker.
	var hook agentAnswer
	fmt.Fprint(&hook.text, "Done.\nREIFU_FEATURE: ready\nThe hook passed.\n")
	hook.response = "The hook passed."
	if marker, _, _ := parseFeatureAnswer(&hook); marker != "ready" {
		t.Fatalf("got %q", marker)
	}
}

func TestParserFinalResponse(t *testing.T) {
	claude := newClaudeOutputParser("plan", AgentCommand{Name: "claude"}, io.Discard)
	fmt.Fprintln(claude, `{"type":"assistant","message":{"content":[{"type":"text","text":"Looking"}]}}`)
	fmt.Fprintln(claude, `{"type":"result","subtype":"success","result":"Final"}`)
	if got := claude.finish(); got.Err != nil || got.Response != "Final" {
		t.Fatalf("claude: %+v", got)
	}
	agy := newAgyOutputParser(agyOutputStreamJSON, "plan", "agy", io.Discard)
	fmt.Fprintln(agy, `{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"Looking"}}`)
	fmt.Fprintln(agy, `{"event":"result","result":{"status":"SUCCESS","response":"Final"}}`)
	if got := agy.finish(); got.Err != nil || got.Response != "Final" {
		t.Fatalf("agy: %+v", got)
	}
}

// saveTestSession rewrites the saved session, as if reifu stopped there.
func saveTestSession(t *testing.T, root string, s model.FeatureSession) {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, s.SessionDir+"/session.json", string(data))
}

func TestFeatureNewDesignNeedsReview(t *testing.T) {
	t.Parallel()
	opts := featureFixture(t, "empty")
	state := runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
	state.ReviewVerdict, state.ReviewAttempts = VerdictPass, 2
	saveTestSession(t, opts.Root, *state)

	opts.Request, opts.Resume = "", true
	setAgentsEnv(&opts.Config, "REIFU_FEATURE_MODE", "review-crash")
	state = runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
	if state.ReviewVerdict != "" || state.ReviewAttempts != 0 || len(state.ChangedFiles) == 0 {
		t.Fatalf("stale review result: %+v", state)
	}
	head := gitOK(t, opts.Root, "rev-parse", "HEAD")
	opts.AllowDirty = true
	state = runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
	if gitOK(t, opts.Root, "rev-parse", "HEAD") != head || state.Commit != "" {
		t.Fatal("committed a design that was never reviewed")
	}
}

func TestFeatureHeadMoved(t *testing.T) {
	t.Parallel()
	t.Run("waiting", func(t *testing.T) {
		t.Parallel()
		opts := featureFixture(t, "qa")
		opts.SingleTurn = true
		runTestFeature(t, opts, model.FeatureWaitingInput, model.ExitOK)
		gitOK(t, opts.Root, "commit", "--allow-empty", "-m", "unrelated work")
		head := gitOK(t, opts.Root, "rev-parse", "HEAD")
		opts.Request, opts.Resume, opts.Reply = "", true, "first reply"
		done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
		if done.BaseCommit != head || gitOK(t, opts.Root, "rev-parse", "HEAD^") != head {
			t.Fatalf("%+v", done)
		}
	})
	t.Run("reviewing", func(t *testing.T) {
		t.Parallel()
		opts := featureFixture(t, "review-crash")
		runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
		gitOK(t, opts.Root, "commit", "--allow-empty", "-m", "docs(feature): add unreviewed")
		opts.Request, opts.Resume, opts.AllowDirty = "", true, true
		if _, err := RunFeature(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "HEAD changed") {
			t.Fatal(err)
		}
	})
	t.Run("unsaved commit", func(t *testing.T) {
		t.Parallel()
		opts := featureFixture(t, "fallback")
		done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
		interrupted := *done
		interrupted.Status, interrupted.Commit = model.FeatureCommitting, ""
		saveTestSession(t, opts.Root, interrupted)
		head := gitOK(t, opts.Root, "rev-parse", "HEAD")
		opts.Request, opts.Resume = "", true
		restored := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
		if restored.Commit != done.Commit || gitOK(t, opts.Root, "rev-parse", "HEAD") != head {
			t.Fatalf("%+v", restored)
		}

		// Another commit on top is not ours.
		saveTestSession(t, opts.Root, interrupted)
		gitOK(t, opts.Root, "commit", "--allow-empty", "-m", "unrelated work")
		if _, err := RunFeature(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "HEAD changed") {
			t.Fatal(err)
		}
	})
}

func TestFeatureAnswerErrorKeepsQuestions(t *testing.T) {
	opts := featureFixture(t, "qa")
	opts.PromptUser = func(context.Context, []string, string) (string, error) { return "bad\x00reply", nil }
	failed := runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
	if len(failed.PendingQuestions) != 2 {
		t.Fatalf("%+v", failed)
	}
	opts.Request, opts.Resume, opts.Reply, opts.PromptUser = "", true, "first reply", nil
	done := runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
	if len(done.Turns) != 3 {
		t.Fatalf("%+v", done)
	}
}

func TestFeatureTimeout(t *testing.T) {
	opts := featureFixture(t, "hang")
	opts.Timeout = 100 * time.Millisecond
	state := runTestFeature(t, opts, model.FeatureFailed, model.ExitDrift)
	if state.FailureKind != model.FailureTimeout || state.Timeout != "100ms" {
		t.Fatalf("%+v", state)
	}
}

func TestFeatureHeartbeatElapsed(t *testing.T) {
	var got model.FeatureEvent
	f := featureExecution{started: time.Now().Add(-time.Hour), opts: FeatureOptions{EventSink: func(ev model.FeatureEvent) { got = ev }}}
	f.emit(model.FeatureEvent{Type: model.EventFeatureHeartbeat, ElapsedMS: 7})
	if got.ElapsedMS != 7 {
		t.Fatalf("heartbeat elapsed = %d", got.ElapsedMS)
	}
}

func TestFeatureDeletedFiles(t *testing.T) {
	opts := featureFixture(t, "qa")
	gitOK(t, opts.Root, "rm", "--quiet", "docs/specs/006_existing.md")
	f := featureExecution{execution: execution{Options: Options{Root: opts.Root}}}
	if err := f.refreshChanges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.session.ChangedFiles, []string{"docs/specs/006_existing.md"}) || len(f.session.SpecFiles) != 0 {
		t.Fatalf("%+v", f.session)
	}
}

// TestFeaturePromptMentionsTestDesign checks reifu's own prompts carry the test design of spec 037 §2.1.
func TestFeaturePromptMentionsTestDesign(t *testing.T) {
	root := filepath.Join("..", "..")
	for rel, phrases := range map[string][]string{
		addFeaturePrompt: {"**テスト設計**（必須", "`T1`・`T2`", "差し替えるもの", "**手動確認**", "`full（固定）`", "1 段階だけ下げる",
			"テスト設計の ID（例: `T3`〜`T5`）", "テスト設計のすべての ID を、いずれかのフェーズに割り当てる"},
		specReviewPrompt: {"仕様書にテスト設計があり、受け入れ基準のすべてがいずれかのテストまたは手動確認に対応しているか",
			"実時間を待たない形か", "テスト設計のすべての ID が、いずれかのフェーズの完了条件に割り当てられているか", "手動確認に回した項目に理由と手順があるか"},
		reviewPrompt: {"実時間を長く待つテスト禁止", "割り当てられた ID のテストが、書かれた置き場所・種別・差し替え方で実装されているか",
			"テスト設計のない古い仕様書では従来どおり"},
	} {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		for _, phrase := range phrases {
			if !strings.Contains(string(content), phrase) {
				t.Errorf("%s missing %q", rel, phrase)
			}
		}
	}
	if !strings.Contains(featureProtocolInstruction, "仕様書（テスト設計を含む）") {
		t.Errorf("featureProtocolInstruction does not mention the test design:\n%s", featureProtocolInstruction)
	}
}

// TestFeaturePromptMentionsTestSizes checks the prompt part of T14 of spec 043.
func TestFeaturePromptMentionsTestSizes(t *testing.T) {
	root := filepath.Join("..", "..")
	for rel, phrases := range map[string][]string{
		addFeaturePrompt: {"種別（Small／Medium／Large／手動）", "以前の「単体」は多くが Small", "`reifu hook verify --size large`",
			"`* **テスト**: small`、`medium`、`full`", "`workflow.test_sizes`", "書かなければ `full` と同じ", "`large` は書けない",
			"最後のフェーズで reifu が回す", "テストの仕組みそのもの",
			"Core ロジック（`* **テスト**: small`）と CLI・外部配線／結合テスト（`* **テスト**: medium`）を別フェーズに分け"},
		specReviewPrompt: {"種別（Small／Medium／Large／手動）", "Small になっていないか", "`* **テスト**:`",
			"Medium のテストを割り当てたフェーズが `small` になっていないか", "いつ・誰が回すか"},
		reviewPrompt: {"種別どおりの大きさ", "Small のテストが子プロセス・Git・ネットワークを使っていないか", "`testing.Short()`",
			"`workflow.verify_steps`・`workflow.test_sizes`・`workflow.gate_test_sizes`", "`* **テスト**:`", "検証を弱めていないか"},
	} {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		for _, phrase := range phrases {
			if !strings.Contains(string(content), phrase) {
				t.Errorf("%s missing %q", rel, phrase)
			}
		}
		for _, old := range []string{"種別（単体／結合／手動）", "WebSearch", "`Skill`", "TodoWrite"} {
			if strings.Contains(string(content), old) {
				t.Errorf("%s contains %q", rel, old)
			}
		}
	}
}

// TestReifuConfigTestSizes checks the configuration part of T14 of spec 043
// (§2.12): reifu's own .reifu.jsonc runs its tests through test_sizes, and
// verify_steps no longer runs go test.
func TestReifuConfigTestSizes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".reifu.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	var config model.ReifuConfig
	if err := jsonc.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	want := model.TestSizes{
		"small":  {{"go", "test", "-short", "-count=1", "./..."}},
		"medium": {{"go", "test", "-count=1", "./..."}},
	}
	if !config.Workflow.TestSizes.Equal(want) {
		t.Errorf("test_sizes = %q, want %q", config.Workflow.TestSizes, want)
	}
	if len(config.Workflow.GateTestSizes) != 0 {
		t.Errorf("gate_test_sizes = %q, want none", config.Workflow.GateTestSizes)
	}
	for _, step := range config.Workflow.VerifySteps {
		if len(step) >= 2 && step[0] == "go" && step[1] == "test" {
			t.Errorf("verify_steps still runs %q", step)
		}
	}
	if !strings.Contains(string(data), "仕様 040") {
		t.Error(".reifu.jsonc lost the reason for -count=1 (spec 040)")
	}
}

// TestFeatureInventoryBounds checks T1 of spec 046: featureInventory lists all
// files up to maxFeatureInventoryItems, caps longer directories to the last 10
// entries with an omission notice, and still computes the next number from all
// matching files.
func TestFeatureInventoryBounds(t *testing.T) {
	t.Parallel()

	t.Run("missing", func(t *testing.T) {
		t.Parallel()
		got, err := featureInventory(t.TempDir(), specsDir, 3)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "省略") || !strings.Contains(got, "次の連番: 001") {
			t.Fatalf("unexpected inventory:\n%s", got)
		}
	})

	t.Run("exactly_ten", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for i := 1; i <= maxFeatureInventoryItems; i++ {
			put(t, root, fmt.Sprintf("%s/%03d_spec.md", specsDir, i), "# spec\n")
		}
		got, err := featureInventory(root, specsDir, 3)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "省略") {
			t.Fatalf("unexpected omission notice for 10 items:\n%s", got)
		}
		requireContains(t, got, `"001_spec.md"`, `"010_spec.md"`, "次の連番: 011")
	})

	t.Run("over_limit_and_out_of_order_max", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		// "100_legacy.md" sorts between "09_phase.md" and "10_phase.md", so it
		// falls into the omitted prefix among 21 files while still determining
		// the next sequence number.
		for i := 1; i <= 20; i++ {
			put(t, root, fmt.Sprintf("%s/%02d_phase.md", phasesDir, i), "# phase\n")
		}
		put(t, root, phasesDir+"/100_legacy.md", "# legacy\n")
		put(t, root, phasesDir+"/notes.txt", "ignored\n")

		got, err := featureInventory(root, phasesDir, 2)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, got,
			"（ほか 11 件は省略。必要ならこのディレクトリか README.md を確認）",
			`"11_phase.md"`,
			`"20_phase.md"`,
			"次の連番: 101",
		)
		for _, omitted := range []string{`"01_phase.md"`, `"10_phase.md"`, `"100_legacy.md"`, `"notes.txt"`} {
			if strings.Contains(got, omitted) {
				t.Errorf("inventory should omit %s:\n%s", omitted, got)
			}
		}
	})
}
