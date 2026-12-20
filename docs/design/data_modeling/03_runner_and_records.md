# 02_data_modeling (3/4): `reifu run` 起動定義・ラン記録・イベント・終了コマンド

## **4.4 `reifu run` エージェント起動定義・`{prompt}` 引数展開・`agy` セッション設定（`--settings`）**

### 既定エージェントコマンド一覧

| エージェント名 | 既定 `argv` | プロンプト引き渡し | 備考 |
| :---- | :---- | :---- | :---- |
| `claude` | `claude -p --output-format stream-json --verbose [--permission-mode acceptEdits] --tools <列挙> [--strict-mcp-config] [--mcp-config .mcp.json] --allowedTools <承認する列挙> Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**) [Bash(...) ...]`（`acceptEdits` は書き込み可能なときだけ） | `stdin` | `.claude/settings.json` を参照。`stream-json` の文・ツールの結果・`permission_denied`・`result` を読み、確認が要った拒否は下記のゲート条件で扱う（deny のルールに当たったもの（`has been denied`）は記録だけ）。差し替えたコマンドでも `--output-format stream-json` があれば読む |
| `codex` | `codex exec -s <sandbox.mode> -c sandbox_workspace_write.network_access=<true/false> -c approval_policy="<sandbox.approval_policy>" [--disable <feature>]... [-c mcp_servers.<name>.enabled=false]... [<キャッシュの引数>] -`（dry-run では調査せず、追加引数を省く） | `stdin` | 値は `.reifu.jsonc` の `sandbox` から取得。カスタム定義は指定引数をそのまま使用。キャッシュの引数（仕様 042。`workflow.cache_dirs` で使えるパスがあるときだけ）: `-s workspace-write` なら `-c sandbox_workspace_write.writable_roots=["<dir>",...]`。`-s read-only`（読み取り専用のレビュー・最終レビュー・`sandbox.mode=read-only`）なら、Windows でだけ `-s read-only` を `-c sandbox_mode="read-only"` に置き換え、`-c default_permissions="reifu_read_only"` と `-c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","<dir>"="write",...}` を足す（`-s` は権限プロファイルより優先されるため外す。ほかの OS では確かめていないので足さない）。`danger-full-access` では足さない。パスは TOML の基本文字列（`\`・`"` をエスケープ） |
| `gemini` | `["gemini", "-p", ""]` | `stdin` | `.gemini/settings.json` を参照 |
| `agy`（別名: `antigravity`） | `["agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"]` | 引数（`{prompt}` 展開、`stdin` なし） | `.reifu.jsonc` の `permissions` が非空の場合、ラン開始時に `--settings .reifu/runs/<run-id>/agy-settings.json` を自動付与。`stream-json` のツール呼び出しと `result` を解析し、失敗判定とコマンド履歴記録を行う |

Claude・agy の確認待ちによる権限エラーだけなら、そのフェーズの承認済みのゲート（`workflow.gate_steps` と、そのフェーズの大きさに対応する `workflow.gate_test_sizes`）が空でなく、実装・修正が `REIFU_IMPLEMENT: complete` または `--fix` のレビューが `REIFU_REVIEW: pass` を報告した場合に警告してゲートへ進む。ゲートが空、未完了、判定行なしの場合は失敗する。agy の `status != "SUCCESS"` は拒否に優先して失敗する。spec review で決まった読み取りコマンドを代行する救済は Claude だけに適用する。

拒否の案内は、コマンド（Claude の `Bash`・agy のシェルのコマンド）には `permissions.allow_commands` を、ツールには `allow_commands` を案内しない。Claude のツールは、内蔵の起動では `runner.tools.claude.implement`（レビューのステップでは `review`）に足す案内、`runner.agents.claude` のカスタム定義で起動したときは `runner.tools` ではなく指定した起動引数と Claude Code の権限設定を確認する案内にする。範囲つきのツール（`Read`・`Edit`・`Write`・`NotebookEdit`）の拒否は範囲の外の操作なので一覧への追加を案内せず、MCP のツール（`mcp__`）は Claude Code の設定での承認を案内する。agy のツールには案内を付けない。

### `{prompt}` プレースホルダと長文プロンプト退避

* `argv[1:]` のいずれかの要素に `{prompt}` が含まれる場合、UTF-8 BOM を除去し改行を LF へ正規化したプロンプト本文をシェル非経由（`exec.CommandContext`）で該当要素へ展開し、`cmd.Stdin` には渡さない（`nil`）。
* Windows 互換エスケープ後のコマンドライン長が **24,000 UTF-16 コード単位**を超える場合、本文を `.reifu/runs/<run-id>/<phase>_<step>_prompt.md` へ UTF-8 / LF でアトミック書き出しし、`Read the full instructions from <path> and follow them completely.` を `{prompt}` へ展開する。退避後なお 32,767 UTF-16 コード単位を超える場合はエラー終了する。

### Antigravity CLI（`agy`）用セッション設定コンパイル（`internal/compiler.CompileAgySettings`）

`reifu run` で内蔵 `agy`（`IsCustom == false`）を使用する場合、`.reifu.jsonc` の `permissions` から `.reifu/runs/<run-id>/agy-settings.json` を生成して `--settings` へ渡す（`allow`・`deny` がともに空なら省略）。グローバル設定（`~/.gemini/antigravity-cli/settings.json`）は一切変更しない。

* **`permissions.allow_commands` → `permissions.allow`** / **`permissions.deny_commands` → `permissions.deny`**:
  * `*` 単独 → `"command(*)"`
  * ワイルドカード（`*` / `?`）なし（例: `go version`）→ `"command(<cmd>)"`。`deny_commands` に限っては Windows の完全一致仕様でサブコマンド／引数付き実行がすり抜けないよう `"command(regex:<quoted> .*)"` も併記する。
  * 末尾 `" *"`（例: `go test *`、`git push *`、`rm -rf *`）→ `"command(<prefix>)"`（プレフィックスにワイルドカードがある場合は `regex:` 形式）と `"command(regex:<glob→regex>)"` の両方を出力し、POSIX 語プレフィックス一致と Windows 行全体 `regex:` 一致の双方で動作させる。
  * その他の `*` / `?` を含むパターン（例: `git reset --hard*`、`reifu status*`）→ `"command(regex:<glob→regex>)"`（`regexp.QuoteMeta` 後に `\*` → `.*`、`\?` → `.`）。
* **`permissions.deny_paths` → `permissions.deny`**:
  * `agy` の `read_file(<path>)` はパスプレフィックス一致（かつ `read_file` 拒否が `write_file` 拒否を暗黙に含む）であるため、`*` / `?` を含まないリテラルパス（例: `.env`）を正規化して `"read_file(<path>)"` として出力する（glob パターンはスキップ）。
* 優先順位は `agy` のパーミッションエンジンに従い **`Deny > Ask > Allow`** が保証される。

### フェーズ別コマンド履歴（`.reifu/runs/<run-id>/<phase>_commands.json`）スキーマ

Claude（`stream-json`）と agy（`stream-json` または `json`）の実行時に取得できたコマンド実行・拒否履歴をフェーズ単位で UTF-8 / LF の JSON として保存する。`PhaseRunRecord`（`.reifu.run.json` / `run.json`）には任意フィールド `commands_log`（相対パス）と `denied_commands`（ヘッドレス自動拒否されたコマンドまたはツール名の配列）を記録する。`--resume` で同一ステップを再実行した場合は当該ステップのエントリを最新結果で置き換える。

```json
{
  "version": 1,
  "phase": "01_setup",
  "commands": [
    {
      "step": "implement",
      "agent": "agy",
      "tool": "run_command",
      "command": "go test ./...",
      "status": "allowed"
    },
    {
      "step": "implement",
      "agent": "agy",
      "tool": "run_command",
      "command": "cargo test --all",
      "status": "denied",
      "denied_by": "headless_auto_deny",
      "error": "permission check failed for unsandboxed \"cargo test --all\": user denied permission to run command:"
    }
  ]
}
```

| フィールド | 型 | 説明 |
| :---- | :---- | :---- |
| `version` | int | 固定値 `1` |
| `phase` | string | 対象フェーズ名（拡張子なし） |
| `commands[].step` | string | `"implement"` または `"review"` |
| `commands[].agent` | string | エージェント名（例: `"agy"`） |
| `commands[].tool` | string | ツール名（例: `"run_command"`, `"Bash"`） |
| `commands[].command` | string (任意) | 実行しようとしたコマンド文字列（取得できた場合） |
| `commands[].status` | string | `"allowed"` / `"denied"` / `"error"` |
| `commands[].denied_by` | string (任意) | `"headless_auto_deny"`（許可不足による自動拒否）または `"deny_rule"`（`deny_commands` 等の明示拒否ルール一致） |
| `commands[].error` | string (任意) | 拒否・エラー時の先頭行メッセージ |
| `commands[].is_custom` | bool (任意) | Claude を `runner.agents.claude` のカスタム定義で起動したとき `true`。拒否されたツールの案内（`runner.tools.claude.*` か起動引数の確認か）の選択に使い、`reifu logs` で過去の拒否を表示するときも同じ案内にする |

`reifu logs` と `summary.md` の拒否一覧は、`denied_commands` が空でないフェーズだけ詳細ログを読む（`denied_commands` は詳細ログから作るため、空なら表示するものがない）。拒否があるフェーズで詳細ログの参照先が欠落・破損・読み取り失敗、または拒否項目が詳細ログにない場合は診断してエラーにする。参照がなくファイルもない旧履歴だけ `denied_commands` のラベルで表示する。

### フェーズ完了台帳（`prompts/phases/completed.json`）スキーマ

`prompts/phases/completed.json` は完了したフェーズを Git リポジトリに保存するための軽量台帳である。ランの実行ログ（`.reifu.run.json`・`.reifu/runs/`）は Git 管理外のため、`git clone` 後や別 PC で開いた環境でも完了済みフェーズを判定できるようにする。フェーズ探索は `prompts/phases/*.md` のみを対象とするため、本ファイルはフェーズとしては扱われない。

* **フォーマット**: UTF-8（BOM なし）・LF・2 スペースインデント・末尾改行。`phases` のキーはフェーズ名（拡張子なし）の昇順で書き出す。コミット SHA やログパスは含めない。

```json
{
  "version": 1,
  "phases": {
    "01_runner_core": {
      "status": "completed",
      "at": "2026-11-29T10:00:00Z",
      "source": "manual"
    },
    "09_completed_phases_from_history": {
      "status": "completed",
      "at": "2026-11-28T19:12:00Z",
      "source": "run",
      "run_id": "20261128T184927Z-b0d10cdc2607e79a"
    }
  }
}
```

| フィールド | 型 | 説明 |
| :---- | :---- | :---- |
| `version` | int | 固定値 `1` |
| `phases.<name>.status` | string | `"completed"` または `"pending"`（`unmark` で未完了に戻した状態） |
| `phases.<name>.at` | string | 書いた時刻（UTC・RFC 3339・秒精度） |
| `phases.<name>.source` | string | `"run"`（ラン完了時）/ `"manual"`（`reifu phase mark`・`unmark`）/ `"history"`（初回作成時のラン履歴取り込み） |
| `phases.<name>.run_id` | string (任意) | `source` が `"run"` または `"history"` のときに記録する有効な `run_id`。`"manual"` では省略（指定不可） |

* **読み込み時の検証**: `version != 1`、不正 JSON、`phases` がオブジェクトでない、`status` / `at` / `source` / `run_id` が不正、不正なフェーズ名、または大文字小文字を区別しない名前の重複がある場合は破損とみなす。`reifu status` は破損した台帳をスキップしてラン履歴のみで判定し、`reifu run` と `reifu phase` は破損状態のまま上書きしないよう終了コード `1` でエラー終了する。
* **初回作成時の履歴取り込み**: 台帳ファイルが未存在の状態で初めて書き込むとき（`reifu run` のフェーズ完了または `reifu phase mark` / `unmark`）は、まずラン履歴（`.reifu.run.json` と `.reifu/runs/<run_id>/run.json`）から完了済みフェーズを `status: "completed"`・`source: "history"`・`at: <そのランの started_at>`・`run_id` 付きで取り込み、今回の変更と同じコミットに含める。
* **ラン時の自動更新**: フェーズ完了時に `status: "completed"`・`source: "run"`・`run_id` をアトミック書き込みし、そのフェーズの最後のコミット（レビュー修正コミット、`--no-review` 時は実装コミット）に含める（`prompts/phases/completed.json` は `runtimePaths` に含めない）。`--no-commit` では書き込みのみ、`--dry-run` では書かない。`--skip-completed` で除外したフェーズや `--resume` で既に完了しているフェーズは書き直さない。


## 終了コマンドの標準入力と環境変数

`run --on-finish` / `REIFU_ON_FINISH` の指定は起動時に解決する。ランの状態には保存せず、再開時もその起動時の指定を使う。

標準入力は UTF-8 / LF の単一 JSON オブジェクトで、書き込み後に閉じる。`schema_version: 1`、`event: "run_finished"`、`run_id`、`root`（絶対パス）、`status`（`completed` / `failed` / `blocked`）、`exit_code`（reifu の終了コード）、`started_at`、`finished_at`（UTC RFC3339Nano）、`completed`、`total`、`phases` を含む。失敗時は終端イベントと同じ `error` を含む。中止とタイムアウトは `failed`。件数と `phases` はそのランの記録にあるフェーズが対象。各フェーズは `name` と `status`、値がある場合は `implement_commit` と `review_commit` を含む。ログ・レビュー・プロンプトの本文やログ・レビューのパスは含めない。

コマンドは起動環境を受け継ぎ、`REIFU_RUN_ID`、`REIFU_ROOT`、`REIFU_RUN_STATUS`、`REIFU_EXIT_CODE`、`REIFU_COMPLETED`、`REIFU_TOTAL` を同じ値で受け取る。エージェントの起動環境からは `REIFU_ON_FINISH` を除く。

`go-cli`、`rust-cli`、`ts-web`、`ts-electron`、`python-uv`、`kotlin-android`、`go-library`、`go-wails`、`rust-tauri`、`rust-rune` で `sandbox.network_access` が `false` の場合、`run` は依存ダウンロードに関する注意を stderr に出して続行する。注意は dry-run でも表示する。

## `RunEvent` の NDJSON スキーマ

`run --stream-json` は各行を UTF-8 / LF の JSON オブジェクトとして出力する。常に `schema_version: 1`、`type`、`timestamp`（UTC RFC3339Nano）、`elapsed_ms` を含む。`elapsed_ms` が意味を持つのは `heartbeat`、`step_completed`、`phase_completed`、`phase_failed` で、他のイベントでは `0` になる。以下の追加フィールドは空なら省略する。

| `type` | 主な追加フィールド |
| --- | --- |
| `run_plan` | `plan`, `network_access`（真偽値）, `codex_trust`（Codex を使う場合） |
| `run_started` | `run_id`, `state`, `network_access`（真偽値）, `codex_trust`（Codex を使う場合） |
| `phase_started` | `phase`, `phase_index`（1 始まり）, `phase_total`, `step` |
| `step_started` | フェーズ識別情報, `step`, `agent`, `path`, `warning`（カスタムエージェント） |
| `log` | フェーズ識別情報, `step`, `agent`, `text` |
| `heartbeat` | フェーズ識別情報, `step`, `agent` |
| `commit` | フェーズ識別情報, `step`, `commit` |
| `step_completed` | フェーズ識別情報, `step`, `agent`, `commit`, `path` |
| `phase_completed` | フェーズ識別情報, `status: "completed"` |
| `secret_scan_failed` | フェーズ識別情報、`step`（`implement_commit` / `review_commit`）、`errors`、`warnings`、`rule_counts`（ルール ID → 件数）。検出値・ファイル名は含まない。続く `phase_failed` は `status: "failed"`。 |
| `phase_failed` | フェーズ識別情報, `status: "failed" \| "blocked"`, `error`, `denied_commands`（許可不足で拒否されたコマンドまたはツールがある場合） |
| `run_completed` | `run_id`, `status: "completed"`, `state` |
| `run_failed` | `run_id`, `status: "failed" \| "blocked"`, `error`, `denied_commands`（許可不足で拒否されたコマンドまたはツールがある場合）, `state` |

Codex を使う dry-run は `run_started` に続けて終端の `run_plan` を返す。`codex_trust` は `trusted`、`untrusted`、`unknown` のいずれかで、`run --dry-run --json` の計画にも含まれる。

`run_started` と終端イベントの `state.phases`、フェーズイベントの `phase_index` / `phase_total`、`run --json` とラン終了時の表、`logs` の一覧とラン別の表、`status --json` の `runner.latest_run` は、いずれもそのランの記録にあるフェーズを対象とする。

ランごとの終端イベントは `run_plan`、`run_completed`、`run_failed` のうち 1 行。ランナーが終端を送る前にエラー終了した場合は、CLI が `run_failed` を補う。フォールバックの `status` は `BLOCKED_REPORT.md` による Exit 2 で `blocked`、それ以外で `failed` になる。`--resume` で `implement_commit` / `review_commit` から再開したステップでは `commit` / `step_completed` が出て、`step_started` は省略される。キャンセルとタイムアウトはどちらも `failed` になり、`error` の `context canceled` / `context deadline exceeded` で区別できる。
