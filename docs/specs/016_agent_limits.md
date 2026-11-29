# 016_agent_limits — エージェントの利用の上限を見分けて、復帰するまで使わせない

## 1. 背景・目的

2026-11-29 に、Codex が利用の上限で止まった（`ERROR: You’ve hit your usage limit. … try again at 11:30 PM.`）。今の reifu は、これを `implement with "codex" …: exit status 1` としか残さないので、ほかの失敗と見分けられない。shikiban でも CLI でも、復帰する前のエージェントをもう一度選んで、同じところで止まってしまう。

これまでのランのログには、次の 3 つの書き方があった。

| エージェント | ログの行（例） | 復帰する時刻の書き方 |
|---|---|---|
| `codex` | `ERROR: You’ve hit your usage limit. Upgrade to Pro (…) or try again at 11:30 PM.` | 時刻だけ（日付なし・この PC の時間帯） |
| `claude` | `You've hit your 5-hour limit · resets 4:50am (Asia/Tokyo)` | 時刻と時間帯 |
| `agy` | `error: Individual quota reached. … Resets in 2h1m10s.`（続けて `AGY_ERROR: {"short_error":"RESOURCE_EXHAUSTED (code 429): …"}`） | 残り時間（`110h58m53s` のように 1 日を超えることもある） |

本仕様では、reifu が組み込みのエージェントの失敗をログから見分け、復帰する時刻を残して、それまでそのエージェントでランを始めないようにする。上限はプロジェクトではなくアカウントのものなので、PC の利用者ごとに 1 つのファイルに残す。

## 2. スコープ

### In-Scope
* 組み込みのエージェント（`claude`・`codex`・`gemini`・`agy`）の失敗のログから、上限と復帰する時刻を見分ける
* ランの記録（`run.json`・イベント）に上限で止まったことを残す
* 利用者ごとの上限の記録と、`reifu limits` / `reifu limits clear <agent>`
* `status --json` の `agent_limits`
* 上限中のエージェントで `reifu run` を始めない
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* 上限のときに、ほかのエージェントへ自動で切り替えること・復帰まで待って自動で続けること
* エージェントの残りの利用量を問い合わせること（各サービスの API は使わない）
* カスタムのエージェント（`runner.agents`）の上限

## 3. 詳細仕様

### 3.1 見分け方

* 組み込みのエージェントの実装・レビューの手順が失敗したとき（終了コードが 0 以外）に、その手順のログを調べる。ログは試すたびに `[<時刻>] <プロンプト> (<agent>)` の見出しから書き足されるので、最後の見出しより後だけを見る。そのうち最後の 64 KiB だけを読む。
* 次の行があれば上限とみなす（大文字・小文字は区別しない。`’` と `'` は同じに扱う）。

| エージェント | 上限とみなす行 | 復帰する時刻 |
|---|---|---|
| `codex` | `You've hit your usage limit` | `try again at <時刻>` |
| `claude` | `You've hit your <種類> limit` | `resets <時刻>`、続けて `(<IANA の時間帯>)` があればその時間帯 |
| `agy`・`gemini` | `quota reached` または `RESOURCE_EXHAUSTED` | `Resets in <h>h<m>m<s>s`（どれかが欠けてもよい） |

* `<時刻>` は `11:30 PM`・`4:50am`・`23:30` の形を読む。日付がない時刻は、手順が失敗した時刻より後で最初に来るその時刻とする（時間帯がなければこの PC の時間帯）。日付付きの形（週の上限）は §5 で確かめた形だけを読む。
* `Resets in` は、手順が失敗した時刻に足す。
* 上限とみなす行が複数あるときは、復帰する時刻が読める行のうち最後のものを使う（`agy` は最後に時刻のない `AGY_ERROR:` の行を出すため）。読める行がなければ最後の行を使う。
* 上限の行はあるが時刻が読めないときは、復帰する時刻が分からない上限とする。
* 見分けたら、手順のエラーを `<agent> hit its usage limit; try again after <RFC 3339 の時刻>`（分からなければ `… usage limit; the reset time is unknown`）にする。フェーズの状態・終了コード・再開の手順は今のまま（`failed`、Exit 1、同じ手順から再開）。

### 3.2 ランの記録

* `run.json` のフェーズに `failure_kind: "usage_limit"`、`limit_agent`、`limit_until`（RFC 3339。分からなければ省く）、`limit_message`（見つけた行。500 文字まで）を足す。
* `phase_failed` のイベントにも同じ 4 つを足す。`summary.md` の Status は `failed (usage limit until <時刻>)` にする。

### 3.3 利用者ごとの記録

* `os.UserCacheDir()/reifu/agent-limits.json`（Windows では `%LOCALAPPDATA%\reifu\agent-limits.json`。更新の確認と同じフォルダー）に、エージェントごとに最新の 1 件を残す。

```json
{
  "version": 1,
  "agents": {
    "codex": {
      "detected_at": "2026-11-29T13:11:25Z",
      "until": "2026-11-29T14:30:00Z",
      "message": "ERROR: You’ve hit your usage limit. … try again at 11:30 PM.",
      "project": "D:/work/todos",
      "run_id": "20261129T130536Z-a8c7577ff4b646a7"
    }
  }
}
```

* 書き込みはロックしてから一時ファイルを置き換える。読めない・壊れているときは、上限がないものとして扱い、警告を出す（ランは止めない）。
* `until` を過ぎた記録は上限中として扱わない（読むときに捨て、次に書くときに消す）。`until` がない記録は、そのエージェントの手順が成功するか、`reifu limits clear` するまで残す。
* そのエージェントの実装・レビューの手順が成功したら、その記録を消す。

### 3.4 コマンドと `status`

* `reifu limits [--json]`: 上限中のエージェントを出す。人向けの出力は `codex: usage limit until 2026-11-29 23:30 (+09:00), 2h14m left` か `codex: usage limit (reset time unknown)`。なければ `no agent is at its usage limit`。
* `reifu limits clear <agent> [--json]`: その記録を消す。課金して上限がリセットされたとき・復帰する時刻を読み違えたときに、利用者が使う。記録がなくても Exit 0。消したことを `cleared: true/false` で返す。
* `reifu status --json` に `agent_limits` を足す（上限中のエージェントだけ。`{"codex":{"detected_at":…,"until":…,"message":…}}`。なければ省く）。人向けの `status` にも 1 行ずつ出す。上限は `HasIssues` に入れない（設定の問題ではないため）。
* 全プリセットの `deny_commands` に `reifu limits clear*` を足す（エージェントに解除させない）。

### 3.5 `reifu run` を始めない

* 始めるとき（再開を含む）に、組み込みの実装担当と、レビューするならレビュー担当が上限中なら、何も始めずに Exit 1 で止める。メッセージ: `codex is at its usage limit until 2026-11-29 23:30 (+09:00); choose another agent or run "reifu limits clear codex"`。`--stream-json` のときは、今の `run_failed` イベントに `failure_kind: "usage_limit"`・`limit_agent`・`limit_until` を入れる（新しいイベントの型は作らない。§5 の結果）。
* `--dry-run` は止めずに警告だけを出す。

## 4. 受け入れ基準

- [x] §1 の 3 つのログの行から、上限と復帰する時刻を正しく読める（時刻だけ・時間帯付き・残り時間・日付をまたぐ場合・時刻が読めない場合）。
- [x] 同じログでも、最後の見出しより前にある上限の行は見ない。成功した手順のログは調べない。
- [x] 上限で止まったフェーズの `run.json`・イベント・`summary.md` に §3.2 の値が入る。
- [x] `reifu limits clear <agent>` で、復帰する時刻の前でもすぐに使えるようになる（課金でリセットしたとき）。
- [x] `agent-limits.json` に記録され、`until` を過ぎると上限中でなくなる。成功した手順・`reifu limits clear` で消える。壊れたファイルでランが止まらない。
- [x] `reifu limits`・`status --json` の `agent_limits` が §3.4 のとおりに出る。
- [x] 上限中の実装担当・レビュー担当で `reifu run` が始まらない。`--no-review` のときはレビュー担当を見ない。カスタムのエージェントは見ない。
- [x] 全プリセットの `deny_commands` に `reifu limits clear*` が入る。
- [x] `README.md`・`HOWTO.md`・`docs/design/02`・`03` が更新されている。

## 5. 実装の前に確かめること（結果を `docs/design/03` の ADR に書く）

* 週の上限のときの Codex と Claude Code のメッセージ（日付が付く形）。手元のログやリリースノートで確かめられた形だけを読む。確かめられなければ、時刻が読めない上限として扱う。
* Antigravity が上限のときに 0 以外で終わるか（0 で終わるなら、どう失敗と見分けるか）。
* Gemini CLI のメッセージ（この PC では動かないので、確かめられなければ `agy` と同じ見分け方にする）。
* `run_refused` に当たる既存のイベントの型があるか。

### §5 の結果（2026-11-30）

* 週の上限のときの Codex と Claude Code のメッセージは、手元のログになく確かめられなかった。日付の付いた形は読まず、時刻の分からない上限として扱う（`reifu limits clear` で解除する）。
* Antigravity が上限のときの終了コードは確かめられなかった。失敗と判定された手順（終了コードが 0 以外、または `agy` の出力の解析で失敗）だけを調べる。
* Gemini CLI はこの PC では動かず確かめられなかった。`agy` と同じ見分け方にした。
* 始めないときのための新しいイベントの型は作らず、`run_failed` を使う。
