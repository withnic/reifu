# Phase 64: `rust-tauri` と `rust-rune` プリセットの追加

* **レビュー**: full（固定）
* **テスト**: medium

## 1. 参照ドキュメント

* `docs/specs/051_library_and_gui_presets.md` の §2・§3.1・§3.4〜3.7・§4・§5
* 起点: `internal/template/embedded/presets/rust-cli.jsonc`、Phase 63 で足した `go-wails.jsonc`・`agents/go-wails/codex.md.tmpl` と表駆動テスト

## 2. 実装タスク

1. `rust-tauri.jsonc` と `rust-rune.jsonc` を §3.4・§3.5 の表どおりに作る。`setup_note` には各節の項目をすべて入れる。§3.1 の雛形の入れ方も書き、仕様書の節番号は出さない。Rune の rev の具体値は書かない。
2. `agents/rust-tauri/codex.md.tmpl` と `agents/rust-rune/codex.md.tmpl` を作る。`rust-rune` では `cargo run` を拒否せず、引数なしで起動しないことと、画面は `--snap` で確かめることを書く。
3. `CORE.md.tmpl`: 「分け方」の `rust-cli` の分岐を 2 つにも使う。「ビルドの重い結合テスト」の例は `--workspace` のコマンドに合うように書き分ける（`rust-cli` の文は変えない）。`### Tauri の決まり`・`### Rune の決まり` の小節を足す。Tauri の小節には、OS の開発用パッケージの不足はコードを変えずに報告することを入れる。
4. `neon-specialist.md.tmpl`・`subagent_rules.md.tmpl`・`03_architecture.md.tmpl`・`phase0.md.tmpl` に 2 つを足す。
5. `04_architecture_rules.md.tmpl` の §3 B と §5 B に、Tauri の workspace 構成と Rune の配置、Core のクレートが `tauri` / `rune` に依存しないことの検査を足す。
6. `internal/app/run_cmd.go` のネットワーク注意の対象に 2 つを足す。

## 3. テストと完了条件

* T1（件数は 11）・T2・T3・T4・T5・T7・T8・T9・T10 に 2 つを足す（テスト名は仕様書 §5.1）。
* T4 で、`cargo publish*` が `rust-tauri`・`rust-rune` だけにあり `rust-cli` にはないこと、`rust-tauri` の鍵ファイルが `deny_paths` と `gitignore` にあること、`rust-rune` が `cargo add rune` を使わないよう書いていること、`rust-tauri` の `strict_allow_commands` に `npm run *` と `cargo run *` がないこと、`setup_note` に `devUrl`・`beforeDevCommand`・OS の前提条件があること、2 つの `setup_note` に雛形の入れ方があることを確かめる。
* T9 で、`rust-tauri` の拒否（`npm run tauri dev`・`npm run tauri -- dev`・`npx tauri dev`・`cargo tauri dev`・`cargo run`）がすべて Codex の rules に出ること、`rust-rune` の Codex の rules に `rune dev` の拒否があり、`cargo run` の拒否がないことを確かめる。
* 漏れ検査: `rust-tauri` は `go mod`・`go.mod`・`gofmt`・`Electron`・`gradlew`・`wails`、`rust-rune` は `npm`・`package.json`・`TypeScript`・`go mod`・`go.mod`・`gofmt`・`gradlew`・`tauri` が出ないこと。`rust-cli` の検査に `tauri` と `anomalyco` を足す。既存の語は外さない。
* 実装中は `go test ./internal/template/` と、`./cmd/reifu/` の対象のテストを `-run` で絞って回す。仕上げに `reifu hook verify` を 1 回通す。
* 仕様書 §4 の A1〜A6・A8〜A10・A12 を確かめてチェックを付ける。
* コミットはしない。`prompts/phases/completed.json` と、このリポジトリの `.reifu.jsonc` は変えない。

## 4. 完了時の出力

変更ファイル、T 番号とテストの対応、検証結果、Phase 65 への引き継ぎ（文書に書く既定値）。
