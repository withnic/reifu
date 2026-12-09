# ADR-024: ほかの AI から agy を動かす防止をやめる

Date: 2026-12-01

## Status

Accepted

## Context

ADR-021 の防止（agy 以外の設定への deny、既定の担当が agy のときの `reifu run` の deny、`AGENTS.md` の「agy を動かさない」、ほかの AI の中から agy を使うランを始めたときの警告）を入れていたが、Antigravity の規約が変わり、ほかのエージェントからの起動が禁止でなくなった。

## Decision

* ADR-021 の防止を取り除く。

## Consequences

* 残すと、要らない deny と警告が各プロジェクトに残り続けるが、それがなくなる。
* 既存のプロジェクトの設定に書かれた deny は、新しい reifu で `reifu sync` すると消える（適用した deny が変わると設定を書き直す）。`AGENTS.md` の決まりは reifu が上書きしないので、要らなければ手で消す。
