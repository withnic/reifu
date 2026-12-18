package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

func writeRunFixture(t *testing.T, root, rel string, run model.RunState) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeRunFixture(id string, startedAt time.Time, phases ...model.PhaseRunRecord) model.RunState {
	dir := runsDir + "/" + id
	for i := range phases {
		if phases[i].File == "" {
			phases[i].File = phasesDir + "/" + phases[i].Name + ".md"
		}
		if phases[i].ImplementLog == "" {
			phases[i].ImplementLog = dir + "/" + phases[i].Name + "_implement.log"
		}
		if phases[i].ReviewReport == "" {
			phases[i].ReviewReport = dir + "/" + phases[i].Name + "_review.md"
		}
	}
	return model.RunState{
		Version:   1,
		RunID:     id,
		StartedAt: startedAt,
		UpdatedAt: startedAt,
		RunDir:    dir,
		Phases:    phases,
	}
}

func writePhaseFiles(t *testing.T, root string, names ...string) {
	t.Helper()
	dir := filepath.Join(root, filepath.FromSlash(phasesDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte("Implement "+name+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompletedPhasesFromHistory(t *testing.T) {
	t0 := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)

	t.Run("across partial runs (--from) and new phases", func(t *testing.T) {
		root := t.TempDir()
		run1 := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_a", Status: model.PhaseCompleted, ImplementCommit: "c01", DurationMS: 10},
			model.PhaseRunRecord{Name: "02_b", Status: model.PhaseCompleted, ImplementCommit: "c02", DurationMS: 20},
			model.PhaseRunRecord{Name: "03_c", Status: model.PhaseCompleted, ImplementCommit: "c03", DurationMS: 30},
			model.PhaseRunRecord{Name: "04_d", Status: model.PhaseCompleted, ImplementCommit: "c04", DurationMS: 40},
			model.PhaseRunRecord{Name: "05_e", Status: model.PhaseCompleted, ImplementCommit: "c05", DurationMS: 50},
		)
		run2 := makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
			model.PhaseRunRecord{Name: "06_f", Status: model.PhaseCompleted, ImplementCommit: "c06", DurationMS: 60},
			model.PhaseRunRecord{Name: "07_g", Status: model.PhaseCompleted, ImplementCommit: "c07", DurationMS: 70},
			model.PhaseRunRecord{Name: "08_h", Status: model.PhaseCompleted, ImplementCommit: "c08", DurationMS: 80},
		)
		writeRunFixture(t, root, run1.RunDir+"/run.json", run1)
		writeRunFixture(t, root, run2.RunDir+"/run.json", run2)
		writeRunFixture(t, root, checkpoint, run2)
		phases := []string{"01_a", "02_b", "03_c", "04_d", "05_e", "06_f", "07_g", "08_h", "09_i", "10_j"}
		writePhaseFiles(t, root, phases...)

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, phases, &warn)
		if warn.Len() != 0 {
			t.Fatalf("unexpected warnings: %s", warn.String())
		}
		if len(completed) != 8 {
			t.Fatalf("want 8 completed phases, got %d: %+v", len(completed), completed)
		}
		if completed["01_a"].ImplementCommit != "c01" || completed["05_e"].ImplementCommit != "c05" ||
			completed["06_f"].ImplementCommit != "c06" || completed["08_h"].ImplementCommit != "c08" {
			t.Fatalf("unexpected carried commits: %+v", completed)
		}
		if _, ok := completed["09_i"]; ok {
			t.Fatalf("09_i should be pending")
		}
		if _, ok := completed["10_j"]; ok {
			t.Fatalf("10_j should be pending")
		}

		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if !slices.Equal(status.PendingPhases, []string{"09_i", "10_j"}) {
			t.Fatalf("want pending [09_i 10_j], got %v", status.PendingPhases)
		}
		if status.LatestRun == nil || status.LatestRun.RunID != run2.RunID {
			t.Fatalf("want latest_run %s, got %+v", run2.RunID, status.LatestRun)
		}
	})

	t.Run("newer non-completed status overrides older completed", func(t *testing.T) {
		for _, newerStatus := range []model.PhaseStatus{
			model.PhasePending, model.PhaseImplementing, model.PhaseImplemented,
			model.PhaseReviewing, model.PhaseFailed, model.PhaseBlocked,
		} {
			t.Run(string(newerStatus), func(t *testing.T) {
				root := t.TempDir()
				oldRun := makeRunFixture("20261129T010000Z-0000000000000001", t0,
					model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "c1"},
					model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "c2"},
				)
				newRun := makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
					model.PhaseRunRecord{Name: "02_SECOND", Status: newerStatus},
				)
				writeRunFixture(t, root, oldRun.RunDir+"/run.json", oldRun)
				writeRunFixture(t, root, newRun.RunDir+"/run.json", newRun)
				writeRunFixture(t, root, checkpoint, newRun)
				writePhaseFiles(t, root, "01_first", "02_second")

				completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, nil)
				if _, ok := completed["01_first"]; !ok {
					t.Fatalf("01_first should remain completed")
				}
				if _, ok := completed["02_second"]; ok {
					t.Fatalf("02_second should be incomplete when newer run is %s", newerStatus)
				}
				status := InspectStatus(context.Background(), root, model.ReifuConfig{})
				if !slices.Equal(status.PendingPhases, []string{"02_second"}) {
					t.Fatalf("want pending [02_second], got %v", status.PendingPhases)
				}
			})
		}
	})

	t.Run("newer --phase completion overrides older failed", func(t *testing.T) {
		root := t.TempDir()
		oldRun := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "c1"},
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseFailed},
		)
		newRun := makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "c2-new"},
		)
		writeRunFixture(t, root, oldRun.RunDir+"/run.json", oldRun)
		writeRunFixture(t, root, newRun.RunDir+"/run.json", newRun)
		writeRunFixture(t, root, checkpoint, newRun)
		writePhaseFiles(t, root, "01_first", "02_second")

		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, nil)
		if completed["01_first"].ImplementCommit != "c1" || completed["02_second"].ImplementCommit != "c2-new" {
			t.Fatalf("unexpected completed records: %+v", completed)
		}
		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if len(status.PendingPhases) != 0 {
			t.Fatalf("want no pending phases, got %v", status.PendingPhases)
		}
	})

	t.Run("checkpoint takes precedence over runs/<run_id>/run.json with same run_id", func(t *testing.T) {
		root := t.TempDir()
		const id = "20261129T020000Z-0000000000000002"
		diskRun := makeRunFixture(id, t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseFailed},
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "from-disk"},
		)
		cpRun := makeRunFixture(id, t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "from-checkpoint"},
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseFailed},
		)
		writeRunFixture(t, root, diskRun.RunDir+"/run.json", diskRun)
		writeRunFixture(t, root, checkpoint, cpRun)
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if warn.Len() != 0 {
			t.Fatalf("unexpected warnings: %s", warn.String())
		}
		if completed["01_first"].ImplementCommit != "from-checkpoint" {
			t.Fatalf("checkpoint did not win for 01_first: %+v", completed)
		}
		if _, ok := completed["02_second"]; ok {
			t.Fatalf("checkpoint failed status should override disk completed for 02_second")
		}
		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if !slices.Equal(status.PendingPhases, []string{"02_second"}) {
			t.Fatalf("want pending [02_second], got %v", status.PendingPhases)
		}
	})

	t.Run("ordering by started_at desc then run_id desc", func(t *testing.T) {
		root := t.TempDir()
		// run-a has newer started_at than run-z despite smaller run_id.
		older := makeRunFixture("run-z", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "older"},
		)
		newer := makeRunFixture("run-a", t0.Add(time.Minute),
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "newer"},
		)
		// Same started_at: tie-break by run_id desc (tie-2 > tie-1).
		tie1 := makeRunFixture("tie-1", t0.Add(2*time.Minute),
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "tie1"},
		)
		tie2 := makeRunFixture("tie-2", t0.Add(2*time.Minute),
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "tie2"},
		)
		for _, r := range []model.RunState{older, newer, tie1, tie2} {
			writeRunFixture(t, root, r.RunDir+"/run.json", r)
		}

		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, nil)
		if completed["01_first"].ImplementCommit != "newer" {
			t.Fatalf("want started_at desc winner, got %+v", completed["01_first"])
		}
		if completed["02_second"].ImplementCommit != "tie2" {
			t.Fatalf("want run_id desc tie-break winner, got %+v", completed["02_second"])
		}
	})

	t.Run("skips corrupt run.json and missing initial snapshot without stopping", func(t *testing.T) {
		root := t.TempDir()
		validRun := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "good"},
		)
		writeRunFixture(t, root, validRun.RunDir+"/run.json", validRun)
		// Corrupt run.json in history and corrupt checkpoint.
		badPath := filepath.Join(root, filepath.FromSlash(runsDir+"/20261129T020000Z-0000000000000bad/run.json"))
		if err := os.MkdirAll(filepath.Dir(badPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(badPath, []byte("{corrupt\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, checkpoint), []byte("{corrupt-cp\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Run directory without run.json yet (in-progress initial snapshot).
		creatingDir := filepath.Join(root, filepath.FromSlash(runsDir+"/20261129T030000Z-0000000000000new"))
		if err := os.MkdirAll(creatingDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if completed["01_first"].ImplementCommit != "good" {
			t.Fatalf("valid run was not used: %+v", completed)
		}
		if _, ok := completed["02_second"]; ok {
			t.Fatalf("02_second should be incomplete")
		}
		lines := strings.Split(strings.TrimSpace(warn.String()), "\n")
		if len(lines) != 2 {
			t.Fatalf("want 2 warning lines (checkpoint + corrupt run.json), got %d:\n%s", len(lines), warn.String())
		}
		if !strings.Contains(warn.String(), checkpoint) || !strings.Contains(warn.String(), "20261129T020000Z-0000000000000bad/run.json") {
			t.Fatalf("warnings missing expected paths:\n%s", warn.String())
		}
		if strings.Contains(warn.String(), "20261129T030000Z-0000000000000new") {
			t.Fatalf("missing initial snapshot should not warn:\n%s", warn.String())
		}

		// ListRuns behavior must remain unchanged (returns error on corrupt run.json).
		if _, err := ListRuns(root); err == nil {
			t.Fatalf("ListRuns should still return an error for corrupt run.json")
		}

		// InspectStatus uses valid run silently.
		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if !slices.Equal(status.PendingPhases, []string{"02_second"}) {
			t.Fatalf("want pending [02_second], got %v", status.PendingPhases)
		}
	})

	t.Run("no runs emits fallback warning when warn writer provided", func(t *testing.T) {
		root := t.TempDir()
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if len(completed) != 0 {
			t.Fatalf("want empty completed, got %+v", completed)
		}
		if !strings.Contains(warn.String(), "warning: could not read .reifu.run.json") {
			t.Fatalf("missing fallback warning: %q", warn.String())
		}

		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if !slices.Equal(status.PendingPhases, []string{"01_first", "02_second"}) {
			t.Fatalf("want all phases pending, got %v", status.PendingPhases)
		}
	})

	t.Run("valid checkpoint shadows corrupt runs snapshot without warning", func(t *testing.T) {
		root := t.TempDir()
		const id = "20261129T020000Z-0000000000000002"
		cpRun := makeRunFixture(id, t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "from-cp"},
		)
		writeRunFixture(t, root, checkpoint, cpRun)
		badPath := filepath.Join(root, filepath.FromSlash(runsDir+"/"+id+"/run.json"))
		if err := os.MkdirAll(filepath.Dir(badPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(badPath, []byte("{corrupt\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writePhaseFiles(t, root, "01_first")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first"}, &warn)
		if warn.Len() != 0 {
			t.Fatalf("shadowed corrupt snapshot should not warn: %q", warn.String())
		}
		if completed["01_first"].ImplementCommit != "from-cp" {
			t.Fatalf("checkpoint should win: %+v", completed)
		}
	})

	t.Run("resolves history without warning when checkpoint is absent", func(t *testing.T) {
		root := t.TempDir()
		run1 := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "from-history"},
		)
		writeRunFixture(t, root, run1.RunDir+"/run.json", run1)
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if warn.Len() != 0 {
			t.Fatalf("unexpected warning when history exists without checkpoint: %q", warn.String())
		}
		if completed["01_first"].ImplementCommit != "from-history" {
			t.Fatalf("history run was not used: %+v", completed)
		}
		if _, ok := completed["02_second"]; ok {
			t.Fatalf("02_second should be incomplete")
		}
	})

	t.Run("skips run snapshot with mismatched run_id", func(t *testing.T) {
		root := t.TempDir()
		validRun := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "valid"},
		)
		mismatched := makeRunFixture("20261129T020000Z-0000000000000002", t0.Add(time.Hour),
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "mismatched"},
		)
		writeRunFixture(t, root, validRun.RunDir+"/run.json", validRun)
		writeRunFixture(t, root, runsDir+"/20261129T030000Z-0000000000000003/run.json", mismatched)
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if completed["01_first"].ImplementCommit != "valid" {
			t.Fatalf("valid run should still be used: %+v", completed)
		}
		if _, ok := completed["02_second"]; ok {
			t.Fatalf("mismatched run_id snapshot must be rejected")
		}
		if !strings.Contains(warn.String(), "20261129T030000Z-0000000000000003/run.json") {
			t.Fatalf("expected warning for mismatched snapshot, got %q", warn.String())
		}
	})

	t.Run("rejects symlinked runs outside project root", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		const escapedID = "20261129T020000Z-0000000000000esc"
		escapedRun := makeRunFixture(escapedID, t0.Add(time.Hour),
			model.PhaseRunRecord{Name: "02_second", Status: model.PhaseCompleted, ImplementCommit: "escaped"},
		)
		writeRunFixture(t, outside, "run.json", escapedRun)

		validRun := makeRunFixture("20261129T010000Z-0000000000000001", t0,
			model.PhaseRunRecord{Name: "01_first", Status: model.PhaseCompleted, ImplementCommit: "inside"},
		)
		writeRunFixture(t, root, validRun.RunDir+"/run.json", validRun)
		directoryLink(t, outside, filepath.Join(root, filepath.FromSlash(runsDir+"/"+escapedID)))
		writePhaseFiles(t, root, "01_first", "02_second")

		var warn bytes.Buffer
		completed := completedPhasesFromHistory(root, []string{"01_first", "02_second"}, &warn)
		if completed["01_first"].ImplementCommit != "inside" {
			t.Fatalf("valid in-root run should still be used: %+v", completed)
		}
		if _, ok := completed["02_second"]; ok {
			t.Fatalf("escaped symlinked run directory must be rejected")
		}
		if !strings.Contains(warn.String(), escapedID+"/run.json") {
			t.Fatalf("expected warning for escaped run directory, got %q", warn.String())
		}
		status := InspectStatus(context.Background(), root, model.ReifuConfig{})
		if !slices.Equal(status.PendingPhases, []string{"02_second"}) {
			t.Fatalf("InspectStatus should ignore escaped run directory, got %v", status.PendingPhases)
		}

		// Also reject when .reifu/runs itself points outside root.
		root2 := t.TempDir()
		outsideRuns := t.TempDir()
		writeRunFixture(t, outsideRuns, escapedID+"/run.json", escapedRun)
		if err := os.MkdirAll(filepath.Join(root2, ".reifu"), 0o755); err != nil {
			t.Fatal(err)
		}
		directoryLink(t, outsideRuns, filepath.Join(root2, filepath.FromSlash(runsDir)))
		writePhaseFiles(t, root2, "02_second")

		var warn2 bytes.Buffer
		completed2 := completedPhasesFromHistory(root2, []string{"02_second"}, &warn2)
		if len(completed2) != 0 {
			t.Fatalf("escaped runs dir must be rejected: %+v", completed2)
		}
		if !strings.Contains(warn2.String(), runsDir) {
			t.Fatalf("expected warning for escaped runs dir, got %q", warn2.String())
		}
		status2 := InspectStatus(context.Background(), root2, model.ReifuConfig{})
		if !slices.Equal(status2.PendingPhases, []string{"02_second"}) {
			t.Fatalf("InspectStatus should ignore escaped runs dir, got %v", status2.PendingPhases)
		}
	})
}

func TestValidateRunStateCarriedArtifacts(t *testing.T) {
	const (
		current = "20261129T000000Z-0123456789abcdef"
		earlier = "20261128T000000Z-fedcba9876543210"
	)
	curDir, oldDir := runsDir+"/"+current, runsDir+"/"+earlier
	record := func(status model.PhaseStatus, dir, stem string) model.PhaseRunRecord {
		return model.PhaseRunRecord{
			Name: "01_first", File: phasesDir + "/01_first.md", Status: status,
			ImplementLog: dir + "/" + stem + "_implement.log", ReviewReport: dir + "/" + stem + "_review.md",
		}
	}
	cases := []struct {
		name  string
		phase model.PhaseRunRecord
		ok    bool
	}{
		{"pending in current run", record(model.PhasePending, curDir, "01_first"), true},
		{"completed in current run", record(model.PhaseCompleted, curDir, "01_first"), true},
		{"completed from earlier run", record(model.PhaseCompleted, oldDir, "01_first"), true},
		{"completed from earlier run after case rename", record(model.PhaseCompleted, oldDir, "01_FIRST"), true},
		{"pending from earlier run", record(model.PhasePending, oldDir, "01_first"), false},
		{"failed from earlier run", record(model.PhaseFailed, oldDir, "01_first"), false},
		{"completed with traversal run ID", record(model.PhaseCompleted, runsDir+"/..", "01_first"), false},
		{"completed outside runs dir", record(model.PhaseCompleted, ".reifu/other", "01_first"), false},
		{"completed with nested directory", record(model.PhaseCompleted, oldDir+"/x", "01_first"), false},
		{"completed with other phase name", record(model.PhaseCompleted, oldDir, "02_second"), false},
		{"completed with mismatched review run", func() model.PhaseRunRecord {
			p := record(model.PhaseCompleted, oldDir, "01_first")
			p.ReviewReport = curDir + "/01_first_review.md"
			return p
		}(), false},
		{"completed with commands log from earlier run", func() model.PhaseRunRecord {
			p := record(model.PhaseCompleted, oldDir, "01_first")
			p.CommandsLog = oldDir + "/01_first_commands.json"
			return p
		}(), true},
		{"completed with mismatched commands log", func() model.PhaseRunRecord {
			p := record(model.PhaseCompleted, oldDir, "01_first")
			p.CommandsLog = curDir + "/01_first_commands.json"
			return p
		}(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := model.RunState{Version: 1, RunID: current, RunDir: curDir, Phases: []model.PhaseRunRecord{tc.phase}}
			if err := validateRunState(run); (err == nil) != tc.ok {
				t.Fatalf("validateRunState(%+v) = %v, want ok=%v", tc.phase, err, tc.ok)
			}
		})
	}
}

type stagedFollowWriter struct {
	bytes.Buffer
	onWrite func(content string) error
}

func (w *stagedFollowWriter) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if err == nil && w.onWrite != nil {
		err = w.onWrite(w.String())
	}
	return n, err
}

func TestFollowLogWaitsForInitialSnapshotAcrossPolls(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	const runID = "20261218T125633Z-a162227b8d62a5aa"
	running := makeRunFixture(runID, time.Date(2026, 12, 18, 12, 56, 33, 0, time.UTC),
		model.PhaseRunRecord{Name: "01_alpha", Status: model.PhaseImplementing},
	)
	// Publish only the checkpoint first (run.json not created yet).
	writeRunFixture(t, root, checkpoint, running)
	logPath := filepath.Join(root, filepath.FromSlash(running.Phases[0].ImplementLog))
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("line 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	step := 0
	out := &stagedFollowWriter{
		onWrite: func(content string) error {
			switch step {
			case 0:
				if strings.Contains(content, "line 1\n") {
					step = 1
					// Append a second line while run.json is still absent so
					// FollowLog must fall back to checkpoint across polls.
					return os.WriteFile(logPath, []byte("line 1\nline 2\n"), 0o644)
				}
			case 1:
				if strings.Contains(content, "line 2\n") {
					step = 2
					done := running
					done.Phases = slices.Clone(running.Phases)
					done.Phases[0].Status = model.PhaseCompleted
					writeRunFixture(t, root, done.RunDir+"/run.json", done)
					writeRunFixture(t, root, checkpoint, done)
				}
			}
			return nil
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := FollowLog(ctx, root, running, "01_alpha", time.Millisecond, out); err != nil {
		t.Fatalf("FollowLog failed while waiting for initial run.json: %v", err)
	}
	if got := out.String(); got != "line 1\nline 2\n" {
		t.Fatalf("output = %q, want %q", got, "line 1\nline 2\n")
	}
}
