# Phase 34: レビュー知見の自動注入・自動蓄積と抽出コア（`docs/specs/029_review_lessons.md` Part 1/2）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/029_review_lessons.md`（本フェーズ担当: §3.1〜§3.5 のコア設計および受け入れ基準 §4.1）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（特に ADR-026）
* 既存コード:
  * Phase 31〜32 で実装済みの `internal/runner/steps.go`、`internal/runner/verdict.go`、`internal/runner/feature.go`、`internal/runner/feature_prompt.go`、`internal/runner/instructions.go`、`internal/runner/scan.go`、`internal/runner/logs.go`
  * `internal/fsx/`（`ValidateWithinRoot`・`OpenRegular`・`WriteFileAtomic`・`WithNamedFileLock`）

## 2. 今回の実装タスク

1. **知見ファイルの安全読み込み・モデル定義（`internal/runner/lessons.go`・`internal/model/`）**:
   * 定数: `CodeLessonsPath = "docs/lessons/code_review.md"`、`SpecLessonsPath = "docs/lessons/spec_review.md"`、最大 64 KiB。
   * `LoadLessons(root, rel string)` を実装する:
     * `fsx.ValidateWithinRoot` ＋ `fsx.OpenRegular` で通常ファイルのみ読み込む（シンボリックリンク・ディレクトリ拒否）。
     * 未存在または空白のみなら空を返す（エラーにしない）。
     * 64 KiB 超過・NUL バイト・不正 UTF-8 はエラー（Exit 1）を返す。
     * UTF-8 BOM 除去・LF 正規化して返す。
   * `LessonsReport`・`LessonFileReport`・`LessonsExtractReport` の型を定義する（仕様 §3.4 の JSON フィールド準拠）。
2. **自動注入（`reifu run` / `reifu feature`）**:
   * `reifu run`: 各ステップ（`implement` / `review` / `review_fix` / `*_gate_fix`）の実行前に `docs/lessons/code_review.md` を読み込み、中身があればプロンプトへ `## 過去のコードレビューからの学び（docs/lessons/code_review.md）` として自動添付する（組み込み・カスタム双方）。
   * `reifu feature`: 各ステップ（`plan` / `review` / `review_fix`）の実行前に `docs/lessons/spec_review.md` を読み込み、中身があればプロンプトへ `## 過去の仕様・設計レビューからの学び（docs/lessons/spec_review.md）` として自動添付する。
   * ラン・セッション途中でファイルが更新された場合も次ステップで最新内容が反映されるようにする。
3. **差し戻し修正・`--fix` 時の自動蓄積指示**:
   * `reifu run` の差し戻し修正プロンプト（`review_fix`）および `--fix` 時レビュープロンプトへ、仕様 §3.1 の抽出品質基準に沿った指示（このプロジェクト固有のドメインルール・仕様の落とし穴・互換性・セキュリティ境界・OS/環境差異など**再現性のある具体的なルールだけ**を、カテゴリ別に「対象・条件 → 守るルール（理由）」の 1〜2 行で `docs/lessons/code_review.md` へ追記・重複統合する。個別バグ・タイポ・自明な一般論・秘密情報は書かず、該当がなければ触らない）を付与する。
   * `reifu feature` の差し戻し修正プロンプト（`review_fix`）および `--fix` 時設計レビュープロンプトへ、同様に仕様・設計・フェーズ分割における再現性のあるルールだけを `docs/lessons/spec_review.md` へ追記・統合する指示を付与する。
4. **現状表示と過去レビュー履歴からの抽出コア（`internal/runner/lessons.go`）**:
   * `InspectLessons(root string) (model.LessonsReport, error)`: 読み取り専用（ロック不要）。`code` / `spec` それぞれの知見ファイル（存在・箇条書き項目数・バイト数・本文）とレビュー履歴件数（`.reifu/runs/*/*_review.md`・`.reifu/features/*/review_*.md`）を返す。
   * `CollectReviewHistory(root, kind string, limit int)`:
     * `code`: `.reifu/runs/<run-id>/*_review.md` を `run_id` 降順・同一ラン内ファイル名昇順で走査。
     * `spec`: `.reifu/features/<session-id>/review_*.md` を `session_id` 降順・同一セッション内ファイル名昇順で走査。
     * `fsx.ValidateWithinRoot` ＋ `fsx.OpenRegular` で安全に読み取り、最大 `limit` 件（1..100、既定 20）、1 ファイル最大 8 KiB（末尾優先・UTF-8 境界切り詰め）、種別合計最大 128 KiB に収める。
   * `ExtractLessons(ctx context.Context, opts LessonsExtractOptions) (model.LessonsExtractReport, error)`:
     * ホームディレクトリ拒否、`kind`（`all` / `code` / `spec`）・`limit`（`1..100`）検証。
     * `--dry-run` 時はエージェントを起動せず対象件数と計画を返す。
     * 実行時は `.reifu/run.lock` 取得、`BLOCKED_REPORT.md`・利用上限・プロジェクト信頼・Git worktree & dirty チェック（`--allow-dirty` / `--no-commit` 対応）。
     * 対象履歴 0 件時はエージェント未起動で正常終了（Exit 0）。
     * 履歴がある種別ごとにエージェントを起動し、仕様 §3.1 の採択／除外基準（プロジェクト固有のドメイン・仕様・互換性・セキュリティ・OS/環境差異の再現性あるルールだけをカテゴリ別の「対象・条件 → 守るルール（理由）」で抽出・重複統合・陳腐化整理し、個別バグや自明な一般論・秘密情報は除外）をプロンプトに明記して `docs/lessons/<kind>_review.md` を更新させ、`REIFU_LESSONS: done|unchanged` を検証し、更新後ファイルの 64 KiB・UTF-8 制約を確認する。
     * `!NoCommit` かつ変更があれば `scan.ScanWorktree` を通してから `CommitAll`（`docs(lessons): update review lessons`）を実行する（スキャンエラー時はコミットせず Exit 2）。
5. **チェックリスト更新**:
   * `docs/specs/029_review_lessons.md` の §4.1 の完了項目を `- [x]` にする。

## 3. テスト要件

* `internal/runner/lessons_test.go` を追加し、仕様 §4.1 の全項目をカバーする:
  * `docs/lessons/code_review.md` が `reifu run` の実装担当・レビューワー双方へ注入され、`docs/lessons/spec_review.md` が `reifu feature` の設計担当・レビューワー双方へ注入されるテスト（未存在・空時はスキップ）。
  * 64 KiB 超過・シンボリックリンク・NUL バイト・不正 UTF-8 の拒否テスト。
  * 差し戻し修正（`review_fix`）と `--fix` のプロンプトに自動蓄積指示が入ることの検証。
  * `CollectReviewHistory` の並び順（新しいラン/セッション優先）・`limit`・8 KiB / 128 KiB 切り詰めテスト。
  * `ExtractLessons` の正常系（抽出→スキャン→自動コミット）、履歴 0 件時のスキップ、スキャンエラー時のコミット阻止（Exit 2）、`--dry-run`、`--no-commit`、dirty 拒否。
* すべての自動テストは実時間待機なしで高速に完了すること。

## 4. 完了条件

* `gofmt -s -w .`、`go vet ./...`、`go test ./...`（`go test -race ./internal/runner/...` 含む）、`CGO_ENABLED=0 go build ./cmd/reifu` がすべて通ること。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
