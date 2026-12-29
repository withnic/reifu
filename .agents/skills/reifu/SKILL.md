---
name: reifu
description: reifu CLI の使い方（機能の設計 reifu feature、フェーズの実装 reifu run、再開・上限・タイムアウトからの復帰、設定の同期 reifu sync、フェーズ台帳 reifu phase、ログ reifu logs）。reifu のコマンドを実行・選択するとき、reifu run / feature が失敗・停止したとき、.reifu.jsonc やエージェントの設定・指示ファイルを変えるときに使う。
---

# reifu の使い方（エージェント向け）

人間向けの詳しい説明は `HOWTO.md`。ここには「やりたいこと → 打つコマンド」と、間違えやすい点だけを書く。各コマンドの全フラグは `reifu <command> --help` で確かめる。

## 早見表

| やりたいこと | コマンド |
| :---- | :---- |
| 機能を設計してフェーズを作る | `reifu feature --agent <agent> --file <要件.md>`（要件は位置引数でも可） |
| 作ったフェーズ（未完了のものだけ）を実装する（既定はレビューなし） | `reifu run --agent <agent>`（レビューするには `--review` または `.reifu.jsonc` の `runner.review: true`。既定は最終結果のみ、逐次進捗は `--verbose`） |
| 完了済みのフェーズをやり直す | `reifu run --agent <agent> --phase <name> --force`（レビューもするなら `--review --reviewer <agent>`） |
| 止まったランを続ける | `reifu run --resume`（下の「止まったとき」を見る） |
| 実行計画だけ見る（エージェントを動かさない） | `--dry-run` を付ける |
| 実装前に仕様だけレビューする | `reifu spec review --agent <agent> --reviewer <agent>` |
| フェーズの完了状態を見る | `reifu phase list` |
| ランの進捗・ログ・レビュー結果を見る | `reifu logs` / `reifu logs --run <id> --phase <name>` / `--review` |
| 実行中の reifu を見る・止める | `reifu ps` / `reifu cancel <id>` |
| レビューの学びを見る・抽出する | `reifu lessons [show\|extract]`（単数形エイリアス `reifu lesson` も可） |
| Git ワークツリーを作成・一覧・削除・開く・親同期する（bare 親の `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` 管理含む） | `reifu worktree <add\|list\|remove\|open\|sync-root>`（`--trust` / `--approve-gate`・`worktree.post_create` 複数コマンド対応） |
| 設定（`.reifu.jsonc`）を各エージェントへ反映する | `reifu sync`（事前確認は `reifu sync --dry-run`） |
| 状態とドリフトを確かめる | `reifu status`（機械向けは `--json`） |
| 検証（フォーマット・vet・テスト・機密スキャン） | `reifu hook verify` |

`<agent>` は `claude` / `codex` / `gemini` / `agy`。`.reifu.jsonc` に `runner.agent` がなければ `--agent` は必須。

## 間違えやすい点

* **`reifu run` は既定でレビューなし（`no-review`）**。フェーズごとのレビューを実行するときは `--review` を付けるか `.reifu.jsonc` に `"runner": { "review": true }` を設定する（`--no-review` で一時無効化可。`--resume` とは `--review` / `--no-review` ともに併用不可）。
* **`reifu run` の前後フック（`runner.hooks`）**: `before_run` / `before_phase` / `after_phase` / `after_run` を `.reifu.jsonc` で設定でき（単一コマンド `["cmd", "arg"]` と複数コマンド `[["cmd1"], ["cmd2"]]` の両方に対応）、`after_run` 未指定時は既定で `reifu lessons extract` を実行する（`"after_run": []` または `--no-hooks` で無効化、`on_failure`: `"stop"` 既定 / `"warn"`）。
* **`worktree.post_create` / `worktree.approve_gate`**: `worktree.post_create` は単一・複数コマンドの両方を受け付け、`--trust` / `--approve-gate`（または設定の `worktree.trust` / `worktree.approve_gate`）で新規ワークツリーの信頼登録・ゲート承認を自動化できる。
* **`reifu run` は既定で完了済みフェーズをスキップする**。新しく足したフェーズだけを回すときは素の `reifu run` でよい（`--phase` を並べて順に回さない）。完了済みフェーズを本当に再実行したいときだけ `--force` を付ける。
* **`--force` と `--resume` は併用できない**。止まったランは `--resume`、完了済みフェーズのやり直しは `--force`。
* **生成されたファイルを直接書き換えない**。正本を直して `reifu sync` する。
  * `.claude/settings.json`・`.codex/config.toml`・`.gemini/settings.json` → 正本は `.reifu.jsonc`
  * `.agents/rules/reifu-agent.md` → 正本は `docs/agents/agy.md`
  * `.claude/skills/<name>` → 正本は `.agents/skills/<name>/`
* **行動規範の置き場所**: 全エージェント共通は `CORE.md`。`CLAUDE.md`・`AGENTS.md`（Codex）・`GEMINI.md`・`docs/agents/agy.md` はエージェントごとの追加だけを書く。
* **`reifu run` の担当として呼ばれているとき**（実装・レビューのステップの中）は、`reifu run` / `reifu feature` / `reifu phase mark` を呼ばない。ランは reifu が進める。
* **`reifu run` / `reifu spec review` / `reifu feature` をバックグラウンド実行している間**は、子エージェントが作業ツリーのファイルを編集・コミットするため、完了するまで親側では読み取り・相談のみに留め、ファイルを編集しない。

## 止まったとき

終了コードと最後のメッセージで判断する。メッセージに次の手順が書かれていれば従う。

| 症状（メッセージ） | 対処 |
| :---- | :---- |
| `step timed out after 30m0s` | `reifu run --resume --timeout 60m`（実装が途中まで進んでいれば変更は作業ツリーに残っている） |
| `Git worktree has uncommitted changes ... use --resume --allow-dirty` | 差分がそのランの作業なら `reifu run --resume --allow-dirty` |
| `<agent> hit its usage limit` / `<agent> is at its usage limit` | 復帰を待つか別のエージェントを選ぶ。復帰済みなのに止まるときは `reifu limits clear <agent>` |
| `missing design agent; specify --agent or set runner.agent` | `--agent <agent>` を付ける |
| `review_failed`（レビューの差し戻しが上限に達した） | `reifu logs --review` で指摘を読み、直してから `reifu run --resume --allow-dirty` |
| `implement_incomplete` | 実装ログ（`reifu logs --phase <name>`）を読み、原因を解消して `reifu run --resume` |
| `gate_failed` | ゲートの出力を見て直し、`reifu run --resume` |
| `BLOCKED_REPORT.md` がある | 中身を読み、原因を解消してファイルを取り除いてから `reifu run --resume` |

終了コード: `0` 成功 / `1` 引数・設定・I/O のエラー / `2` 安全停止（ドリフト、`hook verify` 失敗、`run` の停止など） / `3` `link --check` のリンク不整合。

## `reifu feature` を非対話で使う

`--json` を付けると結果が JSON 1 つで返る。`status` を見る。

* `completed`: 仕様書・フェーズがコミット済み（`commit` にハッシュ）。続けて `reifu run`。
* `waiting_input`: 設計担当から質問がある（`pending_questions`）。人に確かめてから `reifu feature --resume --reply "<回答>"`（長ければ `--reply-file`）。
* `failed` / `blocked`: `error` を読む。

`--single-turn` を付けると、設計担当が質問した時点で止まる。

## `reifu run` の出力と詳細ログの開き方

* **既定出力（端末・パイプ共通）**: `reifu run` / `reifu run --resume` は子プロセス出力・起動コマンド・進捗・終了フック出力を転送せず、終了時にラン ID・結果・保存先（停止時は該当フェーズ・ステップと参照先）だけを標準出力に出し、標準エラーには警告と短いエラー理由だけを出す。シェル呼び出し時のリダイレクトは不要。
* **詳細表示**: 従来の逐次進捗と子プロセス出力を標準エラーで見たいときは `--verbose` を付ける（`--verbose --json` は標準出力の JSON を保ちつつ標準エラーに詳細を出す。`--verbose --stream-json` は併用不可）。
* **停止後に該当ログを開く**:
  * 実装・修正・ゲートの出力: `reifu logs --run <id> --phase <name>`（または出力の `Details:` のパス）
  * レビュー本文: `reifu logs --run <id> --phase <name> --review`
  * 終了フック（`--on-finish`）の出力: `<run_dir>/on_finish.log`
  * 保存済みのラン状態（詳細エラーを含む）: `reifu logs --run <id> --json` または `<run_dir>/run.json`

## `--json` の扱い

`--json` のときは標準出力に JSON だけが出る。`reifu run --json` の標準エラーは通常実行と同じく警告と短いエラー理由だけに絞られ（詳細が要るときは `--verbose --json`）、失敗理由の表示用コピーでは子プロセス出力を除いた短い理由になる（ディスク上の `run.json` には詳細が残る）。他のコマンドや `--verbose` では進捗・警告が標準エラーに出るので、標準出力と標準エラーを分けて受け取る。
