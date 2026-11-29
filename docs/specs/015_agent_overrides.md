# 015_agent_overrides — 共通の決まりに、エージェントごとの追加の命令と制限を足す

## 1. 背景・目的

今は全エージェントが同じ決まりで動く。`AGENTS.md` を正本にして、`CLAUDE.md`・`GEMINI.md` はそのハードリンクにしている。許す・止めるコマンドとサンドボックスも、`.reifu.jsonc` の 1 つの値から全エージェントの設定に書き出す。

2026-11-29 の Surface での確認（ts-electron の todos）で、エージェントごとの違いに合わせられないことが分かった。

* Codex の Windows サンドボックスの中では、Electron（`sandbox: true`）が起動できない。権限を足しても直らなかった。
* Claude Code のように、Windows でコマンドを OS のサンドボックスに入れないエージェントなら起動できる。

本仕様では、全エージェント共通の部分（今の `AGENTS.md`・`.reifu.jsonc`）は変えずに、エージェントごとの追加を足せるようにする。

* 追加の命令: `docs/agents/<agent>.md`
* 追加の制限: `.reifu.jsonc` の `agents.overrides.<agent>`

追加の命令は、各エージェントが自分で読む場所に `reifu sync` が書き出す。対話（Phase 0 など）でもランでも、同じように効く。ハードリンクは変えない。

## 2. スコープ

### In-Scope
* `agents.overrides`（設定のモデル・検査・sync での反映）
* `docs/agents/<agent>.md` の書き出し（sync・`status`・`link --check` との関係）
* `ts-electron` プリセットの `docs/agents/codex.md`（Electron を起動しない指示）
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* サンドボックスの外で reifu が検査を回すこと（別の仕様 016）
* 各エージェントの信頼（別の仕様 017。本仕様の Codex の書き出し先は信頼が要る）
* `AGENTS.md` を分割すること・ハードリンクをやめること

## 3. 詳細仕様

### 3.1 追加の命令の書き出し先

`docs/agents/<agent>.md`（`agent` は `claude`・`codex`・`gemini`・`agy`）があれば、`reifu sync` がエージェントごとに次の場所へ書き出す。ないエージェントには何も書かない。前に書き出したものは消す。

| エージェント | 書き出し先 | 読み込まれ方 |
|---|---|---|
| `claude` | `.claude/rules/reifu-agent.md`（中身を写す） | Claude Code は `.claude/rules/*.md` を `CLAUDE.md` と一緒に読む |
| `codex` | なし（`reifu run` がプロンプトの最後に足す。§5 の結果） | `developer_instructions` は信頼が要り、TOML への埋め込みも要るため使わない |
| `gemini` | なし（`reifu run` がプロンプトの最後に足す。§5 の結果） | この PC では確かめられなかった |
| `agy` | `.agents/rules/reifu-agent.md`（先頭に `trigger: always_on` の front matter） | Antigravity は front matter のある `.agents/rules/*.md` を読む。Gemini CLI は読まない |

* 写したファイルの先頭に `<!-- reifu: generated from docs/agents/<agent>.md. Edit the source and run reifu sync. -->` を入れる。中身が変わっていたら（手で直されたら）、ほかの書き出し先と同じくドリフトとして扱う（`status`・`sync` の終了コードは今のまま）。
* `docs/agents/<agent>.md` は 64 KiB までとし、超えたら設定エラーにする。UTF-8 として読めなければ設定エラーにする。
* `agents.targets` にないエージェントには書き出さない。`agy` は `targets` にないので、`docs/agents/agy.md` があるときだけ書き出す。

### 3.2 追加の制限 `agents.overrides`

```jsonc
"agents": {
  "targets": ["claude", "codex", "gemini"],
  "overrides": {
    "codex": {
      "permissions": {
        "add_deny_commands": ["npm run dev", "npm run test:e2e"],
        "remove_allow_commands": ["npm run dev"]
      }
    }
  }
}
```

* 受け付けるキーは次のものだけ。知らないキーは設定エラーにする。
  * `permissions.add_allow_commands`・`add_deny_commands`・`remove_allow_commands`・`add_deny_paths`
  * `sandbox.mode`・`sandbox.network_access`
* そのエージェントの設定を書き出す前に、共通の値に上書きを当てた「そのエージェントの値」を作り、それを今の各コンパイラーに渡す。
  * `remove_allow_commands` は `allow_commands` と `strict_allow_commands` から同じ文字列を消す。
  * 共通の `deny_commands`・`deny_paths` は消せない（足すだけ）。
* `sandbox` の上書きは、そのエージェントの sync とランの引数（Codex の `-s`・`-c`）にだけ効く。
* `reifu sandbox network` は共通の値だけを変える。上書きがあるエージェントでは、上書きが勝つと注意を出す。
* `status --json` の `targets.<agent>` に、上書きがあるとき `"overrides": true` を出す。

### 3.3 プリセット

* `ts-electron` の `reifu new` / `init` / `preset apply` で、`docs/agents/codex.md` を作る（あれば上書きしない。`init --force` でも上書きしない）。中身は次のとおり。
  * 「Codex の Windows サンドボックスの中では Electron の `sandbox: true` が起動できない。`npm run dev`・`npm run test:e2e`・`npm run package` は実行しない」
  * 「Electron の起動を伴う確認が必要なときは、手順を `docs/design/03_architecture.md` の手動確認の表に書き、ほかの検査が通れば完了にする（BLOCKED にしない）」
* 同時に `agents.overrides.codex.permissions` を、上の例のとおりに入れる。
* ts-electron の `setup_note` に「起動を伴うテストは `npm run test:e2e` に分け、`npm test` には入れない」を足す。
* ほかのプリセットは変えない。

### 3.4 shikiban への知らせ
* `status --json` の `agent_instructions`: `{"claude":"docs/agents/claude.md", …}`（あるものだけ）。

## 4. 受け入れ基準

- [x] `docs/agents/<agent>.md` が、§3.1 の 4 つの場所に正しく書き出される。ソースを消すと、書き出したものも消える
- [x] 書き出したものを手で直すと、`status` でドリフトとして出る
- [x] 64 KiB を超える・UTF-8 でない・知らない `overrides` のキーは設定エラーになる
- [x] `overrides` の `add_*` / `remove_allow_commands` / `sandbox` が、そのエージェントの設定とランの引数にだけ効く。共通の deny は消せない
- [x] `reifu sandbox network` で、上書きのあるエージェントについて注意が出る
- [x] `ts-electron` で作ると、`docs/agents/codex.md` と `overrides.codex` が入り、Codex の rules に `npm run dev` の deny が入る。ほかのエージェントの設定は変わらない
- [x] `CLAUDE.md`・`GEMINI.md` のハードリンクと `link --check` は今のまま
- [x] `status --json` の `overrides` と `agent_instructions`
- [x] `README.md`・`HOWTO.md`・設計書に書かれている

## 5. 実装の前に確かめること（結果を `docs/design/03` の ADR に書く）

* Claude Code: `.claude/rules/*.md` が `claude -p` でも読まれるか。
* Codex: `.codex/config.toml` の `developer_instructions` が、`codex exec` でも効くか。
* Gemini CLI: `context.fileName` にパス（`docs/agents/gemini.md`）を書けるか。書けなければ、`.gemini/reifu-agent.md` を書き出して、`GEMINI.md` から読まれる形にするか、`context.fileName` にファイル名で足す。
* Antigravity: `.agents/rules/*.md` が headless の実行（reifu のラン）でも読まれるか。
* 確かめられないものは、ランのプロンプトの最後に `docs/agents/<agent>.md` を足す形で代わりにする（そのエージェントだけ）。

### §5 の結果（2026-11-29）

* Claude Code 2.1.332: `.claude/rules/*.md` は `claude -p` でも、信頼していないフォルダーでも読まれた。
* Antigravity 1.5.20: `.agents/rules/*.md` は、front matter の `trigger: always_on` があるときだけ headless で読まれた。
* Codex: 利用枠の上限で確かめられなかった。`developer_instructions` は信頼が要るので、プロンプトに足す形にした。
* Gemini CLI 0.71.1: Gemini Code Assist の終了で動かず確かめられなかった。プロンプトに足す形にした。信頼していないフォルダーでは headless の起動を拒否した。
