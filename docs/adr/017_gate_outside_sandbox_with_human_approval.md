# ADR-017: サンドボックスの外の検査は reifu が動かし、コマンドは人が承認する

Date: 2026-11-30

## Status

Accepted

## Context

Codex の Windows サンドボックスの中では Electron を起動できない（ADR-015）。担当は自分で E2E を動かせない。ゲートはサンドボックスの外で動くので、エージェントが `.reifu.jsonc` を書き換えればサンドボックスを抜けられる。`reifu sync` はエージェントも使うので禁止できない。これまでのランの実装とレビューは合わせて 6〜27 分だった。Electron はビルドと E2E の直しで、Android は Gradle 初回依存解決とビルドで長くなる。

## Decision

* E2E をエージェントに任せず、サンドボックスの外で動いている reifu がコミットの前に動かし、失敗したら同じ担当に直させる。出力の最後の 16 KiB を渡す。
* 直す回数は `AGENTS.md` の段階的エスカレーション修復に合わせて 3 段階 × 最大 3 回（既定 9 回）とし、プロジェクト内の `docs/prompts/stage1_local.md`〜`stage3_pivot.md`（未存在時は内蔵テンプレートへフォールバック）へ `{{TASK_SPEC}}`・`{{TARGET_FILES}}`・`{{NG_HISTORY}}`・`{{ERROR_LOG}}` を展開して渡す。エージェントが最終行に `FAIL_REASON:` を出力したか同一エラーが続いた場合は失敗履歴を引き継いで即座に次 Level へ昇格し、Level 3 で `FAIL_REASON:` が出た場合は早期打ち切りする。直しきれないときは失敗にして作業ツリーを残す。reifu は `BLOCKED_REPORT.md` を書かない。
* 承認の記録をプロジェクトの外（利用者のキャッシュのフォルダー）に置き、記録と違うゲートではランを始めない。全プリセットの deny に `reifu gate approve*` を入れ、Claude Code には記録のフォルダーの `Edit` の deny を OS ごとに書き出すにとどめる。記録のフォルダーは利用者ごとに場所が違うので、正本の `deny_paths` には入れない。
* プリセットを選ぶのは人なので、`new`・`init`・`preset apply` で入ったゲートは承認済みにする。設定はランを始めたときの値を使い、途中の書き換えは次のランの承認で止める。
* エージェントの 1 回の呼び出しの制限時間は、プリセットごとに `workflow.step_timeout` で決める（minimal・go-cli・rust-cli・python-uv 30m、ts-web 45m、ts-electron・kotlin-android 60m）。CLI の `--timeout` が優先し、`--timeout 0` で無制限のまま。フェーズがこの時間に収まるよう、Phase 0・add_feature のプロンプトに制限時間とゲートを入れて分け方を指示する。

## Consequences

* サンドボックスの中で動かせない E2E も、コミットの前に検査できる。
* `BLOCKED_REPORT.md` を書くと `--resume` で再開できなくなるので、書かないことで再開できる状態を保つ。
* サンドボックスの中のエージェントはプロジェクトの外に書けないので、承認の記録を書き換えられない。サンドボックスのないエージェントはもともと何でも動かせるので、deny による抑止にとどまる。
