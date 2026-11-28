# Phase 9: 完了済みのフェーズを前のランまでさかのぼって判断する（`docs/specs/006_completed_phases_from_history.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/006_completed_phases_from_history.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/005_run_skip_completed.md`（`--skip-completed` と `pending_phases` の元の仕様）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/runner/runner.go`（`carryCompleted`・`completedPhases`）、`internal/runner/status.go`（`InspectStatus`）、`internal/runner/logs.go`（`loadState`・`ListRuns`・`LoadRun`）、`internal/model/run_state.go`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `internal/runner`: ランの記録を集めて、フェーズごとに完了済みの記録を決める処理を 1 つ作る（仕様 §3.1）。
   * 壊れた `run.json` で止まらないこと。`ListRuns` は壊れた記録があるとエラーを返すので、そのまま使わない。`ListRuns` 自体の動きは変えない。
   * 警告を出すかどうかは、呼び出し側で選べるようにする。
2. `carryCompleted`（`run --skip-completed`）と `InspectStatus`（`runner.pending_phases`）の両方を、1 の処理を使うように変える（仕様 §3.2・§3.3）。
3. `docs/design/02`・`03`、`README.md`・`HOWTO.md` から「最新のチェックポイントだけを見る」制約の記述を消し、仕様 §3.1 の規則を書く。`docs/design/03` の ADR に、日付付きで判断を足す。
4. `docs/specs/006_completed_phases_from_history.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
  * 複数のランの記録は、一時ディレクトリに `.reifu/runs/<run_id>/run.json` とチェックポイントを書いて作ってよい。
  * `run --skip-completed` の結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない（既存のテストと同じ方法）。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* テストのアサーションの緩和・削除・スキップで通したことにしない。
* 一時ファイル・デバッグ出力を残さない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `pending_phases` の決め方が変わったこと（JSON の形は同じ）
