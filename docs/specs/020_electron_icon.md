# 020_electron_icon — ts-electron のアイコンの置き場所を決める

## 1. 背景・目的

`ts-electron` で作ったアプリは、ウィンドウ・タスクバー・exe・インストーラーのどれも Electron の既定のアイコンになる。置き場所が決まっていないので、エージェントごとにばらばらになり、shikiban から差し替えることもできない（shikiban 017）。置き場所と使い方をプリセットで決める。

## 2. スコープ

### In-Scope
* `ts-electron` の `workflow.setup_note` に、アイコンの置き場所と使い方を書く
* `HOWTO.md`・`README.md`・設計書の更新

### Out-of-Scope
* アイコンの画像を作ること（なければ既定のアイコンのまま）
* ほかのプリセット

## 3. 詳細仕様

* アイコンは `build/icon.png`（256×256 以上の正方形の PNG）。electron-builder は `build/` の `icon.png` から Windows の exe とインストーラーのアイコンを作るので、`build.win.icon` は書かない。
* `npm run dev` と `npm start` のウィンドウには、`build/icon.png` があるときだけ `BrowserWindow` の `icon` に渡す（ないときは渡さない。パッケージしたアプリでは exe のアイコンが使われる）。
* `build/icon.png` は shikiban から差し替えられるので、アプリのコードに画像を埋め込まず、毎回このファイルを読む。

## 4. 受け入れ基準

- [ ] `setup_note` に `build/icon.png`・256×256 以上の正方形の PNG・`BrowserWindow` の `icon`・ないときは渡さないことが書かれている（`prompts/phase0.md` に出る）
- [ ] ほかのプリセットは変わらない
- [ ] `README.md`・`HOWTO.md`・設計書に書かれている
