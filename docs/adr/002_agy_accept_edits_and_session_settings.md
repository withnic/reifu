# ADR-002: `agy` のヘッドレス実行モード（`--mode accept-edits`）と `--settings` によるセッション権限適用

Date: 2026-11-28

## Status

Accepted

## Context

公式仕様および `agy` 1.5.18 実機検証の結果、`agy` はプロジェクト内の `.gemini/settings.json` を読み込まず、永続設定はグローバルの `~/.gemini/antigravity-cli/settings.json`（および `~/.gemini/config/projects/`）のみである。また `--mode auto` はビジネス／エンタープライズアカウントやターミナルサンドボックス非対応環境では利用できず `default` モードへフォールバックする。さらにヘッドレス実行では `permissions.allow` に合致しないコマンド実行が自動拒否される。

## Decision

1. 内蔵 `agy` の既定起動引数を `["agy", "--mode", "accept-edits", "--print={prompt}"]` とする（`--dangerously-skip-permissions` は既定にしない）。
2. `.reifu.jsonc` の `permissions` にルールが存在する場合、`reifu run` が `internal/compiler.CompileAgySettings` で `.reifu/runs/<run-id>/agy-settings.json` を生成し、`--settings <path>` で当該セッションにのみ渡す（`runner.agents.agy` でカスタム定義した場合はユーザー指定引数を改変しない）。
3. コマンドルールは `agy` の POSIX 語プレフィックス一致と Windows 行全体 `regex:` 一致の双方で機能するよう `command(...)` と `command(regex:...)` へ変換し、`deny_commands` が `Deny > Ask > Allow` の優先順位で確実に効くようにする。`deny_paths` は `read_file(...)` がパスプレフィックス一致であるためリテラルパスのみ出力する。

## Consequences

* `reifu` の「薄いグローバル・自己完結型ローカル」原則を厳守して `~/.gemini/` を一切書き換えず、`reifu sync` の管理対象ファイルやドリフト面も増やさずに `.reifu.jsonc` の `allow_commands` / `deny_commands` / `deny_paths` をそのまま `agy` のヘッドレス実行へ反映できる。
* `--mode accept-edits` を採用することで、アカウント種別やサンドボックス有無に依存せずワークスペース内のファイル編集を自動承認しつつ、コマンド実行は明示的な `allow` / `deny` ルールで安全に制御できる。
