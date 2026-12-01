# Phase 31: `agent` / `reviewer` 名称統一とレビュー差し戻しループ（`docs/specs/028_feature_and_review_loop.md` Part 1/3）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/028_feature_and_review_loop.md`（本フェーズ担当: §3.1・§3.2 および受け入れ基準 §4.1）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（特に ADR-022・ADR-023・ADR-025）
* 既存コード:
  * `internal/model/run_state.go`、`internal/model/config.go`
  * `internal/runner/agents.go`、`internal/runner/runner.go`、`internal/runner/steps.go`、`internal/runner/verdict.go`、`internal/runner/gate.go`、`internal/runner/logs.go`
  * `internal/app/run_cmd.go`、`internal/app/logs_cmd.go`

## 2. 今回の実装タスク

1. **モデルと設定の更新（`internal/model`）**:
   * `RunnerConfig` に `Agent string`（`json:"agent,omitempty"`）、`ReviewFix bool`（`json:"review_fix,omitempty"`）、`ReviewRetries *int`（`json:"review_retries,omitempty"`）を追加する。`Implementer` はエイリアスとして残し、`EffectiveAgent()` と `EffectiveReviewRetries()`（省略時 `3`）を追加する。
   * `RunnerConfig.Validate()` で `agent` と `implementer` の同時指定をエラーにし、`review_retries` の範囲（`0..9`）を検証する。
   * `ReifuConfig.MarshalJSON` の `runner` 出力条件に新フィールドと `Notify` を反映する。
   * `RunState`・`RunPlan`・`PhaseRunRecord` の JSON 出力フィールドを `implementer` / `implement_agent` から `agent` へ置き換え、`ReviewFix` / `ReviewRetries` / `ReviewAttempts` を追加する。
   * `RunState.UnmarshalJSON` と `PhaseRunRecord.UnmarshalJSON` で旧キー（`implementer` / `implement_agent`）の読み込みフォールバックを実装する（書き出しは `agent` のみ）。
2. **読み取り専用レビューワー起動（`internal/runner/agents.go`）**:
   * `ResolveReviewer(cfg model.ReifuConfig, name string, readOnly bool)` を追加する（`readOnly == true` のとき、`claude` は `--permission-mode acceptEdits` なし、`codex` は `-s read-only`、`agy` は `--mode accept-edits` なし、`gemini` とカスタムは引数変更なし）。
3. **レビュー方式の刷新と差し戻しループ（`internal/runner`）**:
   * `Options` に `Agent`（`Implementer` 互換扱い整理）、`ReviewFix`、`ReviewFixSet`、`ReviewRetries`、`ReviewRetriesSet` を整備する。
   * 差し戻しモード（`!review_fix`）用のレビュープロンプト追記（ファイル編集禁止＋`REIFU_REVIEW: pass|fail`）と、差し戻し修正プロンプト（レビュー出力末尾 16 KiB＋回数表示＋`REIFU_IMPLEMENT: incomplete` 報告可）を `verdict.go` / `steps.go` に実装する。
   * `runPhase` の `reviewStep` で差し戻しループを実装する:
     * `!review_fix` で `fail` / `none` かつ `attempt < review_retries` のとき、`p.ReviewAttempts++` → 担当 `agent` を `step: "review_fix"`（`attempt: attempt+1`）で実行（出力は `p.ImplementLog` 追記、`BLOCKED_REPORT.md` / `REIFU_IMPLEMENT: incomplete` 時は即停止）→ ゲート（`passGate`）→ 再レビュー。
     * 複数ラウンドのレビュー出力を `<phase>_review.md` に記録し、末尾に最終 `## Verdict` を残す。
     * 上限超過または `review_fix == true` での不合格は `ReviewFailedError`（`failure_kind: "review_failed"`・Exit 2・`resume_step: "review"`）で停止。
     * `preflight` で `!NoReview && !ReviewFix && ReviewRetries > 0` の再開時にも `agent` 実行ファイルを確認する。
4. **CLI フラグ更新（`internal/app/run_cmd.go` 等）**:
   * `reifu run` に `--agent`（`--implementer` をエイリアス受理、両方明示指定はエラー）、`--fix`（`--resume` 併用不可）、`--review-retries`（`0..9`）を追加し、テキスト出力の `Implementer` 表記を `Agent` に統一する。
5. **チェックリスト更新**:
   * `docs/specs/028_feature_and_review_loop.md` の §4.1 の完了項目を `- [x]` にする。

## 3. テスト要件

* `internal/model`: `runner.agent` / `runner.implementer` 同時指定エラー、`review_retries` 境界値（`-1`, `0`, `9`, `10`）、`RunState` / `PhaseRunRecord` の `agent` JSON 出力と旧 `implementer` / `implement_agent` 読み込みフォールバック。
* `internal/runner`:
  * `ResolveReviewer` の `readOnly: true / false` における `claude` / `codex` / `agy` / `gemini` / カスタム引数検証。
  * 差し戻しモード（既定）で `fail` → 担当 `agent` 修正 → ゲート → 再レビュー `pass` で完了・コミットされるテスト。
  * 差し戻し上限超過で `review_failed`（Exit 2）・`review_attempts` 記録・`--resume` でレビューから再開できるテスト。
  * `--fix` 指定時は編集可能レビューワーで起動され、`fail` で差し戻さず即停止するテスト。
* `cmd/reifu`: `--agent` と `--implementer` エイリアス・同時指定エラー、`--fix` と `--resume` 併用エラー、`--dry-run --json` の `agent` フィールド検証。
* 既存テストの期待値を `agent` 置き換え・新既定レビュー挙動に合わせて更新する（アサーションの削除・緩和は厳禁）。実時間待機テストを書かないこと。

## 4. 完了条件

* `gofmt -s -w .`、`go vet ./...`、`go test ./...`（並行・ロック変更がある場合は `go test -race ./internal/runner/...` も）、`CGO_ENABLED=0 go build ./cmd/reifu` がすべて通ること。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
