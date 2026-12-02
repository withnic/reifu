# Phase 36: `reifu spec review` コアモデル・対象解決・レビューエンジン実装（`docs/specs/030_spec_review.md` Part 1/2）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/030_spec_review.md`（本フェーズ担当: §3.2〜§3.5、受け入れ基準 §4.1）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * `internal/model/feature_state.go`、`internal/model/run_state.go`
  * `internal/runner/feature.go`、`internal/runner/feature_prompt.go`、`internal/runner/phase.go`、`internal/runner/ledger.go`、`internal/runner/lessons.go`、`internal/runner/steps.go`、`internal/runner/verdict.go`、`internal/runner/scan.go`、`internal/runner/limits.go`
  * `internal/fsx/`（`ValidateWithinRoot`・`WriteFileAtomic`・`WithNamedFileLock`）
  * `internal/template/engine.go`（`FeatureGuide`）

## 2. 今回の実装タスク

1. **モデル定義（`internal/model/spec_review_state.go`）**:
   * `SpecReviewStatus`（`running` / `completed` / `failed` / `blocked`）
   * `SpecReviewPlan`（`root`, `agent`, `reviewer`, `review_fix`, `review_retries`, `no_commit`, `notify`, `timeout`, `phases`, `specs`, `design_docs`）
   * `SpecReviewRecord`（仕様 §3.4 の全フィールド）
   * `SpecReviewEventType` / `SpecReviewEvent`（仕様 §3.4 の全イベント種別：`spec_review_plan`, `spec_review_started`, `step_started`, `log`, `heartbeat`, `step_completed`, `secret_scan_failed`, `commit`, `spec_review_completed`, `spec_review_failed`）
2. **対象解決ロジック（`internal/runner/spec_review.go`）**:
   * `loadLedger`（破損時はエラー）＋ `decidePhases` を再利用し、未完了フェーズ（`pending`）を辞書順で抽出する。
   * `--phase` 明示指定時は既存フェーズと照合（`.md` 接尾辞正規化・大文字小文字照合・存在しない名前や不正パスはエラー。完了済みフェーズの明示指定は許容）。
   * `--spec` 未指定時は対象フェーズ本文から `docs/specs/[a-zA-Z0-9][a-zA-Z0-9_.-]*\.md` を抽出し、`docs/specs/README.md` を除外した上で `fsx.ValidateWithinRoot` を通過する実在通常ファイルのみを昇順・重複排除で収集する。
   * `--spec` 明示指定時は全指定パスを `fsx.ValidateWithinRoot`・通常ファイル・UTF-8 検証し、未存在や脱出パスはエラーとする。
   * 未完了フェーズ 0 件かつ `--spec` 未指定時は明確なエラーを返す。
   * `docs/design/*.md` の実在通常ファイルを昇順で収集する。
3. **仕様レビュー実行エンジン（`internal/runner/spec_review.go`）**:
   * `SpecReviewOptions`・`SpecReviewResult`・`RunSpecReview(ctx context.Context, opts SpecReviewOptions) (SpecReviewResult, error)` を実装する。
   * 排他ロック `.reifu/run.lock`（`--dry-run` 時はロック不要）、`BLOCKED_REPORT.md` 確認、dirty 作業ツリー検査（`--allow-dirty` で許可）、利用上限・プロジェクト信頼チェックを行う。
   * `--fix` または `--review-retries 0` のときはレビューワーのみ解決・検証する（未指定の `--agent` に対して不要な実行ファイル確認を強制しない）。
   * 記録ディレクトリ `.reifu/spec-reviews/<review-id>/` に `review.json`・`review.md`・`fix_01.log`〜・必要時の `agy-settings.json` / 退避プロンプトをアトミック保存する。
   * `prompts/spec_review.md`（未存在時は `template.FeatureGuide(cfg, true)`）と `docs/lessons/spec_review.md`（`withLessons`）を使い、既定の読み取り専用レビュー → 不合格時の差し戻し修正ループ（最大 `review_retries` 回）または `--fix` 直接修正を実行する。
   * 合格後、作業ツリーに差分があれば `scan.ScanWorktree`（検出時は秘密値・ファイル名をイベントに出さず `secret_scan_failed`）を実行し、`!NoCommit` なら `CommitAll`（対象仕様書 1 件なら `docs(spec): address review for <spec-stem>`、それ以外は `docs(spec): address spec review`）する。差分なしならコミットせず正常完了する。
4. **チェックリスト更新**:
   * `docs/specs/030_spec_review.md` の §4.1 の完了項目を `- [x]` にする。

## 3. テスト要件

* `internal/runner/spec_review_test.go` にフェイクエージェントと一時 Git リポジトリを使ったテストを追加する：
  * 未完了フェーズ自動抽出＋フェーズ本文からの `docs/specs/*.md` 自動抽出（`README.md` 除外・重複排除・存在しない参照のスキップ）＋ `docs/design/*.md` 収集。
  * `--phase` / `--spec` 絞り込み、完了済みフェーズの明示指定、未完了 0 件かつ `--spec` 未指定時のエラー、不正パス・外部シンボリックリンク拒否、破損台帳拒否。
  * 既定の読み取り専用レビュー → 不合格時の差し戻し修正 → 再レビュー `pass` → スキャン → 自動コミット完了。
  * 初回 `pass`（差分なし）でコミットせず正常完了、`review_retries` 超過で `ReviewFailedError`、`--fix` 直接修正、`--no-commit`、`--dry-run`。
  * `prompts/spec_review.md`（未存在時フォールバック含む）・`docs/lessons/spec_review.md` 注入、`BLOCKED_REPORT.md`、dirty 拒否・`--allow-dirty`、機密スキャン検出（イベントへ秘密値非露出）。
* すべてのテストは実時間待機なしで高速に完了すること。

## 4. 完了条件

* まず変更パッケージ（`go test ./internal/model/ ./internal/runner/`）を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けず、同じ全体テストを二重実行しない）。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* Phase 37 への引き継ぎ事項（あれば）
