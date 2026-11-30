# 022_review_verdict — レビューと実装の報告で止める

## 1. 背景・目的

実地テスト（2026-11-30、todos の Phase 3）で、レビュー担当が「Phase 3 を未完了のままにし、Phase 4 には進まないでください」と報告したのに、Phase 3 が completed になり Phase 4 が始まった。`runPhase` はレビューの後にゲートと検査が通れば `recordCompleted` を呼び、レビューの結論を見ていない。実装担当が「終わらなかった」と言っても同じく進む。決まった形式の報告を読み、止めるべきときに止める。

## 2. スコープ

### In-Scope
* レビュー担当に判定の行（`REIFU_REVIEW: pass` / `REIFU_REVIEW: fail`）を書かせ、`pass` のときだけ完了にする
* 実装担当が `REIFU_IMPLEMENT: incomplete` と書いたら、実装のコミットの前で止める
* 失敗の種類（`review_failed`・`implement_incomplete`）と判定の記録
* README・HOWTO・設計書の更新

### Out-of-Scope
* Claude の途中の返答を読むこと（仕様 023 の stream-json で扱う）
* ゲートがないときの警告（仕様 024）

## 3. 詳細仕様

### 3.1 レビューの判定

* reifu はレビューの指示（`prompts/review.md`）の後ろに、判定の書き方を足して渡す（プロジェクトの `prompts/review.md` は変えない）。
  * 指摘をすべて直し、検証が通り、このフェーズを完了にしてよいとき: 最後の行に `REIFU_REVIEW: pass`
  * 直せない問題が残っている、または次のフェーズに進むべきでないとき: 最後の行に `REIFU_REVIEW: fail` と、その前に理由
  * フックなどのあとにもう一度返答するときも、最後に判定を書き直す
* 判定は、レビュー担当の出力の中で `REIFU_REVIEW:` で始まる最後の行（前後の空白・大文字小文字・行頭の `>`・`*`・`` ` `` を無視）から読む。`pass` だけが合格。`fail`・ほかの値・判定の行がないときは、レビューのコミットの前で止める（`failure_kind: "review_failed"`）。レビューの差分は作業ツリーに残り、レビューのレポートにも出力が残る。
* 止まったフェーズの再開はレビューからやり直す（`resume_step` は `review` のまま。判定を通らずにレビューのコミットへ進む道はない）。
* フェーズの記録に `review_verdict`（`pass` / `fail` / `none`）を残し、`phase_failed` の `error` に判定と理由の行を入れる。

### 3.2 実装の報告

* reifu は実装の指示の後ろに「このフェーズを最後まで実装できなかったときは、残ったことを書いたうえで最後の行に `REIFU_IMPLEMENT: incomplete` と書く」を足す。
* 実装担当の出力に `REIFU_IMPLEMENT: incomplete` の行があれば、実装のコミットの前で止める（`failure_kind: "implement_incomplete"`。再開は実装から）。書かれていなければ今までどおり進む（ゲートと検査で止める）。

## 4. 受け入れ基準

- [x] レビューの判定が `fail` または判定なしなら、完了にならず次のフェーズへ進まない。`--resume` でもレビューを飛ばさない
- [x] `pass` なら今までどおり完了する
- [x] 実装担当が `REIFU_IMPLEMENT: incomplete` と書いたら、実装のコミットの前で止まる
- [x] `review_verdict` と `failure_kind` が記録され、イベントにも出る
- [x] README・HOWTO・設計書に書かれている
