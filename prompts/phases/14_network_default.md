# Phase 14: エージェントのネットワークを既定で許し、あとから切り替えられるようにする（`docs/specs/011_network_default.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/011_network_default.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/004_companion_api.md`（`--json` の形）、`010_secret_scan.md`（前のフェーズ。`reifu help` とイベントの並びを合わせる）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/template/embedded/presets/*.jsonc`、`internal/compiler/codex.go`、`internal/app/sync_cmd.go`・`status_cmd.go`・`run_cmd.go`・`app.go`（コマンドの登録と help）、`internal/fsx`（`WriteFileAtomic`）、`internal/model/`（イベント）、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. すべてのプリセットの `sandbox.network_access` を `true` にする（仕様 §3.1）。
2. `reifu sandbox network [on|off]` を足す（仕様 §3.2）。`.reifu.jsonc` のコメントとほかのキーを残して値だけを書き換え、そのあと sync と同じ反映をする。
3. `reifu status --json` に `sandbox` を足す（仕様 §3.3）。
4. `reifu run` の最初の注意と、`run_started` の `network_access` を足す（仕様 §3.4）。
5. `README.md`・`HOWTO.md`・`docs/design/02`（`.reifu.jsonc` の例・コマンド・コンパニオン API・イベント）・`03` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（既定を許す側にした理由と、守りを `deny_commands` と `workspace-write` に任せること、既存のプロジェクトを自動で書き換えない理由）。
6. `docs/specs/011_network_default.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* `.reifu.jsonc` の書き換えは、コメント・空行・ほかのキー・キーがない・`sandbox` がないの各場合を一時ディレクトリで確かめる。
* プリセットが `false` であることを前提にした既存のテストは、仕様に合わせて期待を直す。アサーションを消したり緩めたりしない。
* ランの結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `reifu sandbox network on --json` の形と終了コード、`status --json` の `sandbox`、`run_started` の `network_access`
