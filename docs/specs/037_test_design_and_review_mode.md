# 037: 設計時のテスト設計と、実装後のレビューモードの見直し

## 1. 背景・目的

### 1.1 テスト設計（A）

`prompts/add_feature.md` は受け入れ基準のチェックリストだけを書かせ、どのテストでどの基準を確かめるかは実装エージェントに任せている。テストの網羅性は実装後のコードレビューで初めて確認するため、抜けが見つかると差し戻しの往復が増え、フェーズの完了条件も「テストを書く」以上に具体的にならない。

本仕様では、仕様書に「テスト設計」の節を必須にし、受け入れ基準とテスト・差し替えるもの（偽の時計など）・手動確認を設計の段階で対応づける。フェーズファイルはテスト設計の項目を完了条件として引き、仕様レビューとコードレビューはそれを照合する。

### 1.2 レビューモードの見直し（B）

フェーズファイルの `* **レビュー**: full|light|none`（コミット adf49a4 で導入。仕様書なし。§2.2 で今の挙動を書き起こす）は設計の時点で決まり、実装してみて分かった重さ（思ったより小さい・大きい）を反映できない。

そこで実装担当が実装の報告で `REIFU_REVIEW_MODE:` を書けるようにする。ただし実装担当に**自分の成果物のレビューを軽くさせることには利益相反がある**（レビューを省けば早く終わり、指摘も受けない）。次の制限で抑える。

* 上げるのは自由。下げるのは設計時のモードから 1 段階だけ。2 段階以上の要求は無視する。
* フェーズファイルで固定でき、固定したモードは下げられない。
* 下げる要求は reifu が事実（差分の行数・保護パス）で確かめ、満たさなければ採らない。実装担当の理由は記録にだけ使う。

仕組みは小さく保つ。判断の結果はラン記録と標準エラーの 1 行に残すだけにし、イベント・`summary.md`・`reifu logs` の表示・`--final-review` との連携は足さない。

## 2. 詳細仕様

### 2.1 A: テスト設計を設計の段階で行う

対象: `prompts/add_feature.md`・`prompts/spec_review.md`・`prompts/review.md`（reifu 自身）と、`internal/template/embedded/prompts/add_feature.md.tmpl`・`spec_review.md.tmpl`・`review.md.tmpl`（生成用。両方を同じ趣旨で直す。文の細部は各ファイルの既存の書き方に合わせてよい）。

#### 2.1.1 `add_feature.md`（Step 2 に足す）

仕様書の必須の節として「テスト設計」を足す。中身は次の 4 つ。

1. **受け入れ基準との対応**: 受け入れ基準ごとに、確かめるテストを `T1`・`T2` … の ID で挙げる。各テストに置き場所（パッケージ／ファイル）・テスト名の案・種別（単体／結合／手動）を書く。1 つの基準を複数のテストで、1 つのテストで複数の基準を確かめてよいが、どの基準もいずれかのテスト（または手動確認）に対応させる。
2. **ケース**: 正常系・異常系・境界値・セキュリティ回帰（パス境界・権限・入力検証・インジェクション・機密など、該当するもの）。
3. **差し替えるもの**: 時計・タイマー・待ち時間・外部プロセス・ネットワーク・ファイルシステムなどのうち差し替えるものと、差し替え方（偽の時計・モック・短い値・一時ディレクトリなど）。テストで実時間を待たない。
4. **手動確認**: 自動テストにできない項目と、その理由・手順。

既存の「受け入れ基準チェックリスト」の項目はそのまま残す。

#### 2.1.2 `add_feature.md`（Step 3 に足す）

* 各フェーズの完了条件に「このフェーズで書くテスト」を、仕様書のテスト設計の ID（例: `T3`〜`T5`）とテスト名の案で書く。テスト設計のすべての ID を、いずれかのフェーズに割り当てる（手動確認の項目は最後のフェーズに「手動確認の手順を残す」として割り当てる）。
* レビューモードの行の説明に、固定（`* **レビュー**: full（固定）`）と、実装担当による見直し（§2.4。固定しなければ 1 段階だけ下げられることがある）を足す。セキュリティ境界・並行処理・永続データ・外部プロセスを変えるフェーズは `full（固定）` を勧める。

#### 2.1.3 `spec_review.md` に足す確認

* 仕様書にテスト設計があり、受け入れ基準のすべてがいずれかのテストまたは手動確認に対応しているか。
* 各テストが実時間を待たない形か（時計・タイマー・外部プロセスなどの差し替え方が書かれているか）。正常系・異常系・境界値・セキュリティ回帰が揃っているか。
* テスト設計のすべての ID が、いずれかのフェーズの完了条件に割り当てられているか（漏れ・存在しない ID・フェーズとテストの置き場所の食い違いがないか）。
* 手動確認に回した項目に理由と手順があるか。

#### 2.1.4 `review.md` のテスト網羅性の項目

従来の観点に加えて、「対象の仕様書にテスト設計があれば、そのフェーズに割り当てられた ID のテストが、書かれた置き場所・種別・差し替え方で実装されているか。名前や置き場所を変えた場合は同じことを確かめているか」を確認させる。テスト設計のない古い仕様書では従来どおりの観点で見る。

#### 2.1.5 reifu 内部の文言

* `internal/runner/feature_prompt.go` の `featureGuide` は、`prompts/add_feature.md`・`prompts/spec_review.md` がないときに `template.FeatureGuide`（同じテンプレートの描画）を使う。テンプレートを直せばフォールバックも揃うため、コードの分岐は変えない。
* `featureProtocolInstruction` の「仕様書、必要な全体設計の更新、フェーズ計画が揃ったら」を「仕様書（テスト設計を含む）、必要な全体設計の更新、フェーズ計画が揃ったら」にする。`featureFixInstruction` は変えない。
* `HOWTO.md` の「機能を追加・仕様変更する」の設計担当の説明に、仕様書がテスト設計を含み、フェーズの完了条件がその ID を引くことを 1 文で足す。

### 2.2 今のレビューモード（コミット adf49a4 の書き起こし）

* **書き方**: フェーズファイルの最初の `## ` 見出しより前の行で、前後の空白を除いて `* **レビュー**:` または `* **Review**:` で始まる最初の行。値は `full`・`light`・`none`。それ以外の値は `<file>: invalid review mode "<値>" (use full, light, or none)` でランを始めない（Exit 1）。行がなければ空文字（`full` と同じ扱い）。
* **読む時点**: 新しいランの `prepare` で 1 回だけ読み、`PhaseRunRecord.review_mode` に保存する。`--resume` は保存した値を使い、フェーズファイルを読み直さない。
* **`full`（または空）**: `prompts/review.md` を指示にしてレビューし、差し戻しは最大 `review_retries` 回。
* **`light`**: `prompts/review.md` を使わず、「差分の要点と完了条件を確かめる」短い指示でレビューする。差し戻しは `min(review_retries, 1)` 回。
* **`none`**: レビューを省き、台帳の記録を実装のコミットに含める（`--no-review` のフェーズと同じ）。
* **レビュー担当の準備**: `--no-review` でなく、未完了で `none` でないフェーズが 1 つでもあれば、レビュー担当を解決し `prompts/review.md` の存在を確かめる。すべて `none` ならどちらもしない。

本仕様はこの挙動を変えずに §2.3 以降を足す。例外は §2.6 のレビュー担当の準備の条件だけ（`prepare` でレビュー担当を解決する条件と `prompts/review.md` の存在を確かめる条件、`preflight` で実行ファイルを確かめる条件）。

### 2.3 固定

* 値の後ろに `（固定）`・`(固定)`・`(locked)` のいずれかを書ける（値との間の空白は 0 個以上。日本語・英語どちらの見出しでも 3 つとも受け付ける）。例: `* **レビュー**: full（固定）`、`* **Review**: light (locked)`。
* それ以外の後ろの文字は、今と同じ `invalid review mode` のエラーにする。
* 固定の有無を `PhaseRunRecord.review_mode_locked`（偽なら省く）に保存し、`--resume` では保存した値を使う。

### 2.4 実装担当の要求（`REIFU_REVIEW_MODE`）

* `implement` の手順のエージェント自身の返答から、`REIFU_REVIEW_MODE:` の最後の行を読む。読み方は `REIFU_IMPLEMENT:` と同じ（`lastMarker`）。理由は直前の空でない 3 行まで・300 文字まで。
* **読む範囲**: `implement` の手順でも `agentAnswer` を受け取り（`agentWithInstruction` の `answer` 引数）、`firstSet(answer.response, answer.text)` から読む（仕様レビューの `spec_review.go` と同じ）。標準エラーと合わせた出力（`capture`）からは読まない。codex などは標準エラーにプロンプトをエコーするため、フェーズファイルや指示文に行頭が `REIFU_REVIEW_MODE:` の例があっても要求として読まないようにする。`REIFU_IMPLEMENT: incomplete` の検出は今と同じく `capture` から読む（変えない）。
* 指示文（下記）とフェーズファイルの例では、マーカーを行頭に置かず文中のコード表記にする。
* 読むのは `implement` の出力だけ。ゲートの直し・差し戻し修正（`review_fix`）の出力は読まない。`--no-review` のランでは読まない。
* 書かなければ何もしない（記録なし。設計時のモードのまま）。
* 要求は判断まで実行中のメモリにだけ持つ。実装のあと判断の前に止まって `--resume` した場合は要求がないものとして扱う（設計時のモードのまま。安全側）。

#### 指示文

`implement` の手順で `--no-review` でないときだけ、`implementReportInstruction` の前に次の趣旨の節を足す（今のフェーズの値と上限の行数を埋める）。`review_fix` には足さない。

```markdown
## レビューの重さの見直し（任意・reifu が読みます）

このフェーズのレビューモードは設計時に `<design>` です（固定のときは「固定のため下げられません」、`--no-commit` のランでは「このランでは下げられません」を足す）。
実装した結果、モードを変えるべきだと判断したときだけ、`REIFU_IMPLEMENT:` の行より前に、理由を直前の 1〜3 行に書いたうえで `REIFU_REVIEW_MODE: full`・`light`・`none` のどれかを 1 行だけ書いてください。書かなければ設計時のモードのままです。

* 上げる（none → light → full）のはいつでもかまいません。迷ったら上げてください。
* 下げられるのは 1 段階（full → light、light → none）だけです。セキュリティ境界、並行処理・ロック、永続データ・保存形式、外部プロセスの起動に触れた変更では下げないでください。
* reifu は差分の行数（追加＋削除で <maxLines> 行まで）と保護されたパスへの変更を確かめ、条件を満たさなければ下げません。
```

### 2.5 採用の規則

順序を `none < light < full`、設計時のモードを `design`（空は `full`）とし、上から最初に当てはまるものを使う。

| 条件 | 採用するモード | 記録する却下の理由 |
| --- | --- | --- |
| 値が `full`・`light`・`none` 以外 | `design` | `invalid_value` |
| 要求が `full`・`design` が `full` でない・判断の時点で `prompts/review.md` がない | `light`（`design` が `none` でも `light` に上げる） | `review_prompt_missing` |
| 要求が `design` 以上 | 要求 | — |
| 固定 | `design` | `locked` |
| 2 段階以上の引き下げ | `design` | `too_many_steps` |
| 事実を取れない（Git 管理でない・Git の失敗・`--no-commit` のラン） | `design` | `facts_unavailable` |
| 差分が保護パスに触れる | `design` | `protected_path` |
| バイナリの変更がある | `design` | `binary_change` |
| 差分の行数 `> workflow.review_downgrade_max_lines` | `design` | `diff_too_large` |
| それ以外（1 段階の引き下げ） | 要求 | — |

* 2 段階以上の要求は丸めずに無視する（設計と大きく食い違うときは設計の判断を優先する）。
* 事実の取得の失敗はフェーズの失敗にしない（下げないだけ）。
* `review_prompt_missing`: `full` を採用するとレビューの手順で止まり、記録が `full` のため `--resume` のたびに `prepare` が Exit 1 を返して `prompts/review.md` を置くまで進めなくなる。そこで `prompts/review.md` を必要としない `light` に留め、上げる意図はできるだけ残す。`light` のフェーズを再開しても止まらないよう、`prepare` の `prompts/review.md` の確認は `full`（または空）のフェーズと `--final-review` に限る（§2.6）。存在の確認は `prepare` と同じ `requireFile(e.Root, reviewPrompt)` で行う。採用の規則の関数は純粋に保つため、存在の有無は事実の構造体で渡す。
* `--no-commit` のランでは HEAD が進まず、各フェーズの `base_commit` がランの開始時の HEAD のままになる。2 つ目以降のフェーズの差分に前のフェーズのコミットしていない変更や `prompts/phases/completed.json`（組み込みの保護パス）が入り、このフェーズの重さを測れないため、Git 管理かどうかに関係なく事実を取らず `facts_unavailable` にする（上げる要求はそのまま採る）。

### 2.6 事実確認と設定

* **範囲**: フェーズの `base_commit`（空なら空の木）から判断の時点の作業ツリーまで。実装担当が自分でコミットした分と未コミットの変更（未追跡ファイルを含む）を合わせる。既存の `sourcePaths()` の除外（`model.RuntimePaths`）と `.gitignore` に従う。
* **行数**: 追跡済みは `git --no-replace-objects diff --numstat -z --no-renames --no-textconv --no-ext-diff <base> -- <sourcePaths>` の追加＋削除。コマンドの引数はこの形に固定する。`--no-textconv`・`--no-ext-diff` は、実装担当が `.git/config`（作業ツリーの差分に出ない）や `.gitattributes` に書いた textconv のドライバや外部 diff で行数を少なく見せることを防ぐ。`--no-replace-objects` は、実装担当が `git replace` で作った `refs/replace/<base_commit>`（作業ツリーに近い木を持つコミットへの置き換え）で行数を少なく見せることを防ぐ。`-`（バイナリ）があれば `binary_change`。未追跡（`git ls-files --others --exclude-standard -z`）は通常のファイルの行数を足し、先頭 8000 バイトに NUL があれば `binary_change`。通常のファイルでないものは中身を読まない（パスの照合には含める）。読むときは `projectPath` でルートの内側であることを確かめる。
* **読み込みの上限**: 未追跡ファイルは少しずつ読んで行を数え、追跡済みの行数との合計が `review_downgrade_max_lines` を超えた時点で読むのをやめて `diff_too_large` にする（ファイル全体を一度にメモリに読まない）。追跡済みの合計だけで上限を超えたときは未追跡ファイルを読まない。ただし保護パスの照合はすべてのパスで行い、`protected_path`・`binary_change` は `diff_too_large` より優先する（§2.5 の順序）。そのため打ち切ったあとも残りの未追跡ファイルのパスは照合し、NUL の確認は打ち切る前に読んだ範囲だけで行う。打ち切ったときの `diff_lines` は打ち切った時点の数（上限＋1 以上）を記録する。
* **保護パス**: 変更のあったすべてのパス（削除を含む）を、組み込みの保護パスと `workflow.review_protected_paths` の和に照らす。照合はスラッシュ区切り・大文字小文字を区別しない `path.Match`。末尾が `/**` のパターンは、そのディレクトリと配下のすべてに一致する。
* **組み込みの保護パス**（設定で外せない）: `.reifu.jsonc`・`prompts/review.md`・`prompts/phases/**`。レビューの仕組みそのものを変える変更で下げさせないため。
* **設定**（`.reifu.jsonc` の `workflow`。エージェントの設定には書き出さない。`reifu sync` では `master_sha256` が変わるだけ）:
  * `review_downgrade_max_lines`: 整数、既定 `200`、`0`〜`100000`（範囲外は `workflow.review_downgrade_max_lines: must be between 0 and 100000`）。
  * `review_protected_paths`: 文字列の配列、既定 `[]`。各要素は空白だけでない・制御文字なし・`\` を含まない・絶対パスでない・`..` の区間を含まない・末尾の `/**` 以外に `**` を含まない・`path.Match` の構文が正しいこと（違反は `workflow.review_protected_paths[<i>]` のエラー）。
  * 値はランの開始時の設定から読む。
* **reifu 自身の `.reifu.jsonc`**: `"review_protected_paths": ["internal/fsx/**", "internal/sysenv/**", "internal/syncer/**", "internal/model/run_state.go", "internal/model/state.go", "internal/runner/ledger.go"]` を足す。
* **レビュー担当の準備**: 上げる要求で `none` のフェーズにレビューが要ることがあるため、2 か所を直す。
  * `prepare`: `--no-review` でなく未完了のフェーズが 1 つでもあれば（モードに関係なく）、または `--final-review` なら、レビュー担当を解決する。`prompts/review.md` の存在確認は、「`--no-review` でなく、未完了で `review_mode` が `full` または空のフェーズがある」または「`--final-review`」のときだけ行う（今の「`none` でないフェーズがある」から `light` を外す。`light` のレビューは `prompts/review.md` を読まず、最終レビューは読むため）。ないまま `full` に上げる要求は §2.5 の `review_prompt_missing` で `light` に留めるので、そのフェーズを `--resume` しても `prompts/review.md` がないことでは止まらない。
  * `preflight`（実行ファイルを `lookPath` で確かめる場所）: 今の `phaseReview := !e.run.NoReview && phase.ReviewMode != "none"` に加えて、`--no-review` でなく、再開する手順（`resumeStep`）が `implement` で、`review_mode_decision` がまだない `none` のフェーズも、まだ上げられる可能性があるものとして扱う（`implement_commit` からの再開では §2.4 のとおり要求がないため上がらない）。このフェーズは `needsReviewer` に入れ、`--review-fix` でなく `ReviewRetries > 0` なら差し戻しがあり得るので `needsImplementer` にも入れる（今の `phaseReview` の式と同じ形）。`review_mode_decision` があるフェーズや、レビューより後の手順から再開するフェーズは、記録の `review_mode` だけで決める（今と同じ）。
  * これにより、すべて `none` のランで `full` に上げたときも `e.reviewPath` が空のままレビューに進むことはない。

### 2.7 実行の流れと記録

* **判断の時点**: `implement_commit` の手順で、ゲート（`passGate`）とコミット前の機密スキャン（`scanBeforeCommit`）を通ったあと、台帳の記録と実装のコミットの前に 1 回だけ判断する（採用が `none` なら台帳を実装のコミットに含めるため）。`runPhase` の `noReview` は判断のあとに計算し直す。
* **記録**: 要求があったときだけ、`review_mode` を採用したモードで上書きし、`review_mode_decision` に `{"design":"light","requested":"none","adopted":"light","reason":"<実装担当の理由>","rejected_by":"diff_too_large","diff_lines":340}` を保存する（`rejected_by`・`reason`・`diff_lines` は該当するときだけ）。保存してからコミットに進む。
* **`--resume`**: `review_mode_decision` があれば判断をやり直さず、その `review_mode` を使う。
* **表示**: 判断したら標準エラーに 1 行出す（`--stream-json` でないとき）。例: `review mode 47_xxx: light -> none`、`review mode 47_xxx: none requested, kept light (diff_too_large: 340 > 200 lines)`。
* **`--no-review`**: 何もしない。**`review_fix`**: モードを変えない。**`--no-commit`**: 要求は読んで判断するが、下げる要求は事実を取らずに `facts_unavailable` で却下する（§2.5）。上げる要求は採る。

### 2.8 互換性・セキュリティ

* `REIFU_REVIEW_MODE` を書かないエージェント、固定を使わないフェーズファイル、新しいキーのない古いラン記録は今と同じ動きになる。
* 変わる点: すべて `none` のランでも `--no-review` でなければ、`implement` から始まる未判断のフェーズがあるとき、レビュー担当を解決し実行ファイルを確かめる。`prompts/review.md` がなくても、未完了のフェーズが `light`・`none` だけで `--final-review` でなければランを始められる（今は `light` があると Exit 1）。
* 判断の根拠は reifu が取る事実だけ。実装担当の理由は記録・表示するだけ（300 文字まで）。
* 要求はエージェント自身の返答からだけ読み、標準エラーにエコーされたプロンプトからは読まない。
* 差分の行数は textconv・外部 diff・replace refs を無効にして取る（実装担当が書ける Git の設定や参照で行数を変えさせない）。
* 未追跡ファイルはルートの内側だけ読み、シンボリックリンクを辿らない。読む量は上限の行数を超えた時点で打ち切る。保護パスの設定は `..`・絶対パスを拒否する。

## 3. テスト設計

| ID | 対象 | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | 固定の書き方の受理・不正な後ろの文字の拒否・行なしは空 | `internal/runner/runner_test.go` | `TestPhaseReviewModeLocked` | 単体（表駆動・一時ディレクトリ） |
| T2 | `REIFU_REVIEW_MODE` の読み取り（装飾・大文字・不正値・理由 3 行・300 文字） | `internal/runner/review_mode_test.go` | `TestParseReviewModeRequest` | 単体 |
| T3 | 採用の規則（§2.5 の各行と優先順位、`review_prompt_missing` で `none`・`light` から `full` の要求を `light` に留める、空の設計は full、行数ちょうど上限／上限＋1、上限 0） | `internal/runner/review_mode_test.go` | `TestDecideReviewMode` | 単体（表駆動・事実は構造体で注入） |
| T4 | 保護パスの照合（`/**`・大文字小文字・組み込み・削除されたパス） | `internal/runner/review_mode_test.go` | `TestMatchProtectedPaths` | 単体 |
| T5 | 差分の事実（numstat の合計・バイナリ・未追跡の行数と NUL・RuntimePaths の除外・空の木・自分でコミットした分・`.gitattributes` と `.git/config` に出力を空にする textconv のドライバや外部 diff を設定しても行数が変わらない・`git replace` で `base_commit` を作業ツリーに近い木のコミットに置き換えても行数が変わらない・未追跡ファイルの合計が上限を超えた時点で読むのをやめて `diff_too_large` になり、それでも後ろの保護パスは照合される） | `internal/runner/review_mode_test.go` | `TestCollectReviewFacts` | 結合（一時ディレクトリの Git リポジトリ） |
| T6 | 設定の既定値と検証（範囲・パターンの各違反・`..`・絶対パス） | `internal/model` の既存の設定テスト | `TestReviewModeConfig` | 単体 |
| T7 | 引き下げの採用で `none` のとき台帳が実装のコミットに入り、レビューを呼ばない | `internal/runner/runner_test.go` | `TestRunReviewModeLowered` | 結合（偽のエージェントのスクリプト・一時 Git リポジトリ） |
| T8 | 却下（行数超過・保護パス・固定）で設計時のモードのレビューが走り、記録と標準エラーの行が出る。`--no-commit` の 2 フェーズのランで、小さな 2 つ目のフェーズの引き下げが `facts_unavailable` で却下される | `internal/runner/runner_test.go` | `TestRunReviewModeRejected` | 結合 |
| T9 | `none` から `full` への引き上げでレビューが走る。すべて `none` のランで `preflight` がレビュー担当の実行ファイルを確かめる（実行ファイルがなければランを始める前に止まる）。`implement_commit` から再開する未判断の `none` のフェーズだけのランでは、レビュー担当の実行ファイルがなくても始まる。`prompts/review.md` がないランで `full` の要求は `light` に留まり、`review_prompt_missing` が記録されて `light` のレビューで完了する。同じ状況でレビューが `fail` で止まったあと、`prompts/review.md` がないまま `--resume` してもレビューから再開できる | `internal/runner/runner_test.go` | `TestRunReviewModeRaised` | 結合 |
| T10 | `--resume` で記録済みの判断を使う。`--no-review` と `review_fix` の出力では読まない。標準エラーにだけ出た行頭の `REIFU_REVIEW_MODE:`（エコーされたプロンプト）は要求として扱わない。書かないエージェントは今と同じ | `internal/runner/runner_test.go` | `TestRunReviewModeResumeAndIgnored` | 結合 |
| T11 | 生成するプロンプト（3 テンプレート）と `FeatureGuide` にテスト設計と固定の観点が入る | `internal/template/engine_test.go` | 既存の表駆動に語句を足す | 単体 |
| T12 | reifu 自身の `prompts/` 3 ファイルと `featureProtocolInstruction` にテスト設計の観点が入る | `internal/runner/feature_test.go` | `TestFeaturePromptMentionsTestDesign` | 単体 |
| M1 | 実際のエージェントが指示に従って `REIFU_REVIEW_MODE` を書くか | 手動 | §5 の手順 | 手動 |
| M2 | reifu 自身の `.reifu.jsonc` の保護パスと、`HOWTO.md`・`docs/design/02`・`03`・ADR-031 の記述が本仕様と一致するか | 手動 | Phase 48 のタスク 6 で文書を照合する | 手動 |

* **ケース**: 正常系（T3 の引き上げ・引き下げ、T7・T9）、異常系（T1 の不正な後ろの文字、T2 の不正値、T6 の検証）、境界値（T3 の行数ちょうど上限／上限＋1・上限 0 と空の差分、T2 の理由ちょうど 300 文字）、セキュリティ回帰（T4・T8 の `.reifu.jsonc`・`prompts/phases/` の変更で下げない、T5 のルート外を指すシンボリックリンクを辿らない・textconv・外部 diff・replace refs で行数を減らせない・巨大な未追跡ファイルを全体まで読まない、T6 の `..`・絶対パスの拒否、T10 のエコーされたプロンプトを要求として読まない）。T5 の打ち切りは「上限を超えた直後のファイルの後ろに、読まれると分かる内容（数千行）を置き、`diff_lines` が上限＋1 程度で止まる」ことで確かめる。
* **差し替えるもの**: エージェントは既存の runner テストと同じく偽のエージェントのスクリプト（`runner.agents` のカスタム定義）で、出力に `REIFU_REVIEW_MODE` を含める。Git は一時ディレクトリの実リポジトリ。判断は待ち時間を持たないので時計は使わない。ハートビートは既存テストと同じ短い値。
* **手動確認（M1）**: エージェントが実際に指示どおり書くかはモデルの挙動なので自動テストにしない。
* **手動確認（M2）**: 文書どうしの意味の一致は語句の照合では確かめられないため自動テストにしない。手順: Phase 48 のタスク 6 で、`.reifu.jsonc` の `workflow.review_protected_paths` が §2.6 と同じであること、`HOWTO.md` のレビューモードの段落・`docs/design/02` の「フェーズのレビューモード（仕様 037）」・`03` の「レビューモードの見直し」・ADR-031 が §2.3〜§2.8（固定・1 段階・却下の理由・`--no-replace-objects` を含む Git の引数・`--no-commit` の扱い・レビュー担当の準備の条件）と食い違わないことを読み比べ、食い違いがあれば文書を直す。

## 4. 受け入れ基準

- [x] `prompts/add_feature.md` とテンプレートが仕様書のテスト設計（受け入れ基準との対応・ケース・差し替え・手動確認）を必須にし、フェーズの完了条件にテスト設計の ID を書かせる（T11・T12）。
- [x] `prompts/spec_review.md` とテンプレートが、テスト設計の網羅・実時間を待たない形・フェーズへの割り当ての漏れを確かめさせる（T11・T12）。
- [x] `prompts/review.md` とテンプレートが、テスト設計どおりにテストが書かれたかを確かめさせる（T11・T12）。
- [x] `featureProtocolInstruction` と `HOWTO.md` の設計担当の説明がテスト設計に触れる（T12）。
- [x] `（固定）`・`(固定)`・`(locked)` を受け付け、それ以外の後ろの文字はエラー。固定は記録され、再開で使われる（T1・T10）。
- [x] `REIFU_REVIEW_MODE` を `implement` のエージェント自身の返答からだけ読み、エコーされたプロンプトからは読まない（T2・T10）。
- [x] 上げるのはいつでも可、下げるのは 1 段階だけ。2 段階以上・固定・事実を取れない・保護パス・バイナリ・行数超過では下げない。`prompts/review.md` がなければ `full` の要求は `light` に留める（T3・T4・T5・T8・T9）。
- [x] 差分の行数は textconv・外部 diff・replace refs に左右されず、未追跡ファイルは上限を超えた時点で読むのをやめる（T5）。
- [x] `--no-commit` のランでは下げる要求を `facts_unavailable` で却下する（T8）。
- [x] すべて `none` のランでも、`implement` から始まり上げる可能性があればレビュー担当の実行ファイルを `preflight` で確かめる（T9）。
- [x] `prompts/review.md` の確認は `full`（または空）のフェーズと `--final-review` に限り、`review_prompt_missing` で `light` に留めたフェーズは `prompts/review.md` がないまま再開できる（T9）。
- [x] `workflow.review_downgrade_max_lines`（既定 200）と `workflow.review_protected_paths` を検証する（T6）。
- [x] 判断はゲートとスキャンのあと・実装のコミットの前に 1 回だけ。採用が `none` なら台帳を実装のコミットに含め、レビューを呼ばない（T7）。
- [x] `none` から上げたときレビューが走る（T9）。
- [x] 判断を `review_mode_decision` と標準エラーの 1 行に残し、`--resume` で使い回す（T8・T10）。
- [x] 書かないエージェント・既存のフェーズファイル・古いラン記録で今と同じ動き（T10）。
- [x] reifu 自身の `.reifu.jsonc` に保護パスを足し、`HOWTO.md`・`docs/design/02`・`03`・ADR-031 が本仕様と一致する（M2）。
- [ ] 実際のエージェントで `REIFU_REVIEW_MODE` の書き込みと判断の表示を手動で確かめた（M1）。

## 5. 手動確認の手順（M1）

1. 一時的なプロジェクトで `* **レビュー**: light` の小さなフェーズ（数行の変更）と、`* **レビュー**: full` で保護パスに触れるフェーズを用意する。
2. `reifu run --agent claude` と `reifu run --agent codex` でそれぞれ実行する。
3. 小さなフェーズで実装担当が `REIFU_REVIEW_MODE: none` を書いた場合に `none` が採用され、標準エラーに `light -> none` の行が出てレビューが省かれることを確かめる。書かなかった場合は記録がないことを確かめる。
4. 保護パスに触れるフェーズで下げる要求が出た場合に `protected_path` で却下され、`full` のレビューが走ることを確かめる。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `47_review_mode.md` | B の全部（固定・要求の読み取り・採用の規則・事実確認・設定・ランナーへの組み込み・reifu 自身の設定・`HOWTO.md` のレビューモードの段落） | full | T1〜T10 |
| `48_test_design_prompts.md` | A の全部（プロンプト 6 ファイル・`featureProtocolInstruction`・`HOWTO.md`）、手動確認の手順の確認、文書の照合、仕様のチェック更新 | light | T11・T12・M1（手順を残す）・M2（文書を照合する） |

* 47 と 48 は、固定にまだ対応していない今の reifu が実行する。今の `phaseReviewMode` は `full（固定）` を `invalid review mode` として拒否し、`prepare` が選んだ未完了フェーズをすべて読むため、どちらのフェーズも始まらない。今の reifu には引き下げがないので、47 は固定せず `full` と書く（同じ意味になる）。固定は 47 を入れたあとのフェーズから使える。
