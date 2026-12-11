# Phase 47: 実装担当によるレビューモードの見直し（`docs/specs/037_test_design_and_review_mode.md` §2.2〜§2.8）

* **レビュー**: full

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/037_test_design_and_review_mode.md`（本フェーズ担当: §2.2〜§2.8、§3 テスト設計の T1〜T10）
* `docs/design/02_data_modeling.md`（「フェーズのレビューモード（仕様 037）」の段落）、`docs/design/03_architecture.md`（「レビューモードの見直し」）
* `docs/adr/031_implementer_review_mode_downgrade.md`
* 既存コード: `internal/runner/runner.go`（`phaseReviewMode`・`prepare`・`preflight`）、`internal/runner/steps.go`（`runPhase`・`implement`・`agent`・`agentWithInstruction`・`agentAnswer`）、`internal/runner/spec_review.go`（`agentAnswer` から読む例）、`internal/runner/verdict.go`（`lastMarker`・`implementReportInstruction`）、`internal/runner/git.go`（`git`・`sourcePaths`）、`internal/model/run_state.go`（`PhaseRunRecord`）、`internal/model/config.go`・`gate.go`（`WorkflowModel`・検証と既定値の書き方）

## 2. 今回の実装タスク

1. **設定**（§2.6）: `model.WorkflowModel` に `ReviewDowngradeMaxLines *int`（`review_downgrade_max_lines`）・`ReviewProtectedPaths []string`（`review_protected_paths`）を足し、既定値 200 込みの取得関数と検証を足す。
2. **記録の型**（§2.3・§2.7）: `PhaseRunRecord` に `ReviewModeLocked bool`（`review_mode_locked,omitempty`）と `ReviewModeDecision *ReviewModeDecision`（`review_mode_decision,omitempty`。`design`・`requested`・`adopted`・`reason`・`rejected_by`・`diff_lines`）を足す。
3. **固定**（§2.3）: `phaseReviewMode` が固定の有無も返すようにし、`prepare` で保存する。
4. **`internal/runner/review_mode.go`（新規）**: 要求の読み取り（§2.4）、採用の規則（§2.5。`review_prompt_missing` を含む。純粋な関数で、`prompts/review.md` の有無は事実の構造体で渡す）、保護パスの照合（§2.6。純粋な関数）、差分の事実の取得（§2.6。Git の引数は `--no-replace-objects diff --numstat -z --no-renames --no-textconv --no-ext-diff` に固定。未追跡ファイルは少しずつ読み、上限を超えた時点で数えるのをやめる。パスの照合は続ける）。数値（200・100000・8000・300 文字）は名前の付いた定数にする。
5. **指示文と読み取り**（§2.4）: `implement` の手順で `--no-review` でないときだけ、`implementReportInstruction` の前に見直しの節を足す（マーカーは行頭に置かない。固定・`--no-commit` のときは下げられないことを書く）。`implement` の手順で `agentAnswer` を受け取り、`REIFU_REVIEW_MODE:` は `firstSet(answer.response, answer.text)` からだけ読む。`REIFU_IMPLEMENT: incomplete` の検出は今の `capture` のまま。
6. **判断**（§2.7）: `implement_commit` の手順でゲートとスキャンのあと、台帳の記録と実装のコミットの前に 1 回だけ判断し、記録を保存して標準エラーに 1 行出す。`noReview` を判断のあとに計算し直す。`--resume` では記録済みの判断を使う。`--no-commit` のランでは事実を取らず、下げる要求を `facts_unavailable` で却下する（上げる要求は採る）。
7. **レビュー担当の準備**（§2.6）: `prepare` では `--no-review` でなく未完了のフェーズがあれば（モードに関係なく）、または `--final-review` なら、レビュー担当を解決する。`prompts/review.md` の確認は「`--no-review` でなく、未完了で `review_mode` が `full` または空のフェーズがある」または「`--final-review`」のときだけにする（`light` を外す）。`preflight` では、`--no-review` でなく、`resumeStep` が `implement` で `review_mode_decision` がまだない `none` のフェーズを、`needsReviewer` に入れる（`--review-fix` でなく `ReviewRetries > 0` なら `needsImplementer` にも入れる）。`implement_commit` からの再開は含めない。
8. **reifu 自身の `.reifu.jsonc`**（§2.6）: `workflow.review_protected_paths` を足し、`go run ./cmd/reifu sync` で同期する。
9. **`HOWTO.md`**: レビューモードの段落（609 行目付近）に、固定・実装担当の見直し・2 つの設定キー・組み込みの保護パス・`--no-commit` のランでは下げられないことを足す。

## 3. このフェーズで書くテスト（仕様書 §3）

* T1 `TestPhaseReviewModeLocked`、T2 `TestParseReviewModeRequest`、T3 `TestDecideReviewMode`、T4 `TestMatchProtectedPaths`: 表駆動の単体テスト。
* T5 `TestCollectReviewFacts`: 一時ディレクトリの Git リポジトリ。textconv のドライバ・外部 diff を設定しても、`git replace` で `base_commit` を置き換えても行数が変わらないこと、未追跡ファイルの合計が上限を超えた時点で読むのをやめて `diff_too_large` になり、後ろの保護パスは照合されることも確かめる。シンボリックリンクを作れない環境では既存の fsx のテストと同じ扱いにする。
* T8 では、`--no-commit` の 2 フェーズのランで、小さな 2 つ目のフェーズの引き下げが `facts_unavailable` で却下されることも確かめる。
* T9 では、すべて `none` のランで `preflight` がレビュー担当の実行ファイルを確かめること、`implement_commit` から再開する未判断の `none` のフェーズだけなら実行ファイルがなくても始まること、`prompts/review.md` がないときの `full` の要求が `light` に留まり `review_prompt_missing` が記録されること、そのあとレビューが `fail` で止まっても `prompts/review.md` がないまま `--resume` でレビューから再開できることも確かめる。T10 では、標準エラーにだけ出た行頭の `REIFU_REVIEW_MODE:` を要求として扱わないことも確かめる。
* T6 `TestReviewModeConfig`: `internal/model` の既存の設定テストの並び。
* T7〜T10（`TestRunReviewModeLowered`・`TestRunReviewModeRejected`・`TestRunReviewModeRaised`・`TestRunReviewModeResumeAndIgnored`）: 既存の runner の結合テストと同じく、偽のエージェントのスクリプトと一時 Git リポジトリを使い、ハートビートは短い値にする。

## 4. 完了条件

* 上のテストがすべて通る。並行処理は変えないので `-race` は不要。変更したパッケージのテスト（`go test ./internal/model/ ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる（同じ全体テストを重ねて回さない）。
* 既存のテストを消したり緩めたりしない。
* 実時間を待つテストを書かない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと §2 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
