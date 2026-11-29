# 013_codex_trust — 信頼していないプロジェクトでも Codex のネットワークの設定を効かせ、信頼していないことを知らせる

## 1. 背景・目的

2026-11-29 に、shikiban で新しく作った `ts-electron` のプロジェクトを Codex でランした。`.reifu.jsonc` を `network_access: true` にして `reifu sync` しても、`npm install` が `EACCES` のまま止まった。

原因は、Codex がプロジェクトの `.codex/config.toml` を**信頼しているプロジェクトのときだけ**読むこと（利用者の `~/.codex/config.toml` の `[projects.'<パス>'] trust_level = "trusted"`）。信頼していないプロジェクトでは、プロジェクトの `.codex/` の設定・hooks・rules は飛ばされる。shikiban や `reifu new` で作ったばかりのプロジェクトは、Codex で一度も開いていないので信頼されていない。

そのため、信頼していないプロジェクトでは、reifu が Codex 向けに書く次のものが効いていない。

* `.codex/config.toml` の `sandbox_workspace_write.network_access`（ネットワーク）
* `.codex/config.toml` の `approval_policy`・`sandbox_mode`
* `.codex/rules/reifu.rules`（`deny_commands` から作る、`git push` などを止める決まり）

本仕様では、ランで Codex を起動するときに、信頼に頼らずに効かせられるものはコマンドで渡す。効かせられないもの（rules）は、信頼していないことを知らせ、利用者が頼んだときに信頼を書き足せるようにする。

## 2. スコープ

### In-Scope
* `reifu run` で Codex を起動するときのコマンド（`-c` で値を渡す）
* 信頼しているかを確かめて知らせる（`reifu run`・`reifu status`）
* `reifu codex trust` コマンド
* テンプレートの `deny_commands` に `reifu codex trust` を足す
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* 利用者が頼まないのに `~/.codex/config.toml` を書き換えること（`sync`・`new`・`init`・`run` では書かない）
* `trust_level = "untrusted"` の項目を書き換えること
* Claude Code・Antigravity・Gemini の信頼の仕組み

## 3. 詳細仕様

### 3.1 Codex の起動のコマンド

* 組み込みの `codex` のランナー（`runner.agents` で上書きしていないとき）を、次にする。
  ```
  codex exec -s <sandbox.mode> -c sandbox_workspace_write.network_access=<true|false> -c approval_policy="<sandbox.approval_policy>" -
  ```
  * 値は `.reifu.jsonc` から取る（`-s` と同じ）。
  * `-c` の値は TOML の値として書く（真偽値はそのまま、文字列は `"` で囲む）。
* `runner.agents.codex` で上書きしているときは、何も足さない（利用者の指定を優先する）。
* `docs/design/02` のランナーの表を更新する。

### 3.2 信頼しているかを確かめる

* 利用者の Codex の設定の場所: `CODEX_HOME` があれば `<CODEX_HOME>/config.toml`、なければ `~/.codex/config.toml`。
* そのファイルの `[projects.'<パス>']`（`"<パス>"` の形も）の表を読み、プロジェクトのルートと同じパスの `trust_level` を見る。
  * パスの比べ方: 絶対パスにしてシンボリックリンクを解決する。Windows では大文字・小文字を区別せず、`/` と `\` を同じに扱う。
  * Codex は、ルートの親のフォルダーを信頼していても、その下を信頼したことにする。親のパスの項目も見る（近いものを優先）。
* 結果は `trusted`・`untrusted`・`unknown`（項目がない・ファイルがない・読めない）の 3 つ。TOML 全体を解析する必要はない。`[projects.` で始まる表の見出しと、その表の中の `trust_level = "..."` の行だけを読む。

### 3.3 信頼していないときの知らせ

* `reifu run` で、実装かレビューに組み込みの `codex` を使い、§3.2 の結果が `trusted` でないときは、ランの最初に stderr に次を出す。止めはしない。
  > Codex はこのプロジェクトを信頼していないので、プロジェクトの `.codex/` の設定と rules（`deny_commands` から作った決まり）が効きません。ネットワークと承認の設定は reifu が直接渡します。rules を効かせるには、このフォルダーで `codex` を一度起動して信頼するか、`reifu codex trust` を実行してください。
* `untrusted` のときは、「`reifu codex trust` では変えません。Codex の設定で直してください」と足す。
* `--json` の `run_started` に `codex_trust`（`trusted`・`untrusted`・`unknown`。Codex を使わないときは出さない）を足す。`--dry-run` でも出す。
* `reifu status --json` に `"codex": { "trust": "trusted" }` を足す（`.reifu.jsonc` の `agents.targets` に `codex` があるときだけ）。人向けの `status` にも 1 行出す。

### 3.4 `reifu codex trust`

```
reifu codex trust [dir] [--json] [--dry-run]
```

* §3.2 の結果が `trusted` なら、何も書かずに「信頼済みです」で終了コード `0`。
* `unknown` なら、利用者の Codex の設定の末尾に、次を足す。ファイルがなければ作る（ディレクトリも）。
  ```toml

  [projects.'<パス>']
  trust_level = "trusted"
  ```
  * `<パス>` は §3.2 で比べるのと同じ絶対パス。Windows では、Codex が自分で書くのと同じく小文字にする（例: `'c:\users\me\projects\app'`）。パスに `'` が入るときは `"..."` の形でエスケープする。
  * 書く前に、今のファイルを `config.toml.reifu-backup` に写す（前のものは上書き）。書き換えは一時ファイルからの置き換えで行う。今の中身（コメント・並び）は変えず、末尾に足すだけ。
* `untrusted` なら、何も書かずに終了コード `1` で「Codex の設定でこのプロジェクトは信頼しないことになっています（<設定のパス>）。変えるときは自分で直してください」。
* 設定が読めない・書けないときは、何も書かずに終了コード `1`。
* `--dry-run`: 書く場所と足す内容を出すだけ。
* `--json`: `{ "trust": "trusted", "changed": true, "config_path": "...", "backup_path": "..." }`。
* 出力の最後に「Codex の設定（<パス>）に、このプロジェクトを信頼することを書きました」と出す。
* `reifu help` に載せる。

### 3.5 テンプレート

* すべてのプリセットの `permissions.deny_commands` に `reifu codex trust*` を足す（エージェントに信頼を書かせない）。このリポジトリの `.reifu.jsonc` には足さない。

## 4. 受け入れ基準

- [ ] 組み込みの `codex` のコマンドに、`.reifu.jsonc` の値で `-c sandbox_workspace_write.network_access=...` と `-c approval_policy="..."` が付く。`runner.agents.codex` で上書きしたときは付かない
- [ ] §3.2 の確かめが、項目あり（`'...'`・`"..."` の形）・親のフォルダーの項目・大文字小文字と区切りの違い・`untrusted`・項目なし・ファイルなし・`CODEX_HOME` で正しい結果になる
- [ ] Codex を使うランで `trusted` でないと、最初に §3.3 の注意が出て、`run_started` に `codex_trust` が入る。Codex を使わないランでは出ない
- [ ] `status --json` に `codex.trust` が出る
- [ ] `reifu codex trust` が `unknown` のときだけ末尾に足し、バックアップを作り、今の中身を変えない。`trusted` では書かない。`untrusted` では書かずに `1`。`--dry-run` は書かない
- [ ] テストは本物の `~/.codex/config.toml` を読み書きしない（`CODEX_HOME` を一時ディレクトリにする）
- [ ] すべてのプリセットの `deny_commands` に `reifu codex trust*` がある
- [ ] `README.md`・`HOWTO.md`・設計書に書かれている
