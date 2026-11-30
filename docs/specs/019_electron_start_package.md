# 019_electron_start_package — ts-electron に「起動」と「インストーラー」の決まりを足す

## 1. 背景・目的

`ts-electron` のプリセットのコマンドは、開発者モード（`npm run dev`）・ビルド（`npm run build`）・パッケージ（`npm run package`）だけである。

* 開発者モードではない、配るときと同じ設定で起動するコマンドがない。
* `npm run package` で何を作るかが決まっていないので、エージェントによってインストーラーを作らないことがある。

shikiban から「起動」「開発者モードで起動」「インストーラーを作る」を押せるように（shikiban 016）、プリセットでコマンドと中身を決める。

## 2. スコープ

### In-Scope
* `ts-electron` の `workflow.commands` に `{ "step": "Start", "run": "npm start" }` を足す
* `workflow.setup_note` に、`start` と `package` の中身を書く
* `npm start` を `strict_allow_commands` に足し、Codex の上書きで止める（Electron を起動するため）
* `docs/agents/codex.md` のテンプレート、`README.md`・`HOWTO.md`・設計書の更新

### Out-of-Scope
* ほかのプリセットへの `Start`・`Package`
* 作ってあるプロジェクトの `.reifu.jsonc` を書き換えること（`reifu preset apply` で同じプリセットを選び直しても変わらない）
* コード署名（インストーラーは署名なしでよい）

## 3. 詳細仕様

### 3.1 コマンド

* `workflow.commands` は `Setup`・`Run`・`Start`・`Format`・`Lint`・`Typecheck`・`Test`・`Build`・`Package` の順にする。`Start` は `npm start`。
* `strict_allow_commands` に `npm start` を足す。
* `agents.overrides.codex.permissions` の `add_deny_commands` と `remove_allow_commands` に `npm start` を足す。
* `docs/agents/codex.md` の「Electron を起動するコマンド」に `npm start` を足す。

### 3.2 `setup_note`

次を足す（`scripts` の一覧に `start` を入れる）。

* `npm start` は `npm run build` のあと、開発用のサーバーを使わずに `electron .` で起動する（配るときと同じ読み込み方）。
* `npm run package` は electron-builder の NSIS で、`release/` に Windows のインストーラー（`<productName> Setup <version>.exe`）を作る。`package.json` の `build` に `appId`・`productName`・`directories.output: "release"`・`win.target: "nsis"` を書く。コード署名は設定しない。

## 4. 受け入れ基準

- [x] `ts-electron` の `workflow.commands` に `Start`（`npm start`）が `Run` の次にあり、`Package` は `npm run package` のまま
- [x] `npm start` が `strict_allow_commands` にあり、Codex の上書きで止められ、`docs/agents/codex.md` に書かれている
- [x] `setup_note` に `start` と electron-builder の NSIS・`release/` が書かれている（`prompts/phase0.md` の Phase 1 の前提セットアップに出る）
- [x] ほかのプリセットは変わらない
- [x] `README.md`・`HOWTO.md`・設計書に書かれている
