package worktree

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestRenderInitialStatus(t *testing.T) {
	t.Parallel()
	entries := []model.WorktreeEntry{
		{Name: ".bare", Bare: true},
		{Name: "main", Branch: "main"},
		{Name: "feat-x", Branch: "feat/x"},
		{Name: "detached-wt", Detached: true},
	}
	got := renderInitialStatus(entries, func(branch string) bool {
		return branch == "main"
	})
	for _, want := range []string{
		"# STATUS.md — ワークツリー稼働状況・現在地（最大80行以内）",
		"| ワークツリー | ブランチ | 状態 | 現在地 | 残タスク | 次の1手 |",
		"| `main` | `main` | 参照 | 基準ブランチ（直接編集しない） | - | - |",
		"| `feat-x` | `feat/x` | 作業中 | - | - | - |",
		"| `detached-wt` | `(detached)` | 作業中 | - | - | - |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("initial STATUS.md missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, ".bare") {
		t.Errorf("initial STATUS.md should exclude bare entry:\n%s", got)
	}
	if lines := statusLineCount(got); lines > maxStatusLines {
		t.Errorf("initial STATUS.md has %d lines, want <= %d", lines, maxStatusLines)
	}
}

func TestUpsertStatusRow(t *testing.T) {
	t.Parallel()
	base := renderInitialStatus([]model.WorktreeEntry{
		{Name: "main", Branch: "main"},
	}, func(branch string) bool { return branch == "main" })

	t.Run("append new row", func(t *testing.T) {
		t.Parallel()
		updated, changed := upsertStatusRow(base, "feat-a", "feat/a")
		if !changed {
			t.Fatal("expected change when appending row")
		}
		if !strings.Contains(updated, "| `feat-a` | `feat/a` | 作業中 | - | - | - |\n") {
			t.Fatalf("unexpected updated table:\n%s", updated)
		}
	})

	t.Run("reactivate completed row preserving notes", func(t *testing.T) {
		t.Parallel()
		withDone := base + "| `feat-a` | `old/a` | 完了 | 実装済み | レビュー対応 | PR作成 |\n"
		updated, changed := upsertStatusRow(withDone, "feat-a", "feat/a")
		if !changed {
			t.Fatal("expected change when reactivating row")
		}
		want := "| `feat-a` | `feat/a` | 作業中 | 実装済み | レビュー対応 | PR作成 |"
		if !strings.Contains(updated, want) {
			t.Fatalf("got:\n%s\nwant row: %s", updated, want)
		}
	})

	t.Run("escape pipes and normalize CRLF", func(t *testing.T) {
		t.Parallel()
		crlf := strings.ReplaceAll(base, "\n", "\r\n")
		updated, changed := upsertStatusRow(crlf, "feat-pipe", "feat/a|b")
		if !changed {
			t.Fatal("expected change")
		}
		if strings.Contains(updated, "\r") {
			t.Fatalf("expected LF output: %q", updated)
		}
		if !strings.Contains(updated, "| `feat-pipe` | `feat/a\\|b` | 作業中 | - | - | - |") {
			t.Fatalf("escaped pipe row missing:\n%s", updated)
		}
		// Re-running with the same inputs is idempotent.
		again, changedAgain := upsertStatusRow(updated, "feat-pipe", "feat/a|b")
		if changedAgain || again != updated {
			t.Fatalf("expected idempotent upsert: changed=%v\n%s", changedAgain, again)
		}
	})

	t.Run("skip custom document without table", func(t *testing.T) {
		t.Parallel()
		custom := "# Custom Status\n\n- free form notes\n"
		updated, changed := upsertStatusRow(custom, "feat-a", "feat/a")
		if changed || updated != custom {
			t.Fatalf("unexpected edit to custom document: changed=%v\n%s", changed, updated)
		}
	})
}

func TestMarkStatusRemoved(t *testing.T) {
	t.Parallel()
	base := renderInitialStatus([]model.WorktreeEntry{
		{Name: "main", Branch: "main"},
		{Name: "feat-blank", Branch: "feat/blank"},
	}, func(branch string) bool { return branch == "main" }) +
		"| `feat-notes` | `feat/notes` | 作業中 | テスト完了 | なし | マージ済み |\n"

	t.Run("mark blank row completed with default note", func(t *testing.T) {
		t.Parallel()
		updated, changed := markStatusRemoved(base, "feat-blank", "feat/blank")
		if !changed {
			t.Fatal("expected change")
		}
		want := "| `feat-blank` | `feat/blank` | 完了 | ワークツリー削除済み | - | - |"
		if !strings.Contains(updated, want) {
			t.Fatalf("got:\n%s\nwant row: %s", updated, want)
		}
	})

	t.Run("preserve user notes when marking completed", func(t *testing.T) {
		t.Parallel()
		updated, changed := markStatusRemoved(base, "feat-notes", "feat/notes")
		if !changed {
			t.Fatal("expected change")
		}
		want := "| `feat-notes` | `feat/notes` | 完了 | テスト完了 | なし | マージ済み |"
		if !strings.Contains(updated, want) {
			t.Fatalf("got:\n%s\nwant row: %s", updated, want)
		}
	})

	t.Run("fallback to branch match and skip unknown", func(t *testing.T) {
		t.Parallel()
		updated, changed := markStatusRemoved(base, "renamed-dir", "feat/blank")
		if !changed || !strings.Contains(updated, "| `feat-blank` | `feat/blank` | 完了 |") {
			t.Fatalf("expected branch fallback match: changed=%v\n%s", changed, updated)
		}
		same, changedMissing := markStatusRemoved(base, "missing", "feat/missing")
		if changedMissing || same != base {
			t.Fatalf("expected no change for unknown worktree: changed=%v", changedMissing)
		}
	})
}

func TestStatusLineCount(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"\n", 1},
		{"a", 1},
		{"a\n", 1},
		{"a\nb\n", 2},
		{"a\r\nb\r\nc", 3},
		{strings.Repeat("x\n", maxStatusLines), maxStatusLines},
		{strings.Repeat("x\n", maxStatusLines+1), maxStatusLines + 1},
	}
	for _, tc := range cases {
		if got := statusLineCount(tc.in); got != tc.want {
			t.Errorf("statusLineCount(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestSyncStatusSecurityRejectsLinksAndOversize(t *testing.T) {
	t.Parallel()

	t.Run("rejects directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, statusFileName), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := syncStatusFile(dir, false, nil, func(s string) (string, bool) {
			return upsertStatusRow(s, "a", "a")
		}); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("expected regular file error, got %v", err)
		}
	})

	t.Run("rejects oversize file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		oversize := bytes.Repeat([]byte("a"), maxStatusSize+1)
		if err := os.WriteFile(filepath.Join(dir, statusFileName), oversize, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := syncStatusFile(dir, true, nil, func(s string) (string, bool) {
			return upsertStatusRow(s, "a", "a")
		}); err == nil || !strings.Contains(err.Error(), "maximum size") {
			t.Fatalf("expected max size error, got %v", err)
		}
	})

	t.Run("rejects symlink", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.md")
		if err := os.WriteFile(outside, []byte("# outside\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, statusFileName)); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := syncStatusFile(dir, true, nil, func(s string) (string, bool) {
			return upsertStatusRow(s, "a", "a")
		}); err == nil {
			t.Fatal("expected symlink rejection")
		}
	})
}
