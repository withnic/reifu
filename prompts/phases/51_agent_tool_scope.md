# Phase 51: ランのエージェントのツールと MCP — 設定、Claude と Codex の起動引数（`docs/specs/041_agent_tool_scope.md` §2.0・§2.1・§2.2・§2.5）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/041_agent_tool_scope.md`（本フェーズ担当: §2.0 設定、§2.1 Claude の起動引数、§2.2 Codex の起動引数、§2.5 互換性・セキュリティ、§3 テスト設計の T0〜T4）
* `docs/design/02_data_modeling.md` §4.4（既定エージェントコマンド一覧。文書の更新は Phase 52 で行う）、`docs/adr/023_claude_accept_edits_and_stream_json.md`
* 対象ファイル: `internal/model/run_state.go`（`RunnerConfig` と `Validate`）・`internal/model/config.go`（JSON の書き出し）、`internal/runner/agents.go`（`resolveAgent`・`ResolveReviewer`）、`internal/runner/runner.go`（実行の準備。`prepareAgySettings` と同じ位置に Codex を調べる処理を置く）、`internal/runner/feature.go`・`spec_review.go`・`lessons_extract.go`（組み込みの `codex` を使う実行の開始）、`internal/fsx`
* 既存のテスト: `internal/runner/agents_test.go`、`internal/runner/runner_test.go`（偽のエージェントのスクリプトの補助関数）

## 2. 今回の実装タスク

1. **設定**（§2.0）: `model.RunnerConfig` に `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`）を足す。「書かれていない」と「空」を区別し、既定値を返す関数（役割ごと）を用意する。`Validate` に §2.0 の検証を足す（エラーは要素の位置が分かる形）。JSON の読み書きで省略が保たれるようにする。テンプレートとプリセットには書き出さない。
2. **Claude**（§2.1）: `resolveAgent` の `claude` の引数を、`--permission-mode`（今と同じ条件）→ `--tools <列挙>` → `global_mcp` が偽なら `--strict-mcp-config`、さらに `.mcp.json` が通常のファイルなら `--mcp-config .mcp.json` → `--allowedTools ...`（最後）の順にする。`--tools` は、`ResolveAgent` なら `implement`、`ResolveReviewer` なら `review` の一覧（なければ既定値）から、読み取り専用なら書き込み系、ネットワークなしなら Web 系を差し引いた残り（順序はそのまま。空ならエラー）。`.mcp.json` の確認にはプロジェクトルートが要るので、`resolveAgent` に渡せるようにする（呼び出し元の変更は最小に）。カスタムのエージェントは変えない。
3. **Codex**（§2.2）: 止める機能の一覧は `codex_disable`（なければ既定値）。`codex features list` の出力から機能名の集合を作り、一覧のうち集合にあるものだけを `--disable` にする。`global_mcp` が偽のときだけ、`codex mcp list --json` と `.codex/config.toml` の `[mcp_servers.<name>]` の見出しから、止めるサーバーを決めて `-c mcp_servers.<name>.enabled=false` にする（名前は `[A-Za-z0-9_-]+` だけ。ほかは渡さず警告）。引数は `-` の前に入れる。
4. **調べる処理**（§2.2）: 組み込みの `codex` を使う実行（`run`・`feature`・`spec review`・`lessons extract`）の開始時に 1 回だけ調べ、その実行の中で同じ引数を使う。起動は固定の引数・シェルを通さない・作業ディレクトリはルート・10 秒で打ち切り（上限はテストで差し替えられるようにする）。失敗したら、その部分の引数を足さずに `warning: could not inspect codex <features|mcp servers>: <理由>` を 1 行出して続ける。ログに出すのは止めた名前だけ。
5. 起動の差し替え: テストで Codex を調べる起動を差し替えられるようにする（関数の項目、または偽の `codex` スクリプト）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T0 `TestRunnerToolsDefaultsAndValidate`（`internal/model` のテスト）: 既定値（`implement` と `review` は別々に戻る、`global_mcp` は偽）、検証のエラー（空配列・不正な名前・重複、要素の位置）、`codex_disable` の空配列は可、JSON の読み書きで省略が保たれる。
* T1 `TestResolveAgentClaudeToolScope`（`internal/runner/agents_test.go`）: 既定値と設定した一覧、`implement` と `review` の使い分け、書き込みあり・読み取り専用のレビュー・ネットワークの有無での差し引き、差し引いて空ならエラー、`global_mcp` による `--strict-mcp-config` の有無、`--allowedTools` が最後でレビューの `Bash(git diff)` などがその後に続くこと、カスタムのエージェントの引数が変わらないこと。
* T2 `TestClaudeProjectMCPConfig`: 一時ディレクトリで、`global_mcp` が偽かつ `.mcp.json` が通常のファイルのときだけ `--mcp-config .mcp.json`（`global_mcp` が真なら付かない）。ない・ディレクトリ・シンボリックリンク（作れない環境ではそのケースを飛ばす理由をコメントに書く）では付かない。
* T3 `TestCodexScopeArgs`: `codex features list` と `codex mcp list --json` の出力の文字列、`.codex/config.toml` の中身を渡し、作る引数を表駆動で確かめる（既定値・設定した一覧・空の一覧、ある機能だけ・`removed` も可・ない名前は渡さない・プロジェクトのサーバーと `enabled` が偽のものは止めない・`global_mcp` が真なら MCP を調べない・不正な名前は警告・失敗と打ち切りでは足さずに警告）。
* T4 `TestRunCodexScopeProbedOnce`（`internal/runner/runner_test.go`）: 偽の `codex` スクリプトが受け取った引数と、調べるための呼び出しの回数を記録し、実装とレビューの両方に同じ `--disable`・`-c mcp_servers...` が渡り、調べたのが 1 回であることを確かめる。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（外部プロセスは偽のスクリプト、打ち切りは上限を短く差し替える）。変更したパッケージのテスト（`go test -count=1 ./internal/model/ ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない。引数の並びを確かめている既存のテストは、仕様書 §2.1・§2.2 の並びに合わせて期待値を更新する（何を確かめているかは変えない）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.0・§2.1・§2.2・§2.5 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 52 への引き継ぎ（文書に書くべき今の引数の並びと `runner.tools` の形、救済の判定を共通にするために触る箇所）
