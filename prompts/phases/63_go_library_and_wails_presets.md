# Phase 63: `go-library` と `go-wails` プリセットの追加

* **レビュー**: full（固定）
* **テスト**: medium

## 1. 参照ドキュメント

* `docs/specs/051_library_and_gui_presets.md` の §2・§3.1〜3.3・§3.6・§3.7・§5（`rust-*` の節は Phase 64）
* 起点: `internal/template/embedded/presets/go-cli.jsonc`・`ts-electron.jsonc`（`agents.overrides` の形）、`internal/template/embedded/agents/ts-electron/codex.md.tmpl`
* テスト: `internal/template/engine_test.go`、`internal/app/hook_cmd_test.go`、`cmd/reifu/` の `sandbox_test.go`・`main_test.go`・`preset_apply_test.go`・`agent_overrides_test.go`

## 2. 実装タスク

1. `go-library.jsonc` と `go-wails.jsonc` を §3.2・§3.3 の表どおりに作る。`setup_note` には各節の項目をすべて入れる。`go-wails` には §3.1 の雛形の入れ方も書き、仕様書の節番号は出さない。
2. `agents/go-wails/codex.md.tmpl` を §3.6 のとおりに作る。Wails が起動しないことは未確認なので、確認済みとは書かない。rules で止まらない形も含めて GUI を起動しないと書く。
3. `CORE.md.tmpl`: 「分け方」の `go-cli` の分岐を 2 つにも使い（`eq .Preset "go-cli" "go-library" "go-wails"`）、`### Go ライブラリの決まり`・`### Wails の決まり` の小節を足す。`go-library` の小節には、§3.2 の 3 層の読み替えと優先の文を必ず入れる。`go-wails` の「分け方」には、フロントエンドのテストは Small だけという 1 文を足す。小節は短くし、初期セットアップは `workflow.setup_note` を指す。Wails の小節には、Setup の直後のバインディング生成とコミット、`gofmt -w .` を使わないこと、OS の開発用パッケージの不足はコードを変えずに報告することを入れる。「分け方」以外で `gofmt` を決め打ちしている文があれば `go-wails` では出さない。
4. `neon-specialist.md.tmpl`・`subagent_rules.md.tmpl`・`03_architecture.md.tmpl`・`phase0.md.tmpl` に 2 つを足す。`go-library` では、`neon-specialist`・`03`（`features/` の記入例を含む）・`phase0` の 3 層を求める文を §3.2 のとおり分岐させる。ほかのプリセットの描画は変えない。
5. `04_architecture_rules.md.tmpl` の §3 A と §5 A に、ライブラリの読み替え・検査と Wails の配置を足す。
6. `internal/app/run_cmd.go` のネットワーク注意の対象に 2 つを足す。`hook_cmd.go` は変えない。

## 3. テストと完了条件

* T1（`TestPresetsLoadAndRenderBuiltins`。件数は 9。`codex.md` を描く場合の `--no-docs` のファイル数も直す）・T2（`TestPresetTestSizes` ほか）・T5（`TestRenderNeonSpecialistSubagent`・`TestPhase0PresetRecommendationTemplate`）に 2 つを足す。
* T3（`TestGUIPresetVerifyOrder`）と T4（`TestLibraryAndGUIPresetRules`）を、Phase 64 で行を足せる表駆動で作る。T4 では `strict_allow_commands` のワイルドカードの禁止、初回のバインディング生成の記述、`go-wails` のコマンドに `gofmt` がないこと、雛形の入れ方、`go-library` の 3 層の読み替え（`CORE.md`・`03`・`04`・`phase0.md`。`go-cli` と対照）も見る（仕様書 §5.2）。T5 では `go-library` の `neon-specialist` に「3 層依存違反」がないことを見る。
* T9 で、`go-wails` の拒否（`wails3 dev`・`wails3 task dev`・`wails3 task run`・OS ごとの `run`・`go run`）がすべて Codex の rules に出て、`wails3 build` と `wails3 package` の拒否がないことを確かめる。
* T6（`TestSkipNodeScriptWithPrefix`）。
* T7（`TestLibraryAndGUIPresetCLI`）・T8（`TestPresetApplyLibraryAndGUI`）・T9（`TestGUIPresetCodexOverrides`）を表駆動で作り、T10（`TestRunNetworkNotice`）に 2 つを足す。
* T8 には、`go-cli` → `go-library` のあとの `CORE.md` の読み替えと、`ts-electron` → `go-wails` で既存の `agents.overrides.codex`・`docs/agents/codex.md` が残るケース（`go-cli` → `go-wails` と対照）を入れる。`preset_apply.go` は変えない。
* 漏れ検査: `go-library` は `npm`・`package.json`・`TypeScript`・`go run`・`wails`・`cargo `・`gradlew`、`go-wails` は `cargo `・`Cargo.toml`・`Electron`・`gradlew`・`pyproject.toml` が出ないこと。`go-cli` の検査に `wails3` を足す。既存の語は外さない。
* 実装中は `go test ./internal/template/ ./internal/app/` と、`./cmd/reifu/` の対象のテストを `-run` で絞って回す。仕上げに `reifu hook verify` を 1 回通す。
* 仕様書 §4 のチェックは、4 つすべてに関わる項目が多いので Phase 64 で付ける。このフェーズで付けるのは A7・A11 だけにする。
* コミットはしない。`prompts/phases/completed.json` と、このリポジトリの `.reifu.jsonc` は変えない。

## 4. 完了時の出力

変更ファイル、T 番号とテストの対応、検証結果、Phase 64 への引き継ぎ（表駆動テストに行を足す場所）。
