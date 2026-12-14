# 02_data_modeling — 霊符（reifu）目次

> データモデル仕様はトークン節約のため領域別に分割しています。変更箇所に関係するファイルだけをオンデマンドで読んでください（全ファイルを丸読みしないこと）。

| ファイル | 内容 |
| --- | --- |
| [`data_modeling/01_config_schema.md`](data_modeling/01_config_schema.md) | 1. データモデル全体像 / 2. `.reifu.jsonc` スキーマ（`runner.tools`・`workflow.cache_dirs`・`test_sizes`・`gate_test_sizes`）・`internal/model` 型定義・バリデーション |
| [`data_modeling/02_state_and_sync.md`](data_modeling/02_state_and_sync.md) | 3. `.reifu.state.json` スキーマ / 4.1〜4.3 Claude・Gemini・Codex へのコンパイル＆非破壊マージ / 5. 状態遷移・ドリフト検知・`--import` |
| [`data_modeling/03_runner_and_records.md`](data_modeling/03_runner_and_records.md) | 4.4 `reifu run` 起動定義・`{prompt}`・`agy --settings`・コマンド履歴・フェーズ台帳（`completed.json`）・終了コマンド・`RunEvent` NDJSON |
| [`data_modeling/04_cli_and_api.md`](data_modeling/04_cli_and_api.md) | 6. CLI サブコマンド・フラグ・`status --json` / 7. エラーコード・終了ステータス・コンパニオン API |
