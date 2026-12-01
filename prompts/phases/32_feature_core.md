# Phase 32: `reifu feature` コアエンジン実装（`docs/specs/028_feature_and_review_loop.md` Part 2/3）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/028_feature_and_review_loop.md`（本フェーズ担当: §3.3 のコア設計・§3.4 のセキュリティ制約・受け入れ基準 §4.2）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（特に ADR-025）
* 既存コード:
  * Phase 31 で更新済みの `internal/model/run_state.go`、`internal/runner/agents.go`、`internal/runner/runner.go`、`internal/runner/steps.go`、`internal/runner/verdict.go`、`internal/runner/scan.go`、`internal/runner/limits.go`、`internal/runner/git.go`
  * `internal/fsx/`（`ValidateWithinRoot`・`WriteFileAtomic`・`WithNamedFileLock`・`OpenRegular`）
  * `prompts/add_feature.md` および `internal/template/embedded/prompts/add_feature.md.tmpl`

## 2. 今回の実装タスク

1. **モデル定義（`internal/model/feature_state.go`）**:
   * `FeatureStatus`（`planning` / `waiting_input` / `reviewing` / `committing` / `completed` / `failed` / `blocked`）
   * `FeatureTurn`（`number`, `role`, `questions`, `message`, `log`, `at`）
   * `FeatureSession`（仕様 §3.3 の全フィールド：`version`, `session_id`, `session_dir`, `started_at`, `updated_at`, `status`, `agent`, `reviewer`, `no_review`, `no_commit`, `review_fix`, `review_retries`, `notify`, `request`, `request_file`, `base_commit`, `turns`, `pending_questions`, `pending_message`, `spec_files`, `phase_files`, `changed_files`, `review_report`, `review_verdict`, `review_attempts`, `commit`, `error`, `failure_kind`, `denied_commands`, `limit_agent`, `limit_until`, `limit_message`, `timeout`）
   * `FeaturePlan`（`--dry-run` 用計画構造体）
   * `FeatureEventType` / `FeatureEvent`（仕様 §3.3 の全イベント種別：`feature_plan`, `feature_started`, `step_started`, `log`, `heartbeat`, `step_completed`, `secret_scan_failed`, `commit`, `feature_waiting_input`, `feature_completed`, `feature_failed`）
2. **マーカー・質問パーサー（`internal/runner/feature_protocol.go` 等）**:
   * `REIFU_FEATURE:` マーカー解析（`need_input` / `ready` / `incomplete` / なし。既存の `lastMarker` と同じ正規化規則を共有）。
   * `need_input` 出力からマーカー行より前の本文（`pending_message`）と質問一覧（`pending_questions`：箇条書き `- ` / `* ` / 番号付きリスト抽出、該当がなければ非空段落を抽出）を取り出す純粋関数を実装する。
3. **仕様レビュープロンプトの分離とプロンプト構築（`internal/template`・`prompts/spec_review.md`・`internal/runner/feature_prompt.go` 等）**:
   * `internal/template/embedded/prompts/spec_review.md.tmpl` を新規作成する（`[[ .ProjectName ]]`・`[[ or .Config.Workflow.StepTimeout "30m" ]]`・`[[ .Config.Workflow.GateSteps ]]` 等を参照し、要件整合／既存設計およびコード整合／セキュリティ／受け入れ基準チェックリスト／フェーズ分割粒度の観点を含め、利用者がプロジェクト固有の観点を追記しやすい構成にする）。
   * `reifu` リポジトリ自身にも `prompts/spec_review.md` を配置する（`prompts/review.md` はコード実装レビュー専用として維持）。
   * `internal/runner/feature_prompt.go` で、設計ターン用にプロジェクトの `prompts/add_feature.md`（未存在時は内蔵フォールバック）＋ `docs/specs/`・`prompts/phases/` の既存一覧と次連番＋初期要件＋Q&A 履歴＋`REIFU_FEATURE:` プロトコル指示を合成する。
   * 設計レビュー用プロンプトは、プロジェクトの `prompts/spec_review.md` を読み込み（未存在時は内蔵の標準仕様レビューガイドへフォールバック）、初期要件・Q&A 履歴・今回作成/変更されたファイル一覧および差分サマリー・`review_fix` に応じた指摘のみ／直接修正指示を合成する。あわせて差し戻し修正プロンプトを構築する。
4. **`reifu feature` コアオーケストレーター（`internal/runner/feature.go`）**:
   * `FeatureOptions`・`FeatureResult`・`RunFeature(ctx context.Context, opts FeatureOptions) (FeatureResult, error)` を実装する。
   * セッション永続化: `.reifu/features/latest.json` と `.reifu/features/<session-id>/session.json` にアトミック保存。`--session <id>` は `model.ValidateRunID` で検証。ログ・レビュー・`agy-settings.json`・長文退避プロンプトはすべて `.reifu/features/<session-id>/` 配下へ `fsx.ValidateWithinRoot` 経由で保存する。
   * 排他ロック: `.reifu/run.lock`（`reifu run` と同一）を取得する。
   * 開始前検証: ホームディレクトリ拒否、`BLOCKED_REPORT.md` 確認、利用上限チェック、プロジェクト信頼チェック（Codex / その他）、Git リポジトリ＆ワークツリールート・dirty チェック（`--allow-dirty` で許可）。
   * 設計ターンループ:
     * `REIFU_FEATURE: need_input`: `waiting_input` で保存。`SingleTurn == true` または `PromptUser == nil` のときは `feature_waiting_input` を発行して `nil`（Exit 0）で終了。対話コールバック `PromptUser` がある場合は回答を受け取り（空/EOF なら `waiting_input` のまま Exit 0）、`turns` へ記録して次ターンへ進む（連続質問上限 10 回）。
     * `REIFU_FEATURE: ready`: Git 作業ツリーの変更ファイルを検出し、`spec_files` / `phase_files` / `changed_files` を記録。差分ゼロなら `failed`（`failure_kind: "feature_empty"`・Exit 2）。
     * `REIFU_FEATURE: incomplete` またはマーカーなし: `failed`（Exit 2）。
   * 設計レビュー（`!NoReview`）: Phase 31 の `ResolveReviewer` を用い、既定は読み取り専用＋差し戻し最大 `review_retries` 回、`--fix` は直接修正。
     * Phase 31 からの引き継ぎ: 判定の指示（`reviewReadOnlyInstruction` / `reviewVerdictInstruction`）は `docs/agents/` の追記より後ろ、プロンプトの末尾に付ける。再レビューには未コミットの修正を含む最新の差分を渡す。セッションから復元した `review_retries` も `model.ValidateReviewRetries` で検証し、保存した `0` を既定値の `3` に置き換えない。
   * 機密スキャン＆自動コミット（`!NoCommit`）: `scan.ScanWorktree` でエラー検出時は `secret_scan_failed`（秘密情報の実値・ファイル名はイベントに出さない）で Exit 2 停止。問題なければ `CommitAll`（メッセージ `docs(feature): add <spec-stem>` または既定文言）でコミットし `completed` で保存する。
   * 通知（`Notify`）・利用上限検知/クリア・`agy` / `claude` stream-json 解析・ステップタイムアウト・`KillTreeOnCancel` を既存ランナーと共通化して適用する。
5. **チェックリスト更新**:
   * `docs/specs/028_feature_and_review_loop.md` の §4.2 の完了項目を `- [x]` にする。

## 3. テスト要件

* `internal/runner` にフェイクエージェントと一時 Git リポジトリを使った包括的なテストを追加する:
  * 1 回目で `need_input` → `waiting_input` 保存・質問抽出 → 回答付き `--resume` で Q&A 履歴が次プロンプトに渡り `ready` → レビュー → スキャン → 自動コミット完了。
  * 対話コールバック `PromptUser` による複数ターン連続 Q&A と、空回答/EOF での安全な `waiting_input` 中断。
  * 設計レビューの差し戻し（既定：`fail` → 設計エージェント修正 → 再レビュー `pass`）、上限超過での `review_failed`（Exit 2）、`--fix` 直接修正、`--no-review` スキップ。
  * `prompts/spec_review.md` に利用者が追記した独自観点がそのまま設計レビューワーへ渡ること、未存在時は内蔵フォールバックが使われること、および `prompts/review.md` とは独立していることのテスト。
  * `internal/template` テストで `prompts/spec_review.md` の展開（`docs: true` で生成、`docs: false` で除外）を検証する。
  * `ready` だが差分ゼロで `feature_empty`（Exit 2）。
  * 機密スキャンエラーでコミットせず `secret_scan_failed`（Exit 2、イベントに秘密値を含めない）。
  * `BLOCKED_REPORT.md`・dirty 作業ツリー拒否・`--allow-dirty`・`--no-commit`・`--dry-run`・`--session` パストラバーサル拒否・利用上限拒否。
* すべてのテストは実時間待機（長い sleep 等）なしで高速に完了すること。

## 4. 完了条件

* `gofmt -s -w .`、`go vet ./...`、`go test ./...`（`go test -race ./internal/runner/...` 含む）、`CGO_ENABLED=0 go build ./cmd/reifu` がすべて通ること。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
