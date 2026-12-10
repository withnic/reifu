# Phase 48: 設計時のテスト設計 — プロンプトと手順文（`docs/specs/037_test_design_and_review_mode.md` §2.1）

* **レビュー**: light

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/037_test_design_and_review_mode.md`（本フェーズ担当: §2.1 全体、§2.1.2 のレビューモードの固定と見直しの説明、§3 テスト設計の T11・T12・M1・M2、§5 手動確認の手順）。仕様書 §3 そのものが、ここで求める「テスト設計」の節の書き方の例になる。
* 対象ファイル: `prompts/add_feature.md`・`prompts/spec_review.md`・`prompts/review.md`、`internal/template/embedded/prompts/add_feature.md.tmpl`・`spec_review.md.tmpl`・`review.md.tmpl`、`internal/runner/feature_prompt.go`（`featureProtocolInstruction`・`featureGuide`）、`HOWTO.md`（「機能を追加・仕様変更する」）
* 既存のテスト: `internal/template/engine_test.go`（生成するプロンプトの語句の表駆動テスト・`FeatureGuide`）、`internal/runner/feature_test.go`

## 2. 今回の実装タスク

1. **`add_feature.md`（reifu 自身とテンプレート）**: §2.1.1 の「テスト設計」の節（受け入れ基準との対応を `T1` などの ID で・ケース・差し替えるもの・手動確認）を仕様書の必須の中身に足す。§2.1.2 のとおり、Step 3 でフェーズの完了条件にテスト設計の ID を書かせ、すべての ID をいずれかのフェーズに割り当てさせる。レビューモードの行の説明に `（固定）` と実装担当による 1 段階の見直しを足し、境界・並行処理・永続データ・外部プロセスを変えるフェーズには `full（固定）` を勧める。テンプレートの `[[ ... ]]` の分岐は壊さない。
2. **`spec_review.md`（両方）**: §2.1.3 の 4 つの確認を足す。テンプレートの「プロジェクト固有の確認観点」の見出しより前に置く。
3. **`review.md`（両方）**: テスト網羅性の項目に §2.1.4 の確認を足す。テスト設計のない古い仕様書では従来どおりと書く。既存の「偽の時計」の文は残す。
4. **`featureProtocolInstruction`**: §2.1.5 の文言に直す。`featureGuide` のフォールバックの分岐は変えない（テンプレートの描画が同じ内容になることをテストで確かめる）。
5. **`HOWTO.md`**: 設計担当の説明に、仕様書がテスト設計を含み、フェーズの完了条件がその ID を引くことを 1 文で足す。
6. **仕様と文書の照合（M2）**: 仕様書 §3 の M2 の手順で、reifu 自身の `.reifu.jsonc` の保護パスと、`HOWTO.md`（Phase 47 で足したレビューモードの段落を含む）・`docs/design/02`・`03`・ADR-031 が仕様書 §2.3〜§2.8 と一致することを読み比べ、食い違いがあれば文書を直す。そのうえで `docs/specs/037_test_design_and_review_mode.md` §4 の A に関する 4 項目と、ドキュメントの一致の項目（M2）を、満たしたものだけ `- [x]` にする。M1 は手動確認なので `- [ ]` のまま残し、§5 の手順が今の実装と合っているかだけ確かめる（合わなければ手順を直す）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T11（`internal/template/engine_test.go`）: 既存の表駆動の語句の確認に、`prompts/add_feature.md` の `テスト設計`・`T1`・`（固定）`、`prompts/spec_review.md` のテスト設計の網羅とフェーズへの割り当て、`prompts/review.md` のテスト設計どおりかの確認を足す。`FeatureGuide(cfg, false)`・`FeatureGuide(cfg, true)` にも同じ語句が入ることを確かめる。
* T12 `TestFeaturePromptMentionsTestDesign`（`internal/runner/feature_test.go`）: reifu 自身の `prompts/` の 3 ファイルを読んで同じ観点の語句があること、`featureProtocolInstruction` に「テスト設計」が入ること。
* M1: 自動テストにしない。§5 の手順を残す。
* M2: 自動テストにしない。タスク 6 で文書を照合し、完了時の出力に照合した文書と直した箇所を書く。

## 4. 完了条件

* 上のテストが通る。Go のコードの変更は `featureProtocolInstruction` の文言とテストだけ。変更したパッケージのテスト（`go test ./internal/template/ ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。`-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない（文言の変更に合わせた期待値の更新は可）。
* 生成するテンプレートとは別に、reifu 自身の `prompts/` も同じ趣旨になっていること。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、§2.1 の各項目との対応
* 書いたテストと T 番号の対応
* 仕様書 §4 でチェックした項目と、残した項目（M1）
* 検証コマンドの結果
