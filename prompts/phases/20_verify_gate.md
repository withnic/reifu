# Phase 20: コミットの前に reifu がサンドボックスの外でゲートを動かし、ステップの制限時間をプリセットごとに決める（`docs/specs/017_verify_gate.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/017_verify_gate.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（ADR-015・ADR-016）
* 既存コード: `internal/runner/steps.go`（`runPhase`・`agent`）・`runner.go`（`Run`・`fail`）・`limits.go`、`internal/model/config.go`・`run_state.go`、`internal/limits/store.go`（利用者ごとの記録の書き方）、`internal/app/run_cmd.go`・`status_cmd.go`・`init_cmd.go`・`preset_apply.go`、`internal/compiler/claude.go`（`OSDenyRules`）、`internal/template/embedded/presets/*.jsonc`・`prompts/phase0.md.tmpl`・`prompts/add_feature.md.tmpl`・`agents/ts-electron/codex.md.tmpl`

## 2. 今回の実装タスク

1. 設定（仕様 §3.1・§3.7）と検証。
2. ゲートの実行と直し（§3.2・§3.3）。コミットの手順の先頭で動かし、`--resume` でも動かす。
3. 承認の記録・`reifu gate [approve]`・ランの前の確認・プリセットで入ったゲートの承認・deny（§3.4）。
4. 記録とイベント（§3.5）、時間切れの記録（§3.7）。
5. プリセットの `step_timeout`・ts-electron のゲートと文（§3.6）、Phase 0・add_feature のフェーズの分け方（§3.8）。
6. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`・`03`（ADR-017）を更新する。
7. `docs/specs/017_verify_gate.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。ゲートのコマンドにはテストのバイナリを使い、本物の npm・Electron に頼らない。
* テストは利用者の `gate-approvals.json`・`agent-limits.json` を読み書きしない（一時フォルダーを使う）。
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
