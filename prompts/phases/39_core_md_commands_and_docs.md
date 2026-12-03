# Phase 39: `link`・ランナーの CORE.md 対応とドキュメント（`docs/specs/032_core_md_layout.md` Part 2/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復・実時間待機テスト禁止）
* `docs/specs/032_core_md_layout.md`（本フェーズ担当: §2.8・§2.9 のランナー部分・§2.3 の `HOWTO.md` への記述、受け入れ基準 §4.3）
* `docs/design/03_architecture.md` の ADR-027
* Phase 38 で実装済みの `internal/template/embedded/common/CORE.md.tmpl` ほか入口のファイルのテンプレート、`preset apply` / `subagent init` の CORE.md 対応
* 既存コード:
  * `internal/app/link_cmd.go`・`internal/app/app.go`（ヘルプ）
  * `internal/runner/verdict.go`・`lessons.go`・`gate.go`・`instructions.go`
  * `cmd/reifu/main_test.go`（`reifu link` / `reifu help`）・`internal/runner/` の該当テスト
  * `README.md`・`HOWTO.md`

## 2. 今回の実装タスク

1. **`reifu link`（§2.8）**: `links.targets` が空なら `AGENTS.md` がなくてもエラーにせずスキルのリンクだけを再構築する。`reifu help` の `link`・`subagent` の説明を直す。
2. **ランナー（§2.9）**: `verdict.go` のレビュー指示を「`CORE.md`（ない場合は `AGENTS.md`）のテスト方針」、`lessons.go` の抽出指示を「`CORE.md`・`AGENTS.md` 等の単なる言い換え」に直し、`gate.go`・`instructions.go` のコメントを直す。
3. **ドキュメント**: `README.md`・`HOWTO.md` のディレクトリ構成・SSOT の説明・`reifu link`・`subagent init`・`preset apply`・`.reifu.jsonc` の例（`links`・`gemini_context_file`）・エージェントごとの追加（`docs/agents/`）の説明を CORE.md 構成に直し、`HOWTO.md` に既存プロジェクトの手動移行手順（§2.8 の 5 手順）と、`hooks.verify_command` を変えたら入口のファイルの検証の指示も直すこと（§2.3）を書く。例示値に実ユーザー名・個人情報を使わない。`docs/design/01〜03` に実装との細部のズレがあれば最終調整する。

## 3. テスト要件

* `link` の項目（`links.targets: ["CORE.md"]` の拒否・CORE.md 構成の `--check`・`links.targets: []` で `AGENTS.md` なしの再構築・`links.targets` ありで `AGENTS.md` なしのエラー）。
* ランナーの指示文の項目（`internal/runner/` の既存テストの期待値を新しい文面に合わせ、`CORE.md` の語が入ることを確かめる）。
* `reifu help` の出力。
* 古い構成の挙動を確かめる既存テストは消さずに残す。すべて `t.TempDir()` で完結し、実時間を待たないこと。

## 4. 完了条件

* まず `go test ./internal/app/ ./internal/runner/ ./cmd/reifu/` を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けない。並行処理は変えないので `-race` は不要。同じ全体テストを二重実行しない）。
* `docs/specs/032_core_md_layout.md` の §4.3 の完了項目を `- [x]` にし、§4（§5 の手動確認を除く）全体が完了していることを確かめる。
* 失敗時は `CORE.md` の 3 段階エスカレーション修復（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc`・`CORE.md`・入口のファイルは書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
