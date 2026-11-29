# 012_update_check — 新しい版を知らせ、手で更新できるようにする

## 1. 背景・目的

reifu には、新しい版が出たことを知る仕組みがない。一度入れた reifu は、利用者が自分で Release を見に行かない限り古いまま残る。コンパニオンの shikiban は、reifu の新しい機能（`reifu scan`・`reifu sandbox network` など）に頼るので、古い reifu のままだとボタンが理由の分からない失敗になる。

本仕様では、新しい版があるかを確かめるコマンドと、手で実行する更新のコマンドを足す。勝手には更新しない（ランの途中でエージェントが呼ぶ `reifu hook verify` の動きが変わるのを避け、いつ変わったかを利用者が分かるようにするため）。

## 2. スコープ

### In-Scope
* `reifu version --check`
* `reifu update`
* 1 日に 1 回の知らせ
* テンプレートの `deny_commands` に `reifu update` を足す
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* 勝手に更新すること
* 古い版に戻すこと（`reifu update --version` など）
* パッケージマネージャー（winget・Homebrew・`go install`）で入れた reifu の更新（§3.2 のとおり、案内だけ出す）
* Release の署名の検証（`checksums.txt` との照合だけ。shikiban の初回の導入と同じ）

## 3. 詳細仕様

### 3.1 `reifu version --check`

```
reifu version --check [--json]
```

* GitHub の最新の Release（`https://api.github.com/repos/withnic/reifu/releases/latest`）を取得し、`tag_name` と今のバージョンを比べる。下書き（draft）・プレリリースは見ない。
* 比べ方: 先頭の `v` を除き、`MAJOR.MINOR.PATCH` を数値で比べる。今のバージョンが `dev` や数値でないときは「比べられません」とし、`update_available` は `false`。
* 人向けの出力: `reifu 0.8.0（最新 0.8.1）。新しい版があります。reifu update で更新できます` / `reifu 0.8.1 は最新です`。
* `--json`:

  ```json
  { "current": "0.8.0", "latest": "0.8.1", "update_available": true,
    "url": "https://github.com/withnic/reifu/releases/tag/v0.8.1", "comparable": true }
  ```
* 終了コード: 確かめられたら `0`（新しい版の有無によらない）。ネットワーク・GitHub の応答が使えないときは `1` で「確かめられませんでした（<理由>）」。
* 上限時間は 10 秒。応答の大きさに上限を設ける（1 MiB）。
* プロキシは Go の標準の `HTTPS_PROXY` に従う。トークンは送らない（`GITHUB_TOKEN` があっても使わない）。

### 3.2 `reifu update`

```
reifu update [--dry-run] [--json]
```

* §3.1 で最新を確かめ、新しい版がなければ「最新です」で終了コード `0`。
* 自分の OS・アーキテクチャの配布物（GoReleaser の `reifu_<版>_<os>_<arch>.zip` / `.tar.gz`）と `checksums.txt` をダウンロードし、SHA-256 が一致することを確かめる。一致しなければ何も置き換えず終了コード `1`。
* 配布物から `reifu`（Windows は `reifu.exe`）だけを取り出す。展開の大きさに上限を設け、パスの外に出るエントリーは使わない。
* 置き換え:
  * 今動いている実行ファイルの場所（`os.Executable` をシンボリックリンクまで解決したもの）と同じディレクトリに一時ファイルとして書き、権限を合わせる。
  * Windows: 今の EXE を `reifu.exe.old` に名前を変えてから、一時ファイルを `reifu.exe` にする。失敗したら名前を戻す。`reifu.exe.old` は、次に reifu が起動したときに消す（消せなければ黙って残す）。
  * それ以外: 一時ファイルを今のファイルに名前を変えて置き換える。
  * 書き込めないとき（権限がない・パッケージマネージャーの場所）は、何も置き換えず終了コード `1` で「この場所の reifu は更新できません（<パス>）。入れたときの方法で更新してください」と出す。`go install` で入れたもの（`GOPATH/bin`・`GOBIN`）も同じ扱いで、`go install github.com/withnic/reifu/cmd/reifu@latest` を案内する。
* 置き換えたら、新しい実行ファイルで `version --json` を実行して、版が変わったことを確かめる。違えば古いものに戻して終了コード `1`。
* 出力: `reifu を 0.8.0 から 0.8.1 に更新しました`。`--json`: `{ "from": "0.8.0", "to": "0.8.1", "updated": true, "path": "..." }`。
* `--dry-run`: ダウンロードと照合まではせず、何に置き換わるか（今のパス・今の版・最新の版・配布物の名前）を出すだけ。
* ラン中の確認: そのディレクトリかどうかに関係なく、`.reifu.run.json` を見る手段はないので、ここでは確かめない。shikiban などのコンパニオンが、ラン中は呼ばないようにする（docs に書く）。

### 3.3 1 日に 1 回の知らせ

* `reifu run`・`status`・`sync`・`new`・`init` の人向けの実行の終わりに、前に確かめてから 24 時間以上たっていれば §3.1 と同じく確かめ、新しい版があれば stderr に 1 行出す。
  > 新しい版 v0.8.1 があります（今 v0.8.0）。`reifu update` で更新できます
* 確かめた時刻と結果は、利用者のキャッシュのディレクトリ（`os.UserCacheDir()/reifu/update-check.json`）に保存する。書けなければ保存せずに続ける。
* 次のときは確かめない・出さない: `--json`、`hook`（エージェントが呼ぶ）、`REIFU_NO_UPDATE_CHECK=1`、`CI` が空でない、今の版が比べられない、stderr が端末でない。
* 確かめに失敗しても何も出さず、終了コードも変えない。上限時間は 3 秒。

### 3.4 テンプレート

* すべてのプリセットの `permissions.deny_commands` に `reifu update*` を足す（エージェントに更新させない）。このリポジトリの `.reifu.jsonc` には足さない（利用者が直す）。

## 4. 受け入れ基準

- [ ] `version --check` が §3.1 のとおり比べ、人向け・`--json`・終了コードを出す。ネットワークのテストは差し替えたサーバー（`httptest`）で行う
- [ ] `update` が照合に失敗したら何も置き換えない。成功したら置き換えて新しい版を確かめる。確かめに失敗したら戻す
- [ ] Windows の `.old` の名前の変更と、次の起動での削除が動く（Windows のテスト。ほかの OS では置き換えのテスト）
- [ ] 書き込めない場所では何も置き換えず、案内を出す
- [ ] `--dry-run` は何もダウンロード・置き換えしない
- [ ] 1 日に 1 回の知らせが 24 時間に 1 回だけ出て、§3.3 の除外で出ない。失敗しても終了コードが変わらない
- [ ] すべてのプリセットの `deny_commands` に `reifu update*` がある
- [ ] テストは本物の GitHub に接続しない
- [ ] `README.md`・`HOWTO.md`・設計書に書かれている
