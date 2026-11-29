# Phase 12: `--skip-completed` のランは実行したフェーズだけを記録する（`docs/specs/009_run_records_executed_only.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/009_run_records_executed_only.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/005_run_skip_completed.md`・`006_completed_phases_from_history.md`・`007_phase_ledger.md`・`008_run_on_finish.md`（変える元の仕様）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/runner/runner.go`（`carryCompleted`・`--phase` / `--from` の選び方・イベントの件数）、`internal/runner/ledger.go`（`decidePhases`・`ledgerForWrite`・`ListPhases`）、`internal/runner/on_finish.go`、`internal/runner/logs.go`、`internal/app/phase_cmd.go`・`logs_cmd.go`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `--skip-completed` のランで、未完了のフェーズだけをランの記録に入れ、`carryCompleted` をなくす（仕様 §3.1）。
2. 件数がそのランの記録にあるフェーズで数えられることを確かめ、必要なところを直す（仕様 §3.2）。
3. `reifu phase list` の表と `--json` にコミットを足す（仕様 §3.4）。
4. `docs/design/02`・`03`、`README.md`・`HOWTO.md`、`reifu help`、`docs/specs/008_run_on_finish.md` の §3.3 を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（書き写しをやめた理由、プロジェクト全体は `phase list` で見ること、既存の記録を自動で直さない理由（1.0 より前））。
5. `docs/specs/009_run_records_executed_only.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。ランの記録と台帳は一時ディレクトリに直接書いて作ってよい。
* 書き写しを前提にした既存のテストは、仕様 §3.1・§3.2 の動きを確かめる形に直す。アサーションを消したり緩めたりしない。
* ランの結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない（既存のテストと同じ方法）。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `--skip-completed` のランの記録と件数（`phase_index` / `phase_total`・`--json`・`latest_run`・`--on-finish`）が実行したフェーズだけになったこと、プロジェクト全体は `phase list --json` で見ること（コミットを足した）
