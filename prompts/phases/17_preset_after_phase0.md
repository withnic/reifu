# Phase 17: minimal で始めて、Phase 0 で決めたプリセットにあとから切り替える（`docs/specs/014_preset_after_phase0.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/014_preset_after_phase0.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/011_network_default.md`（`reifu sandbox network` の書き換えと sync の扱い）・`013_codex_trust.md`（プリセットの deny の並び）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/app/preset_cmd.go`・`init_cmd.go`・`sandbox_cmd.go`・`status_cmd.go`・`app.go`（help）、`internal/template/engine.go`、`internal/template/embedded/common/*.tmpl`・`prompts/*.tmpl`・`presets/*.jsonc`、`internal/syncer`、`internal/fsx`（`WriteFileAtomic`）、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `reifu preset apply` を足す（仕様 §3.1）。
2. `minimal` の Phase 0 のプロンプトに、プリセットを勧めて記録する指示を足す（仕様 §3.2）。
3. `status` の `recommended_preset`（仕様 §3.3）。
4. すべてのプリセットの `deny_commands` に `reifu preset apply*` を足し、共通の `.gitignore` に `.reifu.jsonc.bak` を足す（仕様 §3.1・§3.4）。
5. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`（コマンド・コンパニオン API）・`03` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（Phase 0 で決めて利用者が切り替える理由、エージェントに切り替えさせない理由、`AGENTS.md` は節だけを置き換える理由）。
6. `docs/specs/014_preset_after_phase0.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* 結合テストは一時ディレクトリに `reifu new --preset minimal` で作ったプロジェクトで行う。
* 既存のテストの期待を直すときは、アサーションを消したり緩めたりしない。
* 検証のときに `GOCACHE` を空の一時ディレクトリにしない（ビルドのやり直しで時間切れになる）。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `reifu preset apply --json` の形と終了コード、`status --json` の `recommended_preset`
