# 021_agy_guard — ほかの AI から agy を動かさせない

> **廃止（2026-12-01）**: Antigravity の規約が変わったため、`027_remove_agy_guard.md` で取り除いた。以下は当時の記録。

## 1. 背景・目的

Antigravity（`agy`）の規約は、個人の Google ログインのまま、ほかの AI やツールの中から agy を動かすことを禁じている（違反はアカウントの停止の理由になる）。今は Claude・Codex・Gemini がシェルから `agy` を実行でき、`reifu run --implementer agy` のように reifu 経由で agy を担当に指定することもできる。agy 以外のエージェントの設定と `AGENTS.md` で、これを止める。人が自分で `reifu run` や shikiban から agy を指定すること、agy 自身が agy を動かすことは止めない。

## 2. スコープ

### In-Scope
* `reifu sync` が書く Claude・Codex・Gemini の設定に、agy を動かすコマンドの deny を足す（agy の設定には足さない）
* 既定の担当（`runner.implementer`・`runner.reviewer`、または `runner.agents` の中身）が agy のときは、`reifu run` そのものを止める
* `AGENTS.md` のひな形に決まりを足す
* README・HOWTO・設計書の更新

* agy を使う `reifu run` がほかの AI の中から始まったときの警告（止めない）

### Out-of-Scope
* `reifu run` が断ること（API キーで動かすのは規約で許されているので、警告だけにする）

## 3. 詳細仕様

* `ForAgent(agent)` は、agent が `agy` でなければ deny_commands の後ろに次を足す（`.reifu.jsonc` は変えない。`agents.overrides` で消せない）。
  * `agy` / `agy *` / `agy.exe*` / `agy.cmd*`
  * `reifu run*agy*` / `reifu run*antigravity*`（Claude は途中の `*` が効くので、オプションの順番にかかわらず止まる）
  * `reifu run --implementer agy*` / `reifu run --implementer=agy*` / `reifu run --reviewer agy*` / `reifu run --reviewer=agy*` と、`antigravity` の同じ形（先頭から照らし合わせる Codex・Gemini のため）
* `runner.implementer`・`runner.reviewer` が `agy`・`antigravity`、または `runner.agents` のどれかのコマンドが `agy`（`agy.exe`・`agy.cmd`、パス付きを含む）で始まるときは、さらに `reifu run` / `reifu run *` を足す。
* `AGENTS.md` の「2. プロジェクト完結・安全ルール」に「agy を動かさない」を足す。
* `reifu run`（`--dry-run` を含む）は、実装・レビュー担当のどちらかが agy（内蔵、またはコマンドが agy で始まるもの）で、環境変数 `CLAUDECODE`（Claude Code）・`CODEX_THREAD_ID`・`CODEX_SANDBOX`・`CODEX_SANDBOX_NETWORK_DISABLED`（Codex）・`GEMINI_CLI`（Gemini CLI）のどれかがあるとき、標準エラーに出す。`ANTIGRAVITY_CONVERSATION_ID`・`ANTIGRAVITY_AGENT` があれば agy の中なので出さない。
  * `GEMINI_API_KEY` がない: 「warning: Claude Code の中から agy を動かそうとしています。GEMINI_API_KEY がないので、agy は個人の Google ログインで動きます。…」
  * ある: 「Claude Code の中から agy を動かします。GEMINI_API_KEY があるので、agy は API キーで動きます。」

## 4. 受け入れ基準

- [x] Claude・Codex・Gemini の設定に §3 の deny が入り、agy の設定には入らない
- [x] 既定の担当が agy のとき、agy 以外には `reifu run` の deny も入る
- [x] `agents.overrides` では消せず、`.reifu.jsonc` は変わらない
- [x] `AGENTS.md` のひな形に決まりがある
- [x] ほかの AI の中から agy を使うランを始めると、API キーの有無に応じた文が出て、agy の中や人が始めたときは出ない
- [x] README・HOWTO・設計書に書かれている
