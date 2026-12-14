package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestParseReviewModeRequest(t *testing.T) {
	exact := strings.Repeat("理", 300)
	for _, tc := range []struct {
		name, answer string
		found        bool
		want         reviewModeRequest
	}{
		{"absent", "done\nREIFU_IMPLEMENT: complete", false, reviewModeRequest{}},
		{"plain", "small change\nREIFU_REVIEW_MODE: none\nREIFU_IMPLEMENT: complete", true, reviewModeRequest{"none", "small change"}},
		{"decorated", "only docs\n**`REIFU_REVIEW_MODE: Light`**\n", true, reviewModeRequest{"light", "only docs"}},
		{"upper case", "- reifu_review_mode: FULL.", true, reviewModeRequest{"full", ""}},
		{"invalid value", "REIFU_REVIEW_MODE: skip", true, reviewModeRequest{"skip", ""}},
		{"empty value", "REIFU_REVIEW_MODE:", true, reviewModeRequest{"", ""}},
		{"long invalid value", "REIFU_REVIEW_MODE: " + strings.Repeat("x", 40), true,
			reviewModeRequest{strings.Repeat("x", reviewModeValueMaxRunes) + "…", ""}},
		{"in a sentence", "書くなら `REIFU_REVIEW_MODE: none` の形です", false, reviewModeRequest{}},
		{"last wins", "REIFU_REVIEW_MODE: none\nmore work\nREIFU_REVIEW_MODE: full", true, reviewModeRequest{"full", "REIFU_REVIEW_MODE: none / more work"}},
		{"three reason lines", "one\ntwo\n\nthree\nfour\nREIFU_REVIEW_MODE: light", true, reviewModeRequest{"light", "two / three / four"}},
		{"reason of 300 runes", exact + "\nREIFU_REVIEW_MODE: light", true, reviewModeRequest{"light", exact}},
		{"reason over 300 runes", exact + "x\nREIFU_REVIEW_MODE: light", true, reviewModeRequest{"light", exact + "…"}},
		{"CRLF", "why\r\nREIFU_REVIEW_MODE: none\r\n", true, reviewModeRequest{"none", "why"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, found := parseReviewModeRequest(tc.answer)
			if found != tc.found || got != tc.want {
				t.Fatalf("got %+v %v, want %+v %v", got, found, tc.want, tc.found)
			}
		})
	}
}

func TestDecideReviewMode(t *testing.T) {
	small := &reviewFacts{Lines: 10, Paths: []string{"main.go"}}
	atLimit := &reviewFacts{Lines: 200, Paths: []string{"main.go"}}
	overLimit := &reviewFacts{Lines: 201, Paths: []string{"main.go"}}
	empty := &reviewFacts{}
	binary := &reviewFacts{Lines: 1, Binary: true, Paths: []string{"logo.png"}}
	protected := &reviewFacts{Lines: 1, Paths: []string{"main.go", "internal/fsx/atomic.go"}}
	builtin := &reviewFacts{Lines: 1, Paths: []string{"Prompts/Phases/completed.json"}}
	// Protected paths and binaries outrank the line count.
	protectedAndLarge := &reviewFacts{Lines: 5000, Binary: true, Paths: []string{"main.go", ".reifu.jsonc"}}
	binaryAndLarge := &reviewFacts{Lines: 5000, Binary: true, Paths: []string{"main.go"}}
	for _, tc := range []struct {
		name               string
		design             string
		locked             bool
		requested          string
		promptMissing      bool
		facts              *reviewFacts
		maxLines           int
		adopted, rejection string
		lines              int // -1: not recorded
	}{
		{"invalid", "light", false, "skip", false, small, 200, "light", model.ReviewRejectInvalidValue, -1},
		{"invalid beats locked", "full", true, "", false, small, 200, "full", model.ReviewRejectInvalidValue, -1},
		{"raise none to light", "none", false, "light", false, nil, 200, "light", "", -1},
		{"raise none to full", "none", false, "full", false, nil, 200, "full", "", -1},
		{"raise locked", "light", true, "full", false, nil, 200, "full", "", -1},
		{"same mode", "light", false, "light", false, nil, 200, "light", "", -1},
		{"empty design is full", "", false, "full", false, nil, 200, "full", "", -1},
		{"empty design lowers to light", "", false, "light", false, small, 200, "light", "", 10},
		{"empty design cannot skip to none", "", false, "none", false, small, 200, "full", model.ReviewRejectTooManySteps, -1},
		{"prompt missing from none", "none", false, "full", true, nil, 200, "light", model.ReviewRejectReviewPromptMissing, -1},
		{"prompt missing from light", "light", false, "full", true, nil, 200, "light", model.ReviewRejectReviewPromptMissing, -1},
		{"prompt missing with full design", "full", false, "full", true, nil, 200, "full", "", -1},
		{"locked", "full", true, "light", false, small, 200, "full", model.ReviewRejectLocked, -1},
		{"locked beats too many steps", "full", true, "none", false, small, 200, "full", model.ReviewRejectLocked, -1},
		{"too many steps", "full", false, "none", false, small, 200, "full", model.ReviewRejectTooManySteps, -1},
		{"facts unavailable", "light", false, "none", false, nil, 200, "light", model.ReviewRejectFactsUnavailable, -1},
		{"protected", "full", false, "light", false, protected, 200, "full", model.ReviewRejectProtectedPath, 1},
		{"built-in protected", "light", false, "none", false, builtin, 200, "light", model.ReviewRejectProtectedPath, 1},
		{"protected beats binary and size", "light", false, "none", false, protectedAndLarge, 200, "light", model.ReviewRejectProtectedPath, 5000},
		{"binary", "light", false, "none", false, binary, 200, "light", model.ReviewRejectBinaryChange, 1},
		{"binary beats size", "light", false, "none", false, binaryAndLarge, 200, "light", model.ReviewRejectBinaryChange, 5000},
		{"at the limit", "light", false, "none", false, atLimit, 200, "none", "", 200},
		{"over the limit", "light", false, "none", false, overLimit, 200, "light", model.ReviewRejectDiffTooLarge, 201},
		{"limit zero with an empty diff", "full", false, "light", false, empty, 0, "light", "", 0},
		{"limit zero with a change", "full", false, "light", false, small, 0, "full", model.ReviewRejectDiffTooLarge, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := decideReviewMode(reviewModeInput{
				Design: tc.design, Locked: tc.locked, Request: reviewModeRequest{Mode: tc.requested, Reason: "because"},
				ReviewPromptExists: !tc.promptMissing, Facts: tc.facts, MaxLines: tc.maxLines,
				Protected: []string{"internal/fsx/**"},
			})
			design := firstSet(tc.design, "full")
			if got.Design != design || got.Requested != tc.requested || got.Adopted != tc.adopted ||
				got.RejectedBy != tc.rejection || got.Reason != "because" {
				t.Fatalf("decision = %+v, want adopted %q rejected by %q", got, tc.adopted, tc.rejection)
			}
			if (got.DiffLines == nil) != (tc.lines < 0) || (got.DiffLines != nil && *got.DiffLines != tc.lines) {
				t.Fatalf("diff lines = %v, want %d", got.DiffLines, tc.lines)
			}
			needs := reviewModeNeedsFacts(tc.design, tc.locked, tc.requested)
			if needs != (tc.lines >= 0 || tc.rejection == model.ReviewRejectFactsUnavailable) {
				t.Fatalf("needs facts = %v for a decision with diff lines %d", needs, tc.lines)
			}
		})
	}
}

func TestMatchProtectedPaths(t *testing.T) {
	patterns := protectedPatterns([]string{"internal/fsx/**", "internal/model/run_state.go", "*.sql", "docs/a?.md"})
	for _, tc := range []struct {
		path string
		want bool
	}{
		{".reifu.jsonc", true},
		{".REIFU.JSONC", true},
		{"prompts/review.md", true},
		{"prompts/phases", true},
		{"prompts/phases/47_review_mode.md", true},
		{"prompts/phases/completed.json", true},
		{"Prompts/Phases/sub/deep.md", true},
		{"prompts/add_feature.md", false},
		{"internal/fsx", true},
		{"internal/fsx/atomic.go", true},
		{"INTERNAL/FSX/sub/x.go", true},
		{"internal/fsxtra/x.go", false},
		{"internal/model/run_state.go", true},
		{"internal/model/run_state_test.go", false},
		{"schema.sql", true},
		{"db/schema.sql", false},
		{"docs/ab.md", true},
		{"docs/abc.md", false},
		{"main.go", false},
		{`internal\fsx\atomic.go`, true},
	} {
		got := len(matchProtectedPaths([]string{tc.path}, patterns)) == 1
		if got != tc.want {
			t.Errorf("%s: protected = %v, want %v", tc.path, got, tc.want)
		}
	}
	// A deleted path is matched like any other: the facts list it.
	if got := matchProtectedPaths([]string{"main.go", "prompts/review.md", "a.go"}, protectedPatterns(nil)); !slices.Equal(got, []string{"prompts/review.md"}) {
		t.Fatalf("matched %q", got)
	}
	if got := matchProtectedPaths([]string{"internal/fsx/a.go"}, protectedPatterns(nil)); len(got) != 0 {
		t.Fatalf("configured patterns leaked into the built-in ones: %q", got)
	}
}

// factsRepo creates a Git repository with one commit holding files.
func factsRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	root := t.TempDir()
	t.Cleanup(func() { makeWritable(filepath.Join(root, ".git")) })
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "absent-git-config"))
	copyGitTemplate(t, "facts-empty", root, func(dir string) error {
		return initEmptyGitTemplate(dir, "Facts Test", "facts@example.invalid")
	})
	for name, body := range files {
		put(t, root, name, body)
	}
	gitOK(t, root, "add", ".")
	gitOK(t, root, "commit", "-m", "base")
	return root, gitOK(t, root, "rev-parse", "HEAD")
}

func lines(n int) string {
	return strings.Repeat("line\n", n)
}

func TestCollectReviewFacts(t *testing.T) {
	ctx := context.Background()
	t.Run("tracked, committed, untracked and runtime paths", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{"a.txt": lines(5), "gone.txt": lines(2)})
		put(t, root, "a.txt", lines(3)+"new\nnew\n") // 2 deleted, 2 added
		if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
			t.Fatal(err)
		}
		put(t, root, "committed.txt", lines(4))
		gitOK(t, root, "add", "committed.txt")
		gitOK(t, root, "commit", "-m", "agent commit")
		put(t, root, "new.txt", "one\ntwo") // no newline at the end
		put(t, root, ".reifu/runs/x/log.txt", lines(100))
		put(t, root, "BLOCKED_REPORT.md", lines(100))
		put(t, root, ".gitignore.d/ignored.txt", lines(100))
		put(t, root, ".gitignore", ".gitignore.d/\n")
		facts, err := collectReviewFacts(ctx, root, base, 200)
		if err != nil {
			t.Fatal(err)
		}
		// a.txt 4 + gone.txt 2 + committed.txt 4 + new.txt 2 + .gitignore 1
		slices.Sort(facts.Paths)
		if facts.Lines != 13 || facts.Binary || !slices.Equal(facts.Paths, []string{".gitignore", "a.txt", "committed.txt", "gone.txt", "new.txt"}) {
			t.Fatalf("facts = %+v", facts)
		}
		// The empty tree stands for an unborn base: every file is new.
		facts, err = collectReviewFacts(ctx, root, "", 200)
		if err != nil {
			t.Fatal(err)
		}
		if facts.Lines != 5+4+2+1 {
			t.Fatalf("facts from the empty tree = %+v", facts)
		}
	})
	t.Run("binary changes", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{"a.txt": "a\n"})
		put(t, root, "tracked.bin", "x\x00y")
		gitOK(t, root, "add", "tracked.bin")
		facts, err := collectReviewFacts(ctx, root, base, 200)
		if err != nil || !facts.Binary {
			t.Fatalf("tracked binary: %+v (%v)", facts, err)
		}
		gitOK(t, root, "rm", "--cached", "-q", "tracked.bin")
		if err := os.Remove(filepath.Join(root, "tracked.bin")); err != nil {
			t.Fatal(err)
		}
		put(t, root, "untracked.dat", "text\n"+strings.Repeat("y", 100)+"\x00")
		facts, err = collectReviewFacts(ctx, root, base, 200)
		if err != nil || !facts.Binary || facts.Lines != 2 {
			t.Fatalf("untracked binary: %+v (%v)", facts, err)
		}
		// NUL beyond the probed prefix is not a binary.
		put(t, root, "untracked.dat", strings.Repeat("z", reviewFactsBinaryProbeBytes)+"\x00\n")
		facts, err = collectReviewFacts(ctx, root, base, 200)
		if err != nil || facts.Binary {
			t.Fatalf("late NUL: %+v (%v)", facts, err)
		}
	})
	t.Run("textconv and external diff are ignored", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{".gitattributes": "*.txt diff=hide\n", "a.txt": lines(1)})
		gitOK(t, root, "config", "diff.hide.textconv", "true")
		gitOK(t, root, "config", "diff.external", "true")
		put(t, root, "a.txt", lines(51))
		facts, err := collectReviewFacts(ctx, root, base, 200)
		if err != nil || facts.Lines != 50 || facts.Binary {
			t.Fatalf("facts = %+v (%v)", facts, err)
		}
	})
	t.Run("replace refs are ignored", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{"a.txt": lines(1)})
		put(t, root, "a.txt", lines(81))
		gitOK(t, root, "add", "a.txt")
		tree := gitOK(t, root, "write-tree")
		fake := gitOK(t, root, "commit-tree", tree, "-m", "looks like the worktree")
		gitOK(t, root, "replace", base, fake)
		if diff := gitOK(t, root, "diff", "--numstat", base); diff != "" {
			t.Fatalf("the replacement does not hide the change: %q", diff)
		}
		facts, err := collectReviewFacts(ctx, root, base, 200)
		if err != nil || facts.Lines != 80 {
			t.Fatalf("facts = %+v (%v)", facts, err)
		}
	})
	t.Run("counting stops at the limit", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{"a.txt": "a\n"})
		put(t, root, "a.txt", "a\nb\n") // 1 tracked line
		put(t, root, "u1.txt", lines(5))
		put(t, root, "u2.txt", lines(5000))
		put(t, root, "u3.bin", "after the stop\x00") // never read
		put(t, root, "prompts/phases/new.md", lines(5000))
		facts, err := collectReviewFacts(ctx, root, base, 10)
		if err != nil {
			t.Fatal(err)
		}
		if facts.Lines != 11 || facts.Binary || !slices.Contains(facts.Paths, "prompts/phases/new.md") || !slices.Contains(facts.Paths, "u3.bin") {
			t.Fatalf("facts = %+v", facts)
		}
		d := decideReviewMode(reviewModeInput{Design: "light", Request: reviewModeRequest{Mode: "none"}, Facts: &facts, MaxLines: 10})
		if d.RejectedBy != model.ReviewRejectProtectedPath || *d.DiffLines != 11 {
			t.Fatalf("decision = %+v", d)
		}
		// Over the limit on tracked lines alone: untracked files are not read.
		put(t, root, "a.txt", lines(20))
		facts, err = collectReviewFacts(ctx, root, base, 10)
		if err != nil || facts.Lines != 21 || facts.Binary || len(facts.Paths) != 5 {
			t.Fatalf("tracked over the limit: %+v (%v)", facts, err)
		}
	})
	t.Run("links are not read", func(t *testing.T) {
		root, base := factsRepo(t, map[string]string{"a.txt": "a\n"})
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte(lines(1000)), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
			if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
				t.Skip("creating symbolic links needs the Windows symlink privilege")
			}
			t.Fatal(err)
		}
		facts, err := collectReviewFacts(ctx, root, base, 200)
		if err != nil || facts.Lines != 0 || !slices.Equal(facts.Paths, []string{"link.txt"}) {
			t.Fatalf("facts = %+v (%v)", facts, err)
		}
	})
	t.Run("not a Git repository", func(t *testing.T) {
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
		if _, err := collectReviewFacts(ctx, t.TempDir(), "", 200); err == nil {
			t.Fatal("collected facts outside Git")
		}
	})
}
