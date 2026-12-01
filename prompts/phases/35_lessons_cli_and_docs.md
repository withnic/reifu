# Phase 35: `reifu lessons` CLI・ドキュメント・E2E テスト（`docs/specs/029_review_lessons.md` Part 2/2）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/029_review_lessons.md`（本フェーズ担当: §3.4 CLI / 出力・§3.5 セキュリティ・受け入れ基準 §4.2）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * Phase 34 で実装済みの `internal/runner/lessons.go`
  * `internal/app/app.go`、`internal/app/phase_cmd.go`、`internal/app/run_cmd.go`、`internal/app/feature_cmd.go`
  * `README.md`、`HOWTO.md`、`prompts/README.md`、`internal/template/embedded/prompts/README.md.tmpl`

## 2. 今回の実装タスク

1. **CLI サブコマンド実装（`internal/app/lessons_cmd.go`・`internal/app/app.go`）**:
   * `app.go` のコマンド一覧・ディスパッチ・`help lessons`（および `help lessons show` / `help lessons extract`）を追加する。
   * `reifu lessons [show] [dir] [--json]`:
     * サブコマンド省略時（例: `reifu lessons`、`reifu lessons --json`、`reifu lessons ./proj`）は `show` と同等に振る舞う。
     * 通常出力では `code_review.md`・`spec_review.md` の状態（存在・項目数・バイト数・本文）と `.reifu/runs/`・`.reifu/features/` のレビュー履歴件数を分かりやすく表示する。
     * `--json` 時は `LessonsReport` を単一 JSON で `stdout` 出力する（`stdout` 非汚染）。
   * `reifu lessons extract [dir] [options]`:
     * フラグ: `--kind`（既定 `all`）、`--agent`、`--limit`（既定 `20`）、`--no-commit`、`--allow-dirty`、`--dry-run`、`--timeout`、`--json`。
     * ホームディレクトリ直下拒否、シグナル処理（Ctrl+C / SIGTERM）、利用上限ディレクトリ・信頼チェック・機密スキャン識別子（`c.scanIdentity()`）の接続を行う。
     * `--json` 時は `LessonsExtractReport` を単一 JSON で `stdout` 出力し、対話実行時は `defer c.updateNotice(*asJSON)` を接続する。
2. **ドキュメント更新**:
   * `README.md`・`HOWTO.md`・`prompts/README.md`・`internal/template/embedded/prompts/README.md.tmpl` に `docs/lessons/code_review.md`・`docs/lessons/spec_review.md` の自動注入＆自動蓄積、および `reifu lessons` / `reifu lessons extract` の使い方を記載する（例示値に実ユーザー名・個人情報を使わない）。
   * `docs/design/01〜03` に実装との細部のズレがあれば最終調整する。
3. **チェックリスト更新**:
   * `docs/specs/029_review_lessons.md` の §4.2 の完了項目を `- [x]` にし、§4 全体が埋まっていることを確認する。

### Phase 34 からの引き継ぎ

* `LessonsExtractOptions.Limit` の `0` は「未指定（既定 20）」として扱う。CLI の `--limit 0` は、`ExtractLessons` を呼ぶ前に Exit 1 で拒否する。`--timeout 0`（無制限）を渡すときは `TimeoutSet: true` も指定する。
* エージェントの異常終了・制限時間・実行中に当たった利用上限・中断は Exit 2 になる。起動前の利用上限による拒否（`ActiveLimitError`）は Exit 1 になる。
* 自動コミットでは、開始後に知見ファイル以外が変わっているとコミットせず Exit 2 で止まる。E2E のフェイクエージェントは、ほかのファイルを作業ツリーに書かないこと。
* `--dry-run` は、対象の履歴があるときだけエージェント名を検証する。ロック・`BLOCKED_REPORT.md`・利用上限・Git の確認はしない。
* Git の確認と起動前の利用上限の確認は、履歴があるときだけ行う（0 件なら Exit 0）。E2E テストでは履歴を用意して確かめる。

## 3. テスト要件

* `cmd/reifu/lessons_test.go`（E2E テスト、`t.TempDir()` 完結）を追加する:
  * `reifu lessons` / `reifu lessons show` の通常出力と `--json` 出力（知見未作成・作成済み・履歴あり）。
  * `reifu lessons extract` の正常系（`--kind code` / `spec` / `all`、`--agent`、`--limit`、`--no-commit`、`--allow-dirty`、`--dry-run`、`--json`、自動コミット確認）。
  * 不正な `--kind` / `--limit`（`0`, `101`）、ホームディレクトリ直下、dirty 作業ツリー拒否、`BLOCKED_REPORT.md` 存在拒否、利用上限拒否。
* すべてのテストは実時間待機なしで高速に完了すること。

## 4. 完了条件

* `gofmt -s -w .`、`go vet ./...`、`go test ./...`（`go test -race ./...` も）、`CGO_ENABLED=0 go build ./cmd/reifu` がすべて通ること。
* `reifu hook verify`（または同等の機密チェック含む検証）が通ること。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
