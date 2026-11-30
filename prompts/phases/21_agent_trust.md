# Phase 21: Codex 以外のエージェントでも、プロジェクトの信頼を確かめて登録する（`docs/specs/018_agent_trust.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/018_agent_trust.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/013_codex_trust.md`（Codex の信頼）と `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/codextrust/trust.go`（書き込み・バックアップ・ロック）、`internal/app/codex_cmd.go`・`status_cmd.go`・`run_cmd.go`・`app.go`、`internal/runner/runner.go`（`checkCodexTrust`）、`internal/model/state.go`・`run_state.go`、`internal/template/embedded/presets/*.jsonc`、`cmd/reifu/codex_trust_test.go`

## 2. 今回の実装タスク

1. `internal/agenttrust`: Claude・Gemini・Antigravity の判定と登録、Codex は `internal/codextrust` を呼ぶ（仕様 §3.1・§3.2）。
2. `reifu trust [dir] [--agent …] [--json] [--dry-run]` と `reifu help trust`（§3.2）。
3. `status --json` の `trust`、`run_started` / `run_plan` の `trust` と診断（§3.3）。
4. すべてのプリセットの `deny_commands` に `reifu trust*`（§3.4）。
5. `README.md`・`HOWTO.md`・`docs/design/02`・`03`（ADR-018）を更新する。
6. `docs/specs/018_agent_trust.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* テストは利用者の `~/.claude.json`・`~/.gemini/`・`~/.codex/` を読み書きしない（一時フォルダーを home にする）。
* 既存のテストの期待を直すときは、アサーションを消したり緩めたりしない。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
