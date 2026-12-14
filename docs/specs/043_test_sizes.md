# 043: テストを Small／Medium／Large に分け、フェーズごとに reifu が回す範囲を決める

## 1. 背景・目的

今は、どのフェーズでも `workflow.verify_steps`（エージェントの `reifu hook verify`）と `workflow.gate_steps`（reifu がコミットの前に回すゲート）が、テスト全体を回す。reifu 自身では、全体で約 4〜5 分（Windows）かかる（`internal/runner` だけで 3〜5 分、`cmd/reifu` で約 4 分）。薄いフェーズでも重いフェーズでも、同じ全体のテストを実装担当・レビュー担当・`hook verify` で何度も回す。時間切れやレビューの長期化（仕様 041 の Phase 53 は約 5 時間）の一因になっている。

仕様 037 で仕様書の「テスト設計」に種別（単体／結合／手動）を書くようになったが、設計の段階の分類で、実行には効いていない。仕様 040 は「変更に関係するテストだけを回すことは別の仕様で扱う」と残している。

本仕様では、テストを触れるもので Small／Medium／Large に分け、フェーズが回す大きさを宣言し、reifu の検証（`hook verify`）とゲートがその大きさのコマンドだけを回す。全体のテストは、フェーズ計画の最後（後ろに未完了のフェーズが残らないフェーズ）で回す。

**主な狙い**は、reifu 自身のテストを速くすることより、**reifu で作るプロジェクトの開発を速くすること**にある。生成するプロジェクトでは、Medium・Large が特に重いことが多い（Android の instrumented テストやエミュレータ、Tauri・Rust のビルドを伴う結合テスト、DB やコンテナを使うテストなど。nod の開発では、薄い配線のフェーズでも毎回 Rust／Tauri のビルドが二重に走っていた）。reifu 自身のテストは偽のエージェントのプロセスを起動するものが多く Medium に寄るため、縮み幅は小さい見込みだが、同じ仕組みを使う。

### 1.1 In-Scope

* 大きさの定義と、仕様 037 の種別との対応（§2.1）
* `.reifu.jsonc` の `workflow.test_sizes`（`hook verify` が回すテスト）と `workflow.gate_test_sizes`（ゲートが回すテスト。承認の対象）（§2.2）
* フェーズファイルの `* **テスト**:` の行（§2.3）と、全体を回すフェーズの決め方（§2.4）
* `reifu hook verify` の `--size` と環境変数 `REIFU_TEST_SIZE`（§2.5）
* `reifu run` がフェーズの大きさをエージェントの環境・ゲート・プロンプトに渡すこと（§2.6）
* 承認・保護（§2.7）、実装担当が大きさを変えられないこと（§2.8）、Large の扱い（§2.9）
* 各プリセットの既定値（§2.10）と、生成するテンプレート・reifu 自身のプロンプト（§2.11）
* reifu 自身のテストの分割と `.reifu.jsonc`（§2.12）
* `HOWTO.md`・`README.md`・`CORE.md`（reifu 自身）・`docs/design/02`・`03`・ADR-035

### 1.2 Out-of-Scope（変えないこと）

* 変更したファイルから関係するテストを選ぶこと（依存の解析）。大きさで選ぶだけにする。
* `hooks.verify_command` が `reifu hook verify` でない（シェルのコマンドを直接書いた）プロジェクトの挙動。そのコマンドは `test_sizes` を読まない。
* `workflow.commands`（`CORE.md` の Development commands の一覧）の既存の行。大きさの説明は Development commands の中の新しい小節で行う（§2.11）。
* `test_sizes` を書かない既存の `.reifu.jsonc`・`* **テスト**:` を書かない既存のフェーズファイル・新しいキーのない古いラン記録の挙動（今と同じく全体を回す）。
* reifu が Large を自動で回すこと（§2.9）。
* `reifu feature`・`reifu spec review`・`reifu lessons extract` の検証の範囲（エージェントの環境から `REIFU_TEST_SIZE` を除くだけ。§2.6）。

## 2. 詳細仕様

### 2.1 大きさの定義

テストが触れるもので分ける。言語によらない。

| 大きさ | 触れるもの | 例 |
| --- | --- | --- |
| Small | 1 プロセスの中で完結し、メモリか一時ディレクトリだけを使う。子プロセス（Git を含む）・ネットワーク・実際の時間を使わない | 純粋な関数、`t.TempDir()` の中のファイル操作、偽の時計 |
| Medium | ローカルの別プロセス・実際のファイルシステムのツール・一時ディレクトリの Git リポジトリ・ローカルのサーバーやエミュレータを使う。外部のネットワークや費用のかかるサービスは使わない | 偽のエージェントのスクリプト、CLI を起動する E2E、Electron の E2E、Rust の結合テスト（ビルドを伴う） |
| Large | 実際の外部ツール・ネットワーク・実際のエージェント・実機・費用のかかるサービスを使う | 仕様 041 の M1 のような実際のエージェントでの確認、Android の instrumented テスト、実モデル・GPU |

* 迷ったら大きい方にする（Small に入れて Small のコマンドが重くなるより、Medium に入れて Small から外す方が害がない）。
* **仕様 037 の種別との対応**: テスト設計の種別を `Small`・`Medium`・`Large`・`手動` にする。仕様 037 の「単体」は多くが Small（子プロセスを起動するものは Medium）、「結合」は Medium（1 プロセスの中で一時ディレクトリだけを使うものは Small）、「手動」は `手動` のまま。自動テストにした Large は reifu が回さず、人が `reifu hook verify --size large` などで回す（§2.9）。古い仕様書の「単体／結合」はそのまま読んでよい（書き換えない）。

### 2.2 設定

```jsonc
"workflow": {
  "verify_steps": [
    ["gofmt", "-s", "-w", "."],
    ["go", "vet", "./..."]
  ],
  // hook verify が verify_steps のあとに回すテスト（大きさごとに、その大きさ以下を全部回すコマンド）
  "test_sizes": {
    "small":  [["go", "test", "-short", "./..."]],
    "medium": [["go", "test", "./..."]],
    "large":  [["go", "test", "-tags", "large", "./..."]]
  },
  // ゲートが gate_steps のあとに回すテスト（承認の対象。§2.7）
  "gate_test_sizes": {
    "medium": [["npm", "run", "test:e2e"]]
  }
}
```

* **形**: キーは `small`・`medium`・`large` のいずれか、値はコマンドの配列（`verify_steps`・`gate_steps` と同じ `[][]string`）。値をコマンドの配列にするのは、1 つの大きさに複数のコマンドが要る言語があるため（例: Android の Large は単体テストと instrumented テスト、Node の Medium は `npm test` と `npm run test:medium`）。
* **累積の意味**: 各大きさのコマンドは「その大きさ以下のテストを全部回す」ものとして書く。Go の `-short` のように「Medium だけ」を表せない言語があるため、reifu は選んだ 1 つの大きさのコマンドだけを回し、小さい大きさのコマンドを重ねて回さない。
* **解決の規則**（`hook verify` とゲートで共通。純粋な関数 `model.ResolveTestSize(sizes, requested) (name string, steps [][]string, err error)`）:
  * 求める大きさ `requested` は `small`・`medium`・`large`・`full`（空は `full`）。`full` は `medium` として扱う（全体は Large を含まない）。
  * 設定にある大きさのうち、求める大きさ以下で最も大きいものを使う（順序は `small < medium < large`）。例: `medium` を求めて `small` だけがあれば `small`、`small` を求めて `medium` だけがあれば何も回さない。
  * 求める大きさ以下に何もなければ、名前は空・コマンドは空（ゲートで `medium` だけを持つときの `small` のフェーズ）。
  * `large` を明示して求めたのに `large` がなければエラー（`workflow.test_sizes.large is not set`）。`full` から `large` には上がらない。
  * 設定が空なら名前は空・コマンドは空（大きさを無視する）。
* **検証**（`Validate`。違反は Exit 1）:
  * キーが `small`・`medium`・`large` 以外: `workflow.test_sizes.<key>: unknown test size (use small, medium, or large)`（`gate_test_sizes` も同じ形）。
  * 値が空の配列: `workflow.test_sizes.<key>: must not be empty (omit the size instead)`。
  * 各コマンドの先頭が空・空白だけ: `workflow.test_sizes.<key>[i]: test step must start with a command`。要素に制御文字: `workflow.test_sizes.<key>[i][j]: contains a control character`。
  * `test_sizes` が空でなく `small` がない: `workflow.test_sizes: small is required when test sizes are set`（`small` のフェーズで `hook verify` がテストを 1 つも回さないことを防ぐ）。`gate_test_sizes` には `small` を求めない（ゲートでは大きいテストだけを回すことがあるため）。
  * 型の違う値（オブジェクトの配列・文字列だけ・数）は `jsonc.Unmarshal` の段階の Go の型エラーで止まり、`Validate` には届かない（文言は問わない。コマンドは起動されない）。
* **`verify_steps` との関係**: `test_sizes` を書くときは、`verify_steps` からテストのコマンドを外す（`hook verify` は `verify_steps` のあとに `test_sizes` のコマンドを足して回すため、残すと二重に回る）。reifu はこの重なりを検出しない（コマンドの形から判断できないため）。`HOWTO.md` と生成する説明に書く。
* `test_sizes` と `gate_test_sizes` は `reifu sync` でエージェントの設定へ書き出さない（`master_sha256` が変わるだけ）。`preset apply` は `workflow` ごと置き換えるので、プリセットの値に切り替わる。

### 2.3 フェーズの宣言（`* **テスト**:`）

* **書き方**: フェーズファイルの最初の `## ` 見出しより前の行で、前後の空白を除いて `* **テスト**:` または `* **Tests**:` で始まる最初の行。値は `small`・`medium`・`full` のいずれか（前後の空白を除いて完全一致。大文字小文字を区別する）。行がなければ空（`full` と同じ）。
* `large` は `<file>: test size "large" is not run by reifu (use small, medium, or full; describe large tests as manual checks)`、それ以外の値・後ろの文字（`（固定）` を含む）は `<file>: invalid test size "<値>" (use small, medium, or full)` でランを始めない（Exit 1）。
* **読む時点**: レビューモード（仕様 037 §2.2）と同じく、新しいランの `prepare` で 1 回だけ読み、`PhaseRunRecord.test_size`（行なしは省く）に保存する。`--resume` は保存した値を使い、フェーズファイルを読み直さない。
* **選び方**（`add_feature.md` に書く）: そのフェーズで書く・変えるテストと、変えるコードを確かめるのに要る最小の大きさにする。Medium のテストを書く・変えるフェーズは `medium` 以上。全体は reifu が最後のフェーズで回すので、全体を回すためだけに `full` を書かない。テストの仕組みそのもの（`test_sizes`・テストの補助関数・大きさの分け方）を変えるフェーズは `full` にする。

### 2.4 有効な大きさと、全体を回すフェーズ

* **最後のフェーズ**: 新しいランの `prepare` で、選んだフェーズ（`--phase`・`--from`・未完了の選択のあと）の最後の 1 つについて、フェーズファイルの並び（`discover` の辞書順）でその後ろに未完了のフェーズ（`decidePhases` で完了と判定されないもの）が 1 つもなければ、`PhaseRunRecord.test_size_final` を `true` にする（偽なら省く）。`--force` のランでも同じ規則で判定する。
  * 例: 未完了の 56〜60 を 1 回のランで回すと 60 が最後。`--phase 57` だけを回すと、後ろに未完了の 58〜60 があるので 57 は最後ではない。59 が失敗してランが止まったら、次のランで 59〜60 の 60 が最後になる。
* **有効な大きさ**（関数 `model.PhaseRunRecord.EffectiveTestSize()`）: `test_size_final` が真、または `test_size` が空か `full` なら `full`。それ以外は `test_size`（`small` / `medium`）。
* 古いラン記録（2 つのキーがない）は `full`（今と同じ）。
* 全体を回す場所を「フェーズ計画の最後」にするのは、仕様ごとにフェーズをまとめる情報がフェーズファイルにないため。最後のフェーズでは、そのフェーズの実装担当・レビュー担当のフックとゲートが全体を回し、前のフェーズが壊したテストもそこで直させる（ゲートの直しの 3 段階 × 3 回の中で）。最終レビュー（`--final-review`）は従来どおりで、大きさを渡さない（§2.6）。

### 2.5 `reifu hook verify` の大きさ

`reifu hook verify [--force] [--size <small|medium|large|full>] [dir]`

* **求める大きさ**: `--size` → 環境変数 `REIFU_TEST_SIZE` → `full` の順で決める。
  * `--size` の値が 4 つ以外なら使い方のエラー（Exit 1）。
  * `REIFU_TEST_SIZE` が未設定、または空の値（`REIFU_TEST_SIZE=`）なら、設定なしと同じく警告を出さずに `full` にする（テストが `t.Setenv("REIFU_TEST_SIZE", "")` で受け継いだ値を消す場合や、値を消しきれない環境で警告が出続けないため）。前後の空白は除かない（空白だけの値は下の不正な値）。
  * `REIFU_TEST_SIZE` は空でない値では `small`・`medium`・`full` だけを受け付ける。それ以外（`large` を含む）は標準エラーに `warning: ignoring invalid REIFU_TEST_SIZE (use small, medium, or full)` を 1 行出して `full` にする（値は出さない）。`large` は `--size large` を明示したときだけ回す（§2.9）。
* **回すステップ**: 今の順（機密スキャン → 設定の検証 → `UV_NO_SYNC` の確認 → `verify_steps`）のあとに、`model.ResolveTestSize(test_sizes, 求める大きさ)` のコマンドを同じ方法（シェル非経由・ルート境界の解決・未定義の npm スクリプトの省略・失敗で Exit 2）で回す。`UV_NO_SYNC` の確認は、`verify_steps` に加えて解決した大きさのコマンドだけを対象にする（回さない大きさのコマンドは見ない）。`test_sizes` が空なら今と同じ（大きさを無視する）。
* **`--size large` で `large` がない**: 機密スキャンの前に `workflow.test_sizes.large is not set` で Exit 1。
* **表示**: 解決した大きさが `full` を解決した大きさと違うとき（`small` のフェーズなど）だけ、ステップの前に標準エラーへ `reifu hook verify: test size small (run with --size full for the full tests)` を 1 行出す。標準出力は今と同じく空に保つ。
* **指紋**（仕様 038）: 指紋の要素に「テストの大きさ」（解決した名前。`test_sizes` が空なら空文字）を足し、形式の文字列を `reifu-verify-state/2` にする。`verifycache.Inputs` に `TestSize string` を足し、要素 5（機密スキャンの利用者情報）のあとに「名前・長さ・中身」の形で流す。`small` で合格して保存したあと、同じ状態で `full` の検証を求められたら飛ばさない（逆も同じ）。既存の保存した指紋は形式が変わるので、1 回目は必ず検証する。
* 既存の省略（`stop_hook_active`・`BLOCKED_REPORT.md`・`require_files`）と `--force`・`REIFU_VERIFY_FORCE` の扱いは変えない。大きさの解決は `require_files` の確認のあと、指紋の計算の前に行う（`--size large` のエラーは既存の省略より後）。
* **設定ファイルの読み込みエラーがあるとき**: 今の `hookVerify` は読み込みエラー（`.reifu.jsonc` の構文・型のエラー）を抱えたまま `require_files` の確認と指紋の計算に進み、そのあとで読み込みエラーで止まる（`internal/app/hook_cmd.go`）。読み込みエラーがあるときは大きさを解決しない（`--size large` でも `workflow.test_sizes.large is not set` を出さない）。指紋の大きさの要素は空文字にして今の流れのまま進め、今までどおり読み込みエラーで止まる（中途半端な設定からのエラーで本当の原因を隠さないため）。`--size` の値そのものの不正（4 つ以外）は引数の解析のエラーなので、設定を読む前に Exit 1 にする（今の使い方のエラーと同じ）。

### 2.6 `reifu run` での扱い

* **エージェントの環境**: フェーズの手順（`implement`・`implement_gate_fix`・`review`・`review_fix`・`review_fix_gate_fix`・`review_gate_fix`）でエージェントを起動するとき、`agentEnvironment` の環境から継承した `REIFU_TEST_SIZE` を除き、`REIFU_TEST_SIZE=<有効な大きさ>`（`small`・`medium`・`full`）を足す。Claude Code の `Stop` フック・Gemini CLI の `AfterAgent` フック・Codex が自分で回す `reifu hook verify` は、この環境を継承して大きさを読む。
* それ以外でエージェントや調べるコマンドを起動するとき（最終レビュー・`reifu feature`・`reifu spec review`・`reifu lessons extract`・Codex の調査）は、継承した `REIFU_TEST_SIZE` を除くだけにする（利用者のシェルに残った値で全体の検証が縮まないため）。
* **ゲート**: フェーズのゲートが回すコマンドは、`gate_steps` のあとに `model.ResolveTestSize(gate_test_sizes, 有効な大きさ)` のコマンドを足したもの（ランの開始時の値）。順に回し、最初の失敗で止める（今と同じ）。`runGateCommand` の環境には、`REIFU_VERIFY_FORCE=1` に加えて `REIFU_TEST_SIZE=<有効な大きさ>` を足す（継承した値は除く。`gate_steps` に書いた `reifu hook verify` が同じ大きさを回すため）。ゲートの記録・イベント（`gate_command`）・直しのプロンプトは今と同じ。ゲートの全体が空（`gate_steps` も解決したコマンドも空）なら、そのフェーズのゲートを回さない。
* **プロンプト**: 有効な大きさが `full` でなく、`test_sizes` か `gate_test_sizes` が空でないとき、実装・差し戻し修正・ゲートの直し・レビュー（`full`・`light`）のプロンプトの最後（報告の書き方の前）に次の節を足す。

  ```markdown
  ## このフェーズのテストの大きさ（reifu）

  このフェーズの大きさは `<有効な大きさ>` です。<検証の文><ゲートの文>
  自分で回すテストも、変えた範囲の `<有効な大きさ>` までにしてください。このフェーズで書く・変える、それより大きいテストがあれば、そのテストだけを回してください。
  全体のテストは、フェーズ計画の最後のフェーズで reifu が回します。
  ```

  差し込む値は、有効な大きさ（`small` / `medium`）と、`model.ResolveTestSize(test_sizes, 有効な大きさ)`・`model.ResolveTestSize(gate_test_sizes, 有効な大きさ)` で解決した名前・コマンドから決める（決め打ちしない）。
  * **検証の文**: `test_sizes` から解決した名前が空でなければ「`reifu hook verify` は `workflow.verify_steps` と `workflow.test_sizes` の `<解決した名前>` のコマンドを回します。」（例: python-uv で有効な大きさが `medium`、`test_sizes` が `small` しか持たなければ `small`）。空なら（`test_sizes` が空で `gate_test_sizes` だけがある場合）「`reifu hook verify` は `workflow.verify_steps` だけを回します。」。
  * **ゲートの文**: `gate_test_sizes` から解決したコマンドがあれば「ゲートは `gate_steps` のあとに `<コマンド>`（`; ` で区切る）を回します。」。なければ何も足さない。
  * 有効な大きさが `full` のとき、`test_sizes` と `gate_test_sizes` がどちらも空のときは節を足さない（上の条件）。
* **警告**: 選んだフェーズのどれかの有効な大きさが `full` でなく、`test_sizes` と `gate_test_sizes` がどちらも空なら、ランの始まり（`--dry-run` も）に標準エラーへ `warning: phases declare test sizes, but workflow.test_sizes and workflow.gate_test_sizes are empty; every phase runs the full verification` を 1 回出す（ランは止めない）。
* **ゲートの空の警告**（仕様 024）: 条件を「`verify_steps` か `test_sizes` があって、`gate_steps` と `gate_test_sizes` がどちらも空」にする。文言は変えない。
* **計画と記録**: `run_plan`・`run_started` の `gate` に `gate_test_sizes`（空なら省く）が入る（`model.Gate` に足すため）。フェーズの記録（`state.phases[]`）に `test_size`・`test_size_final` が入る。
* **`--dry-run` の人向けの出力**（`internal/app/run_cmd.go` が書く。JSON の出力は変えない）:
  * **出す条件**: `test_sizes`・`gate_test_sizes` のどちらかが空でないか、選んだフェーズのどれかが `* **テスト**:` を宣言した（`test_size` が空でない）ときだけ、`Test size:` の行を出す。どれも満たさない（既存のプロジェクト）ときは行を出さず、出力は今と同じ。
  * 条件を満たすとき、選んだフェーズごとに `Test size: <phase>: small` または `Test size: <phase>: full (last phase)`（宣言が `full` か空なら `full`）の行を出す。
  * 今の `Gate: <コマンド>` の行（`gate_steps`）のあとに、`gate_test_sizes` の大きさごとに `Gate (<size>): <コマンド>` の行を出す（例 `Gate (medium): npm run test:e2e`。大きさは `small`・`medium`・`large` の順、1 つの大きさに複数のコマンドがあれば 1 行ずつ）。フェーズごとにどれを回すかは上の `Test size:` の行と §2.2 の解決の規則で決まるので、フェーズごとには出さない。ts-electron の新しい既定値（`gate_steps` が空）でも、dry-run にゲートが出る。

### 2.7 承認と保護

* **`gate_test_sizes` は承認の対象**: ゲートと同じくサンドボックスの外で動くので、`model.Gate` に `TestSizes`（JSON は `gate_test_sizes`、空なら省く）を足し、`reifu gate approve` の記録・`Check`・`Equal` の比較に含める。`Gate.Empty()` は `gate_steps` と `gate_test_sizes` がどちらも空のときだけ真。承認の記録の古い項目（キーなし）は、`gate_test_sizes` が空のゲートと等しい。`ReifuConfig.Gate()` は空のマップ（`"gate_test_sizes": {}`）を nil に揃え、`Gate.Equal` も nil と空のマップを同じとみなす（`{}` と書いただけで承認済みのゲートが未承認になり、ランが `gate_unapproved` で止まらないため）。`reifu gate` の人向けの出力に大きさごとのコマンドを足す。ランは開始時の値を使い、途中の書き換えは次のランの承認で止める（ADR-017 と同じ）。
* **`test_sizes` は承認しない**: `verify_steps` と同じく、エージェントのフックが回す自己検査の指示（仕様 024）で、reifu がコミットの前に強制するものではない。次のもので弱められにくくする。
  * `.reifu.jsonc` は組み込みの保護パス（仕様 037）なので、触れたフェーズは実装担当がレビューを下げられない。
  * `reifu sync` の「検証フックを当てる」警告の比較に `test_sizes` を足す（`.reifu.state.json` の各ターゲットに `applied_test_sizes` を保存し、`applied_verify_steps` と同じく変わったら警告を出す）。
    * 警告の詳細は、今の `reifu hook verify [a && b]` のあと（`verify_steps` が空なら `reifu hook verify` のあと）に `; tests: small=<コマンド>, medium=<コマンド>, large=<コマンド>` をつなぐ。大きさは設定にあるものを `small`・`medium`・`large` の順に全部出し（解決とは関係ない）、1 つの大きさに複数のコマンドがあれば ` && ` でつなぐ。`test_sizes` が空なら今と同じ詳細。
    * `applied_test_sizes` は複製するときに空のマップ（`"test_sizes": {}`）を nil に揃え（`omitempty` で JSON から消えるため）、前回の値との比較でも nil と空のマップを同じとみなす。キーのない古い `.reifu.state.json` は、`test_sizes` が空の設定と等しい（`{}` を書いた設定やバージョンアップの直後に、`reifu sync` のたびに警告が出続けないため）。
  * レビューの観点（§2.11）に、`verify_steps`・`test_sizes`・`gate_test_sizes`・フェーズの `* **テスト**:` の変更が検証を弱めていないかを足す。
* **既存の限界（変えない）**: `gate_steps` に `reifu hook verify` を書くと、その `verify_steps` と `test_sizes` は承認なしにサンドボックスの外で動く（今の `verify_steps` と同じ。ADR-017 は `gate_steps` の文字列だけを承認する）。ADR-035 と `HOWTO.md` に書く。

### 2.8 実装担当は大きさを変えられない

フェーズの大きさは設計担当（と仕様レビュー）だけが決め、実装担当からの見直し（仕様 037 の `REIFU_REVIEW_MODE` のようなもの）は設けない。

* 下げる見直しには、仕様 037 のレビューモードと同じ利益相反がある（小さいテストだけなら早く終わり、壊したものが見えにくい）。
* 上げるのは、実装担当が自分で大きいテストを回せば足りる（プロンプトの節でもそう書く）。reifu の検証の範囲を上げる仕組みは要らない。
* 実装担当がフェーズファイルを書き換えても、大きさはランの開始時に読んだ値を使う（`prompts/phases/**` は組み込みの保護パス）。
* 全体は最後のフェーズで必ず回るので、宣言が小さすぎても計画の終わりまでに捕まる。

### 2.9 Large

* reifu は Large を自動で回さない（実際のエージェント・費用・実機がかかるため）。フェーズの宣言は `large` を受け付けず（§2.3）、`full` は `medium` まで（§2.2）、`REIFU_TEST_SIZE` は `large` を受け付けない（§2.5）。
* `test_sizes.large` は人（またはエージェントが明示して）が `reifu hook verify --size large` で回すためのコマンド。`gate_test_sizes.large` は書けるが、reifu が求めることはない（検証は通す。将来の拡張のため禁止しない）。
* 仕様書のテスト設計では、Large の自動テストも手動確認の手順（いつ・誰が `--size large` を回すか）に書く。

### 2.10 プリセットの既定値

`verify_steps` からテストのコマンドを外し、`test_sizes`（と ts-electron の `gate_test_sizes`）に移す。`full`（＝`medium`、なければ `small`）を解決したコマンドは、今の `verify_steps` のテストと同じ範囲にする（既存の挙動を保つ）。

| プリセット | `small` | `medium` | `large` | 大きさの分け方（テンプレートに書く規約） |
| --- | --- | --- | --- | --- |
| go-cli | `go test -short ./...` | `go test ./...` | `go test -tags large ./...` | Medium は先頭で `if testing.Short() { t.Skip(...) }`（共通の補助関数で呼べば使うテストがまとめて Medium になる）。Large は `//go:build large` のファイル |
| rust-cli | `cargo test -- --skip medium_` | `cargo test` | `cargo test -- --include-ignored` | Medium は名前（関数かモジュール）を `medium_` で始める。Large は `#[ignore = "large"]` |
| ts-web | `npm test` | `npm test`・`npm run test:medium` | `npm test`・`npm run test:medium`・`npm run test:large` | Medium・Large は `test:medium`・`test:large` のスクリプトに分ける（未定義なら `hook verify` が省く） |
| ts-electron | `npm test` | `npm test`・`npm run test:medium` | `npm test`・`npm run test:medium`・`npm run test:large` | 同上。Electron を起動する E2E は `test:e2e` のまま（サンドボックスの中で起動できないため）で、`gate_test_sizes.medium` に `npm run test:e2e` を置き、`gate_steps` は空にする |
| python-uv | `… pytest -m "not slow"` | （なし） | `… --extra slow pytest` | 既存の `slow` マーカーを Large とする（実モデル・GPU・ネットワーク）。Medium が要るプロジェクトは `medium` マーカーと `-m "not slow and not medium"` を足す |
| kotlin-android | `./gradlew testDebugUnitTest` | （なし） | `./gradlew testDebugUnitTest`・`./gradlew connectedDebugAndroidTest` | エミュレータ・実機を使う instrumented テストを Large とする |
| minimal | （なし） | （なし） | （なし） | `test_sizes` を持たない |

* python-uv の `…` は今の `verify_steps` の `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify`。kotlin-android の `verify_steps` は `[["./gradlew", "lintDebug"]]` になる（テストの順序は lint のあとに変わる）。
* **rust-cli の限界**: `cargo test -- --skip medium_` は、結合テスト（`tests/`）を含むすべてのテストのバイナリをビルドしたうえで実行を飛ばすだけなので、ビルドの重さ（Tauri・Rust の結合テストのビルド）は減らない。テンプレートの規約に、ビルドの重い結合テストは Cargo の feature（例: `medium`）の後ろ（`#![cfg(feature = "medium")]`）に置き、そのプロジェクトの `test_sizes.medium` を `cargo test --features medium` にする方法を書く（内蔵の既定値は feature を前提にしないので `--skip medium_` のまま）。
* **python-uv の `--extra slow`**: `large` のコマンドの `--extra slow` は、`slow` extra を定義していないプロジェクトでは uv がエラーにする。既存の Slow test のコマンドの説明と同じく、テンプレートの規約に「`slow` extra がなければ `test_sizes.large` から `--extra slow` を省く」と書き添える。
* go-cli の Medium・Large を分けていない既存のコードでは、`-short` は全体と同じ範囲を回す（`testing.Short()` の分岐がないため）。挙動は今と変わらず、分けた分だけ速くなる。
* ts-electron の E2E は、今は全フェーズのゲートで回る。本仕様のあとは `medium` 以上のフェーズと最後のフェーズだけで回る（`small` のフェーズでは回らない）。
* `step_timeout` などほかの値は変えない。

### 2.11 生成するテンプレートと reifu 自身のプロンプト

対象: `internal/template/embedded/` の `common/CORE.md.tmpl`・`common/neon-specialist.md.tmpl`・`agents/ts-electron/codex.md.tmpl`・`docs/03_architecture.md.tmpl`・`prompts/add_feature.md.tmpl`・`spec_review.md.tmpl`・`review.md.tmpl`・`phase0.md.tmpl`・`README.md.tmpl` と、reifu 自身の `prompts/add_feature.md`・`spec_review.md`・`review.md`。文の細部は各ファイルの書き方に合わせてよい。設定で変えられるコマンドは値を決め打ちせず `workflow.test_sizes` を指し、内蔵プリセットの値は例として書く。

* **`CORE.md.tmpl` の Development commands**: `workflow.test_sizes` が空でないとき、コマンドの一覧のあとに小節「### テストの大きさ」を足す。中身は §2.1 の定義（3 行）、`reifu hook verify` がフェーズの大きさ（`REIFU_TEST_SIZE`）に合わせて `workflow.test_sizes` のコマンドを回すこと、全体は最後のフェーズで回ること、§2.10 のそのプリセットの分け方の規約と例のコマンド、新しく書くテストを大きさに合わせて置くこと（迷ったら大きい方）。Development commands は `preset apply` が描き直す節なので、既存のプロジェクトにも届く。python-uv の既存の「重いテストは `slow` に分ける」は、`slow` が Large にあたることを足す。
* **`CORE.md.tmpl` の「4. テストの回し方」**: 「変更した範囲から」の項に、`test_sizes` があればフェーズの大きさまでに留める（Development commands の「テストの大きさ」）ことを 1 文足す。
* **`03_architecture.md.tmpl` の「5. テスト戦略」**: 「単体テスト」「結合 / E2E テスト」を Small・Medium・Large の 3 項目にし、プリセットごとの分け方（§2.10）を書く欄にする。
* **`add_feature.md(.tmpl)`**:
  * テスト設計の種別を「Small／Medium／Large／手動」にし、§2.1 の定義と仕様 037 の「単体／結合」との対応を 1 文で書く。
  * Step 3 に、フェーズの見出し直下に `* **テスト**: small`・`medium`・`full` を書くこと（§2.3 の選び方。書かなければ `full`。`large` は書けず、Large は手動確認に回す。全体は最後のフェーズで reifu が回す）を足す。
* **`spec_review.md(.tmpl)`**: 各テストの種別が §2.1 の定義に合うか（子プロセス・Git を使うのに Small になっていないか）、各フェーズの `* **テスト**:` が、そのフェーズに割り当てたテストの最大の大きさ以上か（Medium のテストを割り当てたフェーズが `small` になっていないか）、Large が手動確認として手順を持つかを確かめる項目を足す。
* **`review.md(.tmpl)`**: テスト網羅性の項目に、テスト設計の種別どおりの大きさで書かれているか（Small のテストが子プロセスを起動していないか、Medium のテストが Small のコマンドで外れる形になっているか）と、§2.7 の設定・宣言の変更が検証を弱めていないかを足す。
* **`phase0.md.tmpl`**: テストの作成要件に、テストを Small／Medium／Large に分け、Development commands の「テストの大きさ」の規約で置くことを足す。フェーズの見出しの書き方を説明している所があれば `* **テスト**:` を足す。
* **プリセットのテストの移動で古くなる文**（§2.10 でテストが `verify_steps` から `test_sizes` へ、ts-electron の E2E が `gate_steps` から `gate_test_sizes.medium` へ移るため、次の文を直す）:
  * `agents/ts-electron/codex.md.tmpl`: 「`npm run test:e2e` は、reifu がコミットの前にサンドボックスの外で実行します（`workflow.gate_steps`）」を、`workflow.gate_test_sizes` の `medium` として `medium` 以上のフェーズと最後のフェーズのゲートで回る（`small` のフェーズでは回らない）ことに直す。
  * `common/neon-specialist.md.tmpl`（ts-electron の節）: 「E2E テストは `workflow.gate_steps` 側で実行する」を `workflow.gate_test_sizes`（ゲート）に直す。
  * `common/CORE.md.tmpl`（python-uv の「重いテストは `slow` に分ける」）: 「`workflow.verify_steps` の uv 引数で同期を限定し、pytest の `-m "not slow"` で実行対象を絞る」を、「`workflow.test_sizes` の `small` のコマンド（uv 引数で同期を限定し、`-m "not slow"` で絞る）を回し、`slow` は Large（`large` のコマンド）にあたる」に直す。
  * `docs/03_architecture.md.tmpl` の「5. テスト戦略」の「完了検証コマンド」: `workflow.verify_steps` に続けて `workflow.test_sizes` のフェーズの大きさのコマンドも回ること（全体は最後のフェーズ）を足す。
  * `prompts/README.md.tmpl` のゲートの段落: `workflow.gate_steps` に加えて、大きさごとのゲートのコマンド `workflow.gate_test_sizes`（同じく `reifu gate approve` で承認）を足す。
  * `prompts/add_feature.md.tmpl`・`prompts/phase0.md.tmpl` の「1 フェーズの大きさ」のゲートの文: 今は `[[ if .Config.Workflow.GateSteps ]]` で `gate_steps` のコマンドだけを並べるので、ts-electron の `gate_steps` が空になると文ごと消える（ゲートの直しの時間を見込ませる指示が抜ける）。条件を `gate_steps` か `gate_test_sizes` が空でないときにし、括弧の中に `gate_steps` の各コマンド（`` `<コマンド>` ``）、続けて `gate_test_sizes` の各コマンドを `` `<コマンド>`（`<size>` 以上のフェーズと最後のフェーズ） `` の形で、すべて `・` で区切って並べる（大きさは `small`・`medium`・`large` の順。テンプレートの `range` はマップのキーを辞書順に回すので、順序を決めた補助関数か値で並べる）。ts-electron では `ゲート（`npm run test:e2e`（`medium` 以上のフェーズと最後のフェーズ））を` になる。
  * プリセット固有の `docs/agents/<agent>.md`（`codex.md` など）は、`preset apply` が「ないときだけ」作るので、既存のプロジェクトでは書き換わらない。手で直す方法は §2.13 と `HOWTO.md` に書く。
* `featureProtocolInstruction`・`featureGuide` のコードの分岐は変えない（テンプレートを直せばフォールバックも揃う。仕様 037 §2.1.5 と同じ）。

### 2.12 reifu 自身への適用

* **テストの分割**: 子プロセス（Git・偽のエージェントのスクリプト・ビルドした `reifu`・シェル）を起動するテストを Medium にし、先頭で `if testing.Short() { t.Skip("medium: starts processes") }` を呼ぶ。共通の補助関数（`internal/runner` の `fixture`・`gitOK`・偽のエージェントの準備、`cmd/reifu` の Git やビルドの補助など）の中で呼び、使うテストをまとめて Medium にする。新しいパッケージは作らない（各パッケージの `_test.go` に小さな補助関数を置いてよい）。テストの期待値・確かめる内容は変えない（テスト改ざんの禁止）。
* **探す起点**: テストの中の `exec.Command` だけでなく、テストが呼ぶ本番コードが子プロセスを起動する所からも辿る。今の起動箇所は次のとおり（実装の時点で `exec.Command`・`exec.CommandContext`・`sysenv.PrepareCommand` を本番コードで探し直し、増えていれば足す）。
  * `internal/scan/git.go`（機密スキャンの Git）
  * `internal/worktree/add.go`・`manage.go`・`repo.go`（`reifu worktree` の Git）
  * `internal/runner/git.go`（ランの Git）
  * `internal/verifycache/fingerprint.go`（指紋の Git）
  * `internal/agenttrust/trust.go`
  * `internal/app/update_cmd.go`
  * `internal/app/hook_cmd.go`（検証ステップ）・`internal/runner` のエージェント・ゲートの起動（`steps.go`・`gate.go`・`codex_scope.go`）
  * `internal/runner/on_finish.go`（`runner.on_finish` のコマンド。`sysenv.PrepareCommand`）
  * `internal/sysenv`（`command_*.go` の起動、`process_windows.go` の `taskkill`、`notify_*.go` の通知）。`taskkill`（`SystemRoot` からの絶対パス）のように絶対パスで起動するものは `PATH` を空にしても見つかるので、下の確かめ方の対象外として記録する
  これらを呼ぶテスト（`internal/scan`・`internal/worktree`・`internal/runner`・`internal/verifycache`・`internal/agenttrust`・`internal/app`・`internal/sysenv`・`cmd/reifu` など）を Medium の候補にする。
* **確かめ方**: 分け終えたら、`go` の実行ファイルを絶対パスで指定し、環境変数 `PATH` を空の一時ディレクトリだけにして `go test -short -count=1 -json ./...` を 1 回回す（`CGO_ENABLED=0`。Go のコンパイラは `GOROOT` から起動するので `PATH` は要らない）。Git・シェル・ビルドした `reifu` などを起動する Small のテストは、実行ファイルが見つからず失敗する。失敗したテストを Medium にして、失敗がなくなるまで繰り返す。あわせて、`-json` の出力の `"Action":"skip"` のうち、理由が実行ファイルが見つからないこと（`git not found` など、`exec.LookPath` の失敗で飛ばすもの）を示すテストも Medium にする（`PATH` がないと黙って飛ぶため、普段の `-short` で起動しているかどうかが分からない）。Windows の `ComSpec` のように `PATH` によらず起動できるもの、絶対パスで起動するものはこの方法では見つからない。見つからなかった範囲（確かめられたパッケージと、確かめられなかった起動の種類）を M1 の結果に記録する。
* **`.reifu.jsonc`**: `verify_steps` から `["go", "test", "-count=1", "./..."]` を外し、`test_sizes` に `"small": [["go", "test", "-short", "-count=1", "./..."]]`・`"medium": [["go", "test", "-count=1", "./..."]]` を置く（仕様 040 の `-count=1` の理由のコメントを `test_sizes` へ移す）。`gate_test_sizes` は置かない。
* **`CORE.md`（reifu 自身）** の「5. ビルド・テスト・検証コマンド」に、テストの大きさ（Medium は `testing.Short()` で飛ばす）と、`go test -short ./internal/<pkg>/` で Small だけを回せることを足す。
* `docs/design/03_architecture.md` の「6. テスト戦略」は本仕様の設計の段階で更新済み。

### 2.13 互換性・セキュリティ・限界

* **互換性**: `test_sizes`・`gate_test_sizes` のない設定、`* **テスト**:` のないフェーズファイル、新しいキーのない古いラン記録は今と同じ（全体を回す）。承認の記録の古い項目は `gate_test_sizes` が空のゲートと等しいので、プリセットを変えない限り再承認は要らない。古い reifu は `* **テスト**:` の行と新しいキーを無視する（`jsonc.Unmarshal` は知らないキーを無視する）。
* **変わる点**: 内蔵プリセットの `verify_steps` からテストのコマンドが外れ、`test_sizes` に移る（`preset apply` で既存のプロジェクトにも入る）。ts-electron の E2E のゲートは `small` のフェーズで回らなくなる。保存した `hook verify` の指紋は 1 回目に必ず検証し直す。
* **`preset apply` で書き換わらない文書**: プリセット固有の `docs/agents/<agent>.md`（ts-electron の `docs/agents/codex.md` など）は、`preset apply` が「ないときだけ」作る（既存のファイルは書き換えない）。既存の ts-electron のプロジェクトでは、`docs/agents/codex.md` の「`npm run test:e2e` は…`workflow.gate_steps`」の文が古いまま残る。直し方: 該当の行を手で `workflow.gate_test_sizes` の `medium`（`small` のフェーズでは回らない）に書き換えるか、ファイルを消して（手で足した内容がなければ）`reifu preset apply ts-electron` を回し直して作り直す。そのあと `reifu sync` で書き出す。`subagent init` 済みの `.agents/agents/neon-specialist.md` と生成時のままの `prompts/README.md` は `preset apply` が描き直す（既存の挙動。手で変えた `prompts/README.md` は書き換わらないので同じく手で直す）。`HOWTO.md` に書く。
* **セキュリティ**: 新しく reifu がサンドボックスの外で起動するコマンドは `gate_test_sizes` だけで、承認の対象にする（§2.7）。`REIFU_TEST_SIZE` は検証の範囲を選ぶだけで、コマンドを選ばない（コマンドは設定からだけ）。値は 3 つの名前に限り、ほかの値は `full` に倒す（安全側）。警告に値を出さない。
* **限界**: エージェントは `REIFU_TEST_SIZE` を変えて自分の `hook verify` を小さくできるし、`test_sizes` を書き換えられる（`verify_steps` と同じく自己検査で、強制はゲートと `scanBeforeCommit`。§2.7 の保護で見えるようにする）。全体の検証は最後のフェーズまで遅れるので、前のフェーズで壊れた Medium のテストを最後のフェーズの担当が直すことになる。`--phase` で 1 つずつ回すと、後ろに未完了のフェーズがある間は全体を回さない。

## 3. テスト設計

| ID | 対象 | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `test_sizes`・`gate_test_sizes` の検証: 省略・空のオブジェクトは可。知らないキー（`Small`・`huge`）・空の配列・先頭が空のコマンド・制御文字はエラーで位置（`workflow.test_sizes.small[0]` など）が出る。`test_sizes` に `small` がないとエラー、`gate_test_sizes` は `medium` だけで可。オブジェクトの配列・文字列だけの値は `jsonc.Unmarshal` でエラー（文言は比べない）。JSON の読み書きで省略が保たれる | `internal/model/test_sizes_test.go` | `TestTestSizesValidate` | Small（表駆動） |
| T2 | 解決の規則: 求める大きさ（`small`・`medium`・`large`・`full`・空）× 設定（3 つ全部・`small` だけ・`medium` だけ・`small`＋`large`・空）の表。`full` は `large` に上がらない。求める大きさ以下に何もないと空。`large` を明示して `large` がないとエラー。`EffectiveTestSize`（`test_size_final`・空・`full`・`small`・`medium`） | `internal/model/test_sizes_test.go` | `TestResolveTestSize`・`TestEffectiveTestSize` | Small（表駆動） |
| T3 | `Gate` に `gate_test_sizes` が入る: `Empty`（`gate_steps` が空でも大きさがあれば偽）・`Equal`（大きさの違いで偽）。承認の記録のキーのない古い項目は大きさのないゲートと等しく、大きさを足したゲートは `Check` が偽。`"gate_test_sizes": {}` の設定から作った `Gate` はキーのない古い承認と等しく（`Gate()` が nil に揃え、`Equal` が nil と空のマップを同じとみなす）、`Check` が真。`reifu gate --json` に `gate_test_sizes` が出る | `internal/model/gate_test.go`・`internal/gate/store_test.go`・`cmd/reifu/gate_test.go` | `TestGateTestSizes`・`TestStoreCheckGateTestSizes`・既存の `reifu gate` のテストに足す | Small（`internal/gate` は一時ディレクトリ）・Medium（`cmd/reifu`） |
| T4 | `hook verify` の大きさ: `verify_steps` のあとに解決したコマンドが回る（回したステップの順を `.reifu/` の下のファイルに書くスクリプトで確かめる）。`--size` が `REIFU_TEST_SIZE` に勝つ。`REIFU_TEST_SIZE=large`・不正な値（空白だけを含む）は警告（値が出ない）と `full`。`REIFU_TEST_SIZE=`（空）は警告なしで `full`。`--size` の不正な値は Exit 1。`--size large` で `large` がないと Exit 1 でステップが走らない。`.reifu.jsonc` が読み込みエラーのとき、`--size large` でも `large is not set` を出さず読み込みエラーで止まり、ステップが走らない。`test_sizes` が空なら大きさを無視して今と同じ。`small` のときだけ標準エラーに大きさの行、標準出力は空。未定義の npm スクリプトは大きさのコマンドでも省く。`UV_NO_SYNC` の確認が解決した大きさのコマンドに効き、解決しない大きさ（`small` のときの `medium`）の `uv run --locked` では止まらない | `internal/app/hook_cmd_test.go` | `TestHookVerifyTestSizes` | Medium（一時ディレクトリのスクリプト） |
| T5 | 指紋に大きさが入る: 同じ状態で大きさの名前を変えると指紋が変わる。`small` で合格して保存したあと、同じ状態で `full` の `hook verify` は飛ばさずに検証し、もう一度 `full` なら飛ばす。形式が `reifu-verify-state/2` | `internal/verifycache/fingerprint_test.go`・`internal/app/hook_cmd_test.go` | `TestFingerprintDetectsChanges` に足す・`TestHookVerifySkipPerTestSize` | Medium（一時ディレクトリの Git リポジトリ） |
| T6 | `reifu sync` の警告: `test_sizes` を変えると「検証フックを当てる」警告の詳細に大きさのコマンドが出て、`.reifu.state.json` に `applied_test_sizes` が残る。変えなければ警告しない。警告の詳細は `reifu hook verify [<verify_steps>]; tests: small=…, medium=…, large=…`（設定にある大きさを順に。`verify_steps` が空なら括弧なし）。対照: `"test_sizes": {}` の設定で 2 回 sync しても 2 回目は警告しない。`applied_test_sizes` のキーのない古い `.reifu.state.json` に対して、`test_sizes` が空（省略・`{}`）の設定で sync しても警告しない。`hooks.verify_command` が `reifu hook verify` でなければ保存しない | `internal/syncer/syncer_test.go` | `TestSyncWarnsOnTestSizesChange` | Small（一時ディレクトリ） |
| T7 | フェーズの宣言の読み取り: `* **テスト**:`・`* **Tests**:`、3 つの値、行なしは空、`## ` より後ろの行は読まない、`large` は専用のエラー、不正な値・`（固定）` は `invalid test size`。レビューの行と並んでも両方読める | `internal/runner/runner_test.go` | `TestPhaseTestSize` | Small（表駆動・一時ディレクトリ） |
| T8 | 最後のフェーズの判定: 未完了の 3 フェーズのランで最後だけが `test_size_final`。`--phase` で真ん中だけを回すと最後ではない。後ろのフェーズが台帳で完了なら最後。`--force` でも同じ規則。`--resume` は記録を使い、フェーズファイルを書き換えても変わらない。キーのない古いラン記録は `full`。`--dry-run` の `run_plan` の `state.phases[]` に `test_size`・`test_size_final` が出る（人向けの出力は T15） | `internal/runner/runner_test.go` | `TestRunTestSizeFinalPhase` | Medium（偽のエージェントのスクリプト・一時 Git リポジトリ） |
| T9 | 環境とゲート: 偽のエージェント（実装・レビュー・差し戻し修正）とゲートのスクリプトが見た `REIFU_TEST_SIZE` を記録する。`small` のフェーズは `small`、最後のフェーズは `full`。テストのプロセスに `REIFU_TEST_SIZE=small` を入れても、最終レビュー・`feature` のエージェントには渡らない（`t.Setenv`）。ゲートは `gate_steps` のあとに解決したコマンドを回し、`small` のフェーズでは `gate_test_sizes.medium` のコマンドを回さず、最後のフェーズでは回す。ゲートの全体が空のフェーズはゲートを回さない。`gate_test_sizes` を承認と違う値にすると `gate_unapproved` で始まらない | `internal/runner/gate_test.go` | `TestRunTestSizeEnvAndGate` | Medium |
| T10 | プロンプトと警告: `small` のフェーズの実装・レビューのプロンプトに「このフェーズのテストの大きさ（reifu）」の節が入り、ゲートのコマンドがあれば文に入る。有効な大きさが `medium` で `test_sizes` が `small` だけなら、節の大きさは `medium`・検証の文の名前は `small` になる。`test_sizes` が空で `gate_test_sizes` だけなら、検証の文が「`workflow.verify_steps` だけ」になる。`full` のフェーズ・`test_sizes` も `gate_test_sizes` もないときは入らない。大きさを宣言して両方が空なら警告が 1 回出る。ゲートの空の警告が `test_sizes` だけのときも出て、`gate_test_sizes` だけのときは出ない | `internal/runner/runner_test.go` | `TestRunTestSizePromptAndWarnings` | Medium |
| T11 | プリセットの既定値: 各プリセットの `test_sizes`・`gate_test_sizes`・`verify_steps` が §2.10 の表どおりで、`Validate` を通り、テストのコマンドが `verify_steps` に残っていない。ts-electron の `gate_steps` が空。minimal は `test_sizes` なし | `internal/template/engine_test.go` | `TestPresetTestSizes` | Small |
| T12 | 生成する文書: `CORE.md` の Development commands に「テストの大きさ」の小節とプリセットごとの規約が入る（minimal には入らない）。§4 の文、`03_architecture.md` の Small・Medium・Large、`add_feature.md`・`spec_review.md`・`review.md`・`phase0.md` の語句（`* **テスト**:`・`Small／Medium／Large`・`workflow.test_sizes`）と `FeatureGuide`。ts-electron の `docs/agents/codex.md`・`neon-specialist.md` が `workflow.gate_test_sizes` を指し `workflow.gate_steps` の E2E の文を含まない。rust-cli の規約に結合テストを feature の後ろに置く方法、python-uv の規約に `slow` extra がなければ `--extra slow` を省くことが入る。python-uv の `CORE.md` の `slow` の項が `workflow.test_sizes` を指し、`workflow.verify_steps` の uv 引数で `-m "not slow"` に絞る文を含まない。`03_architecture.md` の完了検証コマンドと `prompts/README.md` のゲートの段落が `workflow.test_sizes`・`workflow.gate_test_sizes` を含む。ts-electron の `phase0.md`・`add_feature.md` の「1 フェーズの大きさ」が `ゲート（`npm run test:e2e`（`medium` 以上のフェーズと最後のフェーズ））を` を含み、ほかのプリセットはゲートの文を含まない（既存の `hasGate` の判定の期待値をこの文に付け替える）。特定のエージェントのツール名が入らない | `internal/template/engine_test.go` | 既存の表駆動に語句を足す | Small |
| T13 | `preset apply` で ts-electron に切り替えると、`gate_test_sizes` を含むゲートが承認済みとして記録され、`reifu run --dry-run` に未承認の警告が出ない。go-cli に切り替えると `verify_steps` からテストが外れ `test_sizes` が入る。ts-electron のゲートを前提にした既存の `TestGateCLI`（`cmd/reifu/gate_test.go`。`report.Gate.Steps[0]` が `npm run test:e2e`、dry-run の `Gate: npm run test:e2e --headed`）は、確かめる内容（承認・書き換えで未承認・再承認）を変えずに `gate_test_sizes.medium` と `Gate (medium): npm run test:e2e --headed` の期待値へ付け替える | `cmd/reifu/preset_apply_test.go`・`cmd/reifu/gate_test.go` | `TestPresetApplyTestSizes`・既存の `TestGateCLI` の付け替え | Medium |
| T14 | reifu 自身の `prompts/add_feature.md`・`spec_review.md`・`review.md` に大きさの観点が入り、`.reifu.jsonc` の `test_sizes` が §2.12 のとおり（`-short -count=1` と `-count=1`）で `verify_steps` に `go test` がない | `internal/runner/feature_test.go` | `TestFeaturePromptMentionsTestSizes`・`TestReifuConfigTestSizes` | Small |
| T15 | `--dry-run` の人向けの出力: フェーズごとの `Test size: <phase>: small`・最後のフェーズの `Test size: <phase>: full (last phase)`。`gate_steps` が空で `gate_test_sizes.medium` だけの設定で `Gate (medium): <コマンド>` が出る（`Gate:` の行は出ない）。対照: `test_sizes`・`gate_test_sizes` がなく、どのフェーズも `* **テスト**:` を宣言しない設定では `Test size:`・`Gate (<size>):` の行が出ず今と同じ出力。`test_sizes` がなくても、フェーズが宣言すれば `Test size:` の行が出る | `internal/app/run_cmd_test.go` | `TestRunDryRunTestSize` | Medium（一時 Git リポジトリ） |
| M1 | reifu 自身の分割の効果と範囲: Windows で `go test -short -count=1 ./...` の時間と、`reifu hook verify --force`（全体）の時間、`-short` で飛んだテストの数を計り、§2.12 の `PATH` を空にした確かめ方で確かめられた範囲と残りを記録する | 手動 | §5 の手順 | 手動 |
| M2 | 実際のエージェントで、`small` のフェーズの `Stop` フック・Codex の `reifu hook verify` が small を回し、最後のフェーズで全体を回す | 手動 | §5 の手順 | 手動 |
| M3 | `HOWTO.md`・`README.md`・`CORE.md`・`docs/design/02`・`03`・ADR-035 が本仕様と一致する | 手動 | Phase 60 で文書を照合する | 手動 |

* **ケース**:
  * 正常系: T2（解決）、T4（`verify_steps` のあとに大きさのコマンド）、T8・T9（`small` のフェーズと最後のフェーズ）、T11（プリセット）、T15（dry-run の表示）。
  * 異常系: T1（検証の各違反と型エラー）、T4（不正な `--size`・`large` がない）、T7（`large`・不正な値）。
  * 境界値: T2（求める大きさ以下に何もない・`full` は `large` に上がらない）、T3（`gate_test_sizes: {}` と古い承認）、T4（空の `REIFU_TEST_SIZE`・設定の読み込みエラーと `--size large`）、T8（後ろのフェーズが台帳で完了・`--phase` で真ん中・古いラン記録）、T9（ゲートの全体が空のフェーズ）、T10（`test_sizes` が有効な大きさより小さいものだけ・`gate_test_sizes` だけ）、T15（`gate_steps` が空でゲートの大きさだけ）。
  * セキュリティ回帰: T3・T9（`gate_test_sizes` の変更は承認がないと始まらない）、T4（`REIFU_TEST_SIZE` の不正な値・`large` は `full` に倒れ、値が出ない）、T5（`small` の合格で `full` の検証を飛ばさない）、T6（`test_sizes` の変更が同期の警告に出る）、T9（利用者の環境の `REIFU_TEST_SIZE` が最終レビュー・`feature` に漏れない）。
* **差し替えるもの**:
  * エージェント: 既存の runner テストと同じく偽のエージェントのスクリプト（`runner.agents` のカスタム定義）。環境変数を `.reifu/` の下のファイルに書かせる。
  * ゲート・検証ステップ: 一時ディレクトリのスクリプト（Windows は `.bat`、それ以外は `sh`）で、回った順と見た `REIFU_TEST_SIZE` を記録する。実際の `go test` は回さない。
  * 承認の記録: 既存のテストと同じく一時ディレクトリの `gate.Store`。
  * Git: 一時ディレクトリの実リポジトリ（台帳・未完了の判定）。
  * 時計・待ち時間: 使わない（判定と組み立ては時刻を持たない。ハートビートは既存テストと同じ短い値）。
  * テストのプロセスの環境変数は `t.Setenv` で変え、テストの終わりに戻す。
  * **受け継いだ `REIFU_TEST_SIZE` を消す**: 本仕様のあと、reifu 自身のフェーズではエージェント・ゲートの環境に `REIFU_TEST_SIZE=small` などが入り、そこで動く `go test` がその値を受け継ぐ。大きさの解決・環境に関わるテスト（T4・T5・T8・T9・T10・T15 と、`hook verify`・エージェントの起動・ゲートの環境を確かめる既存のテスト）は、先頭で `t.Setenv("REIFU_TEST_SIZE", "")` を呼んで値を消す（空の値は §2.5 のとおり設定なしと同じで、警告も出ない）。値を入れて確かめるケースは、そのあとで `t.Setenv` する。`REIFU_VERIFY_FORCE` を消す既存のテスト（`internal/app/hook_cmd_test.go` の `t.Setenv(verifyForceEnv, "")`）と同じ形にする。T9 の「reifu 自身の環境には足さない」確認も、消したうえで行う。
  * **受け継いだ値での確認**: Phase 56・57 の完了条件で、変更したパッケージのテストを `REIFU_TEST_SIZE=small` を入れた環境で回す（受け継いだ値で既定の `full` を前提にしたテストが落ちないこと）。値のない環境は終わりの `reifu hook verify` が回すので、同じパッケージのテストを値なしでもう 1 回重ねて回さない。
* **手動確認（M1）**: 時間はマシン・OS で変わり、自動テストで確かめるとテスト自体が遅くなるため。
* **手動確認（M2）**: 実際のエージェントのフックの呼ばれ方・指示への従い方はモデルの挙動で、自動テストにできないため。
* **手動確認（M3）**: 文書どうしの意味の一致は語句の照合では確かめられないため。

## 4. 受け入れ基準

- [x] `workflow.test_sizes`・`workflow.gate_test_sizes` を §2.2 の形で検証し、違反は位置つきのエラー、型の違う値は読み込みのエラーで止まる（T1）。
- [x] 大きさの解決が累積の規則に従い、`full` は `medium` まで、求める大きさ以下に何もなければ空、`large` の明示で `large` がなければエラー（T2）。
- [x] フェーズの `* **テスト**:` を読み、`large`・不正な値は Exit 1、行なしは `full`。開始時に記録し、再開では読み直さない（T7・T8）。
- [x] 後ろに未完了のフェーズがない最後のフェーズは、宣言によらず `full` で回る（T8・T9）。
- [x] `hook verify` が `--size` → `REIFU_TEST_SIZE` → `full` の順で大きさを決め、`verify_steps` のあとに解決したコマンドを回す。不正な環境変数は警告して `full` に倒れ、空の値は警告なしで `full`、設定の読み込みエラーは大きさの解決より優先し、`test_sizes` がなければ今と同じ（T4）。大きさに関わるテストは受け継いだ `REIFU_TEST_SIZE` に左右されない（§3 の差し替えるもの）。
- [x] 指紋に大きさが入り、小さい大きさの合格で大きい大きさの検証を飛ばさない（T5）。
- [x] `reifu run` がフェーズの手順のエージェントとゲートに `REIFU_TEST_SIZE` を渡し、ほかの起動からは継承した値を除く（T9）。
- [x] ゲートが `gate_steps` のあとに `gate_test_sizes` の解決したコマンドを回し、`gate_test_sizes` は承認の対象（空のオブジェクトはキーなしと同じ）（T3・T9・T13）。
- [x] 大きさが `full` でないフェーズのプロンプトに、解決した名前に合わせた大きさの節が入り、設定がないのに宣言したときとゲートが空のときに警告が出る（T10）。
- [x] `--dry-run` の人向けの出力に、大きさの設定か宣言があるときだけフェーズごとの大きさが、`gate_test_sizes` の大きさごとのゲートのコマンドが出て、どちらもない既存のプロジェクトでは今と同じ（T15）。
- [x] `test_sizes` の変更が `reifu sync` の警告に出る（T6）。
- [x] 各プリセットが §2.10 の既定値を持ち、`full` の範囲が今の `verify_steps` のテストと同じ（T11・T13）。
- [x] 生成する `CORE.md`・`03_architecture.md`・`add_feature.md`・`spec_review.md`・`review.md`・`phase0.md` が大きさの定義・分け方・フェーズの宣言・確かめる観点を含み、ts-electron の `codex.md`・`neon-specialist.md`、python-uv の `slow` の項、`prompts/README.md` に、テストの移動で古くなった文が残らない（T12）。
- [x] reifu 自身のプロンプトと `.reifu.jsonc` が更新され、子プロセスを起動するテストが `-short` で飛ぶ。確かめられた範囲と残りが記録されている（T14・M1）。
- [ ] 実際のエージェントで、`small` のフェーズが small を、最後のフェーズが全体を回すことを手動で確かめた（M2）。
- [x] `HOWTO.md`・`README.md`・`CORE.md`・`docs/design/02`・`03`・ADR-035 が本仕様と一致する（M3）。

## 5. 手動確認の手順

### M1（reifu 自身の分割の効果と範囲）

1. Phase 59 で、§2.12 の確かめ方（`go` を絶対パスで指定し、`PATH` を空の一時ディレクトリだけにした `go test -short -count=1 -json ./...`）を回し、出力をファイルに書く（`-v` の出力をそのまま読まない）。失敗したテストと、実行ファイルが見つからないことを理由に飛んだテストを Medium にし、失敗がなくなるまで繰り返す。最後の 1 回の出力から `"Action":"skip"` の数を数え、飛んだテストの数を記録する。
2. 通常の `PATH` で `go test -short -count=1 ./...` を 1 回回し、所要時間をパッケージごと（`internal/runner`・`cmd/reifu`・全体）に記録する。
3. 全体の時間は、`.reifu.jsonc` を変えたあとの `go run ./cmd/reifu hook verify --force`（`full` ＝ `medium` の `go test -count=1 ./...` を含む）の 1 回で計る。`go test -count=1 ./...` を別に回さない（同じ全体のテストを重ねない）。
4. 確かめられたパッケージと、`PATH` によらない起動（Windows の `ComSpec`・絶対パス）など確かめられなかった起動の種類を記録する。
5. 結果を本節の下に書く。縮み幅が小さくても失敗にはしない（§1 の見込み）。

**結果（Phase 59・Windows 11・2026-12-14）**

* **`PATH` を空にした確かめ方**（`PATH` を空の一時ディレクトリだけにし、`C:\Program Files\Go\bin\go.exe` を絶対パスで指定、`CGO_ENABLED=0 go test -short -count=1 -json ./...`）: 失敗 0、所要約 32 秒。`"Action":"skip"` は 372 件で、そのうち 365 件が `medium: starts processes`（`cmd/reifu` 87・`internal/runner` 226・`internal/app` 27・`internal/worktree` 11・`internal/verifycache` 9・`internal/fsx` 3・`internal/agenttrust` 1・`internal/sysenv` 1）。残りの 7 件は Windows でシンボリックリンクの権限がない・ディレクトリを書き込み不可にできないことによる既存の飛ばし（`-short` によらない）。実行ファイルが見つからないことを理由に飛んだテストはなかった。
* **通常の `PATH` の `go test -short -count=1 ./...`**: 全体 34.4 秒（`cmd/reifu` 33.2 秒・`internal/runner` 5.0 秒・`internal/app` 0.8 秒・`internal/worktree` 1.1 秒・`internal/verifycache` 1.1 秒）。`cmd/reifu` は Small のテスト（1 プロセスの中で一時ディレクトリに `init`・`sync`・`preset apply` を回すもの。1 件 0.5〜1.5 秒）が多く、パッケージの時間の大半はこれら。
* **全体（`go run ./cmd/reifu hook verify --force`。`medium` ＝ `go test -count=1 ./...`）**: 4 分 10 秒（`internal/runner` 245.2 秒・`cmd/reifu` 140.4 秒・`internal/app` 28.9 秒・`internal/worktree` 17.6 秒・`internal/verifycache` 15.0 秒）。Small だけなら全体の約 1/7。
* **確かめられた範囲**: Go の全 18 パッケージ（テストのあるもの）。`PATH` から探して起動し、見つからないと失敗または飛ばしになる子プロセス（`git`・`sh`・`cmd`・`go`・偽のエージェントを `PATH` に置くもの・`exec.LookPath` を通すもの）はすべて `-short` で起動しない。
* **確かめられなかった起動の種類**:
  * `PATH` によらず起動できるもの: テストの実行ファイル自身（`os.Args[0]`・`os.Executable()`）を絶対パスで起動するもの、Windows の `ComSpec`（`sysenv` の `command_windows.go`）、`SystemRoot` からの絶対パスで起動する `taskkill`（`process_windows.go`）、`cmd.exe` の `mklink /J`（ジャンクション。Windows はカレントディレクトリと System32 からも探す）。これらは目視で補助関数に Medium を入れた（`startFinishCLI`・`installFakeUV`・`helperGate`・`fakeCodexOnPath`・`TestClaudeStreamRun`・`TestKillDescendantsTerminatesGrandchildren`・各パッケージのジャンクションの補助）が、この方法では漏れを検出できない。
  * 実行ファイルが見つからないエラーを無視するベストエフォートの `git` 判定: `agenttrust.ClaudeWorktreeKey`（`reifu status`・`reifu trust`・`internal/agenttrust` の Claude のテストから呼ばれる）と `runner.InspectStatus` 内の `IsGitRepo`（`reifu status --json`・`internal/runner` のログ／台帳のテストから呼ばれる）。空の `PATH` では `exec.ErrNotFound` を「Git リポジトリではない」として扱うため失敗せず、通常の `PATH` では一時ディレクトリに対しても `git rev-parse` を試みる。Git リポジトリを前提としないテスト自体は Small のまま残した。
  * 仕様の一覧にない本番コードの起動として `internal/runner/codex_cache_dirs.go`（Codex のキャッシュディレクトリの確かめ。`exec.Command`・`sysenv.PrepareCommand`）が増えていた。これを呼ぶテスト（`TestCodexCacheDirsProbe` など）は `LookPath` と起動を偽物に差し替えるか Medium の補助（`fixture`・`fakeCodexOnPath`）を通るため、`-short` では起動しない（空の `PATH` でも失敗なし）。

### M2（実際のエージェント）

1. 一時的な go-cli のプロジェクト（`reifu new`。本仕様の reifu を PATH の先頭に置く）で、`testing.Short()` で飛ぶ Medium のテストを 1 つ、Small のテストを 1 つ用意して最初のコミットを済ませる。
2. `* **テスト**: small` の小さなフェーズと、`* **テスト**: small` の 2 つ目のフェーズを用意し、`reifu run --agent claude` で回す。
3. 1 つ目のフェーズの `Stop` フックの出力（`.reifu/runs/<run>/` のログか `claude --verbose`）に `reifu hook verify: test size small` が出ること、2 つ目（最後）のフェーズでは出ず全体が回ることを確かめる。
4. `reifu run --agent codex` で同じことを行い、Codex が自分で回した `reifu hook verify` が small を回すことを確かめる（Codex がフックを回さなかった場合は未確認として理由を書く）。
5. 合計の確認を数分に収める（フェーズの中身は数行の変更にする）。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `56_test_sizes_core.md` | 設定（`test_sizes`・`gate_test_sizes`・検証・解決の規則・`EffectiveTestSize` の土台）、`model.Gate` と承認、`reifu gate` の表示（`writeGate` は 57）、`hook verify` の `--size`・`REIFU_TEST_SIZE`・指紋、`reifu sync` の警告 | full（固定） | T1〜T6 |
| `57_test_sizes_runner.md` | フェーズの宣言、最後のフェーズの判定と記録、エージェントの環境、ゲートのコマンドと `writeGate` の未承認のエラー文、プロンプトの節、警告、`--dry-run` の表示（`internal/app/run_cmd.go`） | full（固定） | T7〜T10・T15 |
| `58_test_sizes_presets_and_prompts.md` | 各プリセットの既定値、生成するテンプレート（`CORE.md`・`03`・`add_feature`・`spec_review`・`review`・`phase0`（「1 フェーズの大きさ」のゲートの文を含む）・`README`・ts-electron の `codex.md`・`neon-specialist.md`）、reifu 自身の `prompts/` 3 ファイル、`preset apply` の確認、ts-electron のゲートを前提にした `TestGateCLI` の付け替え | full | T11〜T13・T14 のうちプロンプト |
| `59_reifu_test_split.md` | reifu 自身のテストの分割（§2.12 の探す起点と確かめ方）、`.reifu.jsonc`、`CORE.md` §5、M1 の計測と記録 | light | T14 のうち設定・M1 |
| `60_test_sizes_docs.md` | `HOWTO.md`・`README.md`・ADR-035、文書の照合、仕様のチェック更新 | light | M2（手順を残す）・M3（文書を照合する） |

* 56〜60 は、本仕様にまだ対応していない今の reifu（インストール済みの版）が実行する。今の reifu は `* **テスト**:` の行を無視するので害はないが、効かないので 56〜60 のフェーズファイルには書かない（`docs/lessons/spec_review.md` のフェーズファイルの書き方を広げる機能の知見）。新しい書き方は本仕様を入れたあとのフェーズから使う。
* reifu 自身の `hooks.verify_command` は `go run ./cmd/reifu hook verify`（ワークツリーのコード）なので、56 のあとは `hook verify` が `test_sizes` を読める。`.reifu.jsonc` に `test_sizes` を入れるのは 59 で、それまでの検証は今と同じ全体のまま。
* 仕様 042 の Phase 54・55（`WorkflowModel` の `cache_dirs`・go-cli のプリセット・`.reifu.jsonc` を変える）が未完了なら、その後に回す（ファイル名の順で 54・55 が先に回る）。
* **見積もり**（`step_timeout` 未設定の 30 分。Windows の `go test -count=1 ./internal/runner/` は 3〜5 分、`./cmd/reifu/` は約 4 分）:
  * 各フェーズの終わりには、実装担当の終わりのフックの `reifu hook verify` が全体のテストを回す（56〜59 は `.reifu.jsonc` に `test_sizes` がまだないか、今の reifu が `REIFU_TEST_SIZE` を渡さないので、全体の 4〜5 分）。以下の見積もりはこれを含む。
  * 56: 5 つのパッケージ（`internal/model`・`gate`・`verifycache`・`syncer`・`app`）の小さな変更とテストで、実装 10〜12 分。パッケージのテストは `REIFU_TEST_SIZE=small` を入れて 1 回（2〜3 分）、`cmd/reifu` は T3 を足したテストだけを `-run 'TestGateCLI'` で回し（1 分未満。パッケージ全体は終わりの全体検証に任せる）、終わりの全体検証 4〜5 分。合計 17〜21 分。`writeGate` の文言は `internal/runner` を回す 57 へ移した。
  * 57: `internal/runner` の 4 本のテストと `internal/app` の T15。`-run` での新しいテストの繰り返し 5〜8 分、`internal/runner` 全体を `REIFU_TEST_SIZE=small` で 1 回 3〜5 分、終わりの全体検証 4〜5 分、実装を合わせて 25〜30 分で、30 分に近い。契約は分けにくい（宣言・環境・ゲート・プロンプト・`--dry-run` が同じ記録の `test_size` を読む）ので分けず、フェーズファイルの見込みの行に「30 分に近い」と書き、`-run` での絞り込みを優先させる。
  * 58: テンプレートと 7 つのプリセットで、実装 10〜15 分。テストは `internal/template` 全体（1 分未満）、`internal/runner` は変えるテストが `feature_test.go` だけなので `-run 'TestFeaturePrompt'` に絞り（1 分未満）、`cmd/reifu` は `-run 'TestPresetApply|TestGateCLI|TestProjectWorkflowPythonUV|TestHookVerifyPythonUV'` に絞る（1〜2 分）。終わりの全体検証 4〜5 分を合わせて 17〜23 分。
  * 59: 多くのパッケージのテストの分割と、`PATH` を空にした `-short` の繰り返し・`hook verify --force` の 1 回（全体 4〜5 分。合格で指紋が残り終わりのフックは飛ぶ）。30 分に近い。
  * 60: 文書だけで、Go のテストは `hook verify` に任せる（全体 4〜5 分）。
* **打ち切られたとき（人がする手順）**: 56・57・58・59 が `step_timeout` で打ち切られたら、フェーズを分け直さずに `reifu run --resume` で続きから進める（できているテストは作業ツリーに残る）。繰り返し打ち切られるなら、`workflow.step_timeout` を延ばすか `reifu run --resume --timeout 60m` で再開する。
