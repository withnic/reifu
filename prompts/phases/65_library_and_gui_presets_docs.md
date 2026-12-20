# Phase 65: 新しいプリセット 4 種の文書

* **レビュー**: light
* **テスト**: small

## 1. 参照ドキュメント

* `docs/specs/051_library_and_gui_presets.md` の §3・§4・§5.4
* `internal/template/embedded/presets/` の新しい 4 ファイル（既定値の正）
* `README.md`・`HOWTO.md` は、`kotlin-android`・`ts-electron`・`go-cli` を検索して該当箇所だけを読む

## 2. 実装タスク

1. `README.md`: クイックスタートのプリセット一覧に 4 つを足す。「`ts-electron` では、Codex に Electron を起動させない設定が最初から入ります」の説明にも、`go-wails`・`rust-tauri`・`rust-rune` を足す。
2. `HOWTO.md` の一覧と既定値:
   * `--preset` の説明、Phase 0 で勧める一覧、`reifu hook verify` の対象、`test_sizes` のプリセットの一覧
   * `step_timeout` の既定（`go-library` は 30 分、ほかの 3 つは 60 分）と、Rust の 2 つの `gate_timeout`（30 分）
   * `cache_dirs` の既定を持つプリセット（`go-cli`・`go-library`・`go-wails`）
   * Codex に GUI を起動させない上書きを持つプリセット
3. `HOWTO.md` に「ライブラリと GUI のプリセット」の節を足し、プリセットごとに次を短く書く。
   * 始め方（GUI の 3 つは、雛形をプロジェクトの外で作ってルートへ移す手順。`go-wails` は `wails3 init` の `-n`・`-t`・`-mod` を含む。既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足す）と、クローンやワークツリーの直後に動かす Setup
   * `go-wails` で最初に 1 回作るバインディング（`wails3 task common:generate:bindings`）
   * Linux / WSL2 の前提（`wails3 doctor`、Tauri 公式の前提条件）
   * フロントエンドを先にビルドする理由
   * `rust-tauri` へ `preset apply` で切り替えたときに手で足す `deny_paths`
   * 既に `agents.overrides.codex` があるプロジェクトを GUI の 3 つに切り替えたときの直し方（仕様書 §3.7）。プリセットごとの `agents.overrides.codex` の値を JSONC から写して載せる。`docs/agents/codex.md` は、プロジェクトの外に `reifu new <dir> --preset <name> --no-settings` で作った雛形のものに差し替え、自分で足した文は残す。最後に `reifu sync` を動かす
   * `go-library` に切り替えても `03`・`04`・`phase0.md` は描き直されず、`CORE.md` の読み替えが優先すること
   * `rust-rune` の rev の固定と、crates.io の `rune` が別物であること
   * 仕様書 §5.4 の M2 の手順
4. `docs/design/` と `docs/specs/README.md` は設計時に更新済み。実装と食い違う箇所だけを直す。

## 3. 完了条件

* M1: プリセットの名前と既定値を、JSONC と `README.md`・`HOWTO.md`・`docs/design/` で見比べる。合っていれば仕様書 §4 の A13 にチェックを付ける。
* M2 は人が行う。A14 にはチェックを付けず、手順を `HOWTO.md` に書いたことを報告する。
* 仕上げに `reifu hook verify` を 1 回通す。
* コミットはしない。

## 4. 完了時の出力

変更ファイル、M1 の結果、未確認として残る M2 の項目。
