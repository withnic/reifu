# 021_agy_guard — ほかの AI から agy を動かさせない

## 1. 背景・目的

Antigravity（`agy`）の規約は、個人の Google ログインのまま、ほかの AI やツールの中から agy を動かすことを禁じている（違反はアカウントの停止の理由になる）。今は Claude・Codex・Gemini がシェルから `agy` を実行でき、`reifu run --implementer agy` のように reifu 経由で agy を担当に指定することもできる。agy 以外のエージェントの設定と `AGENTS.md` で、これを止める。人が自分で `reifu run` や shikiban から agy を指定すること、agy 自身が agy を動かすことは止めない。

## 2. スコープ

### In-Scope
* `reifu sync` が書く Claude・Codex・Gemini の設定に、agy を動かすコマンドの deny を足す（agy の設定には足さない）
* 既定の担当（`runner.implementer`・`runner.reviewer`、または `runner.agents` の中身）が agy のときは、`reifu run` そのものを止める
* `AGENTS.md` のひな形に決まりを足す
* README・HOWTO・設計書の更新

### Out-of-Scope
* 環境変数などから「AI の中で動いているか」を見分けて `reifu run` が断ること
* `GEMINI_API_KEY` を使う動かし方

## 3. 詳細仕様

* `ForAgent(agent)` は、agent が `agy` でなければ deny_commands の後ろに次を足す（`.reifu.jsonc` は変えない。`agents.overrides` で消せない）。
  * `agy` / `agy *` / `agy.exe*` / `agy.cmd*`
  * `reifu run*agy*` / `reifu run*antigravity*`（Claude は途中の `*` が効くので、オプションの順番にかかわらず止まる）
  * `reifu run --implementer agy*` / `reifu run --implementer=agy*` / `reifu run --reviewer agy*` / `reifu run --reviewer=agy*` と、`antigravity` の同じ形（先頭から照らし合わせる Codex・Gemini のため）
* `runner.implementer`・`runner.reviewer` が `agy`・`antigravity`、または `runner.agents` のどれかのコマンドが `agy`（`agy.exe`・`agy.cmd`、パス付きを含む）で始まるときは、さらに `reifu run` / `reifu run *` を足す。
* `AGENTS.md` の「2. プロジェクト完結・安全ルール」に「agy を動かさない」を足す。

## 4. 受け入れ基準

- [ ] Claude・Codex・Gemini の設定に §3 の deny が入り、agy の設定には入らない
- [ ] 既定の担当が agy のとき、agy 以外には `reifu run` の deny も入る
- [ ] `agents.overrides` では消せず、`.reifu.jsonc` は変わらない
- [ ] `AGENTS.md` のひな形に決まりがある
- [ ] README・HOWTO・設計書に書かれている
