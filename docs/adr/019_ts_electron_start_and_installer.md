# ADR-019: ts-electron の起動とインストーラーをプリセットで決める

Date: 2026-11-30

## Status

Accepted

## Context

ts-electron プリセットには開発者モード（`npm run dev`）しかなく、配るときと同じ読み込み方での起動とインストーラーの作り方が決まっていなかった。shikiban からボタンで起動・パッケージ化したい。コード署名は利用者ごとに違う。

## Decision

* 開発者モード（`npm run dev`）とは別に、配るときと同じ読み込み方で起動する `npm start`（`npm run build` のあと `electron .`）を `workflow.commands` の `Start` に置く。shikiban は `Run`・`Start`・`Package` を「開発者モードで起動」「起動」「インストーラーを作る」のボタンにする（shikiban 016）。
* `npm run package` の中身は electron-builder の NSIS にそろえ、`release/` に `<productName> Setup <version>.exe` を作らせる。コード署名は決めない。
* アイコンは `build/icon.png`（256×256 以上の正方形の PNG）に決める（reifu 020）。electron-builder が `build/` から exe とインストーラーのアイコンを作り、開発者モードと `npm start` のウィンドウには、あるときだけ `BrowserWindow` の `icon` に渡す。コードに埋め込まない。
* `npm start` も Electron を起動するので、`npm run dev` と同じく Codex には止める（ADR-015）。

## Consequences

* NSIS は Windows でよく使われ、`release/` はもともと `.gitignore` にある。
* アイコンをコードに埋め込まないので、shikiban が差し替えられる。
* 作ってあるプロジェクトの `.reifu.jsonc` は書き換えない。
