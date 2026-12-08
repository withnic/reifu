# ADR-003: `agy` の `--output-format stream-json` 解析によるサイレント失敗検知とエージェント非依存の空実行ガード

Date: 2026-11-28

## Status

Accepted

## Context

`agy` 1.5.18 のヘッドレスモードでは、未許可コマンドが自動拒否されて何も作業せずに終了しても、プロセス終了コードが `0` かつ `status: "SUCCESS"`（`response: ""`・`denied_actions` あり）で返るため、終了コードのみの監視では空のフェーズがすべて `completed` と誤認される。

## Decision

1. 内蔵 `agy` の既定引数に `--output-format stream-json` を付与し、`internal/runner/agy_output.go` で `stdout` の NDJSON をリアルタイム解析する（`--output-format json` のカスタム指定も同様に終端エンベロープを解析する）。人間向けログ（`<phase>_implement.log`・`<phase>_review.md`・進捗表示・`--stream-json` の `log` イベント）には生 JSON を流さず、`[tool] ...` の 1 行要約と `text_delta` / `response` 本文のみを出力する。
2. プロセス終了コードが `0` であっても、次のいずれかに該当する場合はステップを `failed` にして停止する（既存の `--resume` で同一ステップからやり直し可能）:
   * 終端の `result` イベントが欠落している（途中切断・壊れた JSON のみ等）
   * `result.status != "SUCCESS"`
   * `result.denied_actions` が非空、または `step_update` でヘッドレス自動拒否（`headless_auto_deny`）が検出された
   * `result.response` が空白のみ（空レスポンス）
   * ※ `deny_commands` による明示拒否（`Matches user-configured deny rule.`）は `result.denied_actions` に含まれず、エージェントが拒否に従って正常完走（`status == "SUCCESS"` かつ非空 `response`）した場合は失敗扱いしない。
3. 壊れた JSON 行・途中切断・未知のイベント種別でもパニックせず安全に処理する（未知イベントは無視、終端 `result` 欠落時は明確なエラー）。
4. **エージェント非依存の安全策**: Git リポジトリ上の実装ステップ（`implement`）において、エージェントが終了コード `0` で終了したにもかかわらず「作業ツリー差分なし・HEAD 未更新・エージェント出力も完全空（空白のみ）」のすべてを満たす場合は `failed` とする。一方、正当な差分ゼロフェーズ（既に要件充足・確認のみ等）ではエージェントが応答テキストを返すため、出力が非空であれば正常完了を許容する。

## Consequences

* `--output-format json` と比較して `stream-json` は終端 `result` に加えてリアルタイムの `step_update`（ツール名・`CommandLine`・成功/拒否状態・`text_delta`）を得られるため、進捗可視化・ハートビート維持・正確なコマンド抽出を同時に満たせる。
* 差分ゼロ＋出力ゼロの組み合わせのみを全エージェント共通の失敗条件とすることで、正当な差分ゼロフェーズの誤停止を避けつつサイレント異常終了を捕捉できる。
