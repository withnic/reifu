# 030_spec_review — 未完了フェーズに紐づく仕様・設計レビューコマンド `reifu spec review`

## 1. 背景・目的

現在、仕様・設計レビュー（`prompts/spec_review.md`）は `reifu feature` の後半ステップにのみ組み込まれている。そのため以下のケースで仕様レビューを実行するコマンドが存在しない：

1. **初回開発（`prompts/phase0.md` 完了直後）**: `docs/design/01〜03`・`docs/specs/001_initial_mvp.md`・`prompts/phases/01_*.md〜` を作成した後、実装（`reifu run`）に入る前に仕様とフェーズ分割をレビューしたい。
2. **手動／対話で仕様を追加・修正した後**: `prompts/add_feature.md` で手動作成した仕様・フェーズ、または `reifu feature --no-review` で止めた後の仕様を単独でレビューしたい。

一方、`reifu` にはすでに `prompts/phases/completed.json`（完了台帳）とラン履歴から**未完了フェーズ（`pending`）を判定する共通ロジック（`decidePhases`）**がある。未完了フェーズとその本文から参照されている仕様書（`docs/specs/*.md`）を自動特定してレビュー対象にすることで、**初回開発と機能追加の双方を単一コマンド `reifu spec review [dir]` で一貫してレビュー・差し戻し修正・コミット**できるようにする。

---

## 2. スコープ

### In-Scope

* 新サブコマンド **`reifu spec review [dir]`** の追加
  * 未完了フェーズ（`decidePhases` の `pending`）を自動抽出し、各フェーズ本文から参照されている `docs/specs/*.md`（プロジェクト内実在ファイルのみ）を自動検出して、関連する `docs/design/*.md`・未完了フェーズ一覧とまとめてレビュー対象にする。
  * `--phase <name>`（複数指定またはカンマ区切り、完了済みフェーズの明示指定も可）および `--spec <path>`（複数指定またはカンマ区切り）による対象の明示絞り込み・上書き。
  * 既定は `reifu feature` / `reifu run` と同一のレビュー方式：
    * 既定（`!review_fix`）: レビューワー（`--reviewer`）を読み取り専用で起動し、指摘のみを返却。不合格なら担当エージェント（`--agent`）へ差し戻して最大 `--review-retries` 回（既定 `3`、`0..9`）まで修正・再レビューする。
    * `--fix`: レビューワー自身が直接修正する（差し戻しなし）。
  * `prompts/spec_review.md`（未存在時は内蔵テンプレートへフォールバック）および `docs/lessons/spec_review.md`（差し戻し修正・`--fix` 時の知見追記指示を含む）を再利用する。
  * 合格後、作業ツリーに修正差分があれば機密スキャン（`scan.Scan`）を実行し、`--no-commit` が未指定なら自動コミットする（修正差分がなければコミットせず正常完了）。
  * ログ・レポート永続化（`.reifu/spec-reviews/<review-id>/`）と `--dry-run` / `--json` / `--stream-json` / `--notify` / `--timeout` / `--allow-dirty` / `--no-commit` / `--cancel-on-stdin-eof` 対応。
* `docs/design/01〜03`、`README.md`、`HOWTO.md`、`prompts/README.md`（および `internal/template/embedded/prompts/README.md.tmpl`）の更新。

### Out-of-Scope

* `.reifu.jsonc`・`.reifu.state.json`・`prompts/phases/completed.json` のスキーマ変更（完全後方互換）
* `reifu feature` の既存仕様レビュー手順の削除・変更
* `reifu spec review` 完了後の `reifu run` 自動起動
* `reifu logs` への spec-review 閲覧モード追加（レポートパスを標準出力・JSON に返すことで十分とし、YAGNI）

---

## 3. 詳細仕様

### 3.1 CLI インターフェース（`reifu spec review [dir]`）

```text
Usage: reifu spec review [dir] [flags]
```

| フラグ | 概要 |
| :--- | :--- |
| `--agent <name>` | 差し戻し修正を担当するエージェント（省略時は `runner.agent` / `runner.implementer`） |
| `--reviewer <name>` | 仕様レビュー担当エージェント（省略時は `runner.reviewer` → 解決済み `--agent`） |
| `--phase <name>` | レビュー対象フェーズを明示指定（繰り返し指定またはカンマ区切り、拡張子 `.md` 有無を許容） |
| `--spec <path>` | レビュー対象仕様書を明示指定（繰り返し指定またはカンマ区切り、プロジェクト相対パス） |
| `--fix` | レビューワーが指摘箇所を直接修正する（既定は `runner.review_fix` または `false`） |
| `--review-retries <N>` | 差し戻し修正の最大回数（`0..9`、既定は `runner.review_retries` または `3`） |
| `--no-commit` | 修正が発生しても自動 Git コミットを行わない |
| `--allow-dirty` | 未コミット変更がある状態での開始を許可する |
| `--timeout <dur>` | エージェント 1 ステップのタイムアウト（`0` で無制限、既定は `workflow.step_timeout` または `30m`） |
| `--notify[=mode]` | 完了・停止時の通知（`off` / `end` / `phase`。値省略時は `end`） |
| `--dry-run` | エージェントを起動せず対象フェーズ・対象仕様書・実行計画を出力 |
| `--json` | 計画（`--dry-run`）または最終結果を `stdout` に単一 JSON 出力 |
| `--stream-json` | リアルタイム進捗イベントを NDJSON で `stdout` に出力（`--json` と併用不可） |
| `--cancel-on-stdin-eof` | 標準入力の EOF で安全中断する |

* `reifu spec` 引数なし／`reifu spec --help` は使い方を表示する。
* `reifu help spec` / `reifu help spec review` に対応する。
* ホームディレクトリ直下での実行は無条件拒否（Exit 1）。

### 3.2 レビュー対象の自動解決と絞り込みルール

1. **フェーズ解決**:
   * `prompts/phases/*.md` を辞書順で列挙し、`loadLedger`（破損時は Exit 1 で拒否）＋ `decidePhases` で完了・未完了を判定する。
   * `--phase` 未指定時:
     * 未完了（`pending`）フェーズのみを対象とする。
     * 未完了フェーズが 0 件かつ `--spec` も未指定の場合は、レビュー対象なしとしてエラー終了（Exit 1、「未完了のフェーズがありません」と `--phase` / `--spec` 指定の案内を返す）。
   * `--phase` 指定時:
     * 指定されたフェーズ名（`.md` 接尾辞は正規化、大文字小文字は既存 `prompts/phases/*.md` と照合）をすべて検証し、存在しないフェーズ名・不正パス（`..`・`/` 等）が含まれていれば Exit 1。完了済みフェーズが明示指定された場合も対象として受理する。
2. **仕様書（`docs/specs/*.md`）の自動抽出**:
   * `--spec` が指定された場合: 指定されたパスのみを検証して対象とする（`fsx.ValidateWithinRoot` でプロジェクト内・通常ファイル・UTF-8 であることを確認し、脱出パスや未存在ファイルは Exit 1）。
   * `--spec` 未指定時: 対象フェーズ各ファイルの本文から `docs/specs/<name>.md` 形式の参照を正規表現（`docs/specs/[a-zA-Z0-9][a-zA-Z0-9_.-]*\.md`）で抽出し、以下を満たすものだけを対象一覧（重複排除・パス昇順）に加える：
     * `docs/specs/README.md` は除外する。
     * `fsx.ValidateWithinRoot` を通過し、通常ファイルとして実在すること。
   * 対象フェーズから 1 件も仕様書参照が見つからない場合でも、対象フェーズ自体と `docs/design/*.md` が存在すればレビューを続行する（仕様書一覧は空配列として明示）。
3. **設計書（`docs/design/*.md`）**:
   * `docs/design/` 配下に実在する `*.md`（`fsx.ValidateWithinRoot` 通過・通常ファイル、昇順）をコンテキスト一覧としてプロンプトに列挙する。

### 3.3 レビュー・差し戻し修正・コミットフロー

1. **事前検証**:
   * 排他ロック `.reifu/run.lock`（`reifu run` / `reifu feature` と同一）を取得する（`--dry-run` 時はロック不要）。
   * `BLOCKED_REPORT.md` が存在する場合は Exit 2 で停止する。
   * 担当エージェント（差し戻し用、`!review_fix` かつ `review_retries > 0` のとき）およびレビュー担当エージェントを `ResolveAgent` / `ResolveReviewer(cfg, name, !reviewFix)` で解決し、実行ファイル存在・利用上限（`limits`）・プロジェクト信頼（`agenttrust`）を検証する。
     * ※ `--fix` 指定時、または `--review-retries 0` 指定時はレビューワーのみ起動するため、未指定の `--agent` に対する実行ファイル・上限チェックを不要に強制しない（ただし `--reviewer` 未指定時は `--agent` 解決値を使う）。
   * Git リポジトリかつ未コミット変更がある場合、`--allow-dirty` 未指定なら Exit 1 で拒否する。
2. **プロンプト構築**:
   * レビュー用プロンプト:
     * プロジェクトの `prompts/spec_review.md`（未存在時は `template.FeatureGuide(cfg, true)` の内蔵テンプレートへフォールバック）をベースとする。
     * 対象フェーズ一覧（パスと未完了/完了区分）、対象仕様書一覧（パス）、設計書一覧（パス）、および再レビュー時の最新作業ツリー差分サマリーを合成する。
     * `docs/lessons/spec_review.md` を `withLessons` で注入し、末尾に `reviewReadOnlyInstruction`（既定）または `reviewVerdictInstruction`（`--fix`）を付与する（`docs/agents/` 追記より後ろに配置）。
   * 差し戻し修正用プロンプト（`!review_fix` で不合格時）:
     * 対象仕様書・対象フェーズ・設計書の一覧と、直前のレビュー出力（末尾 16 KiB）を渡して修正を依頼する。
     * テスト削除・緩和禁止、および再発防止の知見があれば `docs/lessons/spec_review.md` に追記する指示（`withLessons(..., true)`）を付与する。
3. **判定・ループ・ログ保存**:
   * 実行ごとの記録ディレクトリを `.reifu/spec-reviews/<review-id>/`（`review-id` は既存 `generateRunID` 形式、`ValidateRunID` 準拠）とし、以下にアトミック保存する：
     * `review.json`: 結果状態（`SpecReviewRecord`）
     * `review.md`: 各ラウンドのレビューワー出力・差分サマリー・判定（`pass` / `fail` / `unknown`）
     * `fix_01.log`〜: 差し戻し修正時のエージェント出力ログ
     * `agy-settings.json` / 長文退避プロンプト（必要時、既存 `runner` と同一ルール）
   * 判定は既存の `parseReviewVerdict` を使用し、`pass` でループ終了。`review_retries` 超過または `--fix` 時の不合格は `ReviewFailedError`（Exit 2）とする。
4. **機密スキャン・自動コミット**:
   * レビュー合格後、Git 作業ツリーに変更がある場合：
     * `scan.Scan`（`GuardConfig: true`）を実行し、検出時はコミットせず `secret_scan_failed`（Exit 2、イベントやレポートに秘密値・ファイル名を露出しない）で停止する。スキャン自体のエラーで停止した場合は、原因と既存のレビュー記録を保持する。
     * `--no-commit` が未指定なら `CommitAll` でコミットする（メッセージ: `docs(spec): address spec review`、対象仕様書が 1 件のみなら `docs(spec): address review for <spec-stem>`）。
   * 作業ツリーに変更がない場合（指摘ゼロで初回 `pass` 等）はコミットをスキップして正常完了（`commit: ""`・Exit 0）とする。

### 3.4 データ型・JSON / NDJSON 出力・終了コード

* **`model.SpecReviewPlan`**（`--dry-run --json`）:
  * `root`, `agent`, `reviewer`, `review_fix`, `review_retries`, `no_commit`, `notify`, `timeout`, `phases` (`[]string`), `specs` (`[]string`), `design_docs` (`[]string`)
* **`model.SpecReviewRecord`**（`--json` および `review.json`）:
  * `version` (`1`), `review_id`, `review_dir`, `started_at`, `updated_at`, `status` (`running` / `completed` / `failed` / `blocked`), `agent`, `reviewer`, `review_fix`, `review_retries`, `no_commit`, `notify`, `phases`, `specs`, `design_docs`, `changed_files`, `review_report`, `review_verdict`, `review_attempts`, `commit`, `error`, `failure_kind`, `denied_commands`, `limit_agent`, `limit_until`, `limit_message`
* **`model.SpecReviewEvent`**（`--stream-json` NDJSON）:
  * `schema_version` (`1`), `type` (`spec_review_plan` / `spec_review_started` / `step_started` / `log` / `heartbeat` / `step_completed` / `secret_scan_failed` / `commit` / `spec_review_completed` / `spec_review_failed`), `timestamp`, `review_id`, `step`, `agent`, `attempt`, `status`, `text`, `path`, `commit`, `elapsed_ms`, `error`, `failure_kind`, `denied_commands`, `plan`, `record`
* **終了コード**:
  * `0`: 正常完了（`--dry-run` 含む）
  * `1`: 引数・設定・対象未存在・パス不正・dirty 作業ツリー・破損台帳などの実行エラー
  * `2`: レビュー不合格・`BLOCKED_REPORT.md` 存在・機密スキャン検出・利用上限到達・ヘッドレス自動拒否などの停止系エラー

### 3.5 セキュリティ制約

* すべてのファイル読み書き・パス指定（`--spec`・`--phase`・自動抽出した `docs/specs/*.md`・`.reifu/spec-reviews/`）に対して `fsx.ValidateWithinRoot` を適用し、パストラバーサル（`..`・絶対パス）およびプロジェクト外シンボリックリンク脱出を拒否する。
* 既定の読み取り専用レビューでは `ResolveReviewer(cfg, name, true)` を使用し、レビューワーへ書き込み権限を渡さない。
* `agy` 利用時は既存の `CompileAgySettings` で `.reifu/spec-reviews/<review-id>/agy-settings.json` を生成して `--settings` に渡し、グローバル設定を汚さない。
* `--json` / `--stream-json` 時は `stdout` に JSON / NDJSON 以外を一切混入させない。
* 機密スキャン失敗時のイベント・エラー出力に秘密情報の実値を含めない。

---

## 4. 受け入れ基準チェックリスト

### 4.1 コアモデル・対象解決・レビュー実行エンジン（`internal/model`, `internal/runner`）
- [x] `internal/model/spec_review_state.go` に `SpecReviewPlan`・`SpecReviewRecord`・`SpecReviewEvent` が定義されている
- [x] 未完了フェーズ（`decidePhases` の `pending`）が自動抽出され、本文から参照されている実在 `docs/specs/*.md`（`README.md` 除外）と `docs/design/*.md` が重複なく昇順で解決される（テスト）
- [x] `--phase` / `--spec` 指定時の絞り込み、完了済みフェーズ明示指定、未存在・パストラバーサル・外部シンボリックリンク拒否がテストで検証されている
- [x] 未完了フェーズ 0 件かつ `--spec` 未指定時に Exit 1 相当のエラーを返す（テスト）
- [x] 既定の読み取り専用レビュー → 不合格時の `--agent` 差し戻し修正 → 再レビュー `pass` → 機密スキャン → 自動コミットの一連フローがテストで検証されている
- [x] 初回 `pass`（差分なし）でコミットせず正常完了すること、`--review-retries` 超過で `ReviewFailedError`（Exit 2）、`--fix` 直接修正、`--no-commit`、`--dry-run` がテストで検証されている
- [x] `prompts/spec_review.md`（未存在時フォールバック含む）と `docs/lessons/spec_review.md` の注入、`BLOCKED_REPORT.md` 検出、dirty 作業ツリー拒否・`--allow-dirty`、機密スキャン検出（秘密値非露出）がテストで検証されている
- [x] すべてのテストが実時間待機なしで高速に完了する

### 4.2 CLI・ドキュメント・E2E テスト（`internal/app`, `cmd/reifu`, `docs/`, `README.md`, `HOWTO.md`）
- [x] `reifu spec review [dir]` が `internal/app/spec_cmd.go`・`internal/app/app.go` に実装され、`reifu help` / `reifu help spec` / `reifu help spec review` で案内される
- [x] `--dry-run`・`--json`・`--stream-json`・`--phase`・`--spec`・`--agent`・`--reviewer`・`--fix`・`--review-retries`・`--no-commit`・`--allow-dirty`・`--timeout`・`--notify`・`--cancel-on-stdin-eof` が動作し、`--json` と `--stream-json` の併用・ホームディレクトリ実行が拒否される（E2E テスト）
- [x] `cmd/reifu/spec_review_test.go` で、初回開発（全フェーズ未完了）および機能追加後（一部フェーズのみ未完了）の双方に対する `reifu spec review` の E2E 動作、`stdout` 純粋 JSON / NDJSON 出力、エラー時終了コードが検証されている
- [x] `docs/design/01〜03`、`README.md`、`HOWTO.md`、`prompts/README.md`、`internal/template/embedded/prompts/README.md.tmpl` が最新仕様と一致している
- [x] `gofmt -s -w .`、`go vet ./...`、`go test ./...`、`CGO_ENABLED=0 go build ./cmd/reifu`、`reifu scan` がすべて通過する
