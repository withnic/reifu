# 02_data_modeling (2/4): `.reifu.state.json`・コンパイル＆マージ・状態遷移

# **3\. `.reifu.state.json`（状態スナップショット）スキーマ**

ドリフト検知（外部変更の検出）、3-way diff マージ（前回追加分の安全な削除・更新）、および逆取り込み（`--import`）のために保持する内部状態ファイル。

```json
{
  "version": 1,
  "last_synced_at": "2026-11-26T14:00:00Z",
  "master_sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
  "managed_commands": [
    "go build *",
    "go test *",
    "go vet *",
    "gofmt *"
  ],
  "targets": {
    "claude": {
      "path": ".claude/settings.json",
      "exists": true,
      "file_sha256": "8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
      "applied_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ],
      "applied_deny_commands": [],
      "applied_deny_paths": [
        ".env",
        ".env.*"
      ],
      "applied_verify_command": "gofmt -s -w . && go vet ./... 1>&2 && go test ./... 1>&2 || exit 2",
      "observed_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ]
    },
    "codex": {
      "path": ".codex/config.toml",
      "exists": true,
      "file_sha256": "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
      "applied_allow_commands": [],
      "applied_deny_commands": [],
      "applied_deny_paths": [],
      "applied_verify_command": ""
    },
    "gemini": {
      "path": ".gemini/settings.json",
      "exists": true,
      "file_sha256": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a",
      "applied_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ],
      "applied_deny_commands": [],
      "applied_deny_paths": [],
      "applied_verify_command": "gofmt -s -w . && go vet ./... 1>&2 && go test ./... 1>&2 || exit 2"
    }
  }
}
```

# **4\. 各エージェント形式へのコンパイル・マージ仕様**

## **4.1 Claude Code（`.claude/settings.json`）への変換と非破壊マージ**

* **許可コマンド変換ルール**: `permissions.allow_commands` の各要素 `<cmd>` を `"Bash(<cmd>)"` に変換し、`permissions.allow` 配列へ 3-way diff マージする（重複排除）。
* **拒否コマンド変換ルール**: `permissions.deny_commands` の各要素 `<cmd>` を `"Bash(<cmd>)"` に変換し、`permissions.deny` 配列へ 3-way diff マージする。
* **パス拒否変換ルール**: `permissions.deny_paths` の各要素 `<p>` を `"Read(<p>)"`、`"Edit(<p>)"` の 2 エントリに変換し、`permissions.deny` 配列へ 3-way diff マージする（Claude Code では `Edit(...)` が `Edit` / `Write` 等のファイル変更系ツール全般をカバーし、`Write(<path>)` ルールはマッチしないため出力しない。また既存の `permissions.deny` にパス付き `Write(<path>)` が含まれている場合は、`Edit(<path>)` へ自動正規化し、同一の `Edit(<path>)` が既にあれば重複排除する）。
* **フック変換ルール（`hooks.Stop`）**:
  * OS 別解決済み `verify_command`（`--no-hooks` 指定時は空扱い）を以下の構造で設定する:
    ```json
    {
      "hooks": [
        {
          "type": "command",
          "command": "<resolved_verify_command>"
        }
      ]
    }
    ```
  * 既存の `hooks.Stop` 配列に `state.applied_verify_command` と一致するコマンドを持つ霊符管理エントリが存在する場合:
    * 新 `verify_command` が空でない場合はそのコマンドをインプレース更新する。
    * 新 `verify_command` が空の場合はその霊符管理エントリのみ削除する（ユーザー手動追加フックは保持する）。
  * 既存の霊符管理エントリが存在せず、新 `verify_command` が空でない場合は `hooks.Stop` の先頭に追加する。
* **非破壊 3-way diff マージ**: 既存の `.claude/settings.json` を `map[string]any` として読み込み、霊符管理外キーはすべて保持する。`permissions.allow` / `permissions.deny` からは、前回の `state.applied_allow_commands` / `applied_deny_commands` / `applied_deny_paths` に含まれていたが今回の `.reifu.jsonc` から削除されたルールのみをピンポイントで除去する。

## **4.2 Gemini CLI（`.gemini/settings.json`）への変換と非破壊マージ**

※ Antigravity CLI（`agy`）は `.gemini/settings.json` を読み込まないため、`reifu run` 実行時に `.reifu.jsonc` の `permissions` をセッション限定設定（`--settings`）として適用する（4.4 節参照）。

* **コンテキストバインド**: `context.fileName` に `agents.gemini_context_file`（省略時は `"AGENTS.md"`）を設定する。CORE.md 構成では `"GEMINI.md"`（`reifu new` / `reifu init` が書く。プリセットで空なら補う）。省略時の既定は古い構成の互換のために `"AGENTS.md"` のまま変えない。
* **コマンド変換ルール**:
  * `permissions.allow_commands` の各要素 `<cmd>` を `"run_shell_command(<cmd>)"` に変換し、`tools.allowed` 配列へ 3-way diff マージする。
  * `permissions.deny_commands` の各要素 `<cmd>` を `"run_shell_command(<cmd>)"` に変換し、`tools.exclude` 配列へ 3-way diff マージする。
* **`deny_paths` / `sandbox` の扱い**: MVP では Gemini CLI の `settings.json` へ `deny_paths` および `sandbox` は変換しない（既存のユーザー定義キーを破壊せず保持する）。
* **フック変換ルール（`hooks.AfterAgent`）**:
  * Claude Code の `hooks.Stop` と同一の構造・同一の `state.applied_verify_command` ベース非破壊更新／削除ルールで `hooks.AfterAgent` に反映する。

## **4.3 Codex CLI（`.codex/config.toml`）への変換とコメント保持マージ**

* **スカラー設定マッピング**:
  * `approval_policy = "<sandbox.approval_policy>"`（デフォルト `"never"`）
  * `sandbox_mode = "<sandbox.mode>"`
  * `[sandbox_workspace_write]` セクション配下に `network_access = <sandbox.network_access>`（`true` または `false`）
* **TOML パーサー/ライター仕様（ゼロ依存・インジェクション耐性）**:
  * 既存の `.codex/config.toml` を行単位で解析し、管理対象キー（ルート直下の `approval_policy`, `sandbox_mode`、および `[sandbox_workspace_write]` 配下の `network_access`）のみ値を置換・追記し、既存のコメントや他セクション（`[mcp_servers.*]` 等）は完全に保持する。
  * 書き出す値は 2.4 の列挙値バリデーションを通過した値のみを許可し、文字列は必ず二重引用符でクオートして TOML セクション／キー注入を防ぐ。
* **Execpolicy 禁止コマンドルール（`.codex/rules/reifu.rules`）**:
  * `permissions.deny_commands` が非空の場合、Codex CLI が自動読み込みする `.codex/rules/reifu.rules` に `prefix_rule(pattern = [...], decision = "forbidden", justification = "Blocked by reifu deny_commands")` をコンパイル出力する（`deny_commands` が空になった場合は `reifu.rules` を安全削除し、ユーザー独自の `.codex/rules/*.rules` は保持する）。
  * Windows の大文字小文字非区別コマンド（`Remove-Item` / `rd` / `rmdir` / `del` / `erase`）は選択肢リスト（例: `[["rd", "RD"], ["/s", "/S"]]`）へ展開し、`git branch -D` 等は大文字小文字を維持する。
  * `.reifu.state.json` の `targets.codex` に `rules_path` / `rules_file_sha256` を記録し、外部変更をドリフト検知する。


# **5\. 状態遷移とドリフト検知・逆取り込み（`--import`）アルゴリズム**

## **5.1 初期状態（`.reifu.state.json` 未存在時 / `git clone` 直後）の扱い**

* `.reifu.state.json` は `.gitignore` 対象のため、`git clone` 直後は未存在となる。
* `.reifu.state.json` が未存在の場合:
  * `reifu status`（通常実行）は `STATE_MISSING` と再同期推奨の案内を表示し、終了コード `0` を返す。
  * `reifu status --quiet` は未同期状態として終了コード `2` を返す。
* `reifu sync` 実行時に `.reifu.state.json` が未存在の場合、`.reifu.jsonc` の内容を基準として各ターゲット設定へ非破壊マージ（初回ベースライン同期）を実行し、最新の SHA-256 ハッシュと適用済みルールを記録した `.reifu.state.json` を新規生成する。
* **フック適用警告（セキュリティ対策）**: 初回ベースライン同期時、または前回 `state` と比較して `verify_command`・`verify_steps`・`test_sizes` が新規設定・変更される同期時には、設定されるフックコマンド文字列（`reifu hook verify` のときはステップと `test_sizes` の詳細）を警告する。通常は `stderr`、`--json` 時は `warnings` に出力する。`--no-hooks` 指定時はフックの反映を抑止する。

## **5.2 状態判定マトリクス（ファイル単位）**

`reifu sync` および `reifu status` は各ターゲットファイルについて以下の 4 状態（および未存在スキップ時は `SKIPPED`、state 未存在時は `STATE_MISSING`）を判定する。

| 状態コード | 条件 | `reifu sync`（デフォルト）の挙動 | `reifu sync --import` の挙動 |
| :---- | :---- | :---- | :---- |
| `IN_SYNC` | `current_file_sha256 == state.file_sha256` かつ `current_master_sha256 == state.master_sha256` | 何もしない（スキップ） | 何もしない（スキップ） |
| `MASTER_UPDATED` | `current_file_sha256 == state.file_sha256` かつ `current_master_sha256 != state.master_sha256` | マスターの変更をターゲットへコンパイル反映 | マスターの変更をターゲットへ反映 |
| `DRIFTED` | `current_file_sha256 != state.file_sha256` かつ `current_master_sha256 == state.master_sha256` | **エラー終了（Exit Code 2）**。外部変更がある旨と `--import` / `--force` の案内を出力 | ターゲットの `permissions.allow`（Claude）または `tools.allowed`（Gemini）から新規追加コマンドを抽出し、安全検証後に `.reifu.jsonc` の `allow_commands` へ逆追記した上で全ターゲットへ再同期 |
| `CONFLICT` | `current_file_sha256 != state.file_sha256` かつ `current_master_sha256 != state.master_sha256` | **エラー終了（Exit Code 2）**。双方変更競合を警告 | 全ドリフト対象から新規追加コマンドを収集・重複排除して `.reifu.jsonc` へマージ後、マスターを正として全ターゲットへ再同期（`deny_commands` との衝突や危険コマンド検出時は取り込み拒否・警告出力し Exit Code `2`） |

* **外部削除コマンドの扱い**: `--import` は外部追加されたコマンドの逆取り込みのみを行う。コマンドを削除したい場合は正本である `.reifu.jsonc` を直接編集して `reifu sync` する。

## **5.3 逆取り込み（`--import`）のパース規則・安全ガード・コメント保持編集**

* **抽出ルール**:
  * Claude Code の `.claude/settings.json` 内の `permissions.allow` から `"Bash(<pattern>)"` 形式の文字列を抽出し、`<pattern>` を取り出す。
  * Gemini CLI の `.gemini/settings.json` 内の `tools.allowed` から `"run_shell_command(<pattern>)"` 形式の文字列を抽出し、`<pattern>` を取り出す。
  * 複数ターゲットから抽出された `<pattern>` は順序を保って重複排除し、`.reifu.jsonc` の `permissions.allow_commands` に未登録のもののみ候補とする。
* **危険コマンド・矛盾ガード（セキュリティ要件）**:
  * 候補 `<pattern>` が `.reifu.jsonc` の `permissions.deny_commands` と一致する場合、または以下に該当する過度に広範・危険なパターンの場合は、`--force` が明示されない限り自動取り込みを拒否し `stderr` に警告を出力する（終了コード `2`）:
    * ワイルドカード単独（`*`）または空文字
    * 任意シェル起動（`sh *`, `bash *`, `zsh *`, `pwsh *`, `powershell *`, `cmd *` および引数なし一致）
    * 高リスク操作（`rm -rf *`, `git push *`, `git reset --hard*`, `curl *`, `wget *`）
    * 改行・制御文字を含むパターン
* **コメント保持テキスト挿入仕様（`internal/jsonc` が提供）**:
  * 構造体全体を再シリアライズしてコメントを消失させるのではなく、字句解析により `"allow_commands"` 配列の閉じ括弧 `]` の直前位置を特定してテキスト挿入し、既存の `//` および `/* */` コメントを完全に保持する。
  * 挿入する文字列は必ず `json.Marshal(cmd)` でエスケープする。
  * 以下のコーナーケースを正しく処理すること:
    1. **空配列 `[]`**: 先頭カンマを付けずに挿入する。
    2. **末尾トレイリングカンマあり**: 二重カンマ（`,,`）にしない。
    3. **末尾要素の同一行に `//` コメントあり**: コメントの後ろではなく末尾要素の直後にカンマを置くか、構文破壊しない位置へ挿入する。
    4. **1行配列 `["a", "b"]` と複数行配列の両対応**: 既存インデントに合わせて挿入する。
  * 挿入後のテキストは書き込み前に `jsonc.Unmarshal` で構文自己検証し、万一検証に失敗した場合は書き込まずエラーを返す。`"allow_commands"` キー自体が存在しない場合のみフォールバックとして整形 JSON 再出力を行う。
