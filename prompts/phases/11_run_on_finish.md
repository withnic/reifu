# Phase 11: ランが終わったら決めたコマンドを実行する（`docs/specs/008_run_on_finish.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/008_run_on_finish.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/003_run_notify.md`（ランの終わりの通知。実行するときの区別の参考）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/app/run_cmd.go`（フラグ・`--notify`）、`internal/runner/runner.go`（ランの終わり・終端イベント・状態の保存）、`internal/runner/agents.go`（実行ファイルの解決・`.cmd` の扱い・子プロセスの環境）、`internal/sysenv`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `internal/app/run_cmd.go` に `--on-finish` を足し、`REIFU_ON_FINISH` と合わせて指定を決める（仕様 §3.1）。引数の分け方と実行ファイルの検査は、ランを始める前に行う。
2. `internal/runner` に、ランの終わりにコマンドを 1 回実行する処理を足す（仕様 §3.2〜§3.4）。上限時間はテストで短くできるようにする（`runner.Options` などで差し替え）。
3. エージェントの子プロセスの環境から `REIFU_ON_FINISH` を外す（仕様 §3.5）。
4. `docs/design/02`・`03`、`README.md`・`HOWTO.md`、`reifu help` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（`.reifu.jsonc` に書けない理由、終端イベントのあとに実行する理由）。
5. `docs/specs/008_run_on_finish.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
  * 「実行されたコマンド」は、受け取った環境変数と標準入力をファイルに書く小さなテスト用のプログラム（既存の偽のエージェントと同じ作り方）で確かめる。
  * 本物の AI エージェント・ネットワーク・OS の通知を使わない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない（既存のテストと同じ方法）。
* テストで実際の `REIFU_ON_FINISH` を変えない（環境はテストの中で組み立てて渡す）。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* テストのアサーションの緩和・削除・スキップで通したことにしない。
* 一時ファイル・デバッグ出力を残さない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `--on-finish` の使い方、渡す JSON の形、終端イベントとの順序
