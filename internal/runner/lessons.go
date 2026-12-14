package runner

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const (
	CodeLessonsPath         = "docs/lessons/code_review.md"
	SpecLessonsPath         = "docs/lessons/spec_review.md"
	RecommendedLessonsBytes = 8 << 10
	MaxLessonsBytes         = 64 << 10
	DefaultLessonsLimit     = 20
	maxReviewBytes          = 8 << 10
	maxHistoryBytes         = 128 << 10
)

type reviewSource struct {
	dir, pattern string
}

type lessonKind struct {
	name, file string
	sources    []reviewSource
	heading    string
	scope      string
}

var codeLessons = lessonKind{
	name:    "code",
	file:    CodeLessonsPath,
	sources: []reviewSource{{dir: ".reifu/runs", pattern: "*_review.md"}},
	heading: "過去のコードレビューからの学び",
	scope:   "コード実装・レビュー",
}
var specLessons = lessonKind{
	name: "spec",
	file: SpecLessonsPath,
	sources: []reviewSource{
		{dir: featureDir, pattern: "review_*.md"},
		{dir: specReviewsDir, pattern: "review.md"},
	},
	heading: "過去の仕様・設計レビューからの学び",
	scope:   "仕様・設計・フェーズ分割",
}

// errLessons marks a step stopped by an invalid lessons file. Other validation
// errors inside a step remain safe stops.
var errLessons = errors.New("load review lessons")

func stepExitCode(err error) model.ExitCode {
	if errors.Is(err, errLessons) && model.ExitCodeOf(err) == model.ExitGeneral {
		return model.ExitGeneral
	}
	return model.ExitDrift
}

type lessonFile struct {
	raw     []byte
	content string
}

func readLessons(root, rel string) (lessonFile, error) {
	location, err := fsx.PathWithoutLinks(root, rel)
	if err != nil {
		return lessonFile{}, err
	}
	file, err := fsx.OpenRegular(location)
	if errors.Is(err, os.ErrNotExist) {
		return lessonFile{}, nil
	}
	if err != nil {
		return lessonFile{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxLessonsBytes+1))
	if err := errors.Join(err, file.Close()); err != nil {
		return lessonFile{}, fmt.Errorf("read lessons %q: %w", rel, err)
	}
	if len(data) > MaxLessonsBytes {
		return lessonFile{}, fmt.Errorf("lessons %q exceeds %d bytes", rel, MaxLessonsBytes)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return lessonFile{}, fmt.Errorf("lessons %q contains invalid UTF-8 or NUL", rel)
	}
	content := strings.TrimPrefix(string(data), "\ufeff")
	content = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content)
	if strings.TrimSpace(content) == "" {
		content = ""
	}
	return lessonFile{raw: data, content: content}, nil
}

// LoadLessons reads the latest project lessons, returning an empty string for
// a missing or blank file.
func LoadLessons(root, rel string) (string, error) {
	file, err := readLessons(root, rel)
	return file.content, err
}

func warnLargeLessons(diag io.Writer, rel string, size int) {
	if diag == nil || size <= RecommendedLessonsBytes {
		return
	}
	fmt.Fprintf(diag, "warning: %s is %d bytes (recommended <= %d bytes); consolidate or prune old entries to reduce prompt tokens\n",
		rel, size, RecommendedLessonsBytes)
}

func (e *execution) withLessons(kind lessonKind, prompt []byte, accumulate bool) ([]byte, error) {
	file, err := readLessons(e.Root, kind.file)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errLessons, err)
	}
	if len(file.raw) > RecommendedLessonsBytes && !e.lessonsSizeWarned {
		e.lessonsSizeWarned = true
		warnLargeLessons(e.Diagnostics, kind.file, len(file.raw))
	}
	if file.content != "" {
		prompt = fmt.Appendf(prompt, "\n\n## %s（%s）\n\n%s\n", kind.heading, kind.file, file.content)
	}
	if accumulate {
		prompt = append(prompt, lessonQuality(kind)...)
	}
	return prompt, nil
}

func lessonQuality(kind lessonKind) string {
	return fmt.Sprintf(`

## レビュー知見の蓄積

%sの指摘から、このプロジェクト固有のドメインルール・不変条件、仕様の落とし穴、互換性・出力契約、セキュリティ境界、OS・環境差異、アーキテクチャ規約など、今後も再現性のある具体的なルールだけを %s に追記してください。
該当するカテゴリの見出しの下に「対象・条件 → 守るルール（理由）」の形式で 1 項目 1〜2 行にまとめてください。既存の重複・類似項目を統合し、現行設計に照らして陳腐化した項目を整理してください。
個別バグ、タイポ、自明な一般論、CORE.md・AGENTS.md 等の単なる言い換え、秘密情報・個人情報・個人パスは書かないでください。更新すべき知見がなければファイルを変更しないでください。
ファイル全体は 8 KiB（目安）以内に収め、超える場合は特定機能固有のメモを設計書・テストへ委ねて整理してください。初めて追記するときにファイルを作成し、UTF-8（BOM なし）・LF・64 KiB 以下で保存してください。
`, kind.scope, kind.file)
}

type ReviewHistoryReport struct {
	Path    string
	Content string
}

// visitReviewHistory yields matching regular files in newest directory order.
type reviewDirEntry struct {
	name, relDir, pattern string
}

func visitReviewHistory(root string, kind lessonKind, visit func(string) (bool, error)) error {
	var dirs []reviewDirEntry
	for _, source := range kind.sources {
		location, err := fsx.PathWithoutLinks(root, source.dir)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(location)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, dir := range entries {
			if !dir.IsDir() {
				continue
			}
			dirs = append(dirs, reviewDirEntry{
				name:    dir.Name(),
				relDir:  path.Join(source.dir, dir.Name()),
				pattern: source.pattern,
			})
		}
	}
	slices.SortFunc(dirs, func(a, b reviewDirEntry) int {
		if a.name != b.name {
			return strings.Compare(b.name, a.name)
		}
		return strings.Compare(b.relDir, a.relDir)
	})
	for _, item := range dirs {
		location, err := fsx.PathWithoutLinks(root, item.relDir)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(location)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			matched, _ := path.Match(item.pattern, entry.Name())
			// Long prompts are spilled beside feature reports as
			// review_01_review_prompt.md; they are not reviews.
			if matched && !strings.HasSuffix(entry.Name(), "_prompt.md") && entry.Type().IsRegular() {
				stop, err := visit(path.Join(item.relDir, entry.Name()))
				if stop || err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func InspectLessons(root string) (model.LessonsReport, error) {
	root, err := runnerRoot(root)
	report := model.LessonsReport{Root: root}
	if err != nil {
		return report, err
	}
	for _, kind := range []lessonKind{codeLessons, specLessons} {
		file, err := readLessons(root, kind.file)
		if err != nil {
			return report, err
		}
		item := model.LessonFileReport{Path: kind.file, Exists: file.raw != nil,
			Bytes: len(file.raw), Content: file.content}
		for _, line := range strings.Split(file.content, "\n") {
			line = strings.TrimLeft(line, " \t")
			if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
				item.Items++
			}
		}
		err = visitReviewHistory(root, kind, func(rel string) (bool, error) {
			_, err := fsx.PathWithoutLinks(root, rel)
			if err == nil {
				item.HistoryReports++
			}
			return false, err
		})
		if err != nil {
			return report, err
		}
		if kind.name == "code" {
			report.Code = item
		} else {
			report.Spec = item
		}
	}
	return report, nil
}

func lessonsLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultLessonsLimit, nil
	}
	if limit < 1 || limit > 100 {
		return 0, fmt.Errorf("lessons limit must be between 1 and 100")
	}
	return limit, nil
}

func CollectReviewHistory(root, kind string, limit int) ([]ReviewHistoryReport, error) {
	limit, err := lessonsLimit(limit)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "code":
		return collectReviewHistory(root, codeLessons, limit)
	case "spec":
		return collectReviewHistory(root, specLessons, limit)
	default:
		return nil, fmt.Errorf("unknown review history kind %q", kind)
	}
}

func collectReviewHistory(root string, kind lessonKind, limit int) ([]ReviewHistoryReport, error) {
	reports := []ReviewHistoryReport{}
	remaining := maxHistoryBytes
	err := visitReviewHistory(root, kind, func(rel string) (bool, error) {
		content, err := readReviewTail(root, rel, min(remaining, maxReviewBytes))
		if err != nil {
			return false, err
		}
		reports = append(reports, ReviewHistoryReport{Path: rel, Content: content})
		remaining -= len(content)
		return len(reports) == limit || remaining == 0, nil
	})
	return reports, err
}

func readReviewTail(root, rel string, limit int) (string, error) {
	location, err := fsx.PathWithoutLinks(root, rel)
	if err != nil {
		return "", err
	}
	file, err := fsx.OpenRegular(location)
	if err != nil {
		return "", err
	}
	data, readErr := func() ([]byte, error) {
		info, err := file.Stat()
		if err != nil {
			return nil, err
		}
		offset := max(0, info.Size()-int64(limit))
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(file, int64(limit)))
		if offset > 0 {
			for len(data) > 0 && !utf8.RuneStart(data[0]) {
				data = data[1:]
			}
		}
		return data, err
	}()
	if err := errors.Join(readErr, file.Close()); err != nil {
		return "", fmt.Errorf("read review history %q: %w", rel, err)
	}
	// Keep legacy or damaged reports usable without carrying invalid bytes.
	return strings.ReplaceAll(strings.ToValidUTF8(string(data), ""), "\x00", ""), nil
}
