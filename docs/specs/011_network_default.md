# 011_network_default — エージェントのネットワークを既定で許し、あとから切り替えられるようにする

## 1. 背景・目的

2026-11-29 に、shikiban（Release `v0.1.1`）で開発用のツールが入っていない Windows に `ts-electron` のプロジェクトを作り、Codex でランした。Phase 1 で `npm install` が npm レジストリへの接続で `EACCES` になり、修復ループを 9 回回して `BLOCKED_REPORT.md` で止まった。

原因は、すべてのプリセットの既定が `"sandbox": { "network_access": false }` で、Codex の sandbox がネットワークを止めていたこと。依存をダウンロードできないと、`ts-electron`・`ts-web`・`rust-cli`・`go-cli` はほぼ最初のフェーズで止まる。キャッシュがある開発者の PC では起きにくく、初めて使う人ほど止まる。

危ない操作は `permissions.deny_commands`（`git push`・`rm -rf`・`Remove-Item -Recurse` など）と sandbox の `workspace-write` で止めている。Claude Code にはもともとネットワークの制限がない。止まって困る方が大きいので、既定を許す側に変える。

あわせて、すでに `false` で作ったプロジェクトを、`.reifu.jsonc` を手で直さずに切り替えられるようにする（コンパニオンの shikiban から呼ぶ）。

## 2. スコープ

### In-Scope
* すべてのプリセットの `sandbox.network_access` の既定を `true` にする
* `reifu sandbox network on|off` コマンド
* `reifu status --json` に今の値を出す
* `reifu run` の最初の注意
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* 既存のプロジェクトの `.reifu.jsonc` を自動で書き換えること
* 許す宛先を絞ること（ドメインの許可リストなど）
* Claude Code・Antigravity・Gemini のネットワークの制限を新しく足すこと

## 3. 詳細仕様

### 3.1 プリセットの既定

* `minimal`・`go-cli`・`rust-cli`・`ts-web`・`ts-electron` の `sandbox.network_access` を `true` にする。
* `.reifu.jsonc` で `network_access` を省いたときの既定は今のまま変えない（明示した値だけが変わる）。`docs/design/02` の例と説明を、プリセットの既定が `true` であることに合わせる。
* `reifu preset export` の出力も新しい既定になる。

### 3.2 `reifu sandbox network`

```
reifu sandbox network on|off [dir] [--json]
reifu sandbox network [dir] [--json]      # 今の値を出すだけ
```

* `.reifu.jsonc` の `sandbox.network_access` だけを書き換える。コメント・並び・ほかのキーはそのまま残す（行単位で値を置き換える。`sandbox` に `network_access` がなければ足す。`sandbox` がなければ足す）。書き換えは一時ファイルからの置き換えで行う（今の `WriteFileAtomic`）。
* 書き換えたあと、`reifu sync` と同じ反映をする（Codex の `.codex/config.toml` の `network_access` など）。sync がドリフトや衝突で止まったときは、`.reifu.jsonc` は書き換えたまま、sync と同じ終了コードとメッセージを返す。
* 今と同じ値なら、何も書かずに終了コード `0`。
* `.reifu.jsonc` が読めない・検査に通らないときは終了コード `1` で、何も書かない。
* `--json`: `{ "network_access": true, "changed": true, "synced": true }` を出す。
* `reifu help` に載せる。

### 3.3 `reifu status --json`

* 出力に `"sandbox": { "mode": "...", "network_access": true }` を足す（既存のキーは変えない）。`.reifu.jsonc` がないときは出さない。

### 3.4 `reifu run` の最初の注意

* `network_access` が `false` で、プリセットが `go-cli`・`rust-cli`・`ts-web`・`ts-electron` のときは、ランを始めるときに stderr に次を出す。止めはしない。
  > エージェントのネットワークが許されていません（sandbox.network_access: false）。依存をダウンロードできずに止まることがあります。許すには `reifu sandbox network on` を実行してください。
* `--json` の `run_started` イベントに `network_access`（真偽値）を足す。
* `--dry-run` でも出す。

## 4. 受け入れ基準

- [ ] すべてのプリセットの `network_access` が `true` になっている（プリセットのテスト）
- [ ] `reifu sandbox network on|off` が `.reifu.jsonc` の値だけを書き換え、コメント・ほかのキーを残す。キーや `sandbox` がないときは足す。同じ値なら書かない
- [ ] 書き換えのあとに Codex の設定へ反映される。sync が止まったときは sync と同じ終了コードになる
- [ ] 読めない・検査に通らない `.reifu.jsonc` では何も書かずに終了コード `1`
- [ ] `--json` の形が §3.2 のとおり
- [ ] `reifu status --json` に `sandbox.network_access` が出る
- [ ] `network_access: false` で依存をダウンロードするプリセットなら、ランの最初に注意が出て、`run_started` に `network_access: false` が入る。`minimal` では出ない
- [ ] `README.md`・`HOWTO.md`・設計書に書かれている
