# ADR-004: フェーズ別コマンド履歴（`<phase>_commands.json`）の記録と拒否コマンド提示

Date: 2026-11-28

## Status

Accepted

## Context

ヘッドレス実行が権限不足で止まった際、`agy` の `--output-format json` の `denied_actions` にはツール種別（`command` / `Bash`）しか含まれず、どのコマンドを `.reifu.jsonc` の `permissions.allow_commands` に追加すべきか利用者が判別できない。

## Decision

1. `agy` の `stream-json` `step_update`（`tool_info.parameters.CommandLine` 等）から実行・拒否されたコマンドを抽出し、フェーズごとに `.reifu/runs/<run-id>/<phase>_commands.json` へアトミック保存する（`--output-format json` 等でコマンド文字列が取れない場合は `result.denied_actions` のツール名／アクション名をフォールバック記録する）。
2. `denied_by` で許可不足の自動拒否（`headless_auto_deny`）と明示拒否ルール（`deny_rule`）を区別し、`headless_auto_deny` に該当したコマンドのみを `PhaseRunRecord.denied_commands`・`RunEvent.denied_commands`（`phase_failed` / `run_failed`）・`summary.md`・`reifu logs` / `reifu logs --json` および停止時エラーメッセージへ「`permissions.allow_commands` に足す候補」として表示する（`deny_commands` で意図的にブロックしたコマンドは許可候補に出さない）。
3. 記録をもとに `.reifu.jsonc` へ許可を自動追記することはしない（追加判断はユーザーに委ねる）。
4. **他エージェントのスコープ**: 内蔵の `claude` / `codex` / `gemini` は既定でプレーンテキスト出力のためコマンド抽出は現時点では `agy` のみ対象としつつ、`<phase>_commands.json` のスキーマは `agent` フィールドを持つ汎用構造として将来の拡張に備える。

## Consequences

* `--log-file` 等の外部ログ解析に依存せず、`agy` 公式仕様の `stream-json` `tool_info.parameters.CommandLine` からゼロ外部依存かつクロスプラットフォームで正確なコマンドを取得できる。
* 許可の自動昇格を行わないことで `reifu` のセキュリティ境界を維持しつつ、`reifu logs` → `.reifu.jsonc` 追記 → `reifu run --resume` の最短復旧ループを実現できる。
