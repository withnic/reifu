# ADR-014: プリセットは Phase 0 のあとで利用者が切り替える

Date: 2026-11-29

## Status

Accepted

## Context

作る時点では何を作るかが決まっていない。プリセットは許可コマンドと検査のコマンドを決めるので、エージェントに切り替えさせるべきではない。`CORE.md`（古い構成では `AGENTS.md`）は Phase 0 以降に利用者やエージェントが書き足す。設定を整形し直すとコメントが消える。

## Decision

* `minimal` で作って Phase 0 で決める流れを用意する。勧めは `docs/design/01_project_overview.md` の `<!-- reifu:preset=<name> -->` に残す。
* `reifu preset apply*` を全プリセットの `deny_commands` に入れる。切り替えは利用者が `reifu preset apply` で行う。
* 切り替えで変えるのはプリセットで決まるキーだけにし、利用者が決めた `sandbox`・`scan`・`runner`・エージェント・リンクは残す。`deny_commands` は安全側に合わせる。元の設定を `.reifu.jsonc.bak` に保存する。
* `CORE.md`（古い構成では `AGENTS.md`）は `## Development commands` の節だけを置き換える（ADR-027）。プロンプトは生成したときと同じ中身のときだけ描き直す。

## Consequences

* プリセットの勧めを設計書と一緒にレビュー・コミットできる。
* エージェントが許可コマンドと検査のコマンドを切り替えられない。
* 利用者やエージェントが書き足した内容と、整形し直しで消えるコメントを失わない。
