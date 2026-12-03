# 032: `reifu new` / `reifu init` で CORE.md 構成を生成する

## 1. 背景・目的

reifu リポジトリ自身は、コミット 5470d44 で `AGENTS.md`・`CLAUDE.md`・`GEMINI.md` のハードリンクをやめ、次の構成に移した。

| ファイル | 役割 |
| :---- | :---- |
| `CORE.md` | 全エージェント共通の行動規範（旧 `AGENTS.md` の中身） |
| `CLAUDE.md` | `@CORE.md` で `CORE.md` を読み込み、Claude Code だけへの指示を書く |
| `AGENTS.md` | 「先に `CORE.md` を読むこと」と書き、Codex CLI だけへの指示を書く |
| `GEMINI.md` | 「先に `CORE.md` を読むこと」と `@CORE.md` を書き、Gemini CLI だけへの指示を書く |
| `docs/agents/agy.md` | Antigravity だけへの指示（`reifu sync` が `.agents/rules/reifu-agent.md` に書き出す。仕様 015） |
| `.reifu.jsonc` | `links.targets: []`、`agents.gemini_context_file: "GEMINI.md"`（コミット f02e55e で追加した設定） |

ハードリンクで 1 つの中身を共有すると、エージェントごとに違う指示（フックの有無、自分で検証するかどうか）を書けない。また Git はハードリンクを保持しないため、`git clone` のたびに `reifu link` が必要だった。

2026-12-04 に実機で確かめたこと: Antigravity 1.5.22 は `AGENTS.md` と `GEMINI.md` の両方を読み、`@CORE.md` は展開しない。`.agents/rules/*.md`（`trigger: always_on` 付き）は読む。

本仕様では、`reifu new` / `reifu init` で新しく作るプロジェクトもこの構成で生成し、`reifu preset apply`・`reifu subagent init`・ランナーのプロンプトを CORE.md 構成に合わせる。既存のハードリンク構成のプロジェクトは、そのまま動き続ける。

## 2. 詳細仕様

### 2.1 生成するファイル（`reifu new` / `reifu init`）

`internal/template/embedded/common/AGENTS.md.tmpl` を次の 5 つのテンプレートに分ける。

| 出力先 | テンプレート | 中身 |
| :---- | :---- | :---- |
| `CORE.md` | `common/CORE.md.tmpl` | 旧 `AGENTS.md.tmpl` の本文（参照ドキュメント・安全ルール・行動規範・テストの回し方・`## Development commands`）。見出しは `# CORE.md — <name>`。SSOT の説明（旧「`CLAUDE.md` / `GEMINI.md` は `reifu link` で同期する」）を §2.2 のエージェント共通構成の説明に置き換える。エージェント固有のツール名・フックに依存する記述は書かない。 |
| `CLAUDE.md` | `common/CLAUDE.md.tmpl` | 「全エージェント共通の行動規範は `CORE.md` にある。必ず先に読み、従うこと。」・`@CORE.md` の行・`# Claude Code だけへの指示` と検証の指示（§2.3） |
| `AGENTS.md` | `common/AGENTS.md.tmpl`（書き換え） | 「作業を始める前に必ず `CORE.md` を読み、従うこと。本ファイルには Codex CLI だけへの指示を書く。」・`# Codex CLI だけへの指示` と検証の指示（§2.3）。`@` の取り込み行は書かない（Codex は展開しない）。 |
| `GEMINI.md` | `common/GEMINI.md.tmpl` | 「作業を始める前に必ず `CORE.md` を読み、従うこと。本ファイルには Gemini CLI だけへの指示を書く。」・`@CORE.md` の行・`# Gemini CLI だけへの指示` と検証の指示（§2.3） |
| `docs/agents/agy.md` | `common/agy.md.tmpl` | Antigravity だけへの指示（§2.4） |

* 5 つとも `agents.targets` に関係なく常に生成する（Antigravity は `agents.targets` に入らないが `AGENTS.md` と `GEMINI.md` を読む。入口のファイルは小さく、あっても害がない）。`--no-docs` でも生成する（行動規範はドキュメント雛形ではない）。
* 既存ファイルの扱いは今の `reifu init` と同じにする。`CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md` が既にあって中身が違えば `--force` なしではエラー（`initialize <path>: file exists (use --force)`）、`--force` で置き換える。`docs/agents/agy.md` は利用者の文書なので `--force` でも上書きしない（仕様 015 と同じ）。
* プリセット固有の `internal/template/embedded/agents/<preset>/` に `agy.md.tmpl` を置くことは禁止する（共通の `docs/agents/agy.md` と出力先が重なるため）。内蔵プリセットにないことをテストで確かめる。カスタムプリセットはテンプレートを持たないので影響しない。
* テンプレートの区切りは `[[ ]]` のまま。

### 2.2 CORE.md のエージェント共通構成の説明

`CORE.md` の旧 SSOT の引用ブロックを、次の内容に置き換える。

> **エージェント共通構成**: 本ファイル `CORE.md` に全エージェントが守る行動規範を書く。各エージェントの入口のファイル（Claude Code は `CLAUDE.md`、Codex CLI は `AGENTS.md`、Gemini CLI は `GEMINI.md`、Antigravity は `docs/agents/agy.md` から `reifu sync` で書き出す `.agents/rules/reifu-agent.md`）は、本ファイルを読ませたうえで、そのエージェントだけへの指示を足す。エージェントごとの違いは入口のファイルに書き、本ファイルには書かない。各エージェントの設定は `.reifu.jsonc` を編集して `reifu sync` で反映する。

### 2.3 入口のファイルの検証の指示（フックの有無）

`TemplateData` に `Hooks bool` を足し、`RenderOptions` に `NoHooks bool` を足す。`reifu new` / `reifu init` は `RenderOptions.NoHooks` に `--no-hooks || --no-settings` を渡す（`--no-settings` では `.claude/settings.json`・`.gemini/settings.json` を作らずフックが走らないため）。`Hooks` は次の両方を満たすとき `true`。

1. `RenderOptions.NoHooks` が偽（`--no-hooks` でも `--no-settings` でもない）。
2. どの OS でもフックが作られる: `hooks.verify_command` が空でない、または `verify_command_windows` と `verify_command_unix` の両方が空でない（`compiler.ResolveVerifyCommand` は OS 別の値がなければ共通の値に戻るため、片方の OS 別の値だけでは別の OS でフックがない。リポジトリは OS をまたいで共有されるので、どの OS でも走るときだけ「自動検証」と書く）。

検証の指示は、検証コマンドを決め打ちせず `.reifu.jsonc` の `hooks.verify_command` を指す（利用者が別のコマンドにできるため。内蔵プリセットの値は `reifu hook verify`）。以下の「検証コマンド」は「`.reifu.jsonc` の `hooks.verify_command` の検証コマンド（内蔵プリセットでは `reifu hook verify`）」と書く。

| ファイル | 条件 | 書く指示 |
| :---- | :---- | :---- |
| `CLAUDE.md` | `Hooks` かつ `agents.targets` に `claude` | 「**自動検証**: `.claude/settings.json` の `Stop` フックで、応答の終わりに検証コマンドが自動で走る。フックが失敗を返したら、その出力を読んで直す。」 |
| `CLAUDE.md` | 上記以外 | 「**自動検証はない**: 作業を終える前に検証コマンドを自分で回すこと。」 |
| `GEMINI.md` | `Hooks` かつ `agents.targets` に `gemini` | 「**自動検証**: `.gemini/settings.json` の `AfterAgent` フックで、応答の終わりに検証コマンドが自動で走る。…」 |
| `GEMINI.md` | 上記以外 | 「**自動検証はない**: …検証コマンドを自分で回すこと。」 |
| `AGENTS.md` | 常に | 「**自動検証はない**: Codex CLI には終了時の検証フックがない。作業を終える前に検証コマンドを自分で回すこと。」 |
| `docs/agents/agy.md` | 常に | §2.4 |

* 「自動検証」と書くのは、フックが確実に走る向きだけにする。判定が外れる場合は「自分で回す」側に倒す（余分に検証するだけで害はない。逆に「自動検証」と書いてフックがないと検証が抜ける）。
* `--no-hooks` / `--no-settings` は保存されない設定なので、あとで `reifu sync` でフックを足しても入口のファイルは書き換えない（自分で回す指示が残っても、二重に検証するだけで害はない）。あとで `hooks.verify_command` を空にした場合は「自動検証」の文が残るが、入口のファイルは利用者の文書なので reifu は書き換えない（`HOWTO.md` に、`hooks.verify_command` を変えたら入口のファイルの検証の指示も直すよう書く）。
* `reifu preset apply` は入口のファイルを書き換えない（§2.6）。

### 2.4 `docs/agents/agy.md` の中身

reifu リポジトリの `docs/agents/agy.md` と同じ趣旨の 3 項目を書く。

1. **最初に `CORE.md` を読む**: 全エージェント共通の行動規範は `CORE.md` にある。`GEMINI.md` の `@CORE.md` は agy では展開されないので、作業を始める前に `CORE.md` を自分で読み、従うこと。
2. **`AGENTS.md` と `GEMINI.md` の扱い**: agy はこの 2 つも読み込むが、「Codex CLI だけへの指示」と「Gemini CLI だけへの指示」はそれぞれのエージェント向けなので、本ファイルの指示を優先する。
3. **自動検証はない**: agy は `.gemini/settings.json` を読まないので `AfterAgent` フックは走らない。作業を終える前に検証コマンド（`.reifu.jsonc` の `hooks.verify_command`。内蔵プリセットでは `reifu hook verify`）を自分で回すこと。

`reifu new` / `reifu init`（`--no-settings` なし）は初回同期で `.agents/rules/reifu-agent.md`（`trigger: always_on` 付き）を書き出す。これは既存の `internal/syncer` の仕組み（仕様 015。agy の書き出しは `agents.targets` に関係なく行う）をそのまま使う。syncer に足すのは §2.10 の事前確認のための入力（まだディスクにない指示のソースを渡す手段）だけで、同期の判定規則は変えない。

### 2.5 生成する `.reifu.jsonc` の既定

* 内蔵プリセット 5 つ（`minimal` / `go-cli` / `rust-cli` / `ts-web` / `ts-electron`）の `links.targets` を `[]` にし、`agents.gemini_context_file: "GEMINI.md"` を足す。`links.mode` は `auto` のまま（スキルのリンクで使う）。
* `reifu new` / `reifu init` は、プリセット（カスタムプリセットを含む）の `agents.gemini_context_file` が空なら `"GEMINI.md"` を入れてから `.reifu.jsonc` を描く（`GEMINI.md` を生成するので、Gemini CLI に Codex 用の `AGENTS.md` を読ませない）。
* `reifu new` / `reifu init` は、`links.targets` に生成する入口のファイル（`CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`）が入っていればファイルを書く前にエラーにする（Exit 1）。メッセージにはパスと対処を入れる（例: `links.targets contains CLAUDE.md, which reifu now generates as an agent entry file; remove it from the preset's links.targets (use [])`）。旧内蔵プリセットを `reifu preset export` で書き出したカスタムプリセットが該当する。黙って外さない。
* `model.DefaultGeminiContextFile`（キー省略時の既定 `"AGENTS.md"`）は変えない。既存プロジェクトの `.reifu.jsonc` にはこのキーがなく、変えると既存の `.gemini/settings.json` が書き換わるため。

### 2.6 `reifu preset apply`

* `## Development commands` の節を書き換える先を、次の順に選ぶ。
  1. `CORE.md` が通常ファイルで `## Development commands` の見出しを持てば `CORE.md`。
  2. それ以外で `AGENTS.md` が見出しを持てば `AGENTS.md`（ハードリンク構成の既存プロジェクト）。
  3. どちらもなければスキップし、`skipped` に `CORE.md`（`CORE.md` があるとき）または `AGENTS.md` を入れる。テキスト出力の理由は今と同じ「Development commands の見出しがありません」。
* 新しい節は、書き換え先に関係なく新プリセットで描いた `CORE.md` から取り出す（中身は旧 `AGENTS.md.tmpl` と同じ節。テンプレートを分けたあとの `AGENTS.md` には節がないため）。
* 新しく描いた `CORE.md` から節を取り出せないときは、書き換え先を書き換えずスキップする（今のコードは取り出せないと空の節で置き換え、既存の節を消してしまう。これを禁止する）。
* 書き換え先が `AGENTS.md` のときだけ、今と同じく `links.targets` のリンクを張り直す。`CORE.md` のときはリンクを張り直さない。
* **委譲ルールの描き直し**: `subagent init` 済みの委譲ルールの節（`## サブエージェント自動委譲ルール（Orchestrator 運用）`）を描き直す先は §2.7 と同じ選び方（`CORE.md` が通常ファイルとしてあれば `CORE.md`、なければ `AGENTS.md`）にする。条件は今と同じ（節が前のプリセットの描画と同じときだけ新しいプリセットの内容に置き換え、利用者が直していれば残す）。Development commands と委譲ルールが同じファイルにあるときは、両方の書き換えを 1 つの書き込みにまとめる（今と同じ）。描き直し先が `AGENTS.md` のときだけリンクを張り直す。
* `CLAUDE.md`・`AGENTS.md`・`GEMINI.md`（入口のファイル）と、`CORE.md` の Development commands・委譲ルールの節以外は書き換えない（古い構成で `AGENTS.md` が書き換え先のときは `AGENTS.md` の同じ 2 つの節だけ）。
* `docs/agents/` の追加は今と同じく「ないファイルだけ書く」が、共通テンプレートの `docs/agents/agy.md` は対象にしない（`CORE.md` のない既存プロジェクトに「`CORE.md` を読め」という指示を足さないため）。プリセット固有の `docs/agents/<agent>.md`（例: `ts-electron` の `codex.md`）だけを扱う。

### 2.7 `reifu subagent init`

* 委譲ルール（`## サブエージェント自動委譲ルール（Orchestrator 運用）`）の追記先を、`CORE.md` が通常ファイルとしてあれば `CORE.md`、なければ `AGENTS.md` にする。どちらもなければ今と同じくスキップし `skipped` に `AGENTS.md` を入れる。
* 既存の節の検出・`--force` での置き換え・追記の規則は今と同じ（対象ファイルだけを見る）。
* 追記先が `AGENTS.md` のときだけ `links.targets` のリンクを張り直す。

### 2.8 `reifu link` の位置づけと既存プロジェクトとの互換

* `reifu link` は残す。役割は (1) `.agents/skills/` から `.claude/skills/<name>` へのスキル単位のリンク、(2) `links.targets` がある既存プロジェクトの `AGENTS.md` からのリンク、の検証と再構築。リンク元は今と同じ `AGENTS.md`。
* CORE.md 構成（`links.targets: []`）では (1) だけを行う。`reifu link --check` はスキルのリンクだけを確かめ、Exit 3 はスキルのリンク切れのときだけになる。内蔵プリセットの `strict_allow_commands` の `reifu link --check` と `minimal` の `Link check` ステップは残す。
* `links.targets` が空のとき、`reifu link`（`--check` なし）は `AGENTS.md` がなくてもエラーにせず、スキルのリンクだけを再構築する（今は `read AGENTS.md: file does not exist` で止まる）。`links.targets` があるときは今と同じく `AGENTS.md` を必須にする。
* `.reifu.jsonc` がないときの既定（`links.targets: ["CLAUDE.md", "GEMINI.md"]`）は変えない（既存の挙動の互換）。
* `protectedLinkPaths` に `CORE.md` を足し、`links.targets` に `CORE.md` を書くと `link`・`init`・`preset apply`・`subagent init` で拒否する。
* `reifu help` の `link` の説明を「Verify or rebuild skill links and links.targets (legacy AGENTS.md links)」の趣旨に、`subagent` の説明を「…delegation rules in CORE.md (AGENTS.md in older projects)」の趣旨に直す。
* **互換**: ハードリンク構成の既存プロジェクト（`links.targets: ["CLAUDE.md", "GEMINI.md"]`、`CORE.md` なし、`gemini_context_file` なし）は、`reifu sync`・`reifu link`・`reifu status`・`reifu preset apply`・`reifu subagent init`・`reifu run` がこれまでどおり動く。既存の `.reifu.jsonc` も既存のファイルも書き換えない。
* **移行手段**: 自動移行のコマンドは作らない（YAGNI。`AGENTS.md` に利用者が書き足した内容の振り分けを機械では決められない）。`HOWTO.md` に手動の移行手順を書く。
  1. `AGENTS.md` の中身を `CORE.md` に移し、エージェント固有の記述を各入口のファイルへ移す。
  2. `CLAUDE.md`・`GEMINI.md`（ハードリンク）を消し、入口のファイルとして書き直す（`reifu new` で作った別のプロジェクトの雛形を参考にする）。`AGENTS.md` を Codex 用の入口のファイルに書き直す。
  3. 必要なら `docs/agents/agy.md` を作る。
  4. `.reifu.jsonc` を `links.targets: []`・`agents.gemini_context_file: "GEMINI.md"` にして `reifu sync`。
  5. `reifu link --check` で確かめる。

### 2.9 ランナー・プロンプトの `AGENTS.md` 参照の見直し

| 箇所 | 変更 |
| :---- | :---- |
| `internal/runner/verdict.go` のレビュー指示 | 「`AGENTS.md` のテスト方針」→「`CORE.md`（ない場合は `AGENTS.md`）のテスト方針」。既存プロジェクトでも動くため両方を書く。 |
| `internal/runner/lessons.go` の抽出指示 | 「`AGENTS.md` 等の単なる言い換え」→「`CORE.md`・`AGENTS.md` 等の単なる言い換え」 |
| `internal/runner/gate.go`・`instructions.go` のコメント | `AGENTS.md` → `CORE.md`（古い構成では `AGENTS.md`） |
| `internal/template/embedded/prompts/phase0.md.tmpl`・`review.md.tmpl` | `AGENTS.md` → `CORE.md`。新しいプロジェクトと同時に生成するので `CORE.md` だけを書く。 |
| `internal/template/embedded/prompts/add_feature.md.tmpl`・`spec_review.md.tmpl` | `AGENTS.md` → 「`CORE.md`（ない場合は `AGENTS.md`）」（下記の理由） |
| `internal/template/embedded/docs_prompts/stage1〜3*.md` | `AGENTS.md` → `CORE.md`（reifu リポジトリの `docs/prompts/` と同じ文面） |
| `internal/template/embedded/docs/03_architecture.md.tmpl` のディレクトリ構成 | `AGENTS.md` の 1 行を `CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`・`docs/agents/agy.md` の構成に直す |
| `internal/template/embedded/agents/ts-electron/codex.md.tmpl` | 「`AGENTS.md` に足す」→「共通の行動規範（`CORE.md`）に足す」 |

* `reifu feature` / `reifu spec review` が古いプロジェクト向けに `FeatureGuide` で描くプロンプトも同じテンプレートなので `CORE.md` を指す。古いプロジェクトでは `CORE.md` がないが、プロンプトは `prompts/` にあればそちらが使われるため、影響は `prompts/` のない古いプロジェクトに限られる。このため `add_feature.md.tmpl` と `spec_review.md.tmpl` の参照は「`CORE.md`（ない場合は `AGENTS.md`）」と書く。

### 2.10 セキュリティ・エッジケース

* 書き込みは今と同じく `fsx.WriteNewFileAtomic` / `fsx.WriteFileAtomic`・`.reifu.lock`・パス境界検証を通す。新しい書き込み先はすべて固定の相対パス。
* **既存の `.agents/rules/reifu-agent.md` と `reifu init`**: これまで `docs/agents/agy.md` がなければ、reifu が記録していない `.agents/rules/reifu-agent.md` は無視されていた。今後は `agy.md` を必ず用意するので、利用者が置いた中身の違う `.agents/rules/reifu-agent.md` はドリフトになる。雛形を書いたあとの初回同期で Exit 2 にならないよう、ファイルを書く前の事前確認（今の dry-run の同期）で次のように扱う。
  * 事前確認の同期には、書き込み後の `docs/agents/agy.md` の中身（既にあればディスクの中身。`--force` でも上書きしないため。なければ生成する雛形）を指示のソースとして渡す。syncer にはこのための入力（例: `syncer.Options` に、まだディスクにない指示のソースを渡す項目）を足し、ソースの読み方以外の判定は変えない。
  * `--force` なしでドリフトになるときは、ファイルを 1 つも書かずに `initialize .agents/rules/reifu-agent.md: file exists (use --force)` で Exit 1 にする（他の既存ファイルと同じ文面・終了コード。`--dry-run` でも同じエラー）。
  * `--force` のときは、今と同じく初回同期（`Force`）で上書きする。
  * 中身が書き出す内容と同じなら、そのまま通す。`--no-settings` では同期しないので確かめない。
  * `reifu new` は既存ディレクトリを使わないので対象外。
* `CORE.md` などがプロジェクト外を指すシンボリックリンクなら、今の `readRegular` / 境界検証で拒否する。
* `CLAUDE.md` が既存プロジェクトで `AGENTS.md` へのハードリンクのまま `reifu init --force` した場合、アトミック置換でリンクが切れて独立した入口のファイルになる（`AGENTS.md` の中身は `AGENTS.md` の置き換えで別途書かれる）。リンク先の中身を壊さないことをテストで確かめる。
* `--json` の出力は今と同じく JSON だけ。`files` に新しいファイルが入る。

## 3. 設計書の更新

`docs/design/01_project_overview.md`・`02_data_modeling.md`・`03_architecture.md` は本仕様の作成時に更新済み（ADR-027）。

## 4. 受け入れ基準チェックリスト

### 4.1 テンプレート・生成（Phase 38）

- [x] `template.Render`（Docs あり・なし）が `CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`・`docs/agents/agy.md` を返す。
- [x] `CORE.md` に参照ドキュメント・3 層アーキテクチャ・テストの回し方の規則・`## Development commands` とエージェント共通構成の説明があり、`reifu link` で同期する旨の旧 SSOT 文・`Stop`・`AfterAgent` の語がない。
- [x] `CLAUDE.md` と `GEMINI.md` に `@CORE.md` の行があり、`AGENTS.md` にはない。3 つとも `CORE.md` を先に読む指示を持つ。
- [x] `Hooks` が真で対象に `claude` / `gemini` があるとき、`CLAUDE.md` に `Stop` フック、`GEMINI.md` に `AfterAgent` フックの指示が入る。`NoHooks`・`verify_command` が空・対象外のときは「自分で回す」指示になる。`AGENTS.md` は常に「自分で回す」指示。
- [x] `verify_command` が空で `verify_command_windows` だけ（または `verify_command_unix` だけ）が設定されているときは「自分で回す」指示、両方が設定されているときは「自動検証」の指示になる。
- [x] 入口のファイルと `docs/agents/agy.md` の検証の指示が `hooks.verify_command` を指す（`reifu hook verify` は内蔵プリセットの値として書く）。
- [x] `docs/agents/agy.md` に `CORE.md` を自分で読む・`AGENTS.md`/`GEMINI.md` の扱い・自分で検証する、の 3 項目がある。
- [x] 内蔵プリセット 5 つで `links.targets` が `[]`、`agents.gemini_context_file` が `"GEMINI.md"`。内蔵プリセットの `agents/<preset>/` に `agy.md.tmpl` がない。
- [x] 生成した `prompts/*.md`・`docs/prompts/stage*.md`・`docs/design/03_architecture.md` の行動規範の参照が `CORE.md` を指す（`add_feature`・`spec_review` は「`CORE.md`（ない場合は `AGENTS.md`）」）。
- [x] `reifu new <dir>` で 5 つのファイルと `.agents/rules/reifu-agent.md`（`trigger: always_on`）ができ、`CLAUDE.md`・`GEMINI.md` が `AGENTS.md` へのリンクでない（`os.SameFile` が偽）。`.gemini/settings.json` の `context.fileName` が `GEMINI.md`。
- [x] `reifu new --no-hooks` で `CLAUDE.md`・`GEMINI.md` が「自分で回す」指示になる。`--no-settings` でも `CLAUDE.md`・`GEMINI.md` が「自分で回す」指示になり、`.agents/rules/reifu-agent.md` を作らない。
- [x] `reifu new --dry-run --json` の `files` に 5 つのファイルが入り、`links` が空。
- [x] `gemini_context_file` が空のカスタムプリセットで `reifu new` すると、`.reifu.jsonc` に `"gemini_context_file": "GEMINI.md"` が入る。
- [x] `links.targets: ["CLAUDE.md", "GEMINI.md"]` のカスタムプリセットで `reifu new` / `reifu init` すると Exit 1 で、メッセージにパスと `links.targets` の対処が入り、ファイルを 1 つも書かない。
- [x] 既存の `CLAUDE.md` があるディレクトリで `reifu init` は `--force` なしでエラー、`--force` で置き換える。既存の `docs/agents/agy.md` は `--force` でも残る。`CLAUDE.md` が `AGENTS.md` へのハードリンクのときの `--force` で、置き換え後の `CLAUDE.md` と `AGENTS.md` がそれぞれ新しい雛形の中身になる。
- [x] reifu が記録していない、中身の違う `.agents/rules/reifu-agent.md` があるディレクトリで `reifu init`（`--dry-run` を含む）は、ファイルを 1 つも書かずに Exit 1 で `initialize .agents/rules/reifu-agent.md: file exists (use --force)` を出す。`--force` では上書きして Exit 0。中身が書き出す内容と同じなら `--force` なしで Exit 0。`--no-settings` では確かめずに Exit 0。

### 4.2 `preset apply`・`subagent init`（Phase 38）

テンプレートの分割と同時に変えないと、`AGENTS.md` の節の取り出し元がなくなり既存の節を消すため、Phase 38 で扱う。

- [x] CORE.md 構成のプロジェクトで `reifu preset apply` が `CORE.md` の `## Development commands` だけを書き換え、入口のファイルと `CORE.md` のほかの節を変えない。`--dry-run --json` の `files` に `CORE.md` が入り `AGENTS.md` が入らない。
- [x] ハードリンク構成のプロジェクト（`CORE.md` なし、`links.targets` あり、`AGENTS.md` に節あり）で `reifu preset apply` が今までどおり `AGENTS.md` の節を新しいプリセットの内容（新しく描いた `CORE.md` から取り出した節）に書き換えてリンクを張り直し、`AGENTS.md` の節を消さない。
- [x] `CORE.md` に見出しがなく `AGENTS.md` にあるときは `AGENTS.md`、どちらにもないときはスキップで `skipped` に `CORE.md` が入る。
- [x] `reifu preset apply` は `docs/agents/agy.md` を新たに作らない。`ts-electron` への切り替えでは今までどおり `docs/agents/codex.md` を作る。
- [x] CORE.md 構成で `subagent init` 済みのとき、`reifu preset apply` が `CORE.md` の委譲ルールを新しいプリセットの内容にし、`AGENTS.md` を変えない。委譲ルールを利用者が直していれば残す。ハードリンク構成では今までどおり `AGENTS.md` の委譲ルールを描き直す。
- [x] `reifu subagent init` が CORE.md 構成では `CORE.md` に委譲ルールを追記し、`AGENTS.md` を変えない。`--force` で `CORE.md` の既存の節を置き換える。ハードリンク構成では今までどおり `AGENTS.md` に追記してリンクを張り直す。

### 4.3 `link`・ランナー・ドキュメント（Phase 39）

- [x] `links.targets: ["CORE.md"]` を `reifu link` が拒否する（Exit 1）。
- [x] CORE.md 構成で `reifu link --check` がスキルのリンクだけを確かめ、スキルがなければ Exit 0。
- [x] `links.targets: []` で `AGENTS.md` がないとき、`reifu link` が Exit 0 でスキルのリンクを再構築する。`links.targets` があって `AGENTS.md` がないときは今までどおりエラー。
- [x] `verdict.go` のレビュー指示に「`CORE.md`（ない場合は `AGENTS.md`）」、`lessons.go` の抽出指示に「`CORE.md`・`AGENTS.md` 等」が入る。
- [x] `reifu help` の `link`・`subagent` の説明が新しい位置づけになっている。
- [x] `README.md`・`HOWTO.md` のディレクトリ構成・SSOT の説明・`reifu link` の説明・`subagent init`・`preset apply` の説明が CORE.md 構成になり、`HOWTO.md` に既存プロジェクトの手動移行手順（§2.8）と、`hooks.verify_command` を変えたら入口のファイルの検証の指示も直すこと（§2.3）がある。例示値に実ユーザー名・個人情報を使わない。
- [x] 全テストが実時間を待たずに通る。

## 5. 手動確認（自動テストにしない）

- [ ] `reifu new` で作ったプロジェクトで、Claude Code・Codex CLI・Gemini CLI・Antigravity をそれぞれ起動し、`CORE.md` の規範に従っていること（例: 「CORE.md の 1 章の見出しを答えて」）を確かめる。
