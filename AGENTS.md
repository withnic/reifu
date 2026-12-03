# AGENTS.md — 霊符（reifu）

全エージェント共通の行動規範は `CORE.md` にある。作業を始める前に必ず `CORE.md` を読み、従うこと。本ファイルには Codex CLI だけへの指示を書く。

# Codex CLI だけへの指示

* **自動検証はない**: Codex CLI には終了時の検証フックがない。作業を終える前に、`CORE.md` 5 章の検証コマンド（`reifu hook verify` か `gofmt -s -w . && go vet ./... && go test ./...`）を自分で回すこと。
