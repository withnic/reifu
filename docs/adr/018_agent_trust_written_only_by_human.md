# ADR-018: どのエージェントの信頼も、人の操作でだけ書く

Date: 2026-11-30

## Status

Accepted

## Context

Claude Code は信頼していないフォルダーで `permissions.allow` を無視し、Gemini CLI（`folderTrust` が有効なとき）は `.gemini/settings.json` を読まない。信頼はエージェントの利用者ごとの JSON にある。`~/.claude.json` は動いている Claude Code が自分の内容で書き戻す。利用者が差し替えたコマンド（`is_custom`）は、どの設定を読むかが分からない。

## Decision

* Codex（ADR の 013）と同じく、reifu は信頼を確かめて注意を出し、書くのは `reifu trust` を人が実行したときだけにする。全プリセットの deny に `reifu trust*` を入れる。
* ほかのキーと並びを保ち、該当の項目だけを足して、2 文字の字下げで書き直す（エージェントが書く形と同じ）。`~/.claude.json` は書いたあとに読み直し、消えていれば 1 回だけやり直して、それでも消えていれば Claude Code を閉じるよう伝えて失敗にする。
* パスは区切りを `/` にそろえ、Windows と macOS では大文字小文字を区別せずに比べる。親フォルダーの信頼も効く。Gemini CLI は、近いほうの規則（`TRUST_PARENT` はキーの親フォルダー）を優先する。
* ランの担当のうち、利用者が差し替えたコマンド（`is_custom`）は確かめない。

## Consequences

* エージェントが自分で信頼を書いて制限を外すことはできない。
* 動いている Claude Code が書き戻して信頼が消えた場合も、気づかずに進まない。
