# Phase 19: エージェントの利用の上限を見分けて、復帰するまで使わせない（`docs/specs/016_agent_limits.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/016_agent_limits.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/runner/steps.go`（`agent`）・`runner.go`（`Run`・`fail`・`summary`）、`internal/model/run_state.go`、`internal/app/run_cmd.go`・`status_cmd.go`・`update_notice.go`（ユーザーのキャッシュのフォルダー）、`internal/template/embedded/presets/*.jsonc`

## 2. 今回の実装タスク

1. 仕様 §5 を先に確かめ、結果を `docs/design/03` の ADR に日付付きで書く。確かめられないものは仕様の代わりの形にする。
2. 上限の見分け方（仕様 §3.1）と利用者ごとの記録（§3.3）。
3. ランの記録（§3.2）と、上限中のエージェントでランを始めないこと（§3.5）。
4. `reifu limits`・`reifu limits clear`・`status --json` の `agent_limits`（§3.4）と、全プリセットの `deny_commands`。
5. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`・`03` を更新する。
6. `docs/specs/016_agent_limits.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。メッセージは §1 の実際のログの行を使う。
* テストは利用者の `agent-limits.json` を読み書きしない（一時フォルダーを使う）。
* 既存のテストの期待を直すときは、アサーションを消したり緩めたりしない。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 仕様 §5 の確認の結果
* 各検証コマンドの結果
