# ADR-028: Python の内蔵プリセット `python-uv` と重いテストの分離

Date: 2026-12-06

## Status

Accepted

## Context

Python の内蔵プリセットが必要になった（仕様 034）。最初の Ruff から uv の同期が走る。pytest の収集はマーカー選別より先なので、重い import やモデル・GPU の処理が収集時に動きうる。`pyproject.toml` ができるとフックのスキップが解除され、pytest のテスト 0 件による Exit 5 は reifu の Exit 2 になる。

## Decision

* Python の内蔵プリセットには `python-uv` を採用し、`hooks.verify_command: "reifu hook verify"` と argv 配列の `workflow.verify_steps` を使う。OS 共通の実行と既存の機密スキャンを利用する（仕様 034）。
* ユーザー確認に基づき、既存の内蔵プリセットと同じ `network_access: true` と `allow_commands: ["*"]` を既定とする（仕様 011、ADR-005）。限定運用は `new` / `init --strict` で選べる。`preset apply` は既存の限定リストも `["*"]` に置き換え、既存の `sandbox` と `deny_paths` は保持する。限定運用の復元手順は仕様 034 §3.7 と HOWTO に記載する。
* 全検証ステップは `--project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify` を指定する。プロジェクト本体・通常依存と明示した検証グループを同期し、手動テスト専用の重い依存は `slow` extra に置く。既存の既定グループは維持する。重い import やモデル・GPU の処理は `slow` テスト本体または専用 fixture まで遅らせる。
* Python の決まりとセットアップは `python-uv` の Development commands に描く。Phase 1 の同じ作業単位で初期化、依存・マーカー登録、依存方向テスト、`__main__.py` からの起動確認を行う。
* 新規作成では Phase 0 から Phase 1 にセットアップを転記する。切り替え時は `preset apply` で更新された `CORE.md`（旧構成では `AGENTS.md`）から作成済みの Phase 1 に取り込む。設計書 04 に D 節がなければ Development commands の最小要件と仕様 034 §3.4 を使う。導入済みで未編集の委譲節とサブエージェント定義は従来どおり更新する。
* 機密保護はファイルツールの誤操作防止に既存変換を使う。Claude Code は設定元を基準とする `Read`・`Edit` でルート直下とネストを保護し、組み込みの `Write` にも効く。ネストを主作業ディレクトリにして起動する場合はルート直下の設定コピーを `--settings` で明示する。内蔵 `agy` の実装・レビューセッションはルート相対リテラル 3 種を `read_file` の拒否に変換し、同じパスの `write_file` も拒否する。ユーザー確認に基づき、保護にはこの既存の権限変換を使う。Git の無視設定と機密スキャンの範囲は仕様 034 §3.9 に従う。

## Consequences

* 隔離実行は共有環境を同期しない。
* 機密保護で glob は対象外。Gemini CLI・Codex には変換先がなく、Python サブプロセス等の間接経路も範囲外とする。
