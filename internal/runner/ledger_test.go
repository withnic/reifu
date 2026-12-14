package runner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

func writeLedgerFixture(t *testing.T, root, body string) {
	t.Helper()
	put(t, root, ledgerPath, body)
}

func readLedgerFixture(t *testing.T, root string) *model.PhaseLedger {
	t.Helper()
	ledger, err := loadLedger(root)
	if err != nil || ledger == nil {
		t.Fatalf("load ledger: %v (%v)", ledger, err)
	}
	return ledger
}

func TestLedgerFormat(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 999, time.FixedZone("JST", 9*3600))
	ledger := &model.PhaseLedger{Version: 1, Phases: map[string]model.PhaseLedgerEntry{}}
	setLedgerEntry(ledger, "09_b", model.PhaseLedgerEntry{Status: model.LedgerCompleted, At: at, Source: model.LedgerSourceRun, RunID: "20261128T184927Z-b0d10cdc2607e79a"})
	setLedgerEntry(ledger, "01_a", model.PhaseLedgerEntry{Status: model.LedgerCompleted, At: at, Source: model.LedgerSourceManual})
	setLedgerEntry(ledger, "02_C", model.PhaseLedgerEntry{Status: model.LedgerPending, At: at, Source: model.LedgerSourceManual})
	// A case-only rename replaces the old spelling.
	setLedgerEntry(ledger, "02_c", model.PhaseLedgerEntry{Status: model.LedgerPending, At: at, Source: model.LedgerSourceManual})
	data, err := encodeLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "version": 1,
  "phases": {
    "01_a": {
      "status": "completed",
      "at": "2026-11-29T01:00:00Z",
      "source": "manual"
    },
    "02_c": {
      "status": "pending",
      "at": "2026-11-29T01:00:00Z",
      "source": "manual"
    },
    "09_b": {
      "status": "completed",
      "at": "2026-11-29T01:00:00Z",
      "source": "run",
      "run_id": "20261128T184927Z-b0d10cdc2607e79a"
    }
  }
}
`
	if string(data) != want {
		t.Fatalf("unexpected ledger:\n%s\nwant:\n%s", data, want)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "prompts", "phases"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLedger(root, ledger); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ledgerPath)))
	if err != nil || string(raw) != want {
		t.Fatalf("written ledger differs: %q (%v)", raw, err)
	}
	loaded := readLedgerFixture(t, root)
	if len(loaded.Phases) != 3 || !loaded.Phases["09_b"].At.Equal(at.Truncate(time.Second)) {
		t.Fatalf("round trip lost data: %+v", loaded)
	}
}

func TestLedgerValidation(t *testing.T) {
	const entry = `{"status":"completed","at":"2026-11-29T10:00:00Z","source":"manual"}`
	cases := map[string]string{
		"invalid JSON":            `{"version":1,"phases":{`,
		"version":                 `{"version":2,"phases":{}}`,
		"missing version":         `{"phases":{}}`,
		"missing phases":          `{"version":1}`,
		"phases null":             `{"version":1,"phases":null}`,
		"phases not object":       `{"version":1,"phases":[]}`,
		"status":                  `{"version":1,"phases":{"01_a":{"status":"done","at":"2026-11-29T10:00:00Z","source":"manual"}}}`,
		"at":                      `{"version":1,"phases":{"01_a":{"status":"completed","at":"yesterday","source":"manual"}}}`,
		"missing at":              `{"version":1,"phases":{"01_a":{"status":"completed","source":"manual"}}}`,
		"source":                  `{"version":1,"phases":{"01_a":{"status":"completed","at":"2026-11-29T10:00:00Z","source":"robot"}}}`,
		"run without run_id":      `{"version":1,"phases":{"01_a":{"status":"completed","at":"2026-11-29T10:00:00Z","source":"run"}}}`,
		"duplicate (case)":        `{"version":1,"phases":{"01_a":` + entry + `,"01_A":` + entry + `}}`,
		"duplicate (exact)":       `{"version":1,"phases":{"01_a":` + entry + `,"01_a":` + entry + `}}`,
		"invalid phase file name": `{"version":1,"phases":{"../x":` + entry + `}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeLedger([]byte(body)); err == nil {
				t.Fatalf("decodeLedger accepted %s", body)
			}
		})
	}
	if ledger, err := decodeLedger([]byte(`{"version":1,"phases":{"01_a":` + entry + `}}`)); err != nil || len(ledger.Phases) != 1 {
		t.Fatalf("valid ledger rejected: %v", err)
	}

	// A corrupt ledger is skipped by status, but run and phase refuse to use it.
	opts, _ := fixture(t, true)
	t0 := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	old := makeRunFixture("20261129T010000Z-0000000000000001", t0,
		model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted})
	writeRunFixture(t, opts.Root, old.RunDir+"/run.json", old)
	writeLedgerFixture(t, opts.Root, `{"version":1,"phases":{"02_beta":{"status":"finished"}}}`)
	status := InspectStatus(context.Background(), opts.Root, model.ReifuConfig{})
	if !slices.Equal(status.PendingPhases, []string{"02_beta"}) {
		t.Fatalf("status should ignore the corrupt ledger, got %v", status.PendingPhases)
	}
	for _, mode := range []string{"dry-run", "run", "resume", "force"} {
		o := opts
		o.DryRun, o.Resume, o.Force = mode == "dry-run", mode == "resume", mode == "force"
		_, err := Run(context.Background(), o)
		if err == nil || model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), ledgerPath) {
			t.Fatalf("%s with corrupt ledger: %v", mode, err)
		}
	}
	if _, err := ListPhases(opts.Root); err == nil || !strings.Contains(err.Error(), ledgerPath) {
		t.Fatalf("ListPhases accepted corrupt ledger: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath)))
	if _, err := MarkPhases(context.Background(), MarkOptions{Root: opts.Root, Names: []string{"01_alpha"}, Status: model.LedgerCompleted}); err == nil {
		t.Fatal("MarkPhases accepted corrupt ledger")
	}
	after, _ := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath)))
	if string(before) != string(after) {
		t.Fatal("MarkPhases overwrote the corrupt ledger")
	}
}

func TestLedgerDecisions(t *testing.T) {
	t0 := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	ledgerJSON := func(entries ...string) string {
		return `{"version":1,"phases":{` + strings.Join(entries, ",") + `}}`
	}
	entry := func(name string, status model.LedgerStatus, at time.Time, source model.LedgerSource, runID string) string {
		s := `"` + name + `":{"status":"` + string(status) + `","at":"` + at.Format(time.RFC3339) + `","source":"` + string(source) + `"`
		if runID != "" {
			s += `,"run_id":"` + runID + `"`
		}
		return s + "}"
	}
	type check struct {
		name      string
		completed bool
		decidedBy model.PhaseDecisionSource
	}
	cases := []struct {
		name   string
		runs   []model.RunState
		ledger string
		want   []check
	}{
		{
			name:   "ledger only (fresh clone)",
			ledger: ledgerJSON(entry("01_alpha", model.LedgerCompleted, t0, model.LedgerSourceManual, "")),
			want:   []check{{"01_alpha", true, model.DecidedByLedger}, {"02_beta", false, model.DecidedByNone}},
		},
		{
			name: "ledger completed, later --phase run failed",
			runs: []model.RunState{makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
				model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseFailed})},
			ledger: ledgerJSON(entry("01_alpha", model.LedgerCompleted, t0, model.LedgerSourceRun, "20261129T010000Z-0000000000000001")),
			want:   []check{{"01_alpha", false, model.DecidedByRun}},
		},
		{
			name: "old run completed, later unmark",
			runs: []model.RunState{makeRunFixture("20261129T010000Z-0000000000000001", t0,
				model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted},
				model.PhaseRunRecord{Name: "02_beta", Status: model.PhaseCompleted})},
			ledger: ledgerJSON(entry("01_alpha", model.LedgerPending, t0.Add(time.Hour), model.LedgerSourceManual, "")),
			want:   []check{{"01_alpha", false, model.DecidedByLedger}, {"02_beta", true, model.DecidedByRun}},
		},
		{
			name: "same time uses the ledger",
			runs: []model.RunState{makeRunFixture("20261129T010000Z-0000000000000001", t0.Add(400*time.Millisecond),
				model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted},
				model.PhaseRunRecord{Name: "02_beta", Status: model.PhaseFailed})},
			ledger: ledgerJSON(
				entry("01_alpha", model.LedgerPending, t0, model.LedgerSourceManual, ""),
				entry("02_beta", model.LedgerCompleted, t0, model.LedgerSourceManual, "")),
			want: []check{{"01_alpha", false, model.DecidedByLedger}, {"02_beta", true, model.DecidedByLedger}},
		},
		{
			name: "same second, run started after the run that wrote the entry",
			runs: []model.RunState{
				makeRunFixture("20261129T010000Z-0000000000000001", t0.Add(100*time.Millisecond),
					model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted}),
				makeRunFixture("20261129T010000Z-0000000000000002", t0.Add(700*time.Millisecond),
					model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseFailed}),
			},
			ledger: ledgerJSON(entry("01_alpha", model.LedgerCompleted, t0, model.LedgerSourceRun, "20261129T010000Z-0000000000000001")),
			want:   []check{{"01_alpha", false, model.DecidedByRun}},
		},
		{
			name: "run stopped after writing its ledger entry",
			runs: []model.RunState{makeRunFixture("20261129T010000Z-0000000000000001", t0,
				model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseReviewing})},
			ledger: ledgerJSON(entry("01_alpha", model.LedgerCompleted, t0.Add(time.Minute), model.LedgerSourceRun, "20261129T010000Z-0000000000000001")),
			want:   []check{{"01_alpha", false, model.DecidedByRun}},
		},
		{
			name: "sub-second ledger timestamp compares at second precision",
			runs: []model.RunState{
				makeRunFixture("20261129T010000Z-0000000000000001", t0.Add(100*time.Millisecond),
					model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted}),
				makeRunFixture("20261129T010000Z-0000000000000002", t0.Add(700*time.Millisecond),
					model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseFailed}),
			},
			ledger: `{"version":1,"phases":{"01_alpha":{"status":"completed","at":"2026-11-29T01:00:00.500Z","source":"run","run_id":"20261129T010000Z-0000000000000001"}}}`,
			want:   []check{{"01_alpha", false, model.DecidedByRun}},
		},
		{
			name: "neither",
			want: []check{{"01_alpha", false, model.DecidedByNone}, {"02_beta", false, model.DecidedByNone}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writePhaseFiles(t, root, "01_alpha", "02_beta")
			for _, run := range tc.runs {
				writeRunFixture(t, root, run.RunDir+"/run.json", run)
			}
			if tc.ledger != "" {
				writeLedgerFixture(t, root, tc.ledger)
			}
			report, err := ListPhases(root)
			if err != nil {
				t.Fatal(err)
			}
			var pending []string
			for _, phase := range report.Phases {
				if phase.Status == model.LedgerPending {
					pending = append(pending, phase.Name)
				}
			}
			for _, want := range tc.want {
				i := slices.IndexFunc(report.Phases, func(p model.PhaseListEntry) bool { return p.Name == want.name })
				if i < 0 {
					t.Fatalf("missing %s in %+v", want.name, report)
				}
				got := report.Phases[i]
				if (got.Status == model.LedgerCompleted) != want.completed || got.DecidedBy != want.decidedBy {
					t.Fatalf("%s: got %+v, want %+v", want.name, got, want)
				}
				if (got.At == nil) != (want.decidedBy == model.DecidedByNone) {
					t.Fatalf("%s: unexpected at %v", want.name, got.At)
				}
			}
			status := InspectStatus(context.Background(), root, model.ReifuConfig{})
			if !slices.Equal(status.PendingPhases, pending) {
				t.Fatalf("status pending %v, list pending %v", status.PendingPhases, pending)
			}
		})
	}
}

func ledgerCommitFiles(t *testing.T, root, sha string) []string {
	t.Helper()
	out := strings.ReplaceAll(gitOK(t, root, "show", "--name-only", "--format=", sha), "\r", "")
	return strings.Split(out, "\n")
}

func TestRunWritesLedger(t *testing.T) {
	t.Parallel()
	t.Run("review commit carries the ledger even without review changes", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-noop")
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		ledger := readLedgerFixture(t, opts.Root)
		for _, phase := range res.State.Phases {
			if phase.ReviewCommit == "" || phase.ReviewCommit == phase.ImplementCommit {
				t.Fatalf("missing review commit: %+v", phase)
			}
			if files := ledgerCommitFiles(t, opts.Root, phase.ReviewCommit); !slices.Equal(files, []string{ledgerPath}) {
				t.Fatalf("review commit for %s contains %v", phase.Name, files)
			}
			if files := ledgerCommitFiles(t, opts.Root, phase.ImplementCommit); slices.Contains(files, ledgerPath) {
				t.Fatalf("implementation commit for %s contains the ledger", phase.Name)
			}
			entry := ledger.Phases[phase.Name]
			if entry.Status != model.LedgerCompleted || entry.Source != model.LedgerSourceRun || entry.RunID != res.State.RunID {
				t.Fatalf("unexpected ledger entry %+v", entry)
			}
		}
		if status := gitOK(t, opts.Root, "status", "--porcelain", "--", ledgerPath); status != "" {
			t.Fatalf("ledger left uncommitted: %q", status)
		}
		subject := gitOK(t, opts.Root, "log", "-1", "--format=%s")
		if subject != "fix(review): address review for 02_beta" {
			t.Fatalf("unexpected last commit %q", subject)
		}
	})

	t.Run("--no-review puts the ledger in the implementation commit", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		opts.NoReview = true
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		for _, phase := range res.State.Phases {
			files := ledgerCommitFiles(t, opts.Root, phase.ImplementCommit)
			if !slices.Contains(files, ledgerPath) || !slices.Contains(files, phase.Name+"-implement.txt") {
				t.Fatalf("implementation commit for %s contains %v", phase.Name, files)
			}
		}
		if len(readLedgerFixture(t, opts.Root).Phases) != 2 {
			t.Fatal("ledger does not list both phases")
		}
	})

	t.Run("--no-commit writes without committing; --dry-run does not write", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		head := gitOK(t, opts.Root, "rev-parse", "HEAD")
		dry := opts
		dry.DryRun = true
		if _, err := Run(context.Background(), dry); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath))); !os.IsNotExist(err) {
			t.Fatalf("dry run wrote the ledger: %v", err)
		}
		opts.NoCommit = true
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		if len(readLedgerFixture(t, opts.Root).Phases) != 2 {
			t.Fatal("ledger not written with --no-commit")
		}
		if got := gitOK(t, opts.Root, "rev-parse", "HEAD"); got != head {
			t.Fatal("--no-commit created a commit")
		}
		if status := gitOK(t, opts.Root, "status", "--porcelain", "--", ledgerPath); !strings.Contains(status, "??") {
			t.Fatalf("ledger should be untracked, got %q", status)
		}
	})

	t.Run("skipped and previously completed phases are not rewritten", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "fail-review")
		first, err := Run(context.Background(), opts)
		if err == nil {
			t.Fatal("review should fail")
		}
		// 01_alpha's review failed, so it is not in the ledger yet.
		if _, err := os.Lstat(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath))); !os.IsNotExist(err) {
			t.Fatalf("failed phase wrote the ledger: %v", err)
		}
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "")
		resume := opts
		resume.Resume, resume.AllowDirty = true, true
		if _, err := Run(context.Background(), resume); err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		ledger := readLedgerFixture(t, opts.Root)
		if ledger.Phases["01_alpha"].RunID != first.State.RunID || ledger.Phases["02_beta"].RunID != first.State.RunID {
			t.Fatalf("unexpected ledger after resume: %+v", ledger)
		}
		before, err := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath)))
		if err != nil {
			t.Fatal(err)
		}
		// Re-run with --resume on a completed checkpoint and with default skip-completed.
		if _, err := Run(context.Background(), resume); err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		res, err := Run(context.Background(), opts)
		if err != nil || len(res.State.Phases) != 0 {
			t.Fatalf("default skip-completed: %+v (%v)\n%s", res.State, err, progress)
		}
		after, err := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(ledgerPath)))
		if err != nil || string(after) != string(before) {
			t.Fatalf("ledger rewritten:\n%s\nwas:\n%s", after, before)
		}
	})

	t.Run("default run omits ledger-only phases", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		writeLedgerFixture(t, opts.Root, `{"version":1,"phases":{"01_ALPHA":{"status":"completed","at":"2026-11-29T01:00:00Z","source":"manual"}}}`+"\n")
		gitOK(t, opts.Root, "add", ledgerPath)
		gitOK(t, opts.Root, "commit", "-m", "ledger")
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		if len(res.State.Phases) != 1 || res.State.Phases[0].Name != "02_beta" || res.State.Phases[0].Status != model.PhaseCompleted {
			t.Fatalf("unexpected run phases %+v", res.State.Phases)
		}
		if strings.Contains(progress.String(), "01_alpha (implement") {
			t.Fatalf("ledger-only phase was executed:\n%s", progress)
		}
		if _, err := os.Lstat(filepath.Join(opts.Root, "01_alpha-implement.txt")); !os.IsNotExist(err) {
			t.Fatal("ledger-only phase was implemented")
		}
		// The saved run stays loadable and readable.
		saved, err := LoadRun(opts.Root, res.State.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ReadReviews(opts.Root, saved, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadPhaseLog(opts.Root, saved, "01_alpha"); err == nil || !strings.Contains(err.Error(), "unknown phase") {
			t.Fatalf("expected missing phase for ledger-only phase, got %v", err)
		}
		ledger := readLedgerFixture(t, opts.Root)
		if ledger.Phases["01_ALPHA"].Source != model.LedgerSourceManual || ledger.Phases["02_beta"].RunID != res.State.RunID {
			t.Fatalf("unexpected ledger %+v", ledger)
		}
		summary, err := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(res.State.RunDir+"/summary.md")))
		if err != nil || !strings.Contains(string(summary), "02_beta") || strings.Contains(string(summary), "01_alpha") {
			t.Fatalf("summary contains unexpected phases: %s (%v)", summary, err)
		}
	})

	t.Run("--resume succeeds after default run skipped a ledger-only phase", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		writeLedgerFixture(t, opts.Root, `{"version":1,"phases":{"01_alpha":{"status":"completed","at":"2026-11-29T01:00:00Z","source":"manual"}}}`+"\n")
		gitOK(t, opts.Root, "add", ledgerPath)
		gitOK(t, opts.Root, "commit", "-m", "ledger")
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "fail-review")
		if _, err := Run(context.Background(), opts); err == nil {
			t.Fatal("expected 02_beta review to fail")
		}
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "")
		resume := opts
		resume.Resume, resume.AllowDirty = true, true
		res, err := Run(context.Background(), resume)
		if err != nil {
			t.Fatalf("resume after ledger-only skip: %v\n%s", err, progress)
		}
		if res.State.Summary().Completed != 1 || len(res.State.Phases) != 1 || res.State.Phases[0].Name != "02_beta" {
			t.Fatalf("unexpected resumed state: %+v", res.State)
		}
		if _, err := os.Lstat(filepath.Join(opts.Root, "01_alpha-implement.txt")); !os.IsNotExist(err) {
			t.Fatal("ledger-only phase was re-executed during resume")
		}
		ledger := readLedgerFixture(t, opts.Root)
		if ledger.Phases["01_alpha"].Source != model.LedgerSourceManual || ledger.Phases["02_beta"].RunID != res.State.RunID {
			t.Fatalf("unexpected ledger after resume: %+v", ledger)
		}
	})

	t.Run("first write imports completed phases from run history", func(t *testing.T) {
		t.Parallel()
		opts, progress := fixture(t, true)
		t0 := time.Date(2026, 11, 28, 18, 49, 27, 500, time.UTC)
		old := makeRunFixture("20261128T184927Z-b0d10cdc2607e79a", t0,
			model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted, ImplementCommit: "c1"})
		writeRunFixture(t, opts.Root, old.RunDir+"/run.json", old)
		opts.Phase = "02_beta"
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("%v\n%s", err, progress)
		}
		ledger := readLedgerFixture(t, opts.Root)
		imported := ledger.Phases["01_alpha"]
		if imported.Status != model.LedgerCompleted || imported.Source != model.LedgerSourceHistory ||
			imported.RunID != old.RunID || !imported.At.Equal(t0.Truncate(time.Second)) {
			t.Fatalf("unexpected imported entry %+v", imported)
		}
		if ledger.Phases["02_beta"].Source != model.LedgerSourceRun {
			t.Fatalf("unexpected ledger %+v", ledger)
		}
		files := ledgerCommitFiles(t, opts.Root, res.State.Phases[0].ReviewCommit)
		if !slices.Contains(files, ledgerPath) {
			t.Fatalf("import not in the phase's last commit: %v", files)
		}
		show := gitOK(t, opts.Root, "show", res.State.Phases[0].ReviewCommit+":"+ledgerPath)
		if !strings.Contains(show, `"source": "history"`) {
			t.Fatalf("committed ledger lacks the import:\n%s", show)
		}
	})
}

func TestPhaseMarkAndListEdgeCases(t *testing.T) {
	t.Run("mark creates ledger even when phase was already completed in run history", func(t *testing.T) {
		root := t.TempDir()
		writePhaseFiles(t, root, "01_alpha", "02_beta")
		t0 := time.Date(2026, 11, 28, 18, 49, 27, 0, time.UTC)
		old := makeRunFixture("20261128T184927Z-b0d10cdc2607e79a", t0,
			model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseCompleted},
			model.PhaseRunRecord{Name: "02_beta", Status: model.PhaseCompleted})
		writeRunFixture(t, root, old.RunDir+"/run.json", old)

		res, err := MarkPhases(context.Background(), MarkOptions{
			Root: root, Names: []string{"01_alpha"}, Status: model.LedgerCompleted, NoCommit: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Report.Changed, []string{"01_alpha"}) || len(res.Report.Unchanged) != 0 {
			t.Fatalf("unexpected report: %+v", res.Report)
		}
		ledger := readLedgerFixture(t, root)
		if ledger.Phases["01_alpha"].Source != model.LedgerSourceManual || ledger.Phases["01_alpha"].RunID != "" {
			t.Fatalf("01_alpha should be manual: %+v", ledger.Phases["01_alpha"])
		}
		if ledger.Phases["02_beta"].Source != model.LedgerSourceHistory || ledger.Phases["02_beta"].RunID != old.RunID {
			t.Fatalf("02_beta should be imported from history: %+v", ledger.Phases["02_beta"])
		}
	})

	t.Run("list succeeds with empty phases directory and reports orphans", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "prompts", "phases"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeLedgerFixture(t, root, `{"version":1,"phases":{"01_old":{"status":"completed","at":"2026-11-29T01:00:00Z","source":"manual"}}}`+"\n")
		report, err := ListPhases(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Phases) != 0 || !slices.Equal(report.Orphans, []string{"01_old"}) {
			t.Fatalf("unexpected report: %+v", report)
		}
	})

	t.Run("mark refreshes ledger when a newer failed run overrode completed status", func(t *testing.T) {
		root := t.TempDir()
		writePhaseFiles(t, root, "01_alpha")
		t0 := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
		writeLedgerFixture(t, root, `{"version":1,"phases":{"01_alpha":{"status":"completed","at":"2026-11-29T01:00:00Z","source":"run","run_id":"20261129T010000Z-0000000000000001"}}}`+"\n")
		failed := makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
			model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseFailed})
		writeRunFixture(t, root, failed.RunDir+"/run.json", failed)

		before, err := ListPhases(root)
		if err != nil || before.Phases[0].Status != model.LedgerPending || before.Phases[0].DecidedBy != model.DecidedByRun {
			t.Fatalf("expected pending before mark, got %+v (%v)", before, err)
		}
		res, err := MarkPhases(context.Background(), MarkOptions{
			Root: root, Names: []string{"01_alpha"}, Status: model.LedgerCompleted, NoCommit: true,
			Now: func() time.Time { return t0.Add(2 * time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Report.Changed, []string{"01_alpha"}) || len(res.Report.Unchanged) != 0 {
			t.Fatalf("mark should update overridden ledger entry: %+v", res.Report)
		}
		after, err := ListPhases(root)
		if err != nil || after.Phases[0].Status != model.LedgerCompleted || after.Phases[0].DecidedBy != model.DecidedByLedger {
			t.Fatalf("expected completed after mark, got %+v (%v)", after, err)
		}
	})

	t.Run("unborn git repo commits only the ledger and preserves other staged files", func(t *testing.T) {
		root := t.TempDir()
		t.Cleanup(func() { makeWritable(filepath.Join(root, ".git")) })
		copyGitTemplate(t, "runner-empty", root, func(dir string) error {
			return initEmptyGitTemplate(dir, "Runner Test", "runner@example.invalid")
		})
		writePhaseFiles(t, root, "01_alpha")
		put(t, root, "staged.txt", "staged\n")
		gitOK(t, root, "add", "staged.txt")

		res, err := MarkPhases(context.Background(), MarkOptions{
			Root: root, Names: []string{"01_alpha"}, Status: model.LedgerCompleted,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Report.Commit == "" || !slices.Equal(ledgerCommitFiles(t, root, "HEAD"), []string{ledgerPath}) {
			t.Fatalf("unexpected unborn commit: %+v, files=%v", res.Report, ledgerCommitFiles(t, root, "HEAD"))
		}
		if got := gitOK(t, root, "diff", "--cached", "--name-only"); got != "staged.txt" {
			t.Fatalf("other staged file was disturbed: %q", got)
		}
	})

	t.Run("external symlink at prompts/phases is rejected", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		put(t, outside, "01_outside.md", "outside\n")
		put(t, outside, "completed.json", `{"version":1,"phases":{"01_outside":{"status":"completed","at":"2026-11-29T01:00:00Z","source":"manual"}}}`+"\n")
		if err := os.MkdirAll(filepath.Join(root, "prompts"), 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "prompts", "phases")
		if err := os.Symlink(outside, link); err != nil {
			if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
				t.Fatal(err)
			}
			skipMedium(t) // a junction starts cmd.exe
			cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, outside)
			if out, jErr := cmd.CombinedOutput(); jErr != nil {
				t.Fatalf("create junction: %v (%s)", jErr, out)
			}
		}
		if _, err := loadLedger(root); err == nil {
			t.Fatal("loadLedger accepted external symlink")
		}
		if _, err := ListPhases(root); err == nil {
			t.Fatal("ListPhases accepted external symlink")
		}
		if _, err := MarkPhases(context.Background(), MarkOptions{
			Root: root, Names: []string{"01_outside"}, Status: model.LedgerCompleted, NoCommit: true,
		}); err == nil {
			t.Fatal("MarkPhases accepted external symlink")
		}
		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if len(status.Phases) != 0 || len(status.PendingPhases) != 0 {
			t.Fatalf("status leaked phases through external symlink: %+v", status)
		}
	})
}

func TestFormatSkippedPhases(t *testing.T) {
	cases := []struct {
		names []string
		want  string
	}{
		{[]string{"01_a"}, "01_a"},
		{[]string{"01_a", "02_b", "03_c"}, "01_a, 02_b, 03_c"},
		{[]string{"01_a", "02_b", "03_c", "04_d"}, "01_a 〜 04_d"},
	}
	for _, tc := range cases {
		if got := FormatSkippedPhases(tc.names); got != tc.want {
			t.Errorf("FormatSkippedPhases(%v) = %q, want %q", tc.names, got, tc.want)
		}
	}
}
