# ADR-015: 共通の決まりにエージェントごとの追加を足す

Date: 2026-11-29

## Status

Accepted

## Context

Codex の Windows サンドボックスの中では Electron の `sandbox: true` が起動できず、サンドボックスのない Claude Code では起動できる。エージェントの違いに合わせる必要がある。

2026-11-29 にこの PC で確かめた書き出し先: Claude Code 2.1.332 は `.claude/rules/*.md` を `claude -p` でも、信頼していないフォルダーでも読んだ。Antigravity 1.5.20 は `.agents/rules/*.md` を、front matter の `trigger: always_on` があるときだけ headless で読んだ（ないと読まない）。

Codex は `.codex/config.toml` の `developer_instructions` で足せるが、プロジェクトを信頼していないと読まれず（ADR-013）、64 KiB までの文字列を TOML に埋めて管理することになる。Gemini CLI 0.71.1 はこの PC では Gemini Code Assist の終了で動かず確かめられなかった。

## Decision

* 共通の `AGENTS.md`・`.reifu.jsonc` は変えずに、`docs/agents/<agent>.md`（命令）と `agents.overrides`（制限）を足す。`CLAUDE.md`・`GEMINI.md` のハードリンクは変えない。
* Codex と Gemini CLI は、ランのプロンプトの最後に足す。
* 上書きは追加を基本にし、共通の deny は外せないようにする。許可を外す（`remove_allow_commands`）のは、そのエージェントに危ないコマンドを止めたいときの補助に限る。
* 書き出したファイルは skills・Codex の rules と同じく、記録した SHA-256 と違えばドリフトとして止める。`docs/agents/` は利用者の文書なので、`reifu init --force` でも上書きしない。

## Consequences

* Codex と Gemini CLI への追加は、対話で起動したときには効かない。
* Gemini CLI 0.71.1 は、信頼していないフォルダーでは headless の起動を拒否した（`Gemini CLI is not running in a trusted directory`）。信頼は別の仕様で扱う。
