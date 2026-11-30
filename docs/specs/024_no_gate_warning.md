# 024_no_gate_warning — 検証の手順があるのにゲートがないときに警告する

## 1. 背景・目的

実地テスト（2026-11-30）の設定は `verify_steps` があり `gate_steps` がなかった。`verify_steps` はエージェントへの指示で、reifu はコミットの前に検査しないので、エージェントが検証を飛ばしてもフェーズが進んだ。利用者はこの違いに気づきにくいので、ランの始まりに伝える。

## 2. スコープ

### In-Scope
* `workflow.verify_steps` があり `workflow.gate_steps` が空のとき、`reifu run`（`--dry-run` も）の始まりに警告を出す
* HOWTO・設計書の更新

### Out-of-Scope
* `verify_steps` を自動でゲートにすること（サンドボックスの外で動かすコマンドは人が承認する決まり（ADR-017）があるため、別に決める）

## 3. 詳細仕様

* 警告は標準エラーに `warning: workflow.verify_steps があり、workflow.gate_steps が空です。…` を 1 行で出し、`--stream-json` では `run_started` の `warning` に入れる（`--dry-run` でも `run_started` を出す）。
* ランは止めない。

## 4. 受け入れ基準

- [x] `verify_steps` があり `gate_steps` が空なら、ラン（`--dry-run` も）の始まりに警告が出る
- [x] ゲートがある・`verify_steps` がないときは出ない
- [x] HOWTO・設計書に書かれている
