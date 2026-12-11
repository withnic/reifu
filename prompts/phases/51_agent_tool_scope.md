# Phase 51: ランのエージェントのツールと MCP — 設定と Claude の起動引数（`docs/specs/041_agent_tool_scope.md` §2.0・§2.1・§2.5）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/041_agent_tool_scope.md`（本フェーズ担当: §2.0 設定、§2.1 Claude の起動引数（ルートの引数・最終レビューの事前解決・`status` の扱いを含む）、§2.5 互換性・セキュリティ、§3 テスト設計の T0〜T2、§6 フェーズの分け方）
* `docs/design/02_data_modeling.md` §4.4（既定エージェントコマンド一覧。文書の更新は Phase 53 で行う）、`docs/adr/023_claude_accept_edits_and_stream_json.md`
* 対象ファイル: `internal/model/run_state.go`（`RunnerConfig` と `Validate`）・`internal/model/config.go`（JSON の書き出し）、`internal/runner/agents.go`（`ResolveAgent`・`ResolveReviewer`・`resolveAgent`）、ルートを渡す呼び出し元の `internal/runner/runner.go`（`prepare`。最終レビューの事前解決もここ）・`internal/runner/final_review.go`・`internal/runner/feature.go`・`internal/runner/spec_review.go`・`internal/runner/lessons_extract.go`・`internal/runner/status.go`
* 既存のテスト: `internal/runner/agents_test.go`、`internal/runner/runner_test.go`（偽のエージェントのスクリプトの補助関数、`TestResolveAgent`・`TestInspectStatus*`・dry-run のテスト）、`internal/runner/instructions_test.go`（`ResolveAgent` の呼び出し）

## 2. 今回の実装タスク

このフェーズでは Codex の起動引数は変えない（Codex を調べる処理は Phase 52）。

1. **設定**（§2.0）: `model.RunnerConfig` に `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`・`project_mcp`）を足す。「書かれていない」と「空」を区別し、既定値を返す関数（役割ごと。`EffectiveCodexDisable` も含む）を用意する。`Validate` に §2.0 の検証を足す（エラーは要素の位置が分かる形）。JSON の読み書きで省略が保たれるようにする。テンプレートとプリセットには書き出さない。
2. **ルートの引数**（§2.1）: シグネチャを `ResolveAgent(root, cfg, name)`・`ResolveReviewer(root, cfg, name, readOnly)`・`resolveAgent(root, cfg, name, readOnly)` に変え、呼び出し元（`runner.go`・`final_review.go`・`feature.go`・`spec_review.go`・`lessons_extract.go`・`status.go`）と既存のテスト（`runner_test.go`・`instructions_test.go` など）を直す。各実行が持つプロジェクトルートを渡し、空のルートやプロセスの作業ディレクトリを基準にしない。
3. **Claude**（§2.1）: `resolveAgent` の `claude` の引数を、`--permission-mode`（今と同じ条件）→ `--tools <列挙>` → `global_mcp` が偽なら `--strict-mcp-config`、さらに `project_mcp` が真で `<root>/.mcp.json` が通常のファイル（`os.Lstat`）なら `--mcp-config .mcp.json`（`project_mcp` が偽なら `.mcp.json` を見ない）→ `--allowedTools <承認する列挙> Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**)`（最後。レビュー担当の `Bash(...)` は今と同じくその後に続く）の順にする。承認する列挙は、`--tools` の値（差し引いたあと）から範囲つきで許可するツールの定数 `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` を除いた残りを、同じ順で 1 つずつ別の引数にしたもの（§2.0「一覧に入れる＝ランで使える」・§2.1。`--tools` だけでは承認されず、確認の要るツールがヘッドレスで拒否されるため）。`--tools` は、`ResolveAgent` なら `implement`、`ResolveReviewer` なら `review` の一覧（なければ既定値）から、読み取り専用なら書き込み系、ネットワークなしなら Web 系を差し引いた残り（順序はそのまま）。空なら、実行ファイル名を含む `AgentCommand` を返したうえで `errEmptyToolScope` を包んだエラー（役割・設定キー・差し引いた理由つき）を返す。カスタムのエージェントは変えない。
4. **最終レビューの事前解決**（§2.1）: `prepare` で `e.run.FinalReview` が真なら、フェーズのレビュー用の解決（`--fix` なら書き込みあり）に加えて、`final_review.go` と同じ読み取り専用のレビュー担当（`ResolveReviewer(root, cfg, reviewer, true)`）も解決し、エラーならランを始めずに返す。
5. **`reifu status`**（§2.1）: `internal/runner/status.go` の `ResolveAgent` の呼び出しで、`errors.Is(err, errEmptyToolScope)` のときは返されたコマンドで実行ファイルを探し、ほかと同じく表示する（`model.AgentStatus` の形は変えない）。
6. **dry-run**（§2.1）: Claude の引数は外部プロセスなしで作れるので、dry-run の計画の `agent.argv`（`--json` を含む）にも実際と同じ `--tools`・`--strict-mcp-config`・`--mcp-config`・`--allowedTools`（承認する列挙を含む）が出ることを確かめる。

## 3. このフェーズで書くテスト（仕様書 §3）

* T0 `TestRunnerToolsDefaultsAndValidate`（`internal/model` のテスト）: 既定値（`implement` と `review` は別々に戻る、`global_mcp`・`project_mcp` は偽、`codex_disable` の既定値）、検証のエラー（空配列・不正な名前・重複、要素の位置）、`codex_disable` の空配列は可、JSON の読み書きで省略が保たれる。
* T1 `TestResolveAgentClaudeToolScope`（`internal/runner/agents_test.go`）: 既定値と設定した一覧、`implement` と `review` の使い分け、書き込みあり・読み取り専用のレビュー・ネットワークの有無での差し引き、差し引いて空なら `errEmptyToolScope` を包んだエラー（理由と設定キーがメッセージに出る）、`global_mcp` による `--strict-mcp-config` の有無、`--allowedTools` が最後でレビューの `Bash(git diff)` などがその後に続くこと、`--allowedTools` の承認する列挙（列挙した `WebSearch`・`Skill`・設定で足した `Monitor` は入る、`network_access=false` で差し引いた `WebSearch`・読み取り専用で差し引いた `Edit` は入らない、書き込みありでも素の `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` は入らない、固定の 2 件の前に列挙の順で並ぶ）、カスタムのエージェントの引数が変わらないこと。`TestInspectStatusClaudeEmptyToolScope`（`runner_test.go`）: `sandbox.mode=read-only` で `implement` が `["Edit"]` でも、偽の `claude` があれば `status` で使える扱いになる。`TestRunFixFinalReviewEmptyToolScopeStopsBeforeStart`（`runner_test.go`）: `--fix` で最終レビューが有効、`review` が `["Edit"]` のランは、`prepare` で `errEmptyToolScope` を包んだエラーになり、偽の `claude` が一度も呼ばれない。対照として、最終レビューなしの `--fix` では `prepare` を通る。
* T2 `TestClaudeProjectMCPConfig`（`internal/runner/agents_test.go`）: 一時ディレクトリをルートとして渡し、`global_mcp` が偽・`project_mcp` が真・`.mcp.json` が通常のファイルのときだけ `--mcp-config .mcp.json`。`project_mcp` が偽（既定。`--strict-mcp-config` だけ付く）・`global_mcp` が真・ない・ディレクトリ・シンボリックリンク（作れない環境ではそのケースを飛ばす理由をコメントに書く）では付かない。プロセスの作業ディレクトリにだけ `.mcp.json` がある場合も付かない（ルートの引数を見ること）。

## 4. 完了条件

* 一覧に入れたツール（範囲つきの定数を除く）が `--allowedTools` でも承認され、差し引いたものは承認されないことを T1 で確かめている。
* 上のテストが通る。テストは実時間を待たない（外部プロセスは偽のスクリプト）。変更したパッケージのテスト（`go test -count=1 ./internal/model/ ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない。引数の並びを確かめている既存のテストは、仕様書 §2.1 の並びに合わせて期待値を更新する（何を確かめているかは変えない）。呼び出しのシグネチャの変更に合わせて既存のテストの呼び出しを直す。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.0・§2.1・§2.5 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 53 への引き継ぎ（範囲つきで許可するツールの定数の名前と置き場所。拒否の案内の分岐で使う）
* Phase 52 への引き継ぎ（`AgentCommand` に Codex の引数を差し込む位置、`codex_disable`・`global_mcp`・`project_mcp` の取り出し方、最終レビューでレビュー担当を作り直す位置）
