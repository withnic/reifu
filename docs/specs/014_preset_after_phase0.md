# 014_preset_after_phase0 — minimal で始めて、Phase 0 で決めたプリセットにあとから切り替える

## 1. 背景・目的

2026-11-29 の shikiban の手動確認で、New でプロジェクトを作るときに、どのプリセットを選べばよいか分からないことが分かった。作る時点では、まだ何を作るかが決まっていない。何を作るかは、Phase 0 で利用者と話して初めて決まる。

一方、プリセットで決まるもの（許すコマンド・`hooks.verify_command`・`workflow` の検査のコマンド・`AGENTS.md` の Development commands・`.gitignore`）は、今は `reifu new` / `reifu init` のときにしか書かれない。あとから変えるには、`.reifu.jsonc` を手で直すしかない。

本仕様では、`minimal` で作ったプロジェクトの Phase 0 でプリセットを決めて記録し、利用者が頼んだときにそのプリセットへ切り替えられるようにする。

## 2. スコープ

### In-Scope
* `reifu preset apply` コマンド
* `minimal` の Phase 0 のプロンプトで、プリセットを勧めて記録する
* `reifu status --json` に勧めのプリセットを出す
* テンプレートの `deny_commands` に `reifu preset apply` を足す
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* `minimal` 以外から別のプリセットへの切り替えを止めること（コマンドとしてはできるが、勧めの記録は `minimal` の Phase 0 だけ）
* 合うプリセットがないとき（Python など）に、検査のコマンドを自動で作ること（`minimal` のまま。利用者が `.reifu.jsonc` を直す）
* 利用者が自分で書き換えた `AGENTS.md` の Development commands の節以外を書き換えること

## 3. 詳細仕様

### 3.1 `reifu preset apply`

```
reifu preset apply <name> [dir] [--dry-run] [--json]
```

* `<name>` は `reifu preset list` に出るもの（組み込み・利用者のプリセット）。ないときは終了コード `1` で何も書かない。
* `.reifu.jsonc` が読めない・検査に通らないときは終了コード `1` で何も書かない。
* 今のプリセットと同じなら、何も書かずに終了コード `0`（「すでに <name> です」）。
* `.reifu.jsonc` を次のように組み立て直す。
  * 新しいプリセットの値にするもの: `project.preset`、`permissions.allow_commands`・`strict_allow_commands`、`hooks`、`workflow`（ぜんぶ）。
  * 今の値を残すもの: `project.name`、`agents`、`links`、`sandbox`、`permissions.deny_paths`、`scan`、`runner`、そのほかプリセットにないキー。
  * `permissions.deny_commands`: 今のものと新しいプリセットのものを合わせる（今の並びのあとに、ないものを足す）。
  * 書き方は `reifu preset export` と同じ整形でよい（コメントは残らない）。書く前に今のファイルを `.reifu.jsonc.bak` に写す（前のものは上書き）。`.reifu.jsonc.bak` は `.gitignore` に足す（共通のテンプレートにも足す）。
* `AGENTS.md`（実体のあるほう。`links` の先ではない）の `## Development commands` の見出しから、次の `## ` の見出しの前（なければ最後）までを、新しいプリセットで描いた同じ節に置き換える。見出しがないときは書き換えず、注意を出す。
* `.gitignore` に、新しいプリセットの `workflow.gitignore` のうち、まだない行を足す（`# Preset-specific ignores (<name>)` の見出しの下。見出しがなければ末尾に見出しごと足す）。今の行は消さない。
* `prompts/add_feature.md` と `prompts/README.md` は、今の中身が「古いプリセットで描いたもの」と同じときだけ、新しいプリセットで描き直す。違うとき（利用者が直したとき）はそのままにして、注意を出す。`prompts/phase0.md` は書き換えない。
* そのあと `reifu sync` と同じ反映をする。sync がドリフトや衝突で止まったときは、書き換えたファイルはそのまま、sync と同じ終了コードとメッセージを返す。
* 書き換えは、それぞれ一時ファイルからの置き換えで行う（今の `WriteFileAtomic`）。
* `--dry-run`: 変わるファイルと、`.reifu.jsonc` の変わるキーを出すだけ。
* `--json`: `{ "preset": "ts-electron", "previous": "minimal", "changed": true, "files": [".reifu.jsonc", "AGENTS.md", ".gitignore"], "skipped": ["prompts/README.md"], "synced": true, "backup_path": ".reifu.jsonc.bak" }`。
* `reifu help` に載せる。

### 3.2 `minimal` の Phase 0 で勧めて記録する

* プリセットが `minimal` のときだけ、Phase 0 のプロンプト（`prompts/phase0.md` のテンプレート）の Step 1 に、次を足す。
  * 技術の方針が決まったら、組み込みのプリセット（`go-cli`・`rust-cli`・`ts-web`・`ts-electron`。それぞれの言語・用途を 1 行で書く）から合うものを勧め、利用者と決める。合うものがなければ `minimal` のままにする。
  * 決めたら、`docs/design/01_project_overview.md` の先頭の見出しの次の行に `<!-- reifu:preset=<name> -->` を書く（`minimal` のままのときも書く）。
  * プリセットの切り替え（`reifu preset apply`・`.reifu.jsonc` の書き換え）は、エージェントはしない。Phase 0 の最後に、利用者へ「`reifu preset apply <name>` で切り替えてください（shikiban では設計のコミットのときに切り替えられます）」と伝える。
* `minimal` 以外のプリセットのプロンプトは変えない。

### 3.3 `reifu status --json`

* `docs/design/01_project_overview.md` に `<!-- reifu:preset=<name> -->` があれば、`"recommended_preset": "<name>"` を出す（最初の 1 つだけ。名前は英小文字・数字・`-` だけを受け付け、それ以外は出さない）。今のプリセットは既存の出力のまま。
* 人向けの `status` には、今のプリセットと違うときだけ「Phase 0 で勧めたプリセット: <name>（`reifu preset apply <name>` で切り替え）」と 1 行出す。

### 3.4 テンプレート

* すべてのプリセットの `permissions.deny_commands` に `reifu preset apply*` を足す。このリポジトリの `.reifu.jsonc` には足さない。

## 4. 受け入れ基準

- [ ] `minimal` → `ts-electron` で、§3.1 の「新しい値にするもの」が変わり、「残すもの」（`sandbox.network_access: false` に変えてあったもの、`scan.allow`、`runner`、エージェント）が残る。`deny_commands` が合わさる
- [ ] `.reifu.jsonc.bak` ができる。知らないプリセット・読めない設定・同じプリセットでは何も書かない
- [ ] `AGENTS.md` の Development commands の節だけが置き換わり、ほかの節は 1 バイトも変わらない。見出しがないときは書き換えずに注意が出る
- [ ] `.gitignore` に足りない行だけが足される
- [ ] `prompts/add_feature.md`・`prompts/README.md` は、元のままなら描き直され、直してあれば残って注意が出る
- [ ] 書き換えのあとに sync の反映がされる。sync が止まったときは sync と同じ終了コードになる
- [ ] `--dry-run` は何も書かない。`--json` の形が §3.1 のとおり
- [ ] `minimal` の Phase 0 のプロンプトにだけ §3.2 の指示が入る（テンプレートのテスト）
- [ ] `status --json` に `recommended_preset` が出る。おかしな名前は出ない
- [ ] すべてのプリセットの `deny_commands` に `reifu preset apply*` がある
- [ ] `README.md`・`HOWTO.md`・設計書に書かれている
