# 007_phase_ledger — 完了したフェーズを git に入る台帳に記録し、手で完了・未完了にできるようにする

## 1. 背景・目的

006 で、完了済みのフェーズを全ランの記録（`.reifu.run.json` と `.reifu/runs/<run_id>/run.json`）から判断するようにした。だが、ランの記録は git に入らない（ログが大きく、自動コミットの対象からも外している）。そのため、次のときに完了したフェーズが分からなくなる。

* リポジトリを clone し直したとき・別の PC で開いたとき（記録が空になり、全フェーズが未完了になる）
* ランナーができる前に実装したフェーズ（reifu 自身の 01・02）や、手で実装したフェーズがあるとき

その状態で `run --skip-completed`（shikiban は既定で選ぶ）を使うと、済んだフェーズをやり直してしまう。操作を間違えたとき（違うフェーズを完了扱いにした、など）に直す手段もない。

本仕様では次の 2 つを足す。

* 完了したフェーズを、git に入る小さな台帳 `prompts/phases/completed.json` に記録する。ランのときに自動で書く。
* `reifu phase` コマンドで、台帳の一覧を見る・手で完了にする・未完了に戻すことができるようにする。

`status --json` の JSON の形と、既存のフラグ・終了コードは変えない。

## 2. スコープ

### In-Scope
* 台帳 `prompts/phases/completed.json` の形式・読み書き・自動コミットへの組み込み
* ランのときの台帳の更新
* 完了済みかどうかの判定（`run --skip-completed`・`status --json` の `runner.pending_phases`）に台帳を加える
* `reifu phase list` / `reifu phase mark` / `reifu phase unmark`
* 台帳がないプロジェクトで、初めて書くときにランの記録から取り込むこと
* 設計書（`docs/design/02_data_modeling.md`・`03_architecture.md`）、`README.md`・`HOWTO.md`、`reifu help` の更新

### Out-of-Scope
* 台帳にコミットの SHA やログのパスを書くこと（git に入れる中身は最小限にする）
* フェーズのファイルの内容が変わったことの検出（今と同じく名前だけで判断する）
* 消したフェーズのファイルに対応する台帳の項目を自動で消すこと（残しておき、判定では使わない）
* git のマージで台帳が衝突したときの自動解決
* コンパニオン（shikiban）の UI

## 3. 詳細仕様

### 3.1 台帳の形式

* パス: `prompts/phases/completed.json`。フェーズは今と同じく `prompts/phases/*.md` だけで拾うので、台帳はフェーズとして扱われない。
* UTF-8（BOM なし）・LF・2 スペースの字下げ・末尾に改行。項目はフェーズの名前の昇順で並べる（差分を小さくするため）。

```json
{
  "version": 1,
  "phases": {
    "01_runner_core": { "status": "completed", "at": "2026-11-29T10:00:00Z", "source": "manual" },
    "09_completed_phases_from_history": { "status": "completed", "at": "2026-11-28T19:12:00Z", "source": "run", "run_id": "20261128T184927Z-b0d10cdc2607e79a" }
  }
}
```

* `status`: `completed` か `pending`。`pending` は `unmark` で未完了に戻したことを表す。
* `at`: 書いた時刻（UTC・RFC 3339・秒まで）。
* `source`: `run`（ランで完了した）/ `manual`（`mark` / `unmark`）/ `history`（§3.5 の取り込み）。
* `run_id`: `source` が `run` のときだけ書く。
* 名前は `prompts/phases/` のファイル名（拡張子なし）。大文字小文字だけが違う名前を 2 つ持てない（今のフェーズの衝突検査と同じ）。
* 読むときの検査: `version` が `1` でない・JSON として読めない・`status` / `at` / `source` の値が不正・名前の重複（大文字小文字を区別しない）は、壊れているとして扱う。
  * `status` はエラーにしない。台帳を飛ばし、ランの記録だけで判定する。
  * `run` と `phase` はエラー（終了コード `1`）にする。壊れたまま上書きしないため。

### 3.2 完了済みかどうかの判定（006 §3.1 を広げる）

* フェーズごとに、次の 2 つのうち新しい方で決める。
  * 台帳の項目（時刻は `at`）
  * 006 §3.1 でそのフェーズを含む最も新しいラン（時刻はそのランの `started_at`）
* どちらか片方しかなければ、それで決める。どちらもなければ未完了。
* 新しい方が台帳なら `status` で決める。ランなら 006 と同じく、そのランでの `status` が `completed` かどうかで決める。
* 時刻が同じなら台帳を使う。
* この規則で、次の 3 つがすべて満たされる。
  * clone し直してランの記録がなくても、台帳で完了済みと分かる。
  * 完了したあとに `--phase` でやり直して失敗すると、新しいランの失敗で未完了に戻る。
  * `unmark` すると、古いランで完了していても未完了になる。
* `run --skip-completed` で写すのは、ランの記録で完了済みになったもの（006 と同じ項目）。台帳だけで完了済みになったフェーズは、`status` を `completed` にして、コミットとログのパスは空のまま写す。

### 3.3 ランのときの台帳の更新

* フェーズが完了したら（`status` が `completed` になったら）、台帳にそのフェーズを `completed`・`source: run`・`run_id` で書く。
* 台帳への書き込みは、そのフェーズの最後のコミットに含める。
  * 最後のコミットは、レビューの修正のコミットになる。`--no-review` なら実装のコミット。
  * 台帳が変わるので、レビューの修正がなくても、そのコミットは作られる。
* `--no-commit` のときは台帳を書くだけで、コミットはしない。
* `--skip-completed` で写したフェーズと、`--resume` で前から完了しているフェーズは書き直さない。
* `--dry-run` では書かない。
* `prompts/phases/completed.json` は自動コミットの対象に入る（`runtimePaths` に足さない）。
* 書き込みは一時ファイルから置き換える。

### 3.4 `reifu phase`

```
reifu phase list [dir] [--json]
reifu phase mark <name>... [--dir <dir>] [--no-commit] [--dry-run] [--json]
reifu phase unmark <name>... [--dir <dir>] [--no-commit] [--dry-run] [--json]
```

* **`list`**: 今のフェーズを昇順に並べ、§3.2 の判定結果を出す。
  * 出す項目は、名前・`completed` か `pending`・決め手（`ledger` / `run` / `none`）・その時刻・決め手が `run` なら `run_id`。
  * `--json` では次の形の単一 JSON 値を出す。

    ```json
    { "root": "...", "phases": [{ "name": "...", "status": "completed", "decided_by": "ledger", "at": "...", "run_id": "..." }] }
    ```

  * 台帳にあるのに今のファイルがない名前は、`orphans` の配列に出す。
* **`mark` / `unmark`**: 指定したフェーズを、台帳に `completed` / `pending`・`source: manual`・今の時刻で書く。
  * 名前は今のフェーズの名前と大文字小文字を区別せずに照らし合わせ、台帳にはファイル名のとおりに書く。
  * 今のフェーズにない名前が 1 つでもあれば、何も書かずにエラー（終了コード `1`）にする。メッセージには近い名前の候補を出す。
  * 同じ名前を 2 回指定してもかまわない（1 回として扱う）。
  * 書いたあと、既定では台帳のファイルだけをコミットする。メッセージは固定で、`chore(phase): mark completed <name>[, <name>...]` / `chore(phase): mark pending <name>[, <name>...]`。ランのコミット（`feat(phase): complete <name>`・`fix(review): address review for <name>`）と同じく「種類(対象): 動詞 … 名前」の形にそろえる。名前は台帳に書く表記で、昇順に並べる。
    * コミットは `git commit -- prompts/phases/completed.json` で、ほかのステージ済み・未ステージの変更は含めない。作業ツリーがきれいでなくてもよい。
    * git リポジトリでなければ書くだけにし、標準エラーに「コミットしなかった」と出す。
  * `--no-commit` なら書くだけにする。`--dry-run` なら何も書かず、書く予定の内容を出す。
  * `--json` では次の形の単一 JSON 値を出す。

    ```json
    { "root": "...", "changed": ["..."], "unchanged": ["..."], "commit": "<短い SHA か空>", "dry_run": false }
    ```

  * 台帳ですでに同じ `status` のものは `unchanged` に入れて書き直さない。全部が `unchanged` ならコミットしない。
* ランの実行中（`.reifu.lock` がある）は、`mark` / `unmark` をエラー（終了コード `1`）にする。`list` は動く。
* `[dir]` / `--dir` の扱い（既定はカレントディレクトリ、ホームディレクトリ直下の拒否）は `run` と同じ。

### 3.5 台帳がないプロジェクト

* 台帳のファイルがないときの判定は、006 と同じになる（ランの記録だけで判定する）。
* 初めて台帳を書くとき（`run` のフェーズ完了、`mark` / `unmark`）は、先に 006 §3.1 の規則でランの記録から完了済みのフェーズを取り込む。取り込む項目は `completed`・`source: history`・`at` はそのランの `started_at`・`run_id` 付き。
* 取り込んだ項目も、その書き込みと同じコミットに入る。
* これにより、今ランの記録を持っているプロジェクトは、次に台帳を書いた時点で、それまでの完了が git に残る。

## 4. 受け入れ基準

- [x] 台帳の形式: 書き出しが §3.1 のとおり（名前の昇順・LF・末尾の改行・2 スペース）。読み込みの検査で、壊れた台帳が `status` では飛ばされ、`run` と `phase` ではエラーになる
- [x] 判定: ランの記録なし・台帳で完了なら完了済み（clone し直した場合）
- [x] 判定: 台帳で完了・あとの `--phase` のランで失敗なら未完了
- [x] 判定: 古いランで完了・あとで `unmark` なら未完了
- [x] 判定: 時刻が同じなら台帳を使う。どちらもなければ未完了
- [x] ラン: フェーズが完了すると、台帳の更新がそのフェーズの最後のコミット（レビューの修正、`--no-review` なら実装）に入る。レビューの修正がなくてもコミットが作られる
- [x] ラン: `--no-commit` では台帳が書かれるがコミットされない。`--dry-run` では書かれない。写したフェーズと再開前から完了のフェーズは書き直されない
- [x] `run --skip-completed`: 台帳だけで完了済みのフェーズは実行されず、`completed` として写る
- [x] `phase list`: 決め手（`ledger` / `run` / `none`）と `orphans` が正しい。`--json` の形
- [x] `phase mark` / `unmark`: 台帳のファイルだけがコミットされ、ほかの変更は含まれない。コミットのメッセージが §3.4 の固定の形になる。知らない名前で何も書かずに終了コード `1`。`unchanged` だけならコミットしない。`--no-commit`・`--dry-run`・`--json`。git リポジトリでないときは書くだけ。ランの実行中はエラー
- [x] 台帳がないとき: 初めて書くときにランの記録から `source: history` で取り込まれ、同じコミットに入る
- [x] 006 の受け入れ基準のテストと、既存のテスト（`--resume`・新しいラン・`--from`・`--phase`・`--skip-completed`）がそのまま通る
- [x] 設計書・`README.md`・`HOWTO.md`・`reifu help` に、台帳と `reifu phase` が書かれている。HOWTO に、間違えて `mark` したときの直し方（`unmark`）と、clone し直したときの動き
