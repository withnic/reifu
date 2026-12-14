package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/template"
)

const (
	specsDir                 = "docs/specs"
	addFeaturePrompt         = "prompts/add_feature.md"
	specReviewPrompt         = "prompts/spec_review.md"
	featurePlanStep          = "plan"
	maxFeatureInventoryItems = 10
)

const featureProtocolInstruction = `

## 今回の実行手順（reifu が読みます）

以下の出力手順を優先してください。実装・ステージング・コミットは行わないでください。

- 不明点があれば、ファイルを編集せず質問を箇条書きにし、最後の行に REIFU_FEATURE: need_input と書いてください。
- 仕様書（テスト設計を含む）、必要な全体設計の更新、フェーズ計画が揃ったら、変更ファイルと要約を示し、最後の行に REIFU_FEATURE: ready と書いてください。
- 作業を続けられない場合は理由を書き、最後の行に REIFU_FEATURE: incomplete と書いてください。
`

const featureFixInstruction = `

## 差し戻し修正の手順（reifu が読みます）

以下の出力手順を優先してください。レビューの指示ではなく、差し戻しの指摘に沿って仕様書・設計書・フェーズ計画を直してください。実装・ステージング・コミットは行わず、質問もしないでください。

- 修正が終わったら、最後の行に REIFU_FEATURE: ready と書いてください。
- 修正を終えられない場合は理由を書き、最後の行に REIFU_FEATURE: incomplete と書いてください。
`

func featureInventory(root, dir string, width int) (string, error) {
	location, err := projectPath(root, dir)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(location)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("list %s: %w", dir, err)
	}
	var names []string
	maxNumber := 0
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".md") {
			continue
		}
		names = append(names, name)
		prefix, _, ok := strings.Cut(name, "_")
		if ok {
			if n, err := strconv.Atoi(prefix); err == nil && n > maxNumber && n < int(^uint(0)>>1) {
				maxNumber = n
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n### %s\n", dir)
	if len(names) > maxFeatureInventoryItems {
		omitted := len(names) - maxFeatureInventoryItems
		fmt.Fprintf(&b, "（ほか %d 件は省略。必要ならこのディレクトリか README.md を確認）\n", omitted)
		names = names[omitted:]
	}
	for _, name := range names {
		fmt.Fprintf(&b, "- %q\n", name)
	}
	fmt.Fprintf(&b, "\n次の連番: %0*d\n", width, maxNumber+1)
	return b.String(), nil
}

func featureGuide(root string, cfg model.ReifuConfig, review bool) ([]byte, error) {
	rel := addFeaturePrompt
	if review {
		rel = specReviewPrompt
	}
	guide, err := readText(root, rel)
	if errors.Is(err, os.ErrNotExist) {
		return template.FeatureGuide(cfg, review)
	}
	return guide, err
}

func (f *featureExecution) writeRequirements(b *strings.Builder) {
	fmt.Fprintf(b, "\n\n## 初期要件\n\n%s\n\n## Q&A 履歴\n", f.session.Request)
	for _, turn := range f.session.Turns {
		if turn.Role == "agent" && len(turn.Questions) == 0 && turn.Message == "" {
			continue
		}
		if turn.Role == "user" {
			fmt.Fprintf(b, "\n### 回答 %d\n%s\n", turn.Number, turn.Message)
		} else if turn.Role == "agent" {
			fmt.Fprintf(b, "\n### 質問 %d\n%s\n", turn.Number, turn.Message)
		}
	}
}

func (f *featureExecution) designPrompt() (string, error) {
	guide, err := featureGuide(f.Root, f.Config, false)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Write(guide)
	for _, inventory := range []struct {
		dir   string
		width int
	}{{specsDir, 3}, {phasesDir, 2}} {
		list, err := featureInventory(f.Root, inventory.dir, inventory.width)
		if err != nil {
			return "", err
		}
		b.WriteString(list)
	}
	f.writeRequirements(&b)
	return b.String(), nil
}

func (f *featureExecution) reviewPrompt(ctx context.Context) (string, error) {
	guide, err := featureGuide(f.Root, f.Config, true)
	if err != nil {
		return "", err
	}
	summary, err := worktreeStat(ctx, f.Root, f.session.BaseCommit)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.Write(guide)
	f.writeRequirements(&b)
	b.WriteString("\n## 変更ファイル\n")
	for _, file := range f.session.ChangedFiles {
		fmt.Fprintf(&b, "- %q\n", file)
	}
	fmt.Fprintf(&b, "\n## 差分サマリー\n\n%s\n", summary)
	b.WriteString("\nステージングとコミットは reifu が行います。\n")
	return b.String(), nil
}

func featureFixPrompt(review, report string, attempt, retries int) string {
	return fmt.Sprintf("%s\n\n## 差し戻し修正（%d/%d）\n\n%s\n", review, attempt, retries, lastBytes([]byte(report), reviewFeedbackBytes))
}

func featureMarkdownIn(file, dir string) bool {
	return strings.HasPrefix(file, dir+"/") && path.Ext(file) == ".md"
}
