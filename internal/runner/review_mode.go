package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

// The implementer may ask for another review mode after implementing a phase
// (spec 037, ADR-031). Raising is free; lowering is one step at most and only
// when the facts reifu collects from Git allow it.

const (
	reviewModeKey = "REIFU_REVIEW_MODE:"
	// reviewModeValueMaxRunes caps an invalid requested value kept in the record.
	reviewModeValueMaxRunes = 32
	// reviewFactsBinaryProbeBytes is how much of an untracked file is checked for NUL.
	reviewFactsBinaryProbeBytes = 8000
	// reviewFactsReadChunk is how much of an untracked file is read at a time.
	reviewFactsReadChunk = 32 << 10
)

// reviewModes lists the review modes from the heaviest.
var reviewModes = []string{"full", "light", "none"}

// builtinReviewProtectedPaths change how phases are reviewed, so touching
// them never lowers a review. The configuration cannot remove them.
var builtinReviewProtectedPaths = []string{".reifu.jsonc", reviewPrompt, phasesDir + protectedPathAll}

const protectedPathAll = "/**"

// reviewModeRank orders none < light < full. An empty mode is full; an
// unknown mode is -1.
func reviewModeRank(mode string) int {
	switch mode {
	case "none":
		return 0
	case "light":
		return 1
	case "full", "":
		return 2
	default:
		return -1
	}
}

// requestRank is reviewModeRank for a requested mode, which must be spelled out.
func requestRank(mode string) int {
	if mode == "" {
		return -1
	}
	return reviewModeRank(mode)
}

type reviewModeRequest struct {
	Mode, Reason string
}

// parseReviewModeRequest reads the last REIFU_REVIEW_MODE line of the
// implementer's own answer.
func parseReviewModeRequest(answer string) (reviewModeRequest, bool) {
	value, reason, found := lastMarker(answer, reviewModeKey)
	if !found {
		return reviewModeRequest{}, false
	}
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, value)
	if r := []rune(value); len(r) > reviewModeValueMaxRunes {
		value = string(r[:reviewModeValueMaxRunes]) + "…"
	}
	return reviewModeRequest{Mode: value, Reason: reason}, true
}

// reviewFacts are what reifu measured between the phase's base commit and
// the worktree.
type reviewFacts struct {
	// Lines is added plus deleted lines. When counting stopped at the limit it
	// is the count at that point, above the limit.
	Lines  int
	Binary bool
	// Paths are all changed paths, including deleted and untracked ones.
	Paths []string
}

// reviewModeInput holds everything decideReviewMode needs, so the rule stays
// free of Git and the filesystem.
type reviewModeInput struct {
	Design  string
	Locked  bool
	Request reviewModeRequest
	// ReviewPromptExists reports prompts/review.md at the time of the decision.
	ReviewPromptExists bool
	// Facts is nil when they could not be collected.
	Facts     *reviewFacts
	MaxLines  int
	Protected []string
}

// reviewModeNeedsFacts reports whether the decision depends on the diff: a
// one-step lowering of an unlocked mode.
func reviewModeNeedsFacts(design string, locked bool, requested string) bool {
	d, r := reviewModeRank(design), requestRank(requested)
	return !locked && r >= 0 && d-r == 1
}

// decideReviewMode applies the rule of spec 037 §2.5, first match wins.
func decideReviewMode(in reviewModeInput) model.ReviewModeDecision {
	design := in.Design
	if design == "" {
		design = "full"
	}
	requested := in.Request.Mode
	d := model.ReviewModeDecision{Design: design, Requested: requested, Adopted: design, Reason: in.Request.Reason}
	designRank, requestedRank := reviewModeRank(design), requestRank(requested)
	switch {
	case requestedRank < 0:
		d.RejectedBy = model.ReviewRejectInvalidValue
	case requested == "full" && design != "full" && !in.ReviewPromptExists:
		d.Adopted, d.RejectedBy = "light", model.ReviewRejectReviewPromptMissing
	case requestedRank >= designRank:
		d.Adopted = requested
	case in.Locked:
		d.RejectedBy = model.ReviewRejectLocked
	case designRank-requestedRank >= 2:
		d.RejectedBy = model.ReviewRejectTooManySteps
	case in.Facts == nil:
		d.RejectedBy = model.ReviewRejectFactsUnavailable
	default:
		lines := in.Facts.Lines
		d.DiffLines = &lines
		switch {
		case len(matchProtectedPaths(in.Facts.Paths, protectedPatterns(in.Protected))) > 0:
			d.RejectedBy = model.ReviewRejectProtectedPath
		case in.Facts.Binary:
			d.RejectedBy = model.ReviewRejectBinaryChange
		case lines > in.MaxLines:
			d.RejectedBy = model.ReviewRejectDiffTooLarge
		default:
			d.Adopted = requested
		}
	}
	return d
}

// protectedPatterns returns the built-in protected paths and the configured ones.
func protectedPatterns(configured []string) []string {
	return append(append([]string{}, builtinReviewProtectedPaths...), configured...)
}

// matchProtectedPaths returns the paths that match any pattern. Matching uses
// slashes and ignores case; a pattern ending in /** matches the directory and
// everything below it.
func matchProtectedPaths(paths, patterns []string) []string {
	var matched []string
	for _, name := range paths {
		for _, pattern := range patterns {
			if protectedPathMatch(pattern, name) {
				matched = append(matched, name)
				break
			}
		}
	}
	return matched
}

func protectedPathMatch(pattern, name string) bool {
	pattern = strings.ToLower(pattern)
	name = strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	dir, all := strings.CutSuffix(pattern, protectedPathAll)
	if !all {
		ok, _ := path.Match(pattern, name)
		return ok
	}
	parts := strings.Split(name, "/")
	for k := 1; k <= len(parts); k++ {
		if ok, _ := path.Match(dir, strings.Join(parts[:k], "/")); ok {
			return true
		}
	}
	return false
}

// collectReviewFacts measures the changes from base (empty: the empty tree)
// to the worktree, including the implementer's own commits and untracked
// files. Counting stops once the lines exceed maxLines, but every path is
// still listed for the protected path check.
func collectReviewFacts(ctx context.Context, root, base string, maxLines int) (reviewFacts, error) {
	if base == "" {
		base = emptyGitTree
	}
	var facts reviewFacts
	// The arguments are fixed: textconv drivers, external diffs and replace
	// refs are all under the implementer's control (spec 037 §2.6).
	numstat, err := gitOutput(ctx, root, nil, append([]string{"--no-replace-objects", "diff", "--numstat", "-z",
		"--no-renames", "--no-textconv", "--no-ext-diff", base}, sourcePaths()...)...)
	if err != nil {
		return facts, err
	}
	for _, entry := range strings.Split(numstat, "\x00") {
		if entry == "" {
			continue
		}
		fields := strings.SplitN(entry, "\t", 3)
		if len(fields) != 3 {
			return facts, fmt.Errorf("unexpected git diff --numstat entry %q", entry)
		}
		facts.Paths = append(facts.Paths, fields[2])
		if fields[0] == "-" || fields[1] == "-" {
			facts.Binary = true
			continue
		}
		added, addErr := strconv.Atoi(fields[0])
		deleted, delErr := strconv.Atoi(fields[1])
		if err := errors.Join(addErr, delErr); err != nil {
			return facts, fmt.Errorf("parse git diff --numstat entry %q: %w", entry, err)
		}
		facts.Lines += added + deleted
	}
	untracked, err := gitOutput(ctx, root, nil, append([]string{"ls-files", "--others", "--exclude-standard", "-z"}, sourcePaths()...)...)
	if err != nil {
		return facts, err
	}
	for _, name := range strings.Split(untracked, "\x00") {
		if name == "" {
			continue
		}
		facts.Paths = append(facts.Paths, name)
		if facts.Lines > maxLines {
			continue
		}
		lines, binary, err := countUntrackedLines(root, name, maxLines-facts.Lines)
		if err != nil {
			return facts, err
		}
		facts.Lines += lines
		facts.Binary = facts.Binary || binary
	}
	return facts, nil
}

// countUntrackedLines counts the lines of a regular file inside root, reading
// a chunk at a time and stopping once the count exceeds budget. Other kinds of
// files, such as links, are not read.
func countUntrackedLines(root, name string, budget int) (lines int, binary bool, err error) {
	portable := strings.ReplaceAll(name, "\\", "/")
	rel := filepath.FromSlash(portable)
	if portable == "" || strings.HasPrefix(portable, "/") || strings.Contains(portable, ":") ||
		strings.ContainsFunc(portable, unicode.IsControl) || slices.Contains(strings.Split(portable, "/"), "..") ||
		!filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return 0, false, fmt.Errorf("invalid project-relative path %q", name)
	}
	if dir := path.Dir(portable); dir != "." {
		// Validate the parent directory before Lstat so a symlinked parent
		// cannot escape root, without dereferencing a symlink leaf itself.
		if err := fsx.ValidateWithinRoot(root, dir); err != nil {
			return 0, false, err
		}
	}
	candidate := filepath.Join(root, rel)
	info, err := os.Lstat(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("inspect %q: %w", candidate, err)
	}
	if !info.Mode().IsRegular() {
		return 0, false, nil
	}
	location, err := projectPath(root, name)
	if err != nil {
		return 0, false, err
	}
	file, err := fsx.OpenRegular(location)
	if err != nil {
		return 0, false, fmt.Errorf("open %q: %w", location, err)
	}
	defer file.Close()
	buf := make([]byte, reviewFactsReadChunk)
	var read int
	var last byte = '\n'
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if read < reviewFactsBinaryProbeBytes && bytes.IndexByte(chunk[:min(n, reviewFactsBinaryProbeBytes-read)], 0) >= 0 {
				binary = true
			}
			read += n
			last = chunk[n-1]
			for {
				at := bytes.IndexByte(chunk, '\n')
				if at < 0 {
					break
				}
				chunk = chunk[at+1:]
				if lines++; lines > budget {
					return lines, binary, nil
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return lines, binary, fmt.Errorf("read %q: %w", location, readErr)
		}
	}
	if last != '\n' {
		lines++ // A last line without a newline still counts.
	}
	return lines, binary, nil
}

// reviewModeInstruction asks the implementer to review the phase's review
// mode. The marker is never at the start of a line, so an echoed prompt is
// not read as a request.
func reviewModeInstruction(design string, locked, noCommit bool, maxLines int) string {
	if design == "" {
		design = "full"
	}
	note := ""
	switch {
	case locked:
		note = "固定のため下げられません。"
	case noCommit:
		note = "このランでは下げられません（`--no-commit`）。"
	}
	return fmt.Sprintf(`

---

## レビューの重さの見直し（任意・reifu が読みます）

このフェーズのレビューモードは設計時に `+"`%s`"+` です。%s
実装した結果、モードを変えるべきだと判断したときだけ、`+"`REIFU_IMPLEMENT:`"+` の行より前に、理由を直前の 1〜3 行に書いたうえで `+"`REIFU_REVIEW_MODE: full`"+`・`+"`light`"+`・`+"`none`"+` のどれかを 1 行だけ書いてください。書かなければ設計時のモードのままです。

* 上げる（none → light → full）のはいつでもかまいません。迷ったら上げてください。
* 下げられるのは 1 段階（full → light、light → none）だけです。セキュリティ境界、並行処理・ロック、永続データ・保存形式、外部プロセスの起動に触れた変更では下げないでください。
* reifu は差分の行数（追加＋削除で %d 行まで）と保護されたパスへの変更を確かめ、条件を満たさなければ下げません。
`, design, note, maxLines)
}

// applyReviewModeRequest decides the implementer's request once, before the
// ledger update and the implementation commit, and saves the decision.
func (e *execution) applyReviewModeRequest(ctx context.Context, p *model.PhaseRunRecord, request *reviewModeRequest) error {
	if request == nil || e.run.NoReview || p.ReviewModeDecision != nil {
		return nil
	}
	in := reviewModeInput{
		Design: p.ReviewMode, Locked: p.ReviewModeLocked, Request: *request,
		MaxLines: e.Config.Workflow.EffectiveReviewDowngradeMaxLines(), Protected: e.Config.Workflow.ReviewProtectedPaths,
	}
	if request.Mode == "full" {
		in.ReviewPromptExists = requireFile(e.Root, reviewPrompt) == nil
	}
	// Without commits every phase shares the run's start as its base, so the
	// diff would hold earlier phases too (spec 037 §2.5).
	if reviewModeNeedsFacts(p.ReviewMode, p.ReviewModeLocked, request.Mode) && e.gitRepo && !e.run.NoCommit {
		facts, err := collectReviewFacts(ctx, e.Root, p.BaseCommit, in.MaxLines)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err == nil {
			in.Facts = &facts
		}
	}
	decision := decideReviewMode(in)
	p.ReviewMode, p.ReviewModeDecision = decision.Adopted, &decision
	if err := e.save(); err != nil {
		return err
	}
	if e.EventSink == nil {
		fmt.Fprintln(e.Diagnostics, formatReviewModeDecision(p.Name, decision, in.MaxLines))
	}
	return nil
}

func formatReviewModeDecision(name string, d model.ReviewModeDecision, maxLines int) string {
	if d.RejectedBy == "" {
		if d.Adopted == d.Design {
			return fmt.Sprintf("review mode %s: %s requested, kept %s", name, d.Requested, d.Adopted)
		}
		return fmt.Sprintf("review mode %s: %s -> %s", name, d.Design, d.Adopted)
	}
	detail := d.RejectedBy
	if d.RejectedBy == model.ReviewRejectDiffTooLarge && d.DiffLines != nil {
		detail += fmt.Sprintf(": %d > %d lines", *d.DiffLines, maxLines)
	}
	if d.Adopted != d.Design {
		return fmt.Sprintf("review mode %s: %s requested, %s -> %s (%s)", name, d.Requested, d.Design, d.Adopted, detail)
	}
	return fmt.Sprintf("review mode %s: %s requested, kept %s (%s)", name, d.Requested, d.Adopted, detail)
}
