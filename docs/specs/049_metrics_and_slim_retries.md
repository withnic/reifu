# 049: プロンプトサイズ・トークン使用量の可視化、差し戻しプロンプトのスリム化、Small 優先フェーズ分割指針

## 1. 背景・目的

1. **コスト・肥大化の可視化不足**: 現状の `reifu run` は所要時間やリトライ回数こそ記録するが、各フェーズで何バイトのプロンプトを何回送ったか、またエージェント（Claude `stream-json` 等）が報告したトークン使用量がどれだけかを確認できず、肥大化やトークン浪費のボトルネックを実測で追えなかった。
2. **リトライ時のプロンプト肥大化**: `gate_fix`（最大 9 回）や `review_fix`（最大 3 回）のたびに最大 16 KiB の出力末尾が再送され、さらに `gate_fix` では毎回 `docs/lessons/code_review.md` 全文まで添付されていた。
3. **Small 優先フェーズ分割の明文化**: 仕様 043・048 でフェーズサイズ別テストとゲートが整ったため、設計段階で Core ロジック（`small`）と CLI／外部配線（`medium`）を分けてフェーズ化する指針をプロンプトへ 1 行入れておくと、前半フェーズが軽く回りやすくなる。

### In-Scope
* `model.TokenUsage` および `PhaseRunRecord` の `prompt_bytes`・`agent_calls`・`usage` フィールド追加（後方互換の `omitempty`）、`RunEvent` への `prompt_bytes` 追加
* Claude `stream-json` の `result.usage`（`input_tokens`・`output_tokens`・`cache_read_input_tokens`・`cache_creation_input_tokens`）のパースとフェーズ単位の合算
* `reifu run` 完了／停止サマリーへの 1 行メトリクス出力（`Metrics: ...`、`agent_calls > 0` の実ランのみ）
* 差し戻し出力抜粋の上限を 16 KiB → 8 KiB へ削減（`gateOutputBytes`・`reviewFeedbackBytes`・`featureFixPrompt`）
* `*_gate_fix` ステップでは `docs/lessons/code_review.md` の毎回添付を省略（`implement`・`review`・`review_fix` では従来どおり添付）
* `prompts/add_feature.md`・`internal/template/embedded/prompts/add_feature.md.tmpl`・`internal/template/embedded/prompts/phase0.md.tmpl` に Small 優先フェーズ分割の 1 行指針を追記
* `docs/specs/README.md` の索引更新

### Out-of-Scope
* 料金（USD）換算テーブルの組み込み（モデル単価変動で陳腐化するため、トークン数とバイト数の事実のみ記録する）
* Codex / Gemini / Antigravity の独自テキスト出力からの不安定な正規表現トークン抽出（構造化 JSON で安定取得できる Claude `stream-json` から対応し、全エージェント共通では `prompt_bytes` と `agent_calls` を確実に記録する）

## 2. 詳細仕様

### 2.1 メトリクスデータ構造（`internal/model/run_state.go`）
* `TokenUsage`:
  * `input_tokens` / `output_tokens` / `cache_read_input_tokens` / `cache_creation_input_tokens`（すべて `int64`, `omitempty`）
  * `Empty() bool`（全フィールド 0 以下なら真）、`Add(other *TokenUsage)`（nil 安全に合算）
* `PhaseRunRecord`:
  * `prompt_bytes int64`（`omitempty`）: そのフェーズでエージェントへ送った最終プロンプトの累計バイト数
  * `agent_calls int`（`omitempty`）: そのフェーズでのエージェント起動回数（実装・レビュー・差し戻し・ゲート修正の合計）
  * `usage *TokenUsage`（`omitempty`）: 構造化出力から取得できたトークン数の累計（未取得なら `nil` で省略）
* `RunEvent`:
  * `prompt_bytes int64`（`omitempty`）: `step_started` イベントにその呼び出しのプロンプトバイト数を載せる

### 2.2 Claude `stream-json` の `usage` 取得（`internal/runner/claude_output.go`）
* `claudeEvent` に `Usage *model.TokenUsage`（`json:"usage,omitempty"`）を追加し、`result` イベントの `usage` を `agyOutputOutcome.Usage` として返す。
* `agentWithEnv` で `outcome.Usage` が非空なら `p.Usage` に合算する。

### 2.3 `reifu run` サマリーへの 1 行メトリクス表示（`internal/app/run_cmd.go`）
* `printRunSummary` で `printPhaseTable` の直後に、全フェーズ合計 `agent_calls > 0` のときだけ 1 行出力する（`--dry-run` や 0 件スキップ時は出さない）：
  * トークン未取得時:
    `Metrics: <N> agent calls, <size> prompts (retries: review <R>, gate <G>)`
  * トークン取得時:
    `Metrics: <N> agent calls, <size> prompts, tokens in <I> / out <O>[ / cache_read <CR>][ / cache_write <CW>] (retries: review <R>, gate <G>)`
  * `<size>` は 1024 B 未満なら `<B> B`、以上なら `%.1f KiB`（1 MiB 以上なら `%.1f MiB`）。

### 2.4 差し戻しプロンプトのスリム化（`internal/runner/gate.go`, `steps.go`, `feature_prompt.go`）
* `gateOutputBytes = 8 << 10`（8 KiB）。
* `reviewFeedbackBytes = 8 << 10`（8 KiB）を `fixReview` と `featureFixPrompt` で使用。
* `agentWithAnswer` で `strings.HasSuffix(step, "_gate_fix")` のときは `withLessons` を呼ばない（`implement`・`review`・`review_fix` は従来どおり）。

### 2.5 Small 優先フェーズ分割指針
* `prompts/add_feature.md`・`internal/template/embedded/prompts/add_feature.md.tmpl`・`internal/template/embedded/prompts/phase0.md.tmpl` の Step 3 に、Core ロジック（`* **テスト**: small`）と CLI・外部配線／結合テスト（`* **テスト**: medium`）を分けて前半フェーズを `small` で回せるようにする旨を 1 文追記する。

## 3. 受け入れ基準

- [x] `TokenUsage` の合算・空判定、および `formatRunMetrics` の整形（トークン有無・サイズ単位）が期待どおり動く（T1）
- [x] Claude `stream-json` の `result.usage` が `claudeOutputParser` で取得され、`PhaseRunRecord.Usage` に合算される（T2）
- [x] `reifu run` で `PromptBytes`・`AgentCalls` が記録され、`reifu run` の標準出力サマリーに `Metrics:` 行が出る（T3, T5）
- [x] `gate_fix` ステップには `docs/lessons/code_review.md` が添付されず、ゲート失敗出力とレビュー差し戻し出力が 8 KiB 以下に切り詰められる（T4）
- [x] `prompts/add_feature.md` およびテンプレート版 `add_feature.md.tmpl` / `phase0.md.tmpl` に Small 優先フェーズ分割の指針が入る（T6）

## 4. テスト設計

| ID | 対象 | 置き場所 | テスト名 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `TokenUsage` 合算・空判定・`formatRunMetrics` の整形（0 件省略・バイト単位・トークン有無） | `internal/app/run_cmd_test.go` | `TestFormatRunMetrics` | Small |
| T2 | `claudeOutputParser` の `result.usage` パースと未記載時の `nil` 維持 | `internal/runner/claude_output_test.go` | `TestClaudeOutputParserUsage` | Small |
| T3 | `reifu run` の `PromptBytes`・`AgentCalls`・`step_started` イベント記録 | `internal/runner/gate_test.go` | `TestRunRecordsPromptMetrics` | Medium |
| T4 | `gate_fix` で `lessons` が添付されないこと・ゲート出力とレビュー差し戻しが 8 KiB 上限で切られること | `internal/runner/gate_test.go` | `TestSlimRetryPrompts` | Medium |
| T5 | `reifu run` CLI 出力の `Metrics:` 行（実行時あり・0 件スキップ時なし） | `cmd/reifu/run_output_test.go` | `TestRunSummaryOutput`（既存へ確認追加） | Medium |
| T6 | `add_feature.md` / `phase0.md` テンプレートと reifu 自身の `prompts/add_feature.md` の Small 優先分割指針 | `internal/template/engine_test.go`, `internal/runner/feature_test.go` | `TestBuiltInPresets`, `TestFeaturePromptMentionsTestSizes` | Small |

* **差し替えるもの**: 外部プロセスを使う T3〜T5 は既存の偽エージェント・偽ゲートと `t.TempDir()` を使用し、実時間は待たない。
* **手動確認**: なし（すべて自動テストで検証可能）。
