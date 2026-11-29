# Phase 18: 共通の決まりに、エージェントごとの追加の命令と制限を足す（`docs/specs/015_agent_overrides.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/015_agent_overrides.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/013_codex_trust.md`（Codex のプロジェクト設定は信頼が要る）・`014_preset_after_phase0.md`（`preset apply` の書き換え）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/model/config.go`（設定のモデルと検査）、`internal/compiler/*.go`、`internal/syncer`、`internal/runner/agents.go`（Codex の `-s`・`-c`）、`internal/app/status_cmd.go`・`sandbox_cmd.go`・`preset_apply.go`・`init_cmd.go`、`internal/template/embedded/presets/ts-electron.jsonc`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. 仕様 §5 を先に確かめる。手元に入っているエージェントの CLI で、小さな一時ディレクトリを使って確かめ、結果と選んだ書き出し先を `docs/design/03` の ADR に日付付きで書く。確かめられないものは §5 の代わりの形にする。
2. `agents.overrides` のモデル・検査・エージェントごとの値の組み立て（仕様 §3.2）。
3. `docs/agents/<agent>.md` の書き出しとドリフトの判定（仕様 §3.1）。
4. `ts-electron` プリセット（仕様 §3.3）。
5. `status --json` の `overrides`・`agent_instructions`（仕様 §3.2・§3.4）。
6. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`（設定・コンパニオン API）・`03` を更新する。
7. `docs/specs/015_agent_overrides.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。エージェントの CLI を呼ぶテストは足さない（§5 の確認は手で行う）。
* 結合テストは一時ディレクトリに `reifu new --preset ts-electron` で作ったプロジェクトで行う。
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
* 仕様 §5 の確認の結果
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `status --json` の `overrides` と `agent_instructions`
