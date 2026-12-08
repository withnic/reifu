# ADR-027: 行動規範を CORE.md に置き、エージェントごとの入口のファイルを分ける

Date: 2026-12-04

## Status

Accepted

## Context

`AGENTS.md` を正本に `CLAUDE.md`・`GEMINI.md` をハードリンクすると、エージェントごとに違う指示（Claude Code と Gemini CLI には検証フックがあり、Codex CLI と Antigravity にはない）を書けない。Git はハードリンクを保持しないので、`git clone` のたびに `reifu link` も要る。reifu リポジトリ自身はコミット 5470d44 で CORE.md 構成に移した。

**Antigravity**: 2026-12-04 に Antigravity 1.5.22 で確かめた。`AGENTS.md` と `GEMINI.md` の両方を読み、`@CORE.md` は展開しない。`.agents/rules/*.md`（`trigger: always_on`）は読む。

`AGENTS.md` に書き足された内容の振り分けは機械で決められない。

## Decision

* `reifu new` / `reifu init` は `CORE.md`（共通の行動規範）と入口のファイル `CLAUDE.md`（`@CORE.md`）・`AGENTS.md`（読む指示だけ。Codex は `@` を展開しない）・`GEMINI.md`（`@CORE.md`）・`docs/agents/agy.md` を生成し、`.reifu.jsonc` を `links.targets: []`・`agents.gemini_context_file: "GEMINI.md"` にする。入口のファイルは `agents.targets` に関係なく常に作る。検証の指示はフックの有無（`--no-hooks`・`--no-settings`・どの OS でもフックが作られるか（`verify_command`、または OS 別の 2 つの両方）・対象エージェント）で出し分け、判定が外れるときは「自分で回す」側に倒す。文面は検証コマンドを決め打ちせず `hooks.verify_command` を指す。
* **Antigravity**: ADR-015 の `docs/agents/agy.md` → `.agents/rules/reifu-agent.md` で「`CORE.md` を自分で読む」「ほかのエージェント向けの節より本ファイルを優先する」「自分で検証する」を伝える。
* **書き換え先**: `reifu preset apply`（Development commands の節と、前の描画のままの委譲ルール）と `reifu subagent init`（委譲ルール）は `CORE.md` を書き換える。`CORE.md` がない（または節がない）古い構成では今までどおり `AGENTS.md` を書き換えてリンクを張り直す。新しい節は書き換え先に関係なく新しく描いた `CORE.md` から取り出し、取り出せなければ書き換えない。テンプレートの分割と書き換え先の変更は同じフェーズで行う。
* **既存の `.agents/rules/reifu-agent.md`**: 書く前の事前確認の同期に書き込み後の `agy.md` の中身を渡し、`--force` なしなら他の既存ファイルと同じく `file exists (use --force)` で止める。`preset apply` は共通の `docs/agents/agy.md` を足さない。
* **互換と移行**: 古い構成は書き換えず、そのまま動かす。`agents.gemini_context_file` の省略時の既定は `AGENTS.md` のまま。`reifu link` はスキルのリンクと古い構成のリンクのために残す。自動移行のコマンドは作らず `HOWTO.md` に手動の手順を書く。旧内蔵プリセットを書き出したカスタムプリセット（`links.targets` に `CLAUDE.md` など）は、黙って外さずに `new` / `init` をエラーにして対処を示す。
* **ランナーのプロンプト**: レビュー・知見抽出の指示は古い構成でも使うので「`CORE.md`（ない場合は `AGENTS.md`）」と書く。生成するプロンプトは `CORE.md` を指す（`prompts/` のない古いプロジェクトでも使う `add_feature`・`spec_review` は両方を書く）。

## Consequences

* 判定が外れるときに「自分で回す」側に倒すので、「自動検証」と書いてフックがないために検証が抜けることがない。
* 新しい節を取り出せなければ書き換えないので、空の節で置き換えて既存の節を消すことがない。
* `reifu init` は `docs/agents/agy.md` を必ず用意するので、利用者が置いた中身の違う `.agents/rules/reifu-agent.md` はドリフトになる。事前確認で止めることで、雛形を書いたあとに止まらない。
* `preset apply` が `docs/agents/agy.md` を足さないので、`CORE.md` のないプロジェクトに読めない指示を足さない。
