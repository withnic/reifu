# Phase 16: 信頼していないプロジェクトでも Codex のネットワークの設定を効かせ、信頼していないことを知らせる（`docs/specs/013_codex_trust.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/013_codex_trust.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/011_network_default.md`・`012_update_check.md`（`reifu help` とプリセットの並びを合わせる）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/runner/agents.go`（`ResolveAgent`）・`runner.go`（ランの開始・`run_started`）、`internal/compiler/codex.go`・`codex_rules.go`、`internal/app/app.go`（コマンドの登録と help）・`status_cmd.go`・`run_cmd.go`、`internal/fsx`（`WriteFileAtomic`）、`internal/template/embedded/presets/*.jsonc`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. 組み込みの `codex` のコマンドに `-c` を足す（仕様 §3.1）。
2. Codex の信頼を確かめる処理を作る（仕様 §3.2）。設定の場所とファイルの読み書きは差し替えられるようにする。
3. `reifu run` の最初の注意・`run_started` の `codex_trust`・`status` の `codex.trust`（仕様 §3.3）。
4. `reifu codex trust` を足す（仕様 §3.4）。
5. すべてのプリセットの `deny_commands` に `reifu codex trust*` を足す（仕様 §3.5）。
6. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`（ランナーの表・コマンド・コンパニオン API・イベント）・`03` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（値をコマンドで渡す理由、rules は渡せないので知らせる理由、利用者の設定は頼まれたときだけ書く理由）。
7. `docs/specs/013_codex_trust.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* 本物の `~/.codex/config.toml` を読み書きしない。テストでは `CODEX_HOME` を一時ディレクトリにする。結合テストで偽のエージェントを使うときも、子のプロセスに一時ディレクトリの `CODEX_HOME` を渡す。
* 組み込みの `codex` のコマンドを固定で比べている既存のテストは、仕様に合わせて期待を直す。アサーションを消したり緩めたりしない。
* ランの結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `reifu codex trust --json` の形と終了コード、`status --json` の `codex.trust`、`run_started` の `codex_trust`
