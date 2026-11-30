# Phase 24: ほかの AI から agy を動かさせない（`docs/specs/021_agy_guard.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/021_agy_guard.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/model/overrides.go`（`ForAgent`）・`internal/compiler/`（各エージェントの deny の書き方）・`internal/template/embedded/common/AGENTS.md.tmpl`

## 2. 今回の実装タスク

1. `ForAgent` で agy 以外に deny を足す（仕様 §3）。
2. `AGENTS.md` のひな形に決まりを足す。
3. `README.md`・`HOWTO.md`・`docs/design/` を更新し、ADR を足す。
4. `docs/specs/021_agy_guard.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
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
