# 017_verify_gate — 実装のあと、reifu がサンドボックスの外で決まった検査を動かし、失敗したら担当に直させる（あわせて、ステップの制限時間をプリセットごとに決める）

## 1. 背景・目的

ts-electron では、Codex のサンドボックスの中で Electron を起動できない（Electron の `sandbox: true` が、Windows のサンドボックス用の権限で `node_modules\electron\dist` を読めずに止める）。仕様書 015 で Codex には `npm run test:e2e` を動かさないようにしたが、そのままでは E2E が誰にも動かされず、壊れた実装がコミットされる。

reifu 自身はサンドボックスの外で動いている。実装担当が終わったあと、reifu が `.reifu.jsonc` に書いた検査（ゲート）を自分で動かし、失敗したら出力を付けて同じ担当にもう一度直させる。

あわせて、エージェントの 1 回の呼び出しの制限時間をプリセットごとに決め、フェーズをその時間に収まる大きさに分けさせる。

## 2. スコープ

### In-Scope
* `workflow.gate_steps`（ゲートのコマンド）・`workflow.gate_retries`・`workflow.gate_timeout` の設定
* ゲートのコマンドの承認（`reifu gate approve`。記録はプロジェクトの外）
* ステップの制限時間 `workflow.step_timeout`（プリセットごとの既定）と、時間切れの記録（`failure_kind: "timeout"`）
* Phase 0・add_feature のプロンプトで、フェーズを制限時間に収まる大きさに分けるよう指示する
* 実装・レビューのあと、コミットの前にゲートを動かす。失敗したら出力を付けて同じ担当に直させる
* ランの記録・イベント・`status` にゲートの結果を出す
* ts-electron のプリセットに `npm run test:e2e` のゲートを入れ、`docs/agents/codex.md` の文を変える
* `README.md`・`HOWTO.md`・設計書の更新

### Out-of-Scope
* `reifu hook verify`（エージェントが自分で動かす検査）を変えること
* ゲートをサンドボックスの中で動かすこと・別のユーザーで動かすこと
* shikiban の表示・「時間を延ばして再開」（shikiban の仕様書 014 で行う）

## 3. 詳細仕様

### 3.1 設定

```jsonc
"workflow": {
  "gate_steps": [["npm", "run", "test:e2e"]],  // 既定は空（ゲートなし）
  "gate_retries": 9,                            // 失敗したとき直させる回数。0〜9、既定 9（3 段階 × 3 回）
  "gate_timeout": "15m",                        // 1 コマンドあたり。1s〜2h、既定 15m
  "step_timeout": "60m"                         // §3.7
}
```

* `gate_steps` の各要素は `verify_steps` と同じ形（先頭がコマンド、制御文字なし）。シェルを通さずに `verify_steps` と同じ方法で起動する。
* ts-electron のプリセットは `[["npm", "run", "test:e2e"]]` にする。ほかのプリセットは空。

### 3.2 いつ動かすか

* 実装担当が終わり、`BLOCKED_REPORT.md` がないとき、秘密情報の検査とコミットの前に動かす。レビュー担当が終わったあとも、レビューのコミットの前に同じく動かす（`--no-review` のときは実装のあとだけ）。
* コマンドは順に動かし、最初に失敗したところで止める。作業ディレクトリはプロジェクトの一番上、環境は reifu のもの（サンドボックスなし）。
* `--resume` でコミットの手前（`implement_commit`・`review_commit`）から再開したときも、もう一度ゲートを動かす（ゲートは何度動かしても同じ結果になる前提）。
* `--dry-run` では動かすコマンドを出すだけにする。

### 3.3 失敗したとき

* 直させる回数は、`AGENTS.md` の 3 段階エスカレーション修復ループと同じく 3 段階 × 3 回（計 9 回）にする。プロンプトに今が何回目・どの段階かを書く。
  * 1〜3 回目（Level 1）: 失敗した箇所の局所的な修正
  * 4〜6 回目（Level 2）: それまでの直しを整理し、テストの前提・OS の差・環境への依存など別の層から直す
  * 7〜9 回目（Level 3）: 受け入れ基準を満たす、よりシンプルな作りに切り替える
  * `gate_retries` を 9 より小さくしたときも、段階の区切りは 3 回ごとのまま（例: 5 なら Level 2 の 2 回目まで）。
* 終了コードが 0 でない・時間切れのとき、そのステップの担当（実装なら実装担当、レビューならレビュー担当）をもう一度呼ぶ。プロンプトはフェーズのプロンプトの後ろに次を足したもの:
  * 「## reifu のゲートが失敗しました（直し N / M 回目・Level L）」・コマンド・結果（`exit code 1` または `timed out after 15m0s`）・出力の最後の 16 KiB
  * 段階に合わせた直し方と、「テストを消したり緩めたり、ゲートの設定を変えたりしないでください。直せないときは `BLOCKED_REPORT.md` に理由を書いて終了してください」
* 直させたあと、またゲートを動かす。担当が `BLOCKED_REPORT.md` を書いたら、今と同じくフェーズを `blocked` にして止める。`gate_retries` 回直させても通らなければフェーズを `failed` にし、`failure_kind` は `gate_failed`、`gate_command` に失敗したコマンドを入れる。作業ツリーの変更はコミットせずに残し、`--resume` で同じところ（ゲート）から続けられる。reifu は `BLOCKED_REPORT.md` を自分では書かない（書くと再開できなくなるため）。
* 利用の上限（仕様書 016）・時間切れ・ランの中止は、ゲートの直しの途中でも今と同じく扱う。

### 3.4 ゲートの承認（エージェントに書き換えさせない）

ゲートはサンドボックスの外で動くので、サンドボックスの中のエージェントが `.reifu.jsonc` の `gate_steps` を書き換えると、サンドボックスの外でコマンドを動かせてしまう。`reifu sync` はエージェントも使うので禁止せず、ゲートだけ人の承認を要るようにする。

* 承認の記録は利用者ごとの場所（`os.UserCacheDir()/reifu/gate-approvals.json`。利用の上限の記録と同じフォルダー）に、プロジェクトのパスごとに `gate_steps`・`gate_retries`・`gate_timeout`（正規化した値）を残す。サンドボックスの中のエージェント（Codex の `workspace-write` など）はプロジェクトの外に書けないので、記録を書き換えられない。
* `reifu run` は、`.reifu.jsonc` のゲートの設定が承認した内容と違えば始めない（Exit 1。今の設定と承認した設定を出し、`reifu gate approve` を案内する）。`--stream-json` では `run_failed` に `failure_kind: "gate_unapproved"` を入れる。ゲートが空なら承認は要らない。`--dry-run` は止めずに警告だけ出す。
* ランを始めたときの値をランの間使う。途中で `.reifu.jsonc` が変わっても、そのランでは始めたときの値で動かす。
* `reifu gate [--json]` は今の設定・承認した設定・承認済みかを出す。`reifu gate approve [--json]` は今の設定を承認する。`reifu new`・`init`・`preset apply` で入ったプリセットのゲートは、人が実行したコマンドなので承認済みとして記録する（前からあった別のゲートが残ったときは記録しない）。
* 全プリセットの `deny_commands` に `reifu gate approve*` を足す。記録のフォルダーは利用者ごとに場所が違うので `deny_paths` には入れず、Claude Code の設定に OS ごとの deny（`Edit(~/AppData/Local/reifu/**)`・`Edit(~/Library/Caches/reifu/**)`・`Edit(~/.cache/reifu/**)`）として書き出す（サンドボックスのないエージェントはもともとユーザーの権限で何でも動かせるので、ここは念のため）。
* `status` の人向けの出力と `--json`（`gate`）に、ゲートのコマンドと承認済みかを出す。承認されていないゲートは `has_issues` に入れる。

### 3.5 記録とイベント

* ゲートの出力と直しの出力は、フェーズのログ（`<phase>_implement.log`）に `[RFC3339] gate (implement_gate): npm run test:e2e` の見出しの後ろに足す。失敗したら `[gate failed: exit code 1]` を足す。
* `step_started` / `step_completed` に `implement_gate`・`review_gate` のステップを足す（`gate_command` にコマンド、`attempt` に何回目か。失敗した `step_completed` は `status: "failed"`・`error`）。出力は `log` イベント（`step` はゲートのステップ）で流す。直させる呼び出しは `implement_gate_fix`・`review_gate_fix` のステップになる。
* フェーズの記録に `gate_attempts`（そのフェーズで直させた回数の合計）を足す。`phase_failed`・`run_failed` に `failure_kind`・`gate_command` を入れる。
* `run_plan`・`run_started` に `gate`（`gate_steps`・`gate_retries`・`gate_timeout`。空なら省く）を入れる。

### 3.6 ts-electron の文

* `docs/agents/codex.md` に、「`npm run test:e2e` は reifu がコミットの前にサンドボックスの外で実行する。失敗したら出力を付けて直しを頼むので、出力から原因を読み取って直す」と足す。
* `workflow.setup_note` にも同じことを足す。

### 3.7 ステップの制限時間

* `workflow.step_timeout`（`"30m"` のような Go の時間の書き方。1m〜24h）を足す。実装・レビュー・ゲートで直させる 1 回ごとの制限時間で、`reifu run --timeout` を付けたときはそちらを使う（`--timeout 0` で無制限は今のまま）。どちらもなければ 30 分。
* プリセットの既定: minimal・go-cli・rust-cli は `30m`、ts-web は `45m`、ts-electron は `60m`。
* 時間切れで止まったフェーズの記録と `phase_failed`・`run_failed` に、`failure_kind: "timeout"` と `timeout`（そのときの制限時間。例 `"30m0s"`）を入れる。エラーの文には今と同じく `context deadline exceeded` を残す。作業ツリーの変更は今と同じく残し、`--resume --timeout <長い時間>` で同じところから続けられる。
* `run_plan`・`run_started` に `step_timeout`（無制限なら省く）を入れる。`--dry-run` の人向けの出力にも `Step timeout:` を出す。

### 3.8 フェーズの分け方

* Phase 0 と add_feature のプロンプトの「フェーズ数の検討」に、次を足す（値は `.reifu.jsonc` から入れる）。
  * 「reifu は 1 回のエージェント呼び出しを `workflow.step_timeout`（60m）で打ち切る。各フェーズの実装がこの時間の半分ほどで終わる大きさに分ける。ゲート（`npm run test:e2e`）があれば、失敗を直す時間も見込む」
  * ゲートが空のときは、ゲートの文を出さない。

## 4. 受け入れ基準

- [x] ゲートが通るとそのままコミットし、失敗すると出力付きのプロンプトで同じ担当がもう一度呼ばれ、直した変更がそのステップのコミットに入る。
- [x] `gate_retries` 回で通らなければ `failure_kind: "gate_failed"` で止まり、変更がコミットされずに残る。`--resume` でゲートからやり直せる。
- [x] ゲートのコマンドが `gate_timeout` で止まる（子のプロセスもまとめて止める）。
- [x] ゲートの設定が承認と違うと `reifu run` が始まらず、`reifu gate approve` のあとは始まる。プリセットで入ったゲートは承認済みになる。`reifu gate approve` はプリセットの deny に入っている。
- [x] 直させるプロンプトに回数と段階（Level 1〜3）が入り、既定で 9 回まで直させる。
- [x] `--dry-run`・`status`（人向け・JSON）にゲートのコマンドが出る。
- [x] ts-electron の新しいプロジェクトに `npm run test:e2e` のゲートが入り、ほかのプリセットには入らない。
- [x] `step_timeout` がプリセットごとの既定で入り、`--timeout` が優先される。時間切れで止まると `failure_kind: "timeout"` と制限時間が記録・イベントに入る。
- [x] Phase 0・add_feature のプロンプトに、制限時間（とゲートがあればそのコマンド）を入れたフェーズの大きさの指示が入る。
- [x] `README.md`・`HOWTO.md`・設計書（ADR）が更新されている。

## 5. 未確認のこと

* サンドボックスの外の `npm run test:e2e` で、Surface の ts-electron のプロジェクト（todos）の E2E が通るか。
* Linux で `XDG_CACHE_HOME` を変えているとき、Claude Code の deny（`~/.cache/reifu/**`）が記録のフォルダーに当たらない。
