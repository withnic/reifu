# 048: プリセット既定ゲートへのフェーズ別テスト組み込みと、指摘のみレビューの再実行抑止

## 1. 背景・目的

仕様 047 で各言語プリセットの `workflow.gate_steps` に非破壊リンターを既定設定したが、ユニット／結合テストは `workflow.test_sizes`（`reifu hook verify`）側のみに置かれており、Stop フックを持たないエージェント（Codex CLI 等）がテスト実行を省略してもリンターのゲートだけ通ってレビューに進み得る状態だった。

一方、実装直後にゲートでリンターとフェーズの大きさに応じたテストを通過済みであれば、続く「指摘のみレビュー（read-only `review` ステップ）」で同じコマンド一式をもう一度実行する理由はなく、重複実行によるターン数・トークン消費を抑えられる。

本仕様では、各言語プリセットの `workflow.gate_test_sizes` にフェーズサイズ別のテストを既定設定し、`reifu run` のレビュープロンプトへ通過済みゲートコマンドの事実と再実行抑止の指示を明示する。

### In-Scope
* 言語プリセット 6 種（`go-cli`・`rust-cli`・`ts-web`・`ts-electron`・`python-uv`・`kotlin-android`）の `workflow.gate_test_sizes` にフェーズサイズ別のテストを既定設定（`minimal` は空のまま）
* `internal/template/engine.go` の `sizedSteps` で、小さいサイズに既に含まれる同一コマンドの重複表示を抑制
* `internal/runner/steps.go` の `review` プロンプトヘッダに、直前に通過したゲートコマンド一覧（`## Gate verification already passed`）を明記
* 指摘のみモード（`!e.run.ReviewFix`）でゲート通過済みのとき、`reviewReadOnlyInstruction` の後ろに「通過済みコマンドを再実行せず、差分・仕様・セキュリティ・テスト妥当性に集中する」指示を付与（ゲートに `gate_test_sizes` が含まれる場合と `gate_steps` のみの場合で事実を正確に区別する）
* `prompts/review.md` およびテンプレート `internal/template/embedded/prompts/review.md.tmpl` の最終検証欄に、ゲート通過済みコマンドの再実行抑止を 1 文追記
* `docs/specs/README.md` の索引更新

### Out-of-Scope
* `reifu` 自身の `.reifu.jsonc` への `gate_test_sizes` 追加
* 変更ファイルからの依存グラフ解析によるテスト自動選別（言語標準キャッシュ＋仕様 043 のサイズ分割に委ねる）
* 直接修正モード（`--review-fix`）でのレビュー後検証の省略（直接修正モードは編集を伴うため従来どおり）

## 2. 詳細仕様

### 2.1 各言語プリセットの既定 `workflow.gate_test_sizes`

| プリセット | 既定 `workflow.gate_test_sizes` | 備考 |
| --- | --- | --- |
| `go-cli` | `small`: `[["go", "test", "-short", "./..."]]`<br>`medium`: `[["go", "test", "./..."]]` | `large` はゲート対象外 |
| `rust-cli` | `small`: `[["cargo", "test", "--", "--skip", "medium_"]]`<br>`medium`: `[["cargo", "test"]]` | `large` はゲート対象外 |
| `ts-web` | `small`: `[["npm", "test"]]` | 未定義になり得る `test:medium` は入れない（`small` が `medium` / `full` でも解決される） |
| `ts-electron` | `small`: `[["npm", "test"]]`<br>`medium`: `[["npm", "test"], ["npm", "run", "test:e2e"]]` | `small` フェーズでは `test:e2e` を回さず、`medium` 以上と最終フェーズで回す |
| `python-uv` | `small`: `[["uv", "run", ..., "pytest", "-m", "not slow"]]` | `slow`（`large`）はゲート対象外 |
| `kotlin-android` | `small`: `[["./gradlew", "testDebugUnitTest"]]` | Windows では仕様 047 の `resolveGateCommand` で `gradlew.bat` へ解決 |
| `minimal` | なし（空） | 言語未確定のため |

### 2.2 `sizedSteps` の重複表示抑制（`internal/template/engine.go`）
* `sizedSteps(sizes)` は小さいサイズ（`small` → `medium` → `large`）から順に走査し、より小さいサイズで既に出力済みのコマンド文字列は後続サイズでは重複出力しない（プロンプト文面が「`<size>` 以上のフェーズと最後のフェーズ」と記載しているため）。

### 2.3 レビュープロンプトへの通過済みゲート引き継ぎと再実行抑止（`internal/runner/steps.go`）
* `(e *execution) review(...)`:
  * `steps := e.phaseGateSteps(p)` が 1 件以上のとき、プロンプトヘッダ（`diff stat` の直後）に以下のセクションを出力する：
    ```markdown
    ## Gate verification already passed

    reifu already ran and passed the following gate commands on the current changes (test size: <effective size>):
    - `<cmd 1>`
    - `<cmd 2>`
    ```
  * `steps` が空のときは出力しない。
* `(e *execution) agentWithAnswer(...)`:
  * `step == reviewStep && !e.run.ReviewFix` かつ `len(e.phaseGateSteps(p)) > 0` のとき、`reviewReadOnlyInstruction` の直後に以下を追記する：
    * このフェーズで `gate_test_sizes` のコマンドが 1 件以上解決された場合：
      `直前の実装・修正に対し、reifu のゲートが上記のコマンド（リンターおよびこのフェーズの大きさのテスト）を通過済みです。指摘のみモードではこれらを再実行せず、差分・仕様整合性・セキュリティ・テストの妥当性の確認に集中してください（ゲート対象外の個別テストだけ必要時に実行可）。`
    * `gate_steps` のみで `gate_test_sizes` のコマンドが解決されなかった場合：
      `直前の実装・修正に対し、reifu のゲートが上記のコマンドを通過済みです。指摘のみモードでは通過済みのコマンドを再実行しないでください（テストがゲート対象外の場合は必要に応じ変更範囲のテストのみ確認してください）。`
  * 直接修正モード（`e.run.ReviewFix == true`）やゲート未設定時、および `feature` / `spec review` / `final review` にはこの文言を付けない。

### 2.4 レビュープロンプト文面
* `prompts/review.md` および `internal/template/embedded/prompts/review.md.tmpl` の 6.「最終検証」に「`reifu` のゲートで直前に通過済みのコマンド（プロンプト記載）は再実行しない。」を追記する。

## 3. 受け入れ基準

- [x] 言語プリセット 6 種の `workflow.gate_test_sizes` が §2.1 のとおり設定され、`minimal` は空である（T1）
- [x] `sizedSteps` が `ts-electron` の `npm test` のような下位サイズ重複コマンドを二重出力しない（T1）
- [x] `reifu new` / `reifu preset apply` 経由で `gate_steps` と `gate_test_sizes` が自動承認される（T2）
- [x] 指摘のみレビューでゲート通過済みコマンドがヘッダへ記載され、`gate_test_sizes` の有無に応じて正確な再実行抑止メッセージが付き、ゲートなし／直接修正モードでは付かない（T3, T4）
- [x] `prompts/review.md` およびテンプレート版にゲート通過済みコマンドの再実行抑止文言がある（T1）

## 4. テスト設計

| ID | 対象 | 置き場所 | テスト名 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | 全プリセットの `gate_test_sizes`・`sizedSteps` 重複抑止・`review.md` テンプレート文言 | `internal/template/engine_test.go` | `TestBuiltInPresets`, `TestPythonUVPreset`, `TestPresetTestSizes` | Small |
| T2 | `reifu new`・`reifu gate`・`reifu preset apply` での `gate_test_sizes` 反映と自動承認 | `cmd/reifu/gate_test.go`, `cmd/reifu/preset_apply_test.go` | `TestGateCLI`, `TestGateCLIPresetsWithoutGate`, `TestPresetApplyTestSizes` | Medium |
| T3 | `gatePassedHeader` / `gateVerifiedReviewNotice` の 3 分岐（ゲートなし・`gate_steps` のみ・`gate_test_sizes` あり） | `internal/runner/gate_test.go` | `TestReviewGatePassedNotice` | Small |
| T4 | `reifu run`（指摘のみレビュー vs 直接修正レビュー）でレビュアーが通過済みゲート情報と再実行抑止指示を受け取る | `internal/runner/gate_test.go` | `TestRunReviewReceivesPassedGateNotice` | Medium |

* **差し替えるもの**: T4 は既存の偽エージェント・偽ゲートヘルパーと `t.TempDir()` を使用し、実時間は待たない。
* **手動確認**: なし（すべて自動テストで検証可能）。
