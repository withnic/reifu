# Phase 52: ランのエージェントのツールと MCP — Codex の機能と MCP を調べて止める（`docs/specs/041_agent_tool_scope.md` §2.2・§2.5）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/041_agent_tool_scope.md`（本フェーズ担当: §2.2 Codex の起動引数、§2.5 互換性・セキュリティ、§3 テスト設計の T3・T4。§2.0 の `runner.tools` は Phase 51 で実装済み）
* `docs/design/02_data_modeling.md` §4.4（既定エージェントコマンド一覧。文書の更新は Phase 53 で行う）
* 対象ファイル: `internal/runner/agents.go`（`resolveAgent` の `codex`、`withAgySettings` と同じ形の `withCodexScope`）、新しい `internal/runner/codex_scope.go`（調べる処理。置き場所は任意）、`internal/runner/runner.go`（`preflight`。`lookPath` で `e.implementPath`・`e.reviewPath` を決めた後に調べ、実装担当・レビュー担当に当てる）、`internal/runner/final_review.go`（`reviewRun` で作り直すレビュー担当に、`withAgySettings` と同じ位置で同じ引数を当てる）、`internal/runner/feature.go`・`spec_review.go`・`lessons_extract.go`（組み込みの `codex` を使う実行の開始と、それぞれの `DryRun`）、`internal/fsx`（`ValidateWithinRoot`）
* 既存のテスト: `internal/runner/agents_test.go`、`internal/runner/runner_test.go`（偽のエージェントのスクリプトの補助関数・dry-run のテスト・最終レビューのテスト）、`internal/runner/feature_test.go`・`spec_review_test.go`・`lessons_test.go`（dry-run のテスト）

## 2. 今回の実装タスク

1. **引数を作る**（§2.2）: 止める機能の一覧は `codex_disable`（なければ既定値）。`codex features list` の出力から機能名の集合を作り、一覧のうち集合にあるものだけを `--disable` にする。`global_mcp` が偽のときだけ `codex mcp list --json` から `enabled` が真のサーバーを `-c mcp_servers.<name>.enabled=false` で止める。`project_mcp` が真のときだけ `.codex/config.toml` の `[mcp_servers.<name>]` の見出しにあるサーバーを止める対象から外す（偽なら `.codex/config.toml` を読まない）。名前は `[A-Za-z0-9_-]+` だけ。ほかは渡さず警告。引数は `-` の前に入れる。
   * `.codex/config.toml` の読み方: 親（`<root>/.codex`）を `fsx.ValidateWithinRoot` で確かめ、最後の要素を `os.Lstat` で見て通常のファイルだけを開き、1 MiB までしか読まない（超えたら定義なし＋警告。リンク・ディレクトリ・ないときは定義なしで警告なし）。
2. **調べる処理**（§2.2）: 起動は固定の引数・シェルを通さない・解決した実行ファイルのパス・作業ディレクトリはルート・環境は `agentEnvironment`・標準入力は空・10 秒で打ち切り（`context.WithTimeout`。上限は差し替えられるようにする）。標準出力は 1 MiB まで読み、超えたら読めない扱い。失敗したら、その部分の引数を足さずに `warning: could not inspect codex <features|mcp servers>: <理由>`（理由は 1 行に切り詰める）を 1 行出して続ける。ログに出すのは止めた名前だけ。テストで起動を差し替えられるようにする（引数を受け取り、標準出力とエラーを返す関数の項目）。
3. **当てる関数**: 調べた引数を実行の状態に持ち、組み込みの `codex` の `AgentCommand` にだけ `-` の前へ差し込む関数（例: `withCodexScope(agent, args)`。カスタムのエージェント・`codex` 以外には何もしない）を用意する。
4. **入口への組み込み**（§2.2 の「調べる時と回数」）: 組み込みの `codex` を使う実行で、Codex の実行ファイルのパスを解決した直後に 1 回だけ、解決したパスで調べ、その実行の中で同じ引数を使う。パスを解決する前（`prepare` など）では調べない。
   * `run`: `preflight` で `lookPath` が `e.implementPath`・`e.reviewPath` を決めた後。その再開の手順で要ると判断された（`needsImplementer`・`needsReviewer`。最終レビューが残っているときを含む）組み込みの `codex` だけを対象にし、実装担当とレビュー担当の両方が Codex なら 1 回だけ調べて両方に当てる。Codex を使わない再開（コミットの手順からの再開など）では子プロセスを起動しない。**最終レビュー**（`final_review.go` の `reviewRun`）で `ResolveReviewer` から作り直すレビュー担当にも、`withAgySettings` を当て直すのと同じ位置で同じ引数を当てる（調べ直さない）。`--resume` では再開した実行の `preflight` で調べ直す（ラン記録には保存しない）。
   * `feature`: `DryRun`（または完了済み）で戻る分岐より後、`lookPath` が `f.implementPath`・`f.reviewPath` を決めた後。
   * `spec review`: `DryRun` で戻る分岐より後、`lookPath` が `s.implementPath`・`s.reviewPath` を決めた後。
   * `lessons extract`: `runLessonsJobs` の中で、`lookPath` の後、ジョブを回すループの前。警告は `runLessonsJobs` が `result.Warnings` に集める `Diagnostics` に出す（`--json` の `warnings` に載る）。
   * `DryRun` のときはどの入口でも調べない（上の位置はどれも dry-run で戻る分岐より後。計画の `agent.argv` は今と同じ Codex の引数、警告も出さない。`--json` の `stdout` は JSON だけ）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T3 `TestCodexScopeArgs`・`TestCodexScopeProbeBounds`（`internal/runner/agents_test.go` または `codex_scope_test.go`）: `codex features list` と `codex mcp list --json` の出力の文字列、`.codex/config.toml` の中身を渡し、作る引数を表駆動で確かめる（既定値・設定した一覧・空の一覧、ある機能だけ・`removed` も可・ない名前は渡さない・`project_mcp` が偽ならプロジェクトのサーバーも止める・真ならプロジェクトのサーバーは止めない・`enabled` が偽のものは止めない・`global_mcp` が真なら MCP を調べない・不正な名前は警告）。境界: 出力と `.codex/config.toml` が 1 MiB を超える、`.codex/config.toml` がリンク・ディレクトリ、`.codex` がルートの外を指すリンク（作れない環境ではそのケースを飛ばす理由をコメントに書く）。失敗: 差し替えた起動の関数が起動エラー・非ゼロ終了・`context.DeadlineExceeded`（打ち切り。実時間を待たない）を返すと、その部分を足さずに警告。起動の関数が受け取る引数が固定で、環境が `agentEnvironment` と同じであること。
* T4 `TestRunCodexScopeProbedOnce`・`TestDryRunDoesNotProbeCodex`（`internal/runner/runner_test.go`）: 偽の `codex` スクリプトが受け取った引数と、調べるための呼び出しの回数を記録し、実装・レビュー・**最終レビュー**の Codex に同じ `--disable`・`-c mcp_servers...` が渡り、調べたのが 1 回であることを確かめる。`run`・`feature`・`spec review` の `--dry-run` では呼び出しが 0 回で、計画の `agent.argv` に `--disable`・`-c mcp_servers` が入らないことを確かめる。`TestLessonsExtractDryRunDoesNotProbeCodex`（`internal/runner/lessons_test.go`）: `lessons extract --dry-run --agent codex`（抽出する履歴があるとき）で偽の `codex` の呼ばれた回数が 0。`TestCodexScopeAppliedAtEntries`: dry-run でない `feature`・`spec review`・`lessons extract` でも、偽の `codex` が受け取ったエージェントの引数に `--disable` が入り、調べたのが 1 回（表駆動で 1 本にまとめてよい）。`run` で Codex を使わない手順からの再開では調べない。`lessons extract --json` で調べるのに失敗したときの警告が `warnings` に載る。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（外部プロセスは偽のスクリプト、打ち切りは差し替えた起動の関数が `context.DeadlineExceeded` を返す形）。変更したパッケージのテスト（`go test -count=1 ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない。Codex の引数の並びを確かめている既存のテストは、仕様書 §2.2 の並びに合わせて期待値を更新する（何を確かめているかは変えない）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.2・§2.5 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 53 への引き継ぎ（文書に書くべき今の Claude と Codex の引数の並びと `runner.tools` の形（`project_mcp` と MCP の 3 つの状態、dry-run の扱い、最終レビューへの当て方を含む）、救済の判定を共通にするために触る箇所）
