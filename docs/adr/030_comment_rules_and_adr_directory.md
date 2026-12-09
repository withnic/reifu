# ADR-030: 生成する CORE.md にコメントのルールを置き、判断は docs/adr/ に分ける

Date: 2026-12-09

## Status

Accepted

## Context

生成したプロジェクトのエージェントは、関数の上の長い説明・書き方の説明・変更前後の説明をコメントに残しがちで、コードと食い違いやすい。判断の理由を残す場所がなく、コメントや `03_architecture.md` の「設計判断・ハマりどころメモ（ADR）」に混ざっていた。

`preset apply` と `subagent init` は次の `## ` 見出しまでを節とみなす。`init --force` は利用者の文書を消す。

## Decision

* `CORE.md.tmpl` の §4 と `## Development commands` の間に `## 5. コードのコメント`（関数の上は 2 行まで・補足は直上に 1 行・変更前後や書き方の説明を書かない・古いコメントを同じ変更で直す・マジックナンバーを定数にする・判断は ADR へ）を置く。`--no-docs` でないとき `docs/adr/README.md`（命名 `NNN_<topic>.md`・置き換えの運用・テンプレート）を生成する。`03_architecture.md` は今の構成（結果）と §6 の落とし穴・環境制約だけにし、判断は ADR に書いて番号で参照する。
* **節の位置**: §5 を `## Development commands` の前に置き、Development commands を最後の節のまま保つ。
* **既存プロジェクト**: `preset apply` は §5 を足さず、`docs/adr/` も作らない。`init --force` は勧めず、同じプリセットで作った雛形から写す手動の手順を `HOWTO.md` に書く（ADR-027 の移行と同じ考え方）。
* **ADR の形式と reifu 自身**: ADR は一般的な Michael Nygard の形式（Status / Context / Decision / Consequences）にそろえる。reifu 自身の ADR-001〜030 も `03_architecture.md` から `docs/adr/` に番号のまま 1 件 1 ファイルで移し、生成物と置き方をそろえる（仕様 036 §2.8）。

## Consequences

* Development commands が最後の節のまま保たれるので、`preset apply` と `subagent init` の節の置き換えが §5 を巻き込まない。
* 既存プロジェクトには自動では §5 も `docs/adr/` も入らず、利用者が手で写す。
* 生成物と reifu 自身で ADR の置き方がそろう。
