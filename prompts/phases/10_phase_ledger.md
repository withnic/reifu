# Phase 10: フェーズの台帳と `reifu phase`（`docs/specs/007_phase_ledger.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/007_phase_ledger.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/006_completed_phases_from_history.md`・`005_run_skip_completed.md`（完了済みの判定の元の仕様）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/app/app.go`（サブコマンドの登録・`help`）、`internal/app/run_cmd.go`、`internal/runner/runner.go`（`carryCompleted`）、`internal/runner/logs.go`（006 で足した履歴の判定）、`internal/runner/status.go`（`InspectStatus`）、`internal/runner/steps.go`（実装・レビューのステップとコミット）、`internal/runner/git.go`（`runtimePaths`・`CommitAll`）、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `internal/model` か `internal/runner` に、台帳の型・読み込みと検査・書き出し（仕様 §3.1）を足す。
2. 完了済みの判定（006 で足したもの）に台帳を加える（仕様 §3.2）。`run --skip-completed` と `status --json` の両方がこれを使う。
3. ランのときに、フェーズの完了で台帳を書き、そのフェーズの最後のコミットに含める（仕様 §3.3）。台帳がなければ、先にランの記録から取り込む（仕様 §3.5）。
4. `internal/app` に `phase` サブコマンド（`list` / `mark` / `unmark`）を足す（仕様 §3.4）。`mark` / `unmark` のコミットは台帳のファイルだけを対象にする。`reifu help` に載せる。
5. `docs/design/02`・`03`、`README.md`・`HOWTO.md` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（台帳を git に入れる理由、コミットの SHA を書かない理由、台帳の書き込みをフェーズの最後のコミットに含める理由）。
6. `docs/specs/007_phase_ledger.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
  * ランの記録と台帳は、一時ディレクトリに直接書いて作ってよい。
  * ランの結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない（既存のテストと同じ方法）。コミットの中身（含まれるファイル）は `git show --name-only` などで確かめる。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* テストのアサーションの緩和・削除・スキップで通したことにしない。
* 一時ファイル・デバッグ出力を残さない。
* このフェーズの実装中に、リポジトリの `prompts/phases/completed.json` を手で作らない（ランナーが書く）。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: 台帳のパスと形式、`reifu phase list --json` / `mark` / `unmark` の使い方、`pending_phases` の決め方が変わったこと（JSON の形は同じ）
