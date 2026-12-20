# ADR-036: ライブラリと GUI の内蔵プリセットは、フロントエンドを先にビルドし、GUI を起動せずに検証する

Date: 2026-12-20

## Status

Accepted

## Context

`go-library`・`go-wails`・`rust-tauri`・`rust-rune` を内蔵プリセットに足す（仕様 051）。既存のプリセットにない問題が 4 つあった。

* Wails の `main.go` は `//go:embed all:frontend/dist`、Tauri の `generate_context!` は `frontendDist` をコンパイル時に読む。どちらも Git に入らないので、クローンやワークツリーの直後はコンパイルできないことがある。
* GUI は、エージェントのサンドボックスの中で起動できるとは限らない。
* Rune はプレリリースでタグがなく、crates.io の `rune` は別物である。
* 共通アーキテクチャ規約の 3 層は、import されるだけのライブラリに合わない。

検討して採らなかった案:

* **空の `frontend/dist` をコミットする**: Vite がビルドのたびに中身を消すので、Git に差分が出続ける。
* **検証の中で `npm ci` を動かす**: 毎回遅くなり、ネットワークも要る。
* **`npm --prefix` を未定義スクリプトの省略処理に対応させる**: 必要なスクリプトがないときに検証が黙って抜ける。
* **Codex で `cargo run` を拒否する**: rules は前方一致なので、画面の確認に使う `cargo run -- --snap` も止まる。
* **Rune の rev をプリセットに固定する**: reifu のリリースのたびに古くなる。
* **規約にライブラリや GUI の節を新しく作る**: 同じ言語の配置が 2 か所に分かれる。
* **`wails3 generate bindings` を直接使う**: 引数なしでは JavaScript を出し、`wails3 build` の中で作る TypeScript と入れ替わる。引数を書き写すと、雛形の設定を変えたときにずれる。
* **Wails でも `gofmt -s -w .` を使う**: `go.mod` の `ignore` が効かず、`frontend/node_modules` の Go のファイルまで書き換える。
* **`preset apply` で既存の `agents.overrides.codex` に統合する**: 利用者が意図して外した拒否まで戻しうる。

## Decision

* `go-wails` と `rust-tauri` は、`verify_steps` と `gate_steps` の先頭でフロントエンドをビルドする。`node_modules` は Setup で人かエージェントが入れる。
* Wails のバインディングは、雛形のタスク `wails3 task common:generate:bindings` で Setup の直後に 1 回作り、コミットする。Go の整形は `go fmt ./...` にする。
* `--strict` の許可は、npm と `wails3` のコマンドを 1 つずつ並べ、ワイルドカードを使わない。
* 検証とゲートには GUI を起動するコマンドを入れない。Codex には GUI を起動するコマンドだけを拒否し、指示を `docs/agents/codex.md` に書く。
* `rust-rune` の検証は cargo だけで組む。rev は初期化のときに調べて固定させる。画面は `rune::Runtime` の単体テスト（Small）と `--snap`（Medium）で確かめさせる。
* `cargo publish*` を `rust-tauri` と `rust-rune` で拒否する。crates.io への公開は取り消せないため。`rust-cli` は変えない。
* 規約は「A. Go」と「B. Rust」に固有ルールとして足す。ライブラリには 3 層を求めず、公開 API を小さく保つことと、プロセスを終わらせたり標準出力に書いたりしないことを検査する。読み替えは、`preset apply` でも置き換わる `CORE.md` の Development commands に書き、ほかの文書より優先させる。
* GUI の雛形は、プロジェクトの外で作ってからルートへ移すよう `setup_note` で案内する。`wails3 init` は空でない場所に作れないため。

## Consequences

* 依存さえ入っていれば、クローン直後でも検証が通る。
* 検証のたびにフロントエンドのビルドの時間がかかる。
* Codex のサンドボックスで Wails・Tauri・Rune の GUI が起動するかは確かめていない。起動できるなら、この拒否は要らない制限になる。
* Codex の rules は前方一致なので、GUI の起動をすべては止められない。残りは `codex.md` の指示に頼る。`go-wails` の Codex は、補助ツールの `go run` も使えない。
* 別の GUI プリセットから切り替えると、前の Codex の拒否と指示が残る。`HOWTO.md` の手順で手で直す。
* Linux / WSL2 で GTK / WebKitGTK の開発用パッケージがないと、GUI を起動しない検証も失敗する。事前の確認を `setup_note` で求める。
* `rust-cli` と、新しい Rust の 2 つで `cargo publish` の扱いが違う。
* Rune の API が変わると `setup_note` が古くなる。固定した rev の README を正とするよう書いて補う。
