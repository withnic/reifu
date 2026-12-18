package worktree

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const (
	statusFileName   = "STATUS.md"
	handoffFileName  = "HANDOFF.md"
	indexFileName    = "INDEX.md"
	knowledgeDirName = "knowledge"
	maxStatusLines   = 80
	maxStatusSize    = 1 << 20
)

const handoffTemplate = `# HANDOFF.md — セッション・エージェント間の引き継ぎ

ディレクトリ移動や AI エージェント切り替え時にセッション記憶が途切れないよう、直近の進捗・決定事項・要約や調査ログを記録します。

## 直近の進捗

- （未記入）

## 決定事項

- （未記入）

## 要約・調査ログ

- （未記入）
`

const indexTemplate = `# INDEX.md — 親ディレクトリ・知見インデックス

タスク完了時に ` + "`knowledge/`" + ` 配下へ抽出した知見の一覧を管理します。

## 基本ドキュメント

- [STATUS.md](STATUS.md) — ワークツリーの稼働状況・現在地（最大80行以内）
- [HANDOFF.md](HANDOFF.md) — セッション・エージェント間の引き継ぎ

## 知見（` + "`knowledge/`" + `）

| ファイル | 概要 | 更新日 |
| --- | --- | --- |
`

func renderInitialStatus(entries []model.WorktreeEntry, isProtected func(branch string) bool) string {
	var b strings.Builder
	b.WriteString("# STATUS.md — ワークツリー稼働状況・現在地（最大80行以内）\n\n")
	b.WriteString("作業開始時はまず本ファイルのみを読み、作業の区切りごとに上書き更新してください。\n\n")
	b.WriteString("| ワークツリー | ブランチ | 状態 | 現在地 | 残タスク | 次の1手 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, entry := range entries {
		if entry.Bare {
			continue
		}
		branch := entry.Branch
		if entry.Detached || branch == "" {
			branch = "(detached)"
		}
		status := "作業中"
		location := "-"
		if !entry.Detached && entry.Branch != "" && isProtected != nil && isProtected(entry.Branch) {
			status = "参照"
			location = "基準ブランチ（直接編集しない）"
		}
		b.WriteString(formatMarkdownRow([]string{
			formatCodeCell(entry.Name),
			formatCodeCell(branch),
			status,
			location,
			"-",
			"-",
		}))
		b.WriteByte('\n')
	}
	return b.String()
}

func readStatusFile(bareRoot string) ([]byte, bool, error) {
	path, err := fsx.PathWithoutLinks(bareRoot, statusFileName)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("inspect %s: %w", statusFileName, err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s must be a regular file", statusFileName)
	}
	if info.Size() > maxStatusSize {
		return nil, false, fmt.Errorf("%s exceeds maximum size of %d bytes", statusFileName, maxStatusSize)
	}
	file, err := fsx.OpenRegular(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("open %s: %w", statusFileName, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxStatusSize+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, false, fmt.Errorf("read %s: %w", statusFileName, err)
	}
	if int64(len(data)) > maxStatusSize {
		return nil, false, fmt.Errorf("%s exceeds maximum size of %d bytes", statusFileName, maxStatusSize)
	}
	return data, true, nil
}

func syncStatusFile(bareRoot string, dryRun bool, warnings io.Writer, transform func(string) (string, bool)) (bool, error) {
	if bareRoot == "" {
		return false, nil
	}
	apply := func() (bool, error) {
		data, exists, err := readStatusFile(bareRoot)
		if err != nil || !exists {
			return false, err
		}
		updated, changed := transform(string(data))
		if !changed || dryRun {
			return changed, nil
		}
		if err := fsx.WriteFileAtomic(bareRoot, statusFileName, []byte(updated)); err != nil {
			return false, fmt.Errorf("write %s: %w", statusFileName, err)
		}
		if lines := statusLineCount(updated); lines > maxStatusLines && warnings != nil {
			fmt.Fprintf(warnings, "warning: %s has %d lines (limit %d); archive or trim completed entries\n", statusFileName, lines, maxStatusLines)
		}
		return true, nil
	}
	if dryRun {
		return apply()
	}
	var updated bool
	err := fsx.WithFileLock(bareRoot, func() error {
		var applyErr error
		updated, applyErr = apply()
		return applyErr
	})
	return updated, err
}

func upsertStatusRow(content, name, branch string) (string, bool) {
	lines, trailingNewline := splitLinesNormalized(content)
	_, sepIdx, endIdx, cols, ok := findFirstTable(lines)
	if !ok {
		return content, false
	}
	if branch == "" {
		branch = "(detached)"
	}
	for i := sepIdx + 1; i < endIdx; i++ {
		cells, parsed := splitMarkdownRow(lines[i])
		if !parsed || len(cells) == 0 {
			continue
		}
		if normalizeCellKey(cells[0]) != name {
			continue
		}
		cells = padCells(cells, cols)
		cells[0] = formatCodeCell(name)
		cells[1] = formatCodeCell(branch)
		state := normalizeCellKey(cells[2])
		if state == "" || state == "-" || state == "完了" {
			cells[2] = "作業中"
		}
		row := formatMarkdownRow(cells)
		if row == lines[i] {
			return content, false
		}
		lines[i] = row
		return joinLinesNormalized(lines, trailingNewline), true
	}
	newCells := make([]string, cols)
	newCells[0] = formatCodeCell(name)
	newCells[1] = formatCodeCell(branch)
	newCells[2] = "作業中"
	for i := 3; i < cols; i++ {
		newCells[i] = "-"
	}
	updated := make([]string, 0, len(lines)+1)
	updated = append(updated, lines[:endIdx]...)
	updated = append(updated, formatMarkdownRow(newCells))
	updated = append(updated, lines[endIdx:]...)
	return joinLinesNormalized(updated, true), true
}

func markStatusRemoved(content, name, branch string) (string, bool) {
	lines, trailingNewline := splitLinesNormalized(content)
	_, sepIdx, endIdx, cols, ok := findFirstTable(lines)
	if !ok {
		return content, false
	}
	matchIdx := -1
	branchMatchIdx := -1
	for i := sepIdx + 1; i < endIdx; i++ {
		cells, parsed := splitMarkdownRow(lines[i])
		if !parsed || len(cells) < 2 {
			continue
		}
		if normalizeCellKey(cells[0]) == name {
			matchIdx = i
			break
		}
		if branch != "" && branchMatchIdx < 0 && normalizeCellKey(cells[1]) == branch {
			branchMatchIdx = i
		}
	}
	if matchIdx < 0 {
		matchIdx = branchMatchIdx
	}
	if matchIdx < 0 {
		return content, false
	}
	cells, _ := splitMarkdownRow(lines[matchIdx])
	cells = padCells(cells, cols)
	cells[2] = "完了"
	if cols >= 4 {
		loc := normalizeCellKey(cells[3])
		if loc == "" || loc == "-" {
			cells[3] = "ワークツリー削除済み"
		}
	}
	row := formatMarkdownRow(cells)
	if row == lines[matchIdx] {
		return content, false
	}
	lines[matchIdx] = row
	return joinLinesNormalized(lines, trailingNewline), true
}

func statusLineCount(content string) int {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if normalized == "" {
		return 0
	}
	trimmed := strings.TrimSuffix(normalized, "\n")
	if trimmed == "" {
		return 1
	}
	return strings.Count(trimmed, "\n") + 1
}

func splitLinesNormalized(content string) ([]string, bool) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if normalized == "" {
		return nil, false
	}
	trailing := strings.HasSuffix(normalized, "\n")
	trimmed := strings.TrimSuffix(normalized, "\n")
	return strings.Split(trimmed, "\n"), trailing
}

func joinLinesNormalized(lines []string, trailingNewline bool) string {
	out := strings.Join(lines, "\n")
	if trailingNewline && out != "" {
		out += "\n"
	}
	return out
}

func findFirstTable(lines []string) (headerIdx, sepIdx, endIdx, cols int, ok bool) {
	for i := 0; i+1 < len(lines); i++ {
		header, okHeader := splitMarkdownRow(lines[i])
		if !okHeader || len(header) < 3 {
			continue
		}
		sep, okSep := splitMarkdownRow(lines[i+1])
		if !okSep || len(sep) != len(header) || !isSeparatorRow(sep) {
			continue
		}
		end := i + 2
		for end < len(lines) {
			if _, okRow := splitMarkdownRow(lines[end]); !okRow {
				break
			}
			end++
		}
		return i, i + 1, end, len(header), true
	}
	return 0, 0, 0, 0, false
}

func splitMarkdownRow(line string) ([]string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.Contains(trimmed, "|") {
		return nil, false
	}
	if !strings.HasPrefix(trimmed, "|") {
		return nil, false
	}
	trimmed = strings.TrimPrefix(trimmed, "|")
	if hasUnescapedTrailingPipe(trimmed) {
		trimmed = trimmed[:len(trimmed)-1]
	}
	var cells []string
	var cur strings.Builder
	escaped := false
	for _, r := range trimmed {
		switch {
		case escaped:
			cur.WriteRune('\\')
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	if len(cells) == 0 {
		return nil, false
	}
	return cells, true
}

func isSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, cell := range cells {
		s := strings.TrimSpace(cell)
		if s == "" {
			return false
		}
		dashes := 0
		for _, r := range s {
			switch r {
			case '-':
				dashes++
			case ':':
			default:
				return false
			}
		}
		if dashes == 0 {
			return false
		}
	}
	return true
}

func padCells(cells []string, cols int) []string {
	if len(cells) >= cols {
		return cells[:cols]
	}
	padded := make([]string, cols)
	copy(padded, cells)
	for i := len(cells); i < cols; i++ {
		padded[i] = "-"
	}
	return padded
}

func normalizeCellKey(cell string) string {
	s := strings.TrimSpace(cell)
	for len(s) >= 2 && strings.HasPrefix(s, "`") && strings.HasSuffix(s, "`") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	s = strings.ReplaceAll(s, `\|`, "|")
	return strings.TrimSpace(s)
}

func formatCodeCell(value string) string {
	sanitized := formatPlainCell(value)
	if strings.Contains(sanitized, "`") {
		return sanitized
	}
	return "`" + sanitized + "`"
}

func formatPlainCell(value string) string {
	s := strings.ReplaceAll(value, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.TrimSpace(s)
}

func formatMarkdownRow(cells []string) string {
	return "| " + strings.Join(cells, " | ") + " |"
}

func hasUnescapedTrailingPipe(s string) bool {
	if !strings.HasSuffix(s, "|") {
		return false
	}
	backslashes := 0
	for i := len(s) - 2; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 0
}
