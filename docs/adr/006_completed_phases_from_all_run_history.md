# ADR-006: 完了済みフェーズの判定を全ラン履歴へ拡大

Date: 2026-11-29

## Status

Accepted

## Context

005 実装時点では `run --skip-completed` と `status --json` の `runner.pending_phases` が最新チェックポイント（`.reifu.run.json`）のみを参照していたため、`--from` や `--phase` で一部フェーズだけを実行したあとに過去のランで完了済みのフェーズまで未完了扱いになり、コンパニオン（shikiban）の既定実行で過去フェーズが再実行される問題が起きた。

## Decision

1. `internal/runner` に共通の履歴解決処理（`loadRunHistory` / `completedPhasesFromHistory`）を設け、`.reifu.run.json` と `.reifu/runs/<run_id>/run.json` の全記録を集約する。同一 `run_id` はチェックポイントを優先し、`started_at` 降順・同値は `run_id` 降順（`ListRuns` と同一順序）で並べ、各フェーズを含む最も新しいランの `status == completed` のみを完了済みと判定する（大文字小文字非区別、全フェーズ確定時点で走査終了）。
2. 006 の実装当時の `carryCompleted`（`run --skip-completed`、009 で廃止）と `InspectStatus`（`runner.pending_phases`）の双方をこの共通処理へ統一する。`runner.latest_run` の決め方は変えない。
3. 読めない・壊れた `run.json` で停止せずスキップし、呼び出し側で警告出力の有無を切り替えられるようにする（`run` は stderr に 1 行ずつ警告、`status` は無警告のベストエフォート）。初回保存前の `run.json` 未作成は警告なしで飛ばす。既存の `ListRuns` は厳格エラーのまま変更しない。

## Consequences

* 既存のフラグ・終了コード・JSON スキーマを保ちながら、`--from` / `--phase` と `--skip-completed` を混在させた運用でも正確な未完了フェーズ一覧と引き継ぎを実現できる。
* 判定ロジックを 1 箇所に集約することで `status` と `run` の挙動の不一致を防げる。
