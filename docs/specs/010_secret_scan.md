# 010_secret_scan — コミットと push の前に、秘密情報と個人情報を探す

## 1. 背景・目的

reifu のランでは、エージェントが書いた変更をそのままコミットする。エージェントは、テスト・仕様書・ログの例に、その PC のパス（`C:\Users\<名前>\...`）、メールアドレス、手元の API キーなどを書き込むことがある。利用者がそれに気づかずに push すると、公開される。

今の守りは入口の側だけである（AGENTS.md の決まり、`.gitignore` の `.env`、Claude Code の deny、レビューのプロンプトの「機密露出」）。コミットの中身を機械的に探す仕組みはない。

本仕様では、秘密情報と個人情報を探す処理を reifu に入れる。

* ランでは、コミットの前に探して、見つかったらコミットせずに止める。履歴に残らない。
* `hook verify` でも探して、エージェントが自分で直せるようにする。
* `reifu scan` で、まだ push していないコミットを探せるようにする。shikiban などのコンパニオンは、これを呼んで結果を見せる。

## 2. スコープ

### In-Scope
* 探す処理（ルール・許可リスト・結果の形）
* `reifu scan` コマンド（作業ツリーの変更と、まだ push していないコミット）
* `reifu hook verify` での検出
* `reifu run` のコミットの前の検出
* `README.md`、`HOWTO.md`、設計書、テンプレートの AGENTS.md の更新

### Out-of-Scope
* 見つかったものを自動で消す・書き換えること
* 過去の履歴全体を探すこと（`--range` で利用者が範囲を指定すれば探せる）
* push の実行・push のフックの導入
* 外部のツール（gitleaks など）の呼び出し・外部への送信
* ファイルの中身以外（画像・バイナリの中）を探すこと

## 3. 詳細仕様

### 3.1 探すもの

探すのは、対象の差分の**足された行**と、**足されたファイルの名前**だけ。消された行と、変わっていない行は見ない。バイナリのファイルは中身を見ない（名前のルールだけ）。

| ルール ID | 重さ | 見つけるもの |
|---|---|---|
| `private-key` | error | `-----BEGIN ... PRIVATE KEY-----`（RSA・EC・OPENSSH・PGP など） |
| `api-key` | error | よく知られた形のキー: AWS（`AKIA` + 16 文字）、GitHub（`ghp_`・`gho_`・`ghs_`・`ghu_` + 36 文字、`github_pat_` + 22 文字以上）、Anthropic（`sk-ant-` + 20 文字以上）、OpenAI（`sk-` + 20 文字以上。`sk-ant-` を除く）、Google（`AIza` + 35 文字）、Slack のトークン（`xox[abprs]-`） |
| `webhook-url` | error | Slack の Incoming Webhook（`hooks.slack.com/services/` のあとに `T…/B…/…` のトークンが続くもの）、Discord の Webhook（`discord.com/api/webhooks/`・`discordapp.com/api/webhooks/` のあとに数字の ID とトークンが続くもの）。どのルールも、先頭の形だけ（例の説明に出てくる形）では当たらない |
| `secret-file` | error | 足されたファイルの名前が `.env`・`.env.*`（`.env.example`・`.env.sample`・`.env.template` を除く）、`*.pem`・`*.key`・`*.pfx`・`*.p12`、`id_rsa`・`id_ed25519`・`id_ecdsa`（`.pub` を除く） |
| `home-path` | error | 今の利用者のホームのパス。`USERPROFILE`・`HOME` と、ユーザー名（`USERNAME`・`USER`）から作る `C:\Users\<名前>`・`C:/Users/<名前>`・`/home/<名前>`・`/Users/<名前>`・`/mnt/c/Users/<名前>`。大文字・小文字は区別しない。ユーザー名が 2 文字以下のときは、パスの形のときだけ見る |
| `email` | warning | メールアドレス。次は除く: `example.com`・`example.org`・`example.net` とその下、`.example`・`.test`・`.invalid`・`.localhost` で終わるもの、`users.noreply.github.com`、`noreply@` で始まるもの |
| `author-email` | warning | `--range` のとき、コミットの作者・コミッターのメールアドレスが `email` の除外に当たらないもの（GitHub の noreply を勧める） |

* 結果には、ファイル・行番号・ルール ID・重さ・見つけた文字列の**伏せた形**を出す。秘密の値そのものは出さない（例: `ghp_****…3f9a`。先頭の形の文字と最後の 4 文字だけ。メールアドレスは `y***@example.com`、ホームのパスは `C:\Users\<ユーザー名>`）。
* `.reifu/runs/` の中は探さない（git に入らないため）。`.gitignore` で無視されているファイルは、作業ツリーの対象に入らない（git が拾わないため）。
* 作業ツリーを探すときは、`reifu run` がコミットに入れないランタイムのパス（直下の `.reifu/`・`.reifu.run.json`・`.reifu.state.json`・`.reifu.lock`・`.reifu.tmp.*`・`BLOCKED_REPORT.md`）も、`.gitignore` に書かれていなくても探さない。範囲を探すときは、コミットに入ってしまったものとして探す。

### 3.2 許可リスト

* `.reifu.jsonc` の `scan.allow` に、見つけても無視するものを書ける。

  ```jsonc
  "scan": {
    "allow": [
      { "rule": "email", "value": "you@example.com" },
      { "rule": "api-key", "path": "testdata/fake_keys.txt" }
    ]
  }
  ```

  * `rule` は必須。`value`（その文字列と完全に同じとき）と `path`（そのファイル。`*` のグロブ可）の少なくとも一方を書く。
  * `private-key`・`home-path` は、`path` だけでは許可できない（`value` も要る）。
* 行の中に `reifu:allow-secret` と書いた行は、その行の `warning` だけを無視する（`error` は無視しない）。
* **エージェントが許可リストで逃げないための決まり**: ランと `hook verify` では、対象の差分で `.reifu.jsonc` の `scan` が変わっていたら、`scan-config-changed`（error）を出す。許可リストは、利用者がランの外で直してコミットする。

### 3.3 `reifu scan`

```
reifu scan [dir] [--range <rev>..<rev> | --unpushed] [--json]
```

* 何も付けないとき: 作業ツリーの変更（HEAD からの、ステージ済み・未ステージ・未追跡のファイル）を探す。次のコミットに入るものと同じ。
* `--unpushed`: 今のブランチの上流（`@{upstream}`）から HEAD までのコミットを探す。上流がないときは、既定のブランチ（`origin/HEAD` が指すもの。なければ `main`）から HEAD まで。どれもなければ、終了コード `1` でそう伝える。
* `--range A..B`: その範囲のコミットを探す。
* 範囲を探すときは、各コミットの差分を 1 つずつ見て、どのコミットで足されたかも結果に出す。あとのコミットで消えていても、履歴に残るので出す。
* 出力（人向け）: 見つけたものを、ファイル・行・ルール・伏せた値で並べ、最後に件数を出す。何もなければ「見つかりませんでした（<対象>）」。
* `--json`: 次の形を 1 つ出す（コンパニオン用。`docs/design/02` のコンパニオン API に足す）。

  ```json
  {
    "target": "unpushed",
    "range": "origin/main..HEAD",
    "commits": 4,
    "findings": [
      { "rule": "home-path", "severity": "error", "path": "docs/x.md", "line": 12,
        "commit": "b1108f0", "masked": "C:\\Users\\<ユーザー名>" }
    ],
    "errors": 1,
    "warnings": 0
  }
  ```
* 終了コード: error が 1 件以上なら `2`、warning だけなら `0`（`--strict` で `2`）、見つからなければ `0`。git がない・リポジトリでないときは `1`。

### 3.4 `reifu hook verify`

* `verify_steps` を実行する前に、作業ツリーの変更を §3.3 と同じく探す。`stop_hook_active`・`BLOCKED_REPORT.md`・`require_files` で飛ばす決まりは今のまま（探すのも飛ばす）。
* error があれば、見つけたものを stderr に出して終了コード `2` にする（verify の失敗と同じ）。エージェントは直してから終える。warning は stderr に出すだけで止めない。
* `verify_steps` が空でも探す。

### 3.5 `reifu run`

* 実装のあとのコミットと、レビューのあとのコミットの直前に、作業ツリーの変更を探す。
* error があれば、コミットせずに安全停止する（終了コード `2`。今のエージェントの異常終了と同じ扱い）。フェーズは `failed` にし、理由に「秘密情報か個人情報が見つかったので、コミットしていません」と件数を残す。変更は作業ツリーに残す（利用者が直して `--resume` できる）。
* 見つけたものはログと stderr に出す（伏せた形）。`--json` のイベントに `secret_scan_failed`（件数・ルール ID ごとの数。値は入れない）を足す。
* `--no-commit` のときは探さない（コミットしないため）。warning だけなら止めない。

### 3.6 テンプレート

* テンプレートの AGENTS.md の「機密保護」に、「コミットの前に `reifu hook verify` が秘密情報と個人情報（ホームのパス・メールアドレス・API キー）を探す。例には `C:\Users\me`・`you@example.com` のような例示用の値を使う」と足す。

## 4. 受け入れ基準

- [x] §3.1 のルールごとに、見つかる例と見つからない例（除外の例を含む）のテストがある
- [x] 結果と出力に秘密の値そのものが出ない（伏せた形だけ）
- [x] 許可リスト（`value`・`path`・`reifu:allow-secret`）が効き、`private-key`・`home-path` は `path` だけで許可できない
- [x] 差分で `.reifu.jsonc` の `scan` が変わると、ランと `hook verify` で `scan-config-changed` が出る
- [x] `reifu scan`（作業ツリー・`--unpushed`・`--range`・`--json`・終了コード）が §3.3 のとおり動く。上流がないときは既定のブランチを使う
- [x] `hook verify` で error があると終了コード `2` になり、warning では止まらない
- [x] `reifu run` で error があると、コミットせずに安全停止し、フェーズが `failed` になり、変更が作業ツリーに残る。`--resume` で続けられる
- [x] テストは本物のホームのパスに頼らない（環境変数を差し替える）
- [x] `README.md`・`HOWTO.md`・設計書・テンプレートの AGENTS.md に書かれている
