# Phase 52: 権限エラーの救済と案内、文書（`docs/specs/041_agent_tool_scope.md` §2.4・§2.6）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/041_agent_tool_scope.md`（本フェーズ担当: §2.4 権限エラーの救済と案内、§2.6 文書、§3 テスト設計の T5・T6・M1、§5 手動確認の手順）
* `docs/design/02_data_modeling.md` §4.4、`docs/adr/023_claude_accept_edits_and_stream_json.md`、`docs/adr/002_agy_accept_edits_and_session_settings.md`、`docs/adr/README.md`（ADR の書き方）
* 対象ファイル: `internal/runner/steps.go`（Claude の権限エラーをゲートへ進める判定）、`internal/runner/claude_output.go`（`claudePermissionError` と案内）、`internal/runner/agy_output.go`（agy の拒否と案内）、`internal/runner/runner.go`（ラン終了時の `Denied commands` の一覧）、`internal/runner/spec_review.go`（`soleClaudePermissionError`。動きは変えない）
* 既存のテスト: `internal/runner/claude_output_test.go`、`internal/runner/runner_test.go`（偽の Claude・agy の `stream-json`）、`cmd/reifu/main_test.go`（拒否されたコマンドの表示）

## 2. 今回の実装タスク

1. **共通の権限エラー**（§2.4）: Claude と agy の権限エラーを同じ型（例: `agentPermissionError`。エージェント名・拒否されたコマンド・拒否されたツール）で表す。`steps.go` の「ゲートがあり `complete`（または `--fix` のレビューで `pass`）なら警告してゲートへ進む」判定を、両方に効かせる。ゲートが空・`incomplete`・判定の行がないときは今と同じく失敗。`spec review` の救済の対象と動きは変えない。
2. **案内の分割**（§2.4）: 拒否されたものをコマンド（Claude の `Bash`、agy のシェルのコマンド）とツール（それ以外）に分ける。コマンドには今と同じく `permissions.allow_commands` を案内し、ツールには `allow_commands` を案内せず、仕様書 §2.4 の文言（Claude では `runner.tools.claude.implement` または `review` に足す案内つき、agy では案内なし）を書く。ラン終了時の一覧も 2 つに分ける。イベントとラン記録の `denied_commands` の形は変えない。
3. **文書**（§2.6）:
   * `docs/design/02_data_modeling.md`: `.reifu.jsonc` のスキーマの説明に `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`、既定値・検証・役割の対応・差し引き）を足す。§4.4 の Claude・Codex の行を、Phase 51 で実装した今の引数に直す。救済の条件（ゲートが空でなく、完了を報告したとき）を書く。
   * `docs/adr/033_agent_tool_scope.md`: 仕様書 §2.6 の判断と採らなかった案。
   * `HOWTO.md`: ランのエージェントが使えるツールと MCP、`runner.tools` で一覧を変える方法（実装する側とレビューする側、足すと危ないツールの例）、プロジェクトで MCP を使う方法（Claude は `.mcp.json`、Codex は `.codex/config.toml`、または `global_mcp`）、ツールが拒否されたときの案内。
4. **文書の照合**: `HOWTO.md`・`docs/design/02`・ADR-033 を仕様書 §2 と読み比べ、食い違いがあれば文書を直す。そのうえで仕様書 §4 の満たした項目を `- [x]` にする。M1 は手動確認なので `- [ ]` のまま残し、§5 の手順が今の実装と合っているかだけ確かめる（合わなければ手順を直す）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T5 `TestAgyPermissionDenialWithGate`（`internal/runner/runner_test.go`）: 偽の agy が `denied_actions` を返す。ゲートがあり `REIFU_IMPLEMENT: complete` なら警告の行が出てゲートへ進む。ゲートが空なら失敗。`incomplete` なら失敗。
* T6 `TestDenialAdviceSplitsToolsAndCommands`（`internal/runner/claude_output_test.go`・`runner_test.go`）: Claude で `Monitor` が拒否されたときのエラーと一覧に `allow_commands` の案内がない。`Bash` のコマンドが拒否されたときは案内がある。ラン終了時の一覧がコマンドとツールに分かれる。`denied_commands` の形は今と同じ。
* M1: 自動テストにしない。仕様書 §5 の手順を残す。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（偽のエージェントの出力を使う）。変更したパッケージのテスト（`go test -count=1 ./internal/runner/ ./cmd/reifu/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない。案内の文言を確かめている既存のテストは、仕様書 §2.4 の文言に合わせて期待値を更新する（コマンドの拒否の案内が残ることは確かめ続ける）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.4・§2.6 の各項目との対応
* 書いたテストと T 番号の対応
* 仕様書 §4 でチェックした項目と、残した項目（M1）
* 照合した文書と直した箇所
* 検証コマンドの結果
