# Phase 62　reifu ps の継続表示

* **レビュー**: light

## 実装タスク

1. `CORE.md`、`docs/specs/045_ps_watch.md`、`internal/app/proc_cmd.go` と対応するテストを読む。単発の一覧取得・整形を監視でも使い、各回の経過時間と進捗を更新する。
2. `--watch` と `--interval`、端末とパイプでの表示、エラー処理を実装する。`logs --follow` と同様に中断を受け取り、待機・画面制御の後始末を行う。
3. CLI ヘルプと `HOWTO.md` のプロセス一覧の節に起動例と終了方法を書く。

## このフェーズで書くテストと完了条件

* T1（TestPSWatchRefresh）で即時表示と一覧の変化、T2（TestPSWatchOutputAndStop）で端末・パイプ・中断・入出力エラー、T3（TestPSWatchFlags）で間隔・引数検証と単発表示を確認する。
* 実時間を待たずに各項目を検証し、仕様書の対応する受け入れ基準を更新する。
