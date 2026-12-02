# Phase 37: `reifu spec review` CLI・ドキュメント・E2E テスト（`docs/specs/030_spec_review.md` Part 2/2）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/030_spec_review.md`（本フェーズ担当: §3.1・§3.4・§3.5、受け入れ基準 §4.2）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * Phase 36 で実装済みの `internal/model/spec_review_state.go`、`internal/runner/spec_review.go`
  * `internal/app/app.go`、`internal/app/feature_cmd.go`、`internal/app/run_cmd.go`
  * `cmd/reifu/feature_test.go`、`README.md`、`HOWTO.md`、`prompts/README.md`、`internal/template/embedded/prompts/README.md.tmpl`

## 2. 今回の実装タスク

1. **CLI サブコマンド実装（`internal/app/spec_cmd.go`・`internal/app/app.go`）**:
   * `app.go` のコマンド一覧・ディスパッチ・`help spec` / `help spec review`・JSON 出力対応一覧に `spec` を追加する。
   * `internal/app/spec_cmd.go` に `reifu spec review [dir]` と仕様 §3.1 の全フラグ（`--agent`, `--reviewer`, `--phase`, `--spec`, `--fix`, `--review-retries`, `--no-commit`, `--allow-dirty`, `--timeout`, `--notify`, `--dry-run`, `--json`, `--stream-json`, `--cancel-on-stdin-eof`）を実装する。
   * `--phase`・`--spec` は複数回指定およびカンマ区切りの双方を受理する（`flag.Value` 実装）。
   * `--fix` / `--review-retries` / `--timeout` は明示指定時のみ `*Set` フラグを立てる（`feature_cmd.go` と同等の扱い）。
   * `--json` と `--stream-json` の併用拒否、ホームディレクトリ直下拒否、シグナル処理（Ctrl+C / SIGTERM）および `--cancel-on-stdin-eof` を `feature_cmd.go` / `run_cmd.go` と同等に実装する。
   * `--json`（`SpecReviewPlan` / `SpecReviewRecord` の単一 JSON）、`--stream-json`（`SpecReviewEvent` NDJSON、前提エラー時は CLI が `spec_review_failed` を 1 行補う）、通常テキスト出力（対象フェーズ・対象仕様書・レビューレポートパス・コミット SHA の簡潔表示）を実装する。
   * `defer c.updateNotice(*asJSON || *streamJSON)` を接続する。
2. **ドキュメント更新**:
   * `README.md`、`HOWTO.md`、`prompts/README.md`、`internal/template/embedded/prompts/README.md.tmpl` に `reifu spec review` の使い方（Phase 0 直後の初回仕様レビュー・機能追加後の未完了フェーズ仕様レビュー・`--phase` / `--spec` / `--fix` / `--dry-run`）を追記する（例示値に実ユーザー名・個人情報を使わない）。
   * `docs/design/01〜03` に実装との細部のズレがあれば最終調整する。
3. **チェックリスト更新**:
   * `docs/specs/030_spec_review.md` の §4.2 の完了項目を `- [x]` にし、§4 全体が完了していることを確認する。

## 3. テスト要件

* `cmd/reifu/spec_review_test.go` に E2E テスト（`t.TempDir()` 完結）を追加する：
  * 初回開発シナリオ（全フェーズ未完了）での `reifu spec review --dry-run --json` および実行（差し戻し修正 → 再レビュー `pass` → 自動コミット）。
  * 機能追加シナリオ（一部フェーズが完了済み、新規フェーズのみ未完了）で未完了フェーズに紐づく仕様書だけが対象になること。
  * `--phase` / `--spec` による絞り込み、未完了 0 件時の Exit 1、パストラバーサル拒否。
  * `--json` / `--stream-json` 時の純粋 JSON / NDJSON 出力、`--json` と `--stream-json` 併用拒否、ホームディレクトリ拒否、レビュー不合格時の Exit 2、`--cancel-on-stdin-eof` 動作。
  * `reifu help` / `reifu help spec` / `reifu help spec review` の出力確認。
* すべてのテストは実時間待機なしで高速に完了すること。

## 4. 完了条件

* まず変更パッケージ（`go test ./internal/app/ ./cmd/reifu/ -run TestSpecReview` 等）を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けず、同じ全体テストを二重実行しない）。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
