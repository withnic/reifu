# 027_remove_agy_guard — ほかの AI から agy を動かす防止をやめる

## 1. 背景・目的

021 では、Antigravity（`agy`）の規約がほかの AI やツールの中から個人のログインで agy を動かすことを禁じていたため、agy 以外のエージェントの設定と `AGENTS.md` でそれを止めた。2026-12-01 に規約が変わり、ほかのエージェントからの起動は禁止でなくなった。残すと、要らない deny・警告・決まりが各プロジェクトに残り続け、負債になるので取り除く。

## 2. スコープ

### In-Scope
* 021 で足したものをすべて取り除く
  * `ForAgent` が agy 以外の設定に足していた deny（`agy`・`reifu run` で agy を担当に指定する形、既定の担当が agy のときの `reifu run`）
  * ほかの AI の中から agy を使うランを始めたときの警告（`internal/runner/agy_caller.go`）
  * `AGENTS.md` のひな形と reifu 自身の `AGENTS.md` の「agy を動かさない」
  * README・HOWTO・設計書の記述（設計書は ADR-021 を ADR-024 に置き換える）
* reifu 自身の Claude・Codex・Gemini の設定から、その deny を `reifu sync` で消す

### Out-of-Scope
* 既存のプロジェクトの `AGENTS.md`（reifu は上書きしない。要らなければ利用者が消す）
* 適用した deny が変わったら設定を書き直す仕組み（e69ac8c）。既存のプロジェクトから deny を消すのに使うので残す

## 3. 詳細仕様

* 既存のプロジェクトは、新しい reifu で `reifu sync` すると、設定から agy の deny が消える（前の sync で適用した deny と今の deny が違うので書き直す）。

## 4. 受け入れ基準

- [x] agy 以外の設定に agy の deny が入らない（既存のテストを 021 の前の期待に戻す）
- [x] ガードを入れた reifu が書いた設定から、次の `reifu sync` で agy の deny が消える（テスト）
- [x] 新しく作るプロジェクトの `AGENTS.md` に「agy を動かさない」が入らない（テスト）
- [x] ほかの AI の中から agy を使うランを始めても警告を出さない（警告のコードとテストを削除）
