# 051: 内蔵プリセット 4 種の追加（`go-library` / `go-wails` / `rust-tauri` / `rust-rune`）

## 1. 背景・目的

内蔵プリセットは 7 種（`minimal`・`go-cli`・`ts-web`・`ts-electron`・`rust-cli`・`python-uv`・`kotlin-android`）で、Go のライブラリと、Go / Rust のデスクトップアプリに合うものがない。次の 4 つを足し、`reifu new` / `init` / `preset list|export|apply` で使えるようにする。

| 名前 | 用途 |
| --- | --- |
| `go-library` | 他プロジェクトから import される Go ライブラリ（main なし） |
| `go-wails` | Wails v3 のデスクトップアプリ（Go + TypeScript フロントエンド） |
| `rust-tauri` | Tauri 2 のデスクトップアプリ（Rust + TypeScript フロントエンド） |
| `rust-rune` | GUI フレームワーク Rune（`https://github.com/anomalyco/rune`）のネイティブアプリ（Rust のみ） |

判断の理由は ADR-036 に残す。

### In-Scope

* プリセットの JSONC 4 つ、Codex だけへの指示（`docs/agents/codex.md`）3 つ、テンプレートの分岐、`reifu run` のネットワーク注意の対象追加
* 自動テスト、`README.md`・`HOWTO.md`・`docs/design/` の更新

### Out-of-Scope

* アプリの雛形コードの生成、ツールチェーンや CLI の自動インストール、モバイル向けの対応、署名・公開の自動化
* 既存 7 プリセットの定義と挙動の変更、既存プロジェクトの `.reifu.jsonc` の書き換え
* `reifu hook verify` とゲートの実行処理の変更（§3.1 のとおり今のコードで足りる）、`workflow.cache_dirs` の固定の表への追加

## 2. 前提にする事実

| 対象 | 事実 | 確かめ方 |
| --- | --- | --- |
| Wails v3.0.0 | `main.go` は `//go:embed all:frontend/dist`。雛形の gitignore は `.task`・`bin`・`frontend/dist`・`frontend/node_modules` を含み、`frontend/bindings` は含まない。go.mod は `go 1.26.0` | モジュールキャッシュの雛形 |
| Wails v3.0.0 | フロントエンドの `scripts` は `dev`・`build:dev`・`build`・`preview` だけで、`typecheck`・`test` はない。`build` が `tsc` を含むかは雛形で違う（react は含み、vanilla は含まない） | 同上 |
| Wails v3.0.0 | `wails3 init` は `frontend/bindings` を作らないが、雛形の `frontend/src` は `../bindings/<module path>` を import する。雛形の `common:generate:bindings` タスクは、TypeScript の雛形の既定で `wails3 generate bindings -f '<BUILD_FLAGS>' -clean=true -ts -i` を動かし、フロントエンドのビルドより先に回る。引数なしの `wails3 generate bindings` は JavaScript を出し、既定の `-clean` で既存の `.ts` を消す | `internal/commands/init.go`・`build_assets/Taskfile.tmpl.yml`・`internal/flags/` |
| Wails v3.0.0 | `wails3 init` の出力先は常に `<-d の値（既定はカレント）>/<-n の値>` で、`-n` は必須。出力先が空でないと失敗する。`-mod` も `-git` も付けないと module path は `changeme` になり、バインディングの import パスにも入る | `internal/commands/init.go` の `Init`・`internal/templates/templates.go` の `Install` |
| Wails v3.0.0 | vanilla の雛形は `typescript` が `^4.9.3` なのに、`tsconfig.json` は TypeScript 5 で入った `moduleResolution: "bundler"` と `verbatimModuleSyntax` を使う。react・svelte・vue は 5 系 | 雛形の `package.json`・`tsconfig.json` |
| Go | `go.mod` の `ignore` は `go` コマンドの `./...` に効く。`go fmt ./...` は `ignore` した場所を触らず、`gofmt .` はたどって書き換え、構文エラーのファイルがあれば失敗する | Go 1.27.4 の一時モジュールで実行 |
| tauri-codegen 2.8.0 | `frontendDist` のディレクトリがないとコンパイル時に panic する。例外は、開発用のビルドで `devUrl` が設定されているとき | cargo のレジストリのソース |
| Rune | 要件に書かれた 2026-12-20 時点の README の内容（プレリリース・タグなし・rev 固定・`rune-cli`・`rune::Runtime`・`--snap`） | 要件の記載。設計時にはネットワークで再確認していない |
| `reifu hook verify` | 未定義の npm スクリプトを省くのは、ルートに `package.json` があり、`step[1]` が `run` か `test` のときだけ | `internal/app/hook_cmd.go` の `shouldSkipNodeScript` |
| ゲート | 未定義の npm スクリプトを省かない。`gate_steps` を先に、続けて `gate_test_sizes` を順に動かし、最初の失敗で止まる | `internal/runner/gate.go` の `runGate` |
| Codex の rules | `deny_commands` は前方一致の `prefix_rule` になる。`cargo run` を拒否すると `cargo run -- --snap …` も止まる | `internal/compiler/codex_rules.go` |

## 3. 詳細仕様

### 3.1 共通

* `version`・`agents`・`links`・`sandbox`・`hooks`・`deny_commands`・`deny_paths` は `go-cli` / `rust-cli` と同じ値から始め、下に書いた差だけを加える。`allow_commands` は `["*"]`。`strict_allow_commands` には、各プリセットの `commands`・検証・ゲートで使うコマンドと、既存と同じ `reifu` の 4 つだけを入れる。npm と `wails3` は `ts-electron` と同じく 1 つずつ並べ、`npm --prefix frontend *`・`npm run *`・`wails3 *` のようなワイルドカードは使わない（`publish`・`exec`・任意のパッケージの追加・任意のタスクまで許すため）。
* **公開系コマンド**: `rust-tauri` と `rust-rune` の `deny_commands` に `cargo publish*` を足す。crates.io への公開は取り消せず、アプリのクレートは既定で公開できてしまうため。Go の公開は `git push` で行われ、既に拒否されているので足さない。npm は `package.json` を `"private": true` にすると公開できないので、`setup_note` でそれを求める。`rust-cli` は変えない（対象外）。
* **ゲートは GUI を起動しない**ものだけにする。
* **npm の省略処理**: `npm --prefix frontend run <script>` は `step[1]` が `--prefix` なので省略の対象にならず、スクリプトが未定義なら失敗する。検証が黙って抜けないのでこの形をそのまま使い、コードは変えない。代わりに、必要なスクリプトの定義を `setup_note` で求める。
* **`setup_note` と `CORE.md` の分担**: `setup_note` は `phase0.md` に出るが、`preset apply` は `phase0.md` を描き直さない。そこで `CORE.md` の Development commands に `### <スタック> の決まり` の小節を置き、常に守ることを短く書く。小節の最初に「初期セットアップは `.reifu.jsonc` の `workflow.setup_note` に従う」と書き、手順の全文は重ねない。
* **雛形の入れ方（GUI の 3 つ）**: `reifu new` の直後のルートは空でないので、雛形の CLI をルートで直接動かさない。プロジェクトの外の空の一時ディレクトリで雛形を作り、中身（隠しファイルを含み、`.git/` は除く）を、`require_files` がルートから見て揃う位置へ移す。`README.md`・`.gitignore` などルートに既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足す（reifu の `.gitignore` にある `.reifu/` などの行を失わないため）。この手順を 3 つの `setup_note` に書く。reifu は自動では行わない。

### 3.2 `go-library`

| キー | 値 |
| --- | --- |
| `stack` / `linter` | `Go 1.23+（ライブラリ）` / `gofmt -s -w . / go vet ./...` |
| `step_timeout` | `30m` |
| `require_files` | `["go.mod"]` |
| `commands` | Setup `go mod download`、Format `gofmt -s -w .`、Lint `go vet ./...`、Test `go test ./...`、Docs `go doc -all .`、Build `go build ./...` |
| `verify_steps`・`gate_steps`・`test_sizes`・`gate_test_sizes`・`cache_dirs`・`gitignore` | `go-cli` と同じ |
| `strict_allow_commands` | `go-cli` から `go run *` を除き、`go doc *` を足す |

* `setup_note` に書くこと: `go mod init <公開する module path>`、公開 API を小さく保ち内部は `internal/` に置く、公開識別子の doc comment、`Example` テスト、v2 以降は module path に `/v2`、後方互換、`log.Fatal`・`os.Exit`・`panic` を呼び出し側に押し付けない。
* **配置**: 公開パッケージをルート（必要なら用途別のサブパッケージ）に、実装の詳細を `internal/` に置く。`cmd/`・`features/` と 3 層の分割は求めない。読み替えは次の場所に入れる。
  * `CORE.md` の `### Go ライブラリの決まり`: 「§3 の 3 層と `features/` は、このライブラリには求めない。公開パッケージはルート、実装は `internal/` に置く。3 層を求めるほかの記述（`docs/design/`・`prompts/`）よりこの節を優先する」と書く。`preset apply` は `04_architecture_rules.md`・`03_architecture.md`・`phase0.md` を描き直さないが、この節は置き換わるので、切り替えたプロジェクトにも読み替えが入る。
  * `04_architecture_rules.md`: §3 A にライブラリの読み替えを書く。
  * `03_architecture.md`（§2 の本文と `features/` の記入例）・`neon-specialist`（Go の観点の「3 層依存違反」）・`phase0.md`（03 の説明の「3 層と機能ごとの縦割りに従う」）: `go-library` のときだけ、公開パッケージと `internal/` の境界を守る文に分岐させる。ほかのプリセットの文は変えない。
  * `CORE.md` §3 の共通の 3 層の行と `review.md` は変えない。上の優先の文で読み替える。
* **依存の検査（04 §5 A）**: 3 層の向きの代わりに、テスト以外のコードで `os.Exit`・`log.Fatal*`・`fmt.Print*`・`os.Stdout`・`os.Stderr` を使っていないことを `internal/archtest/arch_test.go` で確かめる。

### 3.3 `go-wails`

| キー | 値 |
| --- | --- |
| `stack` / `linter` | `Go 1.26+ / Wails v3 / TypeScript` / `go fmt ./... / go vet ./... / tsc --noEmit（npm --prefix frontend run typecheck）` |
| `step_timeout` | `60m` |
| `require_files` | `["go.mod", "frontend/package.json"]` |
| `commands` | Setup `go mod download`、Setup frontend `npm --prefix frontend install`、Run `wails3 dev -config ./build/config.yml`、Bindings `wails3 task common:generate:bindings`、Format `go fmt ./...`、Lint `go vet ./...`、Typecheck `npm --prefix frontend run typecheck`、Test `go test ./...`、Test frontend `npm --prefix frontend test`、Build `wails3 build`、Package `wails3 package` |
| `verify_steps` | `npm --prefix frontend run build` → `npm --prefix frontend run typecheck` → `go fmt ./...` → `go vet ./...` |
| `gate_steps` | `npm --prefix frontend run build` → `npm --prefix frontend run typecheck` → `go vet ./...` |
| `test_sizes` | `small`: `go test -short ./...`・`npm --prefix frontend test`<br>`medium`: `go test ./...`・`npm --prefix frontend test`<br>`large`: `go test -tags large ./...`・`npm --prefix frontend test` |
| `gate_test_sizes` | `test_sizes` の `small` と `medium` |
| `cache_dirs` | `go-cli` と同じ |
| `gitignore` | `.task/`・`bin/`・`frontend/dist/`・`frontend/node_modules/`・`*.exe`・`*.test`・`*.out`・`coverage.out` |
| `strict_allow_commands` | `go mod download`・`go fmt *`・`go vet *`・`go test *`・`go build *`、`npm --prefix frontend install`・`npm --prefix frontend run build`・`npm --prefix frontend run typecheck`・`npm --prefix frontend test`、`wails3 dev -config ./build/config.yml`・`wails3 task common:generate:bindings`・`wails3 build`・`wails3 package`・`wails3 doctor` |

* **`frontend/dist` の順番**: 検証もゲートも最初にフロントエンドをビルドする。`dist` は Git に入らないので、クローンやワークツリーの直後でも、この順番なら Go のコンパイルの前に必ずできる。
* **整形は `go fmt ./...`**: `gofmt -s -w .` は `frontend/node_modules` の Go のファイルまで書き換えるので使わない。`go.mod` の `ignore` が効く `go fmt ./...` にする。`go fmt` は `-s`（式の簡略化）を渡せないが、書き方の好みの差だけなので、依存を壊さないことを優先する。
* **バインディングは最初に 1 回作る**: `wails3 init` は作らないので、そのままだと検証の先頭のフロントエンドのビルドが import を解決できずに失敗する。雛形を入れて Setup を済ませた直後に生成し、コミットする。コマンドは、`wails3 build` の中で動くものと同じ雛形のタスク `wails3 task common:generate:bindings` にする。`wails3 generate bindings` を直接使うと、引数の差で `.js` と `.ts` が入れ替わるためである。
* **`node_modules` は自動で入れない**: 検証のたびに `npm ci` を動かすと遅く、ネットワークも要る。クローンやワークツリーの直後に Setup の 2 つを 1 回動かすよう `setup_note` と `CORE.md` に書く。忘れたときは最初のステップが失敗する。
* `setup_note` に書くこと:
  * Wails は v3 を使う。v2 の `wails dev`・`wails.json` は使わない。CLI は `wails3`、出力は `bin/`。
  * 雛形は、プロジェクトの外の空の一時ディレクトリで `wails3 init -n <name> -t <TypeScript の雛形> -mod <module path>` を動かして作り、できた `<name>/` の中身をプロジェクトのルートへ移す。`wails3 init` は `-n` の名前のサブディレクトリに作り、空でない場所には作れないので、ルートに直接は作れない。既にあるファイルの扱いは §3.1 のとおり。`-mod` を省くと module path が `changeme` になる。
  * `frontend/package.json` を `"private": true` にし、`build`・`typecheck`（`tsc --noEmit`。vue は `vue-tsc --noEmit`、svelte は `svelte-check`）・`test`（1 回で終わる形。Vitest なら `vitest run`）を定義する。雛形には `typecheck` と `test` がない。`vitest run` はテストが 0 件だと失敗するので、最初のテストを 1 件置く。vanilla の雛形は `typescript` を 5 系に上げる（4 系では雛形の `tsconfig.json` を読めない）。
  * TypeScript の雛形を使う。`frontend/bindings` は雛形に入っていないので、Setup の直後に `wails3 task common:generate:bindings` で 1 回作ってコミットし、Go のサービスを変えるたびに作り直す。引数なしの `wails3 generate bindings` は JavaScript を出すので使わない。
  * `//go:embed` はルートの `main.go` だけに置き、ドメイン処理は Wails に依存しない `internal/` のパッケージに分ける。
  * `go.mod` に `ignore ./frontend/node_modules` を書き、npm のパッケージに含まれる Go のファイルを `./...` から外す。整形に `gofmt -w .` は使わない。
  * 始める前に `wails3 doctor` で OS ごとの前提を確かめる。Linux / WSL2 では GTK / WebKitGTK の開発用パッケージがないと、GUI を起動しない `go vet` もコンパイルで失敗する。
* **フロントエンドのテストの大きさ**: `frontend/` のテストは Small だけにし、別プロセスやブラウザーを使うテストは置かない。Medium は Go 側に書き、画面を通す確認は手動確認に回す。`CORE.md` の「分け方」に 1 文で書く。
* **`docs/agents/codex.md` と `agents.overrides.codex`**: `wails3 dev*`・`wails3 task dev*`・`wails3 task run*`・`wails3 task windows:run*`・`wails3 task darwin:run*`・`wails3 task linux:run*`・`go run*` を拒否し、`remove_allow_commands` で `wails3 dev -config ./build/config.yml` を外す。`go run` は補助ツールの起動も止まるが、`go run .` だけを確実に止める書き方がないので全体を拒否する。`wails3 build`・`wails3 package` は GUI を起動しないので拒否しない。

### 3.4 `rust-tauri`

| キー | 値 |
| --- | --- |
| `stack` / `linter` | `Rust / Tauri 2 / TypeScript (Vite)` / `cargo fmt --all --check / cargo clippy --workspace --all-targets -- -D warnings / tsc --noEmit（npm run typecheck）` |
| `step_timeout` / `gate_timeout` | `60m` / `30m`（初回の依存のコンパイルが 1 コマンド 15 分の既定を超えうるため） |
| `require_files` | `["Cargo.toml", "src-tauri/Cargo.toml", "package.json"]` |
| `commands` | Setup `npm install`、Run `npm run tauri dev`、Format `cargo fmt --all`、Lint `cargo clippy --workspace --all-targets -- -D warnings`、Typecheck `npm run typecheck`、Test `cargo test --workspace`、Test frontend `npm test`、Build frontend `npm run build`、Build `npm run tauri build` |
| `verify_steps`・`gate_steps` | `npm run build` → `npm run typecheck` → `cargo fmt --all --check` → `cargo clippy --workspace --all-targets -- -D warnings` |
| `test_sizes` | `small`: `cargo test --workspace -- --skip medium_`・`npm test`<br>`medium`: `cargo test --workspace`・`npm test`・`npm run test:medium`<br>`large`: `cargo test --workspace -- --include-ignored`・`npm test`・`npm run test:medium`・`npm run test:large` |
| `gate_test_sizes` | `small`: `cargo test --workspace -- --skip medium_`・`npm test`<br>`medium`: `cargo test --workspace`・`npm test` |
| `deny_paths`（追加） | `*.key`・`**/*.key`・`*.pfx`・`**/*.pfx`・`*.p12`・`**/*.p12` |
| `gitignore` | `target/`・`node_modules/`・`dist/`・`src-tauri/gen/schemas/`・`coverage/`・`*.pdb`・`*.key`・`*.pfx`・`*.p12` |
| `strict_allow_commands` | `rust-cli` の cargo のコマンド（`cargo run *` を除く）、`npm install`・`npm run build`・`npm run typecheck`・`npm test`・`npm run test:medium`・`npm run test:large`・`npm run tauri dev`・`npm run tauri build` |

* ゲートは未定義の npm スクリプトを省かないので、`test:medium` は `test_sizes` だけに入れる（`ts-electron` と同じ扱い）。
* **`frontendDist` の順番**: 開発用のビルドでは `devUrl` があれば `dist` がなくても通るが、設定やビルドの種類で結果が変わる。`npm run build` を先に回し、設定によらず通るようにする。
* `setup_note` に書くこと:
  * 雛形を使うなら、§3.1 のとおりプロジェクトの外で作ってからルートへ移し、次の構成に直す。
  * ルートに Cargo workspace の `Cargo.toml`、`src-tauri/` にアプリのクレート、ルートに `package.json`（TypeScript + Vite）を置く。
  * `package.json` を `"private": true` にし、`dev`（Vite の開発サーバー）・`build`（フロントエンドだけ。`tauri build` は含めない）・`typecheck`（`tsc --noEmit`）・`test`（1 回で終わる形。Vitest なら `vitest run`。テストが 0 件だと失敗するので、最初のテストを 1 件置く）・`tauri` を定義する。`tauri.conf.json` の `build` は `frontendDist` を `../dist`、`devUrl` を Vite の開発サーバーの URL（Vite 側は `strictPort: true` でポートを固定）、`beforeDevCommand` を `npm run dev`、`beforeBuildCommand` を `npm run build` にする。
  * ドメイン処理は Tauri に依存しないクレート（`crates/<app>-core`）に分け、GUI なしで試験する。
  * capabilities / permissions は必要最小限にし、CSP を設定し（`null` にしない）、command の引数は Rust 側で検証する。
  * 署名鍵（`TAURI_SIGNING_PRIVATE_KEY` の値と鍵ファイル）をコミットしない。
  * 始める前に Tauri 公式の前提条件（Prerequisites）を OS ごとに満たす。Linux / WSL2 では WebKitGTK などの開発用パッケージがないと、GUI を起動しない `cargo clippy` もコンパイルで失敗する。
* `preset apply` は `deny_paths` を今の値のまま残すので、切り替えたプロジェクトには鍵ファイルの拒否が入らない。`HOWTO.md` に手で足す行を書く（`gitignore` は足される）。
* **`docs/agents/codex.md` と `agents.overrides.codex`**: `npm run tauri dev*`・`npm run tauri -- dev*`・`npx tauri dev*`・`cargo tauri dev*`・`cargo run*` を拒否し、`remove_allow_commands` で `npm run tauri dev` を外す。

### 3.5 `rust-rune`

| キー | 値 |
| --- | --- |
| `stack` / `linter` | `Rust / Rune（anomalyco/rune）` / `cargo fmt --all --check / cargo clippy --workspace --all-targets -- -D warnings` |
| `step_timeout` / `gate_timeout` | `60m` / `30m` |
| `require_files` | `["Cargo.toml"]` |
| `commands` | Setup `cargo fetch`、Run `cargo run`、Snapshot `cargo run -- --snap target/snap.png --scene <name>`、Format `cargo fmt --all`、Lint `cargo clippy --workspace --all-targets -- -D warnings`、Test `cargo test --workspace`、Build `cargo build --release` |
| `verify_steps`・`gate_steps` | `cargo fmt --all --check` → `cargo clippy --workspace --all-targets -- -D warnings` |
| `test_sizes` | `small`: `cargo test --workspace -- --skip medium_`<br>`medium`: `cargo test --workspace`<br>`large`: `cargo test --workspace -- --include-ignored` |
| `gate_test_sizes` | `test_sizes` の `small` と `medium` |
| `gitignore` | `target/`・`*.pdb` |
| `strict_allow_commands` | `rust-cli` の cargo のコマンド、`rune check`・`rune doctor` |

* 検証とゲートは cargo だけで組み、`rune` CLI がなくても通る。
* **テストの分け方**: `rune::Runtime` の単体テスト（frame・find・pointer_down で状態と位置を確かめる）は Small。デバッグビルドの実行ファイルを `--snap` で起動するテストは別プロセスなので Medium とし、名前を `medium_` で始めて、一時ディレクトリに出力する。
* **画面の確認を手順に入れる**: 画面を変えたら Snapshot のコマンドで PNG と要素ツリーを出し、エージェントが自分で見て確かめるよう `CORE.md` に書く。
* `setup_note` に書くこと:
  * crates.io の `rune` は別物（組み込みスクリプト言語）なので、`cargo add rune` を使わない。
  * 依存は `rune = { git = "https://github.com/anomalyco/rune", rev = "<40 桁の SHA>" }` の形で固定し、関連クレートも同じ URL・同じ rev に揃える。rev は初期化のときに `git ls-remote https://github.com/anomalyco/rune refs/heads/dev` で調べる。
  * CLI は任意。入れるなら `cargo install --git https://github.com/anomalyco/rune --rev <rev> rune-cli`。`rune new <name>` が雛形を作る。既存のルートに直接作れるかは未確認なので、§3.1 のとおりプロジェクトの外で作ってからルートへ移す。
  * プレリリースで API が変わりうるので、固定した rev の README と `examples/hello` を正とする。
  * `rust-toolchain.toml` を、固定した rev のリポジトリのものに合わせる（2026-12-20 時点は 1.99.1）。Windows は MSVC ツールチェーンを使う。
* **`docs/agents/codex.md` と `agents.overrides.codex`**: `rune dev*` だけを拒否する。`cargo run` は拒否すると `--snap` も止まるので、引数なしで起動しないことを指示として書く。

### 3.6 プリセット名で分岐している箇所

| ファイル | 変更 |
| --- | --- |
| `internal/app/run_cmd.go` | ネットワーク注意の `switch` に 4 つを足す |
| `common/CORE.md.tmpl` | 「分け方」の分岐（Go の 2 つは `go-cli`、Rust の 2 つは `rust-cli` の規約を使い、GUI の差分を足す）と、§3.1 の `### <スタック> の決まり` の小節 |
| `common/neon-specialist.md.tmpl`・`subagent_rules.md.tmpl` | 4 つの分岐。`go-library` は 3 層の代わりに公開パッケージと `internal/` の境界を観点にする。GUI の 3 つは境界（bindings / command・capabilities / `Runtime` の状態）を観点に入れる |
| `docs/03_architecture.md.tmpl` | `go-library`・`go-wails` は「A. Go」、`rust-tauri`・`rust-rune` は「B. Rust」。フロントエンドを持つ 2 つは「C. TypeScript」も示す。`go-library` は 3 層と `features/` を求めない文にする（§3.2） |
| `docs/04_architecture_rules.md.tmpl` | 新しい節は作らず、§3 と §5 の A（ライブラリ・Wails）と B（Tauri・Rune）に固有ルールを足す。全プリセットに同じ内容が出る |
| `prompts/phase0.md.tmpl` | `minimal` の推奨一覧に 4 つを足す。`go-library` では 3 層を求めない文にする（§3.2） |
| `agents/{go-wails,rust-tauri,rust-rune}/codex.md.tmpl` | 新規。GUI を起動しない、起動できないことを理由に BLOCKED にしない、確かめられない項目は `03_architecture.md` の手動確認に書く |

Codex の rules はトークンの前方一致なので、オプションを前に挟んだ形や、ビルドした実行ファイルの直接の起動までは拒否できない。rules はよく使う形を止めるものとし、残りは `codex.md` に「ビルドした実行ファイルを含め、どの形でも GUI を起動しない」と書いて補う。

Codex のサンドボックスで Electron が起動しないことは実機で確認済みだが、Wails・Tauri・Rune は未確認である。`codex.md` には「起動できないことが確認された」とは書かず、「GUI の起動はサンドボックスの中で確かめない」と書く。

### 3.7 エッジケース・セキュリティ

* **既存の Codex 上書きは残る**: `preset apply` は、`agents.overrides.codex` が既にあるとプリセットの上書きを足さず、既存の `docs/agents/codex.md` も書き換えない（今の挙動。利用者の編集を守るため変えない）。たとえば `ts-electron` から `go-wails` や `rust-tauri` に切り替えると、Electron 用の拒否と指示が残り、`wails3 dev` などの拒否は入らない。`HOWTO.md` に、手で直す内容（GUI の 3 つの `agents.overrides.codex` の値、`codex.md` の差し替え方、そのあとの `reifu sync`）を書く。
* `require_files` が揃うまで `reifu hook verify` は検証を飛ばす（今の挙動）。`go-wails` と `rust-tauri` はフロントエンドの `package.json` も条件に入れ、片方だけの段階で失敗しないようにする。
* OS の開発用パッケージが足りないときの失敗は、コードの修正では直らない。`go-wails` と `rust-tauri` の `CORE.md` の小節に、ヘッダーやライブラリが見つからないコンパイルエラーはコードを変えずに不足を報告するよう書く。自動では入れない。
* プリセットのゲートは `new`・`init`・`preset apply` で承認済みになる（今の挙動）。npm の `build` と Cargo の `build.rs` はゲートとしてサンドボックスの外で動き、その中身はエージェントが書ける。既存の npm / cargo のゲートと同じ限界で、承認の対象はコマンドの文字列だけである（ADR-017）。
* `deny_paths` はファイルツールの誤操作への防御で、シェルからの読み取りは防げない。署名鍵はリポジトリの外に置くよう書く。

## 4. 受け入れ基準

- [x] A1: `preset list` に 4 つが `builtin` として出て、`new`・`init`・`preset export`・`preset apply` がそれぞれ成功する
- [x] A2: 4 つの `workflow`（コマンド・検証・ゲート・大きさ・時間・`require_files`・`cache_dirs`・`gitignore`）が §3.2〜3.5 のとおりである
- [x] A3: `go-wails` と `rust-tauri` の検証とゲートで、フロントエンドのビルドが Go / Rust をコンパイルするどのコマンドよりも先に来る
- [x] A4: どの検証・ゲートにも GUI を起動するコマンドと `rune` CLI が入っていない
- [x] A5: 権限が §3.1〜3.5 のとおりで、`--strict` で限定リストが展開され、npm と `wails3` のワイルドカードの許可がなく、`preset apply` で既存の `deny_paths` が残る
- [x] A6: `setup_note` と `CORE.md` に §3.2〜3.5 の決まりが出て、`preset apply` のあとの `CORE.md` にも小節が入る
- [x] A7: `go-library` の生成物に `go run` と実行ファイル前提の記述がなく、3 層を求めない配置の説明が `CORE.md`・`03`・`04`・`phase0.md`・`neon-specialist` にある。`preset apply` で切り替えたあとの `CORE.md` にも読み替えが入る
- [x] A8: 新しい 4 つのうち GUI の 3 つだけに Codex の指示と拒否が入り、Claude の設定には入らない。`go-wails` は `go run`、`rust-tauri` は `cargo run` も拒否し、`rust-rune` の rules は `cargo run` を拒否しない。既存の Codex の上書きと `codex.md` は `preset apply` で変わらない
- [x] A9: 4 つの生成物に他スタックの語が漏れず、既存プリセットの漏れ検査は緩めずに通る
- [x] A10: `network_access: false` のとき、4 つで依存ダウンロードの注意が出る
- [x] A11: `npm --prefix frontend run <script>` は、ルートの `package.json` の有無や内容によらず省略されない
- [x] A12: 既存 7 プリセットの定義と、既存のテストの期待値が変わらない（件数と一覧への追加を除く）
- [ ] A13: `README.md`・`HOWTO.md`・`docs/design/` が新しい一覧と既定値に一致する
- [ ] A14: 実際のツールで、雛形の作成から `reifu hook verify` までが通る（手動）

## 5. テスト設計

### 5.1 受け入れ基準との対応

| ID | 基準 | 置き場所 | テスト名案 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | A2・A6・A9・A12 | `internal/template/engine_test.go` | `TestPresetsLoadAndRenderBuiltins`（件数・時間・ゲートの文・規約の節・漏れ検査に 4 つを足す） | Small |
| T2 | A2・A12 | 同上 | `TestPresetTestSizes`・`TestPresetCacheDirs`・`TestPresetParallelTestGuidance`・`TestBuiltinPresetsUseCoreLayout` | Small |
| T3 | A3・A4 | 同上 | `TestGUIPresetVerifyOrder` | Small |
| T4 | A5・A6・A7 | 同上 | `TestLibraryAndGUIPresetRules`（`setup_note`・`CORE.md`・`03`・`04`・`phase0.md` の語句、`deny_*`、`strict_allow_commands`） | Small |
| T5 | A7・A9 | 同上 | `TestRenderNeonSpecialistSubagent`・`TestPhase0PresetRecommendationTemplate` に 4 つを足す | Small |
| T6 | A11 | `internal/app/hook_cmd_test.go` | `TestSkipNodeScriptWithPrefix` | Small |
| T7 | A1・A5 | `cmd/reifu/sandbox_test.go`・`main_test.go` | `TestLibraryAndGUIPresetCLI`（表駆動）、`preset list` の一覧 | Medium |
| T8 | A5・A6・A7・A8 | `cmd/reifu/preset_apply_test.go` | `TestPresetApplyLibraryAndGUI` | Medium |
| T9 | A8 | `cmd/reifu/agent_overrides_test.go` | `TestGUIPresetCodexOverrides` | Medium |
| T10 | A10 | `cmd/reifu/sandbox_test.go` | `TestRunNetworkNotice` に 4 つを足す | Medium |
| M1 | A13 | — | 文書の突き合わせ（§5.4） | 手動 |
| M2 | A14 | — | 実機での確認（§5.4） | 手動 |

### 5.2 ケース

* **正常系**: 4 つの読み込み・検証・描画、`new`（既定と `--strict`）・`init`・`export`・`apply`。
* **異常系**: T6 で、ルートの `package.json` に同名のスクリプトがない場合も省略されないこと。`npm run <未定義>` が今までどおり省略されること（対照）。
* **境界値**: T3 は「フロントエンドのビルドの位置 < 最初の `go vet`・`go test`・`cargo clippy`・`cargo test` の位置」を、`verify_steps` に各大きさの `test_sizes` をつないだ列と、ゲートの同じ列で確かめる。T4 は `minimal`・`go-cli`・`rust-cli` の `CORE.md` に新しい小節が出ないこと、`go-wails` の `setup_note` と `CORE.md` に初回のバインディング生成（`wails3 task common:generate:bindings`）があること、`go-wails` の `commands`・検証・ゲートに `gofmt` と引数なしの `wails3 generate bindings` がないことも見る。`go-wails` の `setup_note` に `wails3 init` の `-n`・`-mod` があり、GUI の 3 つの `setup_note` にプロジェクトの外で作って移すことと `.gitignore` を上書きしないことがあるのも見る。
* **3 層の読み替え**: T4 で、`go-library` の `CORE.md` に読み替えと優先の文があり、`03` と `phase0.md` に 3 層へ従う文がないこと、`go-cli` の同じファイルには今の文が残ること（対照）。T5 で、`go-library` の `neon-specialist` に「3 層依存違反」がないこと。T8 で、`go-cli` から `go-library` に切り替えたあとの `CORE.md` に読み替えがあること。
* **既存の上書き**: T8 で、`ts-electron` から `go-wails` に切り替えると `agents.overrides.codex` と `docs/agents/codex.md` が元のまま残ること、上書きのない `go-cli` からなら `go-wails` のものが入ること（対照）。
* **セキュリティ回帰**: `cargo publish*` は `rust-tauri`・`rust-rune` だけにあること。T4 で、4 つの `strict_allow_commands` に `npm --prefix frontend *`・`npm run *`・`wails3 *` がなく、`go-library`・`go-wails` に `go run *`、`rust-tauri` に `cargo run *` がないこと。T9 で §3.3〜3.5 の拒否がすべて Codex の rules に出ること。T8 で独自の `deny_paths` が残ること。T9 で Codex の拒否が Claude に漏れないこと。

### 5.3 差し替えるもの

* Wails・Tauri・Rune・npm・cargo・ネットワークは使わない。T1〜T6 は設定と描画結果だけを見る。
* T7〜T10 は既存の `cliTest` と偽のエージェント、`t.TempDir()` を使い、ホーム・`CODEX_HOME`・キャッシュの場所を一時ディレクトリに向ける。実時間は待たない。

### 5.4 手動確認

実際のツールチェーンとネットワークに依存するため自動化しない。リリース前に人が行う。初回の依存のダウンロードとコンパイルの時間は環境によるので、先に済ませておく。

* **M1（文書）**: `reifu preset list` の名前と、`README.md`・`HOWTO.md`・`docs/design/01_project_overview.md` の一覧、`HOWTO.md` の `step_timeout` の既定を見比べる。
* **M2（実機）**: 使い捨ての場所で `reifu new <dir> --preset <name>` のあと、次を確かめる。
  1. `go-library`: `go mod init example.com/lib`、関数 1 つと `Example` テストを書き、`reifu hook verify` が通る。
  2. `go-wails`: プロジェクトの外の空の一時ディレクトリで `wails3 init -n <name> -t <TypeScript の雛形> -mod example.com/app` を動かし、中身をルートへ移す（既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足す）。ルートに `go.mod` と `frontend/package.json` があることを見て、`typecheck`・`test`（テスト 1 件を含む）と `go.mod` の `ignore` を足し、Setup の 2 つと `wails3 task common:generate:bindings` を動かしてコミットする。`frontend/dist` を消した状態から `reifu hook verify --force` が通る。続けて `wails3 build` を動かし、`git status` で `frontend/bindings` に差分が出ない。
  3. `rust-tauri`: Tauri 2 の雛形をプロジェクトの外で作ってルートへ移し、§3.4 の構成にして `npm install` を動かす。`dist` を消した状態から `reifu hook verify --force` が通る。
  4. `rust-rune`: `dev` の SHA を調べて固定し、プロジェクトの外で `rune new` の雛形を作ってルートへ移す。`rune` を PATH から外した状態で `reifu hook verify` が通り、Snapshot のコマンドで PNG ができる。

  `--force` を付けるのは、検証の指紋が Git の無視するファイルを見ず、一度通ったあとに `dist` を消しても `skipped` で成功になるためである。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト | 割り当て |
| --- | --- | --- | --- | --- |
| `63_go_library_and_wails_presets` | Go の 2 つとテンプレート・CLI のテスト | `full（固定）` | `medium` | T1〜T10 のうち Go の 2 つ、T6 |
| `64_rust_tauri_and_rune_presets` | Rust の 2 つとテンプレート・CLI のテスト | `full（固定）` | `medium` | T1〜T5・T7〜T10 のうち Rust の 2 つ |
| `65_library_and_gui_presets_docs` | `README.md`・`HOWTO.md`・設計書の突き合わせ | `light` | `small` | M1・M2 の手順 |

Small と Medium でフェーズを分けず、スタックで分ける。JSONC を置いた時点でプリセットが公開されるので、公開するフェーズに CLI の回帰テストも入れるためである。
