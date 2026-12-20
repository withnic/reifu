# Feature Specs — reifu

このディレクトリには、機能単位の仕様書兼チェックリストを連番で保管します（例: `001_phase_runner.md`）。
**必要な仕様書だけをこの索引から特定して読んでください**（全ファイルを丸読みしないこと）。

* **現在の最新全体設計**: `docs/design/`（常に最新へ更新）
* **仕様追加・変更の履歴と進捗**: 本ディレクトリ `docs/specs/`（`prompts/add_feature.md` で追加）

## 仕様書一覧

| No | ファイル | 概要 |
| --- | --- | --- |
| 001 | `001_phase_runner.md` | フェーズ実行・レビュー自動化オーケストレーター（`reifu run`） |
| 002 | `002_skills_sync.md` | `.agents/skills/` 正本によるマルチエージェント Skills 連携 |
| 003 | `003_run_notify.md` | `reifu run` 完了・停止時のクロスプラットフォーム通知 |
| 004 | `004_companion_api.md` | コンパニオンアプリ連携向けストリーミング・キャンセル・JSON API |
| 005 | `005_run_skip_completed.md` | 完了済みフェーズを引き継いで残りだけを実行 |
| 006 | `006_completed_phases_from_history.md` | 完了済みフェーズを前のラン履歴までさかのぼって判定 |
| 007 | `007_phase_ledger.md` | 完了フェーズ台帳（`completed.json`）と手動 `phase mark` / `unmark` |
| 008 | `008_run_on_finish.md` | ラン終了コマンド（`--on-finish` / `REIFU_ON_FINISH`） |
| 009 | `009_run_records_executed_only.md` | `--skip-completed` ランでは実行対象フェーズのみ記録 |
| 010 | `010_secret_scan.md` | コミット・push 前の秘密情報・個人情報スキャン |
| 011 | `011_network_default.md` | エージェントのネットワーク既定許可と `sandbox network` 切替 |
| 012 | `012_update_check.md` | 更新通知と自己更新（`reifu update`） |
| 013 | `013_codex_trust.md` | 未信頼プロジェクトでの Codex ネットワーク設定と信頼確認 |
| 014 | `014_preset_after_phase0.md` | `minimal` 開始後の `reifu preset apply` 切替 |
| 015 | `015_agent_overrides.md` | エージェント別の追加指示（`docs/agents/`）と制限 |
| 016 | `016_agent_limits.md` | エージェント利用上限の検知・記録・ブロック |
| 017 | `017_verify_gate.md` | サンドボックス外検証ゲート（`gate_steps`・`reifu gate approve`）とステップ制限時間 |
| 018 | `018_agent_trust.md` | Codex 以外のエージェントのプロジェクト信頼確認・登録 |
| 019 | `019_electron_start_package.md` | `ts-electron` プリセットの起動・パッケージ化コマンド |
| 020 | `020_electron_icon.md` | `ts-electron` のアイコン配置規約 |
| 021 | `021_agy_guard.md` | 他 AI からの `agy` 起動抑止（027 で撤廃） |
| 022 | `022_review_verdict.md` | レビュー判定・実装報告マーカーによる停止制御 |
| 023 | `023_claude_stream.md` | Claude stream-json 解析とコマンド拒否の記録 |
| 024 | `024_no_gate_warning.md` | `verify_steps` あり・ゲート空時の警告 |
| 025 | `025_no_real_time_tests.md` | テストでの実時間待機禁止ルール |
| 026 | `026_layered_architecture.md` | 共通アーキテクチャ規約（`04_architecture_rules.md` 言語標準 × 3 層） |
| 027 | `027_remove_agy_guard.md` | `agy` 起動抑止ルールの撤廃 |
| 028 | `028_feature_and_review_loop.md` | `reifu feature`・`agent`/`reviewer` 統一・レビュー差し戻しループ |
| 029 | `029_review_lessons.md` | レビュー知見の蓄積・自動注入と `reifu lessons` |
| 030 | `030_spec_review.md` | 未完了フェーズ紐づき仕様レビュー（`reifu spec review`） |
| 031 | `031_process_list_and_cancel.md` | 実行中プロセス一覧（`reifu ps`）とキャンセル（`reifu cancel`） |
| 032 | `032_core_md_layout.md` | `reifu new` / `init` での `CORE.md` 共通構成生成 |
| 033 | `033_worktree.md` | Git bare ワークツリー管理（`reifu worktree`） |
| 034 | `034_python_uv_preset.md` | Python プリセット `python-uv`（uv / ruff / pytest） |
| 035 | `035_kotlin_android_preset.md` | Android プリセット `kotlin-android`（Jetpack Compose / Gradle） |
| 036 | `036_comment_rules_and_adr.md` | 生成 `CORE.md` のコメント規約と ADR 導入 |
| 037 | `037_test_design_and_review_mode.md` | 仕様書のテスト設計と実装後レビューモード見直し |
| 038 | `038_verify_skip_unchanged.md` | 未変更時の `reifu hook verify` 指紋スキップ |
| 039 | `039_short_manual_checks.md` | エージェント実機確認の短時間化ルール |
| 040 | `040_go_test_count.md` | reifu 自身での `go test -count=1` 適用 |
| 041 | `041_agent_tool_scope.md` | エージェントの利用ツール・MCP 範囲制御（`runner.tools`） |
| 042 | `042_codex_cache_dirs.md` | Codex sandbox でのビルドキャッシュ共有（`workflow.cache_dirs`） |
| 043 | `043_test_sizes.md` | テストの大きさ（Small / Medium / Large）とフェーズ別検証 |
| 044 | `044_run_output.md` | `reifu run` 既定出力の最終結果絞り込み |
| 045 | `045_ps_watch.md` | `reifu ps --watch` 継続表示 |
| 046 | `046_prompt_token_budget.md` | プロンプト肥大化防止（`featureInventory` 制限・`lessons` 推奨上限警告・仕様索引） |
| 047 | `047_parallel_tests_and_default_gate_linters.md` | テスト並列化ガイドとプリセット既定ゲート（リンター）の追加 |
| 048 | `048_gate_tests_and_review_reuse.md` | プリセット既定ゲートへのフェーズ別テスト組み込みと指摘のみレビューの再実行抑止 |
| 049 | `049_metrics_and_slim_retries.md` | プロンプトサイズ・トークン使用量の可視化、差し戻しプロンプトのスリム化、Small 優先フェーズ分割指針 |
| 050 | `050_worktree_status_handoff.md` | bare 親ディレクトリの状態管理・引き継ぎ・知見整理（`STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/`） |
| 051 | `051_library_and_gui_presets.md` | ライブラリと GUI のプリセット（`go-library` / `go-wails` / `rust-tauri` / `rust-rune`） |
