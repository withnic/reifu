---
trigger: always_on
---
<!-- reifu: generated from docs/agents/agy.md. Edit the source and run reifu sync. -->

# Antigravity（agy）だけへの指示

* **最初に `CORE.md` を読む**: 全エージェント共通の行動規範は `CORE.md` にある。`GEMINI.md` の `@CORE.md` は agy では展開されないので、作業を始める前に `CORE.md` を自分で読み、従うこと。
* **`AGENTS.md` と `GEMINI.md` の扱い**: agy はこの 2 つも読み込むが、`AGENTS.md` の「Codex CLI だけへの指示」と `GEMINI.md` の「Gemini CLI だけへの指示」はそれぞれのエージェント向けなので、本ファイルの指示を優先する。
* **自動検証はない**: agy は `.gemini/settings.json` を読まないので、`AfterAgent` フックは走らない。作業を終える前に、`CORE.md` 5 章の検証コマンド（`reifu hook verify` か `gofmt -s -w . && go vet ./... && go test -count=1 ./...`）を自分で回すこと。

## サブエージェント自動委譲ルール（Orchestrator 運用）

通常の機能実装・単体テスト作成・定型リファクタリングは Orchestrator のまま実行する。以下のトリガーに該当したときだけ、自分で試行錯誤せず `.agents/agents/neon-specialist.md`（`neon-specialist`）へ委譲する。

### 委譲トリガー（Go / reifu）

1. **連続失敗時のエスカレーション（必須）**: 同一テストスイートまたはビルド修正が **2 回連続で失敗** した時点（Level 1 の 3 回目に入る前）。
2. **アーキテクチャ・I/F 設計の変更**: 3 ファイル以上にまたがる公開 I/F 変更、または環境隔離層（`internal/sysenv`・`internal/fsx`）とドメイン層（`internal/syncer`・`internal/compiler`・`internal/runner`）にまたがる構造・永続化スキーマ変更。
3. **並行処理・排他制御の難解なバグ**: `-race` データ競合、goroutine リーク、デッドロック、`.reifu.lock` / `.reifu/run.lock` 競合、子プロセスツリー停止の調査。

### 委譲時のコンテキスト圧縮プロトコル

会話履歴全体を丸投げせず、以下の 4 項目だけをプロンプトにまとめて渡す：

* **タスク目的**（1〜2 文）
* **対象ファイル**（変更中・エラー発生中のファイルパス一覧）
* **エラー要点**（失敗コマンドとスタックトレース・失敗アサーションの該当箇所のみ）
* **試行済みアプローチ（NG 履歴）**（直前 2 回で失敗した修正内容）

### 完了後の復帰フロー

* 報告（原因・変更内容・次アクションの 3 点要約）を受け取ったら Orchestrator へ復帰し、対象パッケージ単体のみ通過している場合は親側で全体テスト（`go test -count=1 ./...` や `reifu hook verify`）を確認する。
* 利用枠・レート制限等で起動できない場合は再委譲せず親セッションで段階的エスカレーション修復を継続する。打ち切り時の `FAIL_REASON:` 出力と `BLOCKED_REPORT.md` 作成は親が担当する。
