# Phase 58: テストの大きさ — プリセットの既定値・生成するテンプレート・reifu 自身のプロンプト（`docs/specs/043_test_sizes.md` §2.1・§2.10・§2.11）

* **レビュー**: full

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針。§4 のエージェント中立な指示）
* `docs/specs/043_test_sizes.md`（本フェーズ担当: §2.1 大きさの定義と仕様 037 の種別との対応、§2.10 プリセットの既定値、§2.11 生成するテンプレートと reifu 自身のプロンプト、§3 テスト設計の T11〜T13 と T14 のうちプロンプト。設定・`hook verify`・ランナーは Phase 56・57 で実装済み）
* `docs/specs/037_test_design_and_review_mode.md` §2.1（テスト設計の節。同じ所を直す）、`docs/specs/034_python_uv_preset.md`（`slow` マーカー）、`docs/specs/017_verify_gate.md` §3.4（プリセットで入ったゲートは承認済みとして記録する）
* `docs/lessons/spec_review.md` の「生成する指示文」（設定で変えられるコマンドは設定キーを指し、値は例として書く。`preset apply` 後の初期セットアップは Development commands に置く）
* 対象ファイル: `internal/template/embedded/presets/*.jsonc`（7 つ）、`internal/template/embedded/common/CORE.md.tmpl`（Development commands の新しい小節・§4 の文・python-uv の「重いテストは `slow` に分ける」の `workflow.verify_steps` の文）、`internal/template/embedded/common/neon-specialist.md.tmpl`（ts-electron の E2E の `workflow.gate_steps`）、`internal/template/embedded/agents/ts-electron/codex.md.tmpl`（`npm run test:e2e` の `workflow.gate_steps`）、`internal/template/embedded/docs/03_architecture.md.tmpl`（§5 と完了検証コマンド）、`internal/template/embedded/prompts/add_feature.md.tmpl`・`spec_review.md.tmpl`・`review.md.tmpl`・`phase0.md.tmpl`・`README.md.tmpl`（ゲートの段落）、テンプレートに渡すデータ（`TemplateData` に `test_sizes` を渡す所。Development commands の小節を `workflow.test_sizes` の有無で出し分けるため）、reifu 自身の `prompts/add_feature.md`・`prompts/spec_review.md`・`prompts/review.md`
* 既存のテスト: `internal/template/engine_test.go`（プリセットとプロンプトの表駆動。`phase0.md`・`add_feature.md` のゲートの文を確かめる `hasGate`）、`cmd/reifu/preset_apply_test.go`、`cmd/reifu/gate_test.go`（`TestGateCLI` は ts-electron の `gate_steps` の `npm run test:e2e` を前提にしている）、`cmd/reifu/python_uv_test.go`（python-uv の `verify_steps` を確かめていれば合わせて直す）、`internal/runner/feature_test.go`（`TestFeaturePromptMentionsTestDesign`）

## 2. 今回の実装タスク

1. 7 つのプリセットを §2.10 の表どおりにする（`verify_steps` からテストを外し、`test_sizes` に移す。ts-electron は `gate_steps` を空にして `gate_test_sizes.medium` に `npm run test:e2e`。ts-electron の `setup_note` の「`npm run test:e2e` は reifu がコミットの前にサンドボックスの外で実行します（`workflow.gate_steps`）」を `workflow.gate_test_sizes` の medium として、`small` のフェーズでは回らないことを書き添える）。`full` を解決したコマンドが今の `verify_steps` のテストと同じ範囲になることを確かめる。
2. `CORE.md.tmpl`: Development commands の小節「### テストの大きさ」（§2.11。`workflow.test_sizes` が空でないときだけ。プリセットごとの分け方の規約と例のコマンド）、§4「変更した範囲から」の 1 文、python-uv の `slow` が Large にあたること。
3. `03_architecture.md.tmpl` §5 を Small・Medium・Large の 3 項目にし、完了検証コマンドに `workflow.test_sizes` を足す。
4. テストの移動で古くなる文を直す（§2.11 の「プリセットのテストの移動で古くなる文」）: ts-electron の `codex.md.tmpl`・`neon-specialist.md.tmpl` の `workflow.gate_steps` を `workflow.gate_test_sizes`（`small` のフェーズでは回らない）に、python-uv の `CORE.md.tmpl` の `slow` の項を `workflow.test_sizes` に、`prompts/README.md.tmpl` のゲートの段落に `workflow.gate_test_sizes` を足す。
5. `add_feature.md.tmpl`・`spec_review.md.tmpl`・`review.md.tmpl`・`phase0.md.tmpl` と、reifu 自身の `prompts/add_feature.md`・`spec_review.md`・`review.md` を §2.11 のとおりに直す（テスト設計の種別を「Small／Medium／Large／手動」に、Step 3 に `* **テスト**:` の書き方と選び方、仕様レビュー・コードレビューの観点）。特定のエージェントのツール名を書かない。
6. `preset apply` でプリセットのゲートが承認済みとして記録される既存の処理が、`gate_test_sizes` を含むゲートでも働くことを確かめる（Phase 56 で `Gate` に入ったので、コードの変更は要らない見込み。働かなければ直す）。
7. `add_feature.md.tmpl`・`phase0.md.tmpl` の「1 フェーズの大きさ」のゲートの文（今は `[[ if .Config.Workflow.GateSteps ]]`）を、`gate_steps` か `gate_test_sizes` があるときに出し、`gate_test_sizes` のコマンドを `` `<コマンド>`（`<size>` 以上のフェーズと最後のフェーズ） `` の形で並べる（仕様書 §2.11 の「プリセットのテストの移動で古くなる文」。大きさは `small`・`medium`・`large` の順。ts-electron の `gate_steps` が空になって文ごと消えないため）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T11 `TestPresetTestSizes`（`internal/template/engine_test.go`）
* T12 既存の表駆動に語句を足す（`internal/template/engine_test.go`。`CORE.md` の Development commands の小節（minimal には入らない）・§4 の文・`03_architecture.md`・`add_feature.md`・`spec_review.md`・`review.md`・`phase0.md`・`FeatureGuide`、ts-electron の `codex.md`・`neon-specialist.md`、python-uv の `slow` の項、`prompts/README.md` のゲートの段落。古い文が残らないことも確かめる）
* T13 `TestPresetApplyTestSizes`（`cmd/reifu/preset_apply_test.go`）と、既存の `TestGateCLI`（`cmd/reifu/gate_test.go`）の付け替え（承認・書き換えで未承認・再承認を確かめる内容は変えず、`report.Gate.Steps[0]` を `report.Gate.TestSizes["medium"][0]` に、dry-run の `Gate: npm run test:e2e --headed` を `Gate (medium): npm run test:e2e --headed` に直す）
* T14 のうちプロンプト: `TestFeaturePromptMentionsTestSizes`（`internal/runner/feature_test.go`。reifu 自身の `prompts/` 3 ファイル）

## 4. 完了条件

* 上のテストが通る。変更したテストに絞って回す: `go test ./internal/template/`、`go test -count=1 -run 'TestFeaturePrompt' ./internal/runner/`（このフェーズで変える `internal/runner` のテストは `feature_test.go` だけ）、`go test -count=1 -run 'TestPresetApply|TestGateCLI|TestProjectWorkflowPythonUV|TestHookVerifyPythonUV' ./cmd/reifu/`（ほかに期待値を直したテストがあれば、その名前を `-run` に足す）。パッケージ全体は仕上げの `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 見積もり: 実装 10〜15 分、上のテスト 2〜4 分、終わりの全体検証 4〜5 分で 17〜23 分。
* 規約には、rust-cli の結合テストを Cargo の feature の後ろに置く方法と、python-uv の `slow` extra がなければ `test_sizes.large` から `--extra slow` を省くことも書く（仕様書 §2.10）。
* プリセットの `verify_steps`・`gate_steps` の変更で直す既存のテスト（`engine_test.go` の `hasGate`・`python_uv_test.go`・`gate_test.go` の `TestGateCLI` など）は、何を確かめているかを変えずに期待値だけを直す（テストのコマンドが `test_sizes` に移ったことを確かめる形にする）。既存のテストの期待値を消したり緩めたりしない。
* reifu 自身の `.reifu.jsonc`・`CORE.md`・テストの分割は変えない（Phase 59）。`HOWTO.md`・`README.md` は変えない（Phase 60）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.10・§2.11 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 60 への引き継ぎ（生成される「テストの大きさ」の小節の文言、`HOWTO.md` に書くべきプリセットの変化（ts-electron の E2E のゲート、`preset apply` で書き換わらない `docs/agents/codex.md` の直し方））
