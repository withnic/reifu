# 026_layered_architecture — 共通アーキテクチャ規約（言語標準レイアウト × 3 層）を入れる

## 1. 背景・目的

作るプロジェクトの構成が、エージェントによってばらばらになる。ロジックがファイル・プロセス・UI と混ざると、テストで偽の実装に差し替えられず（025 の「実時間を待たない」も守りにくい）、直すときの影響も読みにくい。AI エージェントのコンテキスト効率と保守性のため、全プロジェクトを「言語標準のエントリーポイント」×「機能ごとの縦割り（`features/`）× 3 層（Presentation → Core ← Infra）」で作る。規約の本文は利用者が用意したもの（2026-12-01）を正本とする。

## 2. スコープ

### In-Scope
* 新しく作るプロジェクトに `docs/design/04_architecture_rules.md`（共通アーキテクチャ規約）を全プリセットで出す。本文は利用者の規約に、次の 2 つを足したもの
  * §4-5「`shared/` を物置にしない」（2 つ以上の機能が使う基盤だけを置く）
  * §5「依存の向きを機械で検査する」（Go は標準ライブラリだけのアーキテクチャのテスト、Rust は Core を別クレートに分けて `clippy.toml` の `disallowed-*` で禁止、TypeScript は dependency-cruiser とリンターの console 禁止）
* `AGENTS.md` のテンプレートに規約の要約を足し、参照ドキュメントに 04 を加える（04 は書き換えない）
* `docs/design/03_architecture.md` のテンプレートの §2 に、プリセットに合う規約の節（`go-cli` は A、`rust-cli` は B、`ts-electron`・`ts-web` は C、`minimal` は Phase 0 で決めた言語の節）を書く
* `prompts/phase0.md`（Phase 1 に §5 の検査を入れる）と `prompts/review.md`（3 層・`shared/`・§5 の検査を確かめる）のテンプレート

### Out-of-Scope
* reifu 自身の構成（reifu は `internal/sysenv`・`internal/fsx` に環境依存を隔離する別の決まりで作られている）
* 既存のプロジェクトの書き換え（reifu はこれらのファイルを上書きしない。必要なら利用者が 04 を足す）
* 検査のコードを reifu が生成すること（Phase 1 でエージェントが作る）

## 3. 詳細仕様

* 規約の本文（§1〜§4）は利用者の規約のまま変えない。足すのは §4-5 と §5 だけ。
* `AGENTS.md` の要約: 依存の向き、Core が扱ってはいけないもの、Presentation は薄く、Infra に業務判断を書かない、4 層以上に分けない、`shared/` の決まり、§5 の検査を緩めない、詳細は 04。

## 4. 受け入れ基準

- [x] 新しく作るプロジェクトに `docs/design/04_architecture_rules.md` が出る（全プリセット、テスト）
- [x] `AGENTS.md` に要約と 04 への参照が入り、`review.md` が 3 層・`shared/`・§5 の検査を確かめる（テスト）
- [x] `03_architecture.md` にプリセットに合う規約の節が書かれる（テスト）
- [x] `phase0.md` が Phase 1 に §5 の検査を入れるよう求める（テスト）
