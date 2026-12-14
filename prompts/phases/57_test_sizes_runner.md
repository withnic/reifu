# Phase 57: テストの大きさ — フェーズの宣言・最後のフェーズ・エージェントの環境・ゲート・プロンプト（`docs/specs/043_test_sizes.md` §2.3・§2.4・§2.6）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/043_test_sizes.md`（本フェーズ担当: §2.3 フェーズの宣言、§2.4 最後のフェーズの判定、§2.6 `reifu run` での扱い、§3 テスト設計の T7〜T10・T15。§2.7 のうち `writeGate` の未承認のエラー文。§2.2・§2.5・§2.7 の土台は Phase 56 で実装済み。Phase 56 の引き継ぎを参照）
* `docs/specs/037_test_design_and_review_mode.md` §2.2（レビューモードの行の読み方。同じ形で読む）、`docs/specs/017_verify_gate.md` §3.2・§3.5（ゲートの流れと記録）、`docs/specs/024_no_gate_warning.md`
* `docs/design/02_data_modeling.md`（「テストの大きさ」の節、ゲートの段落）・`docs/design/03_architecture.md` §4.6「テストの大きさ」
* 対象ファイル: `internal/runner/runner.go`（`phaseReviewMode` の隣に大きさの行の読み取り、`prepare` の記録と最後のフェーズの判定、`selectPendingPhases`・`decidePhases` の使い方）、`internal/runner/steps.go`（エージェントの起動の環境）、`internal/runner/agents.go`（`agentEnvironment`）、`internal/runner/codex_scope.go`・`final_review.go`・`feature.go`・`spec_review.go`・`lessons_extract.go`（フェーズの外の起動で継承した値を除く所。共通の `agentEnvironment` で除けば呼び出し元は変えなくてよい）、`internal/runner/gate.go`（`checkGate`・`passGate`・`runGate`・`runGateCommand`・ゲートの空の警告・`writeGate` の未承認のエラー文）、実装・レビューのプロンプトを組み立てる所、`internal/app/run_cmd.go`（`--dry-run` の人向けの出力。今は `plan.Gate.Steps` の `Gate:` 行だけを出す）
* 既存のテスト: `internal/runner/runner_test.go`（`fixture`・偽のエージェントのスクリプトの補助関数・`TestPhaseReviewModeLocked`）、`internal/runner/gate_test.go`（`TestGateSetsVerifyForce` などゲートのスクリプトの補助関数・未承認のエラー文を比べるテスト）、`internal/app/run_cmd_test.go`（`--dry-run` の出力のテスト）

## 2. 今回の実装タスク

1. フェーズファイルの `* **テスト**:`・`* **Tests**:` の読み取り（§2.3。エラーの文言どおり）。新しいランの `prepare` でレビューモードと同じ所で読み、`PhaseRunRecord.TestSize` に入れる。
2. 最後のフェーズの判定（§2.4）: 選んだフェーズの最後の 1 つについて、`discover` の並びで後ろに `decidePhases` で未完了のフェーズがなければ `TestSizeFinal` を真にする。`--force`・`--phase`・`--from` でも同じ規則。`--resume` では記録を使う。
3. エージェントの環境（§2.6）: `agentEnvironment` で継承した `REIFU_TEST_SIZE` を除き、フェーズの手順の起動でだけ `REIFU_TEST_SIZE=<EffectiveTestSize>` を足す。
4. ゲート（§2.6）: フェーズのゲートのコマンドを `gate_steps` ＋ `ResolveTestSize(gate_test_sizes, 有効な大きさ)` にし、全体が空ならそのフェーズのゲートを回さない。`runGateCommand` の環境に `REIFU_TEST_SIZE` を足す（継承した値は除く。`REIFU_VERIFY_FORCE=1` は今のまま、`cmd.Environ()` から作る形も今のまま）。承認の確認（`checkGate`）は Phase 56 の `Gate` の比較をそのまま使う。`writeGate`（未承認のエラー文）に `gate_test_sizes` の大きさごとのコマンドを足す（Phase 56 から移した。既存のテストが文言を比べていれば、何を確かめるかを変えずに期待値を合わせる）。
5. プロンプトの節（§2.6 の文）を、有効な大きさが `full` でなく `test_sizes` か `gate_test_sizes` があるときだけ、実装・差し戻し修正・ゲートの直し・レビュー（`full`・`light`）のプロンプトの最後（報告の書き方の前）に足す。大きさ・検証の文・ゲートの文は §2.6 のとおり `ResolveTestSize` で解決した名前・コマンドから組み立てる（`small` と決め打ちしない。`test_sizes` が有効な大きさより小さいものだけを持つ場合・`test_sizes` が空で `gate_test_sizes` だけの場合の文を §2.6 のとおりにする）。
6. 警告（§2.6）: 大きさを宣言したのに設定が空のときの警告を 1 回。ゲートの空の警告の条件を「`verify_steps` か `test_sizes` があり、`gate_steps` と `gate_test_sizes` がどちらも空」にする（文言は変えない）。
7. `--dry-run` の人向けの出力（`internal/app/run_cmd.go`）に `Test size: <phase>: <大きさ>`（最後のフェーズは `full (last phase)`。§2.6 の出す条件を満たすときだけ）の行と、`Gate:` の行のあとに `gate_test_sizes` の大きさごとの `Gate (<size>): <コマンド>` の行を足す（§2.6）。JSON は `state.phases[]` の新しいキーと `gate.gate_test_sizes` で出る。

## 3. このフェーズで書くテスト（仕様書 §3）

* T7 `TestPhaseTestSize`（`internal/runner/runner_test.go`）
* T8 `TestRunTestSizeFinalPhase`（`internal/runner/runner_test.go`）
* T9 `TestRunTestSizeEnvAndGate`（`internal/runner/gate_test.go`）
* T10 `TestRunTestSizePromptAndWarnings`（`internal/runner/runner_test.go`）
* T15 `TestRunDryRunTestSize`（`internal/app/run_cmd_test.go`）

各テストの中身は仕様書 §3 の表の「対象」のとおり。偽のエージェント・ゲートのスクリプトに、見た `REIFU_TEST_SIZE` と回したコマンドを `.reifu/` の下のファイルへ書かせる。テストのプロセスの環境変数は `t.Setenv` で変える。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（偽のエージェント・ゲートのスクリプト・一時 Git リポジトリ・既存テストと同じ短いハートビート）。変更したパッケージのテスト（`go test -count=1 ./internal/runner/` と `go test ./internal/app/`）を、環境変数 `REIFU_TEST_SIZE=small` を入れた状態で回し（受け継いだ値で既定の `full` を前提にしたテストが落ちないことの確認。値のない状態は仕上げの `reifu hook verify` が回すので、値なしで重ねて回さない）、仕上げは `reifu hook verify` に任せる。
* 大きさ・環境に関わるテスト（T8〜T10・T15 と、エージェントの起動・ゲートの環境を確かめる既存のテスト）は、先頭で `t.Setenv("REIFU_TEST_SIZE", "")` を呼んで受け継いだ値を消してから、確かめるケースの値を入れる（仕様書 §3 の「差し替えるもの」）。T9 の「reifu 自身の環境には足さない」確認も、消したうえで行う。
* `--dry-run` の `Test size:` の行は、`test_sizes`・`gate_test_sizes` のどちらかが空でないか、選んだフェーズのどれかが大きさを宣言したときだけ出す（仕様書 §2.6）。T15 で出ない対照ケースも確かめる。並行処理は変えないので `-race` は不要。
* ステップの制限時間（未設定で 30 分）に収めるため、T8〜T10 はそれぞれ表駆動で 1 本にまとめ、偽のエージェントとゲートのスクリプトの準備は既存の補助関数（`fixture`・`reviewModeFixture`・`TestGateSetsVerifyForce` が使うもの）を使う。`internal/runner` のテストは `-run` で新しいテストと直したテストだけを先に回し、パッケージ全体は最後に 1 回だけ回す。見込みは終わりの全体検証を含めて 25〜30 分で、30 分に近い（`-run` での絞り込みを優先し、パッケージ全体を繰り返し回さない）。
* `* **テスト**:` のないフェーズファイル・`test_sizes` も `gate_test_sizes` もない設定・新しいキーのない古いラン記録で、エージェントの起動・ゲート・プロンプトが今と同じ（環境に `REIFU_TEST_SIZE=full` が足されることを除く）。既存のテストの期待値を消したり緩めたりしない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.3・§2.4・§2.6 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 58 への引き継ぎ（プロンプトの節の実際の文言、`--dry-run` の行の形、ゲートの空の警告の条件）
