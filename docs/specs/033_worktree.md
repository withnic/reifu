# 033: Git ワークツリー管理（`reifu worktree`）

## 1. 背景・目的

Git bare + worktree 構成（`.bare/` + `.git` + `main/` + 作業用ワークツリー）や複数ワークツリーによる並行開発では、素の `git worktree add` だけでは以下のローカル状態が引き継がれず、毎回手作業のセットアップが必要になる。

1. `.gitignore` 対象のローカル設定ファイル（`.env` / `.env.local` 等）のコピー
2. スキルリンク（`.claude/skills/` → `.agents/skills/`）の作成（`reifu link`）
3. 同期ベースライン（`.reifu.state.json`）の作成と設定同期（`reifu sync`）
4. 新しいワークツリーパスに対する各エージェントの信頼登録（`reifu trust`）
5. ワークツリー固有の初期化スクリプト（`.env` 内のパス書き換え・ポート設定・依存準備等）の実行
6. 差分レビュー用に新しいワークツリーをエディタ（Zed / VS Code 等）で新規ウィンドウとして開く操作

7. bare ルート（親ディレクトリ）からエージェントを起動して複数ワークツリーを横断操作する場合に、親直下へ薄い入口ファイル・安全ガードレール・スキルリンクを展開する操作（`sync-root`）

本仕様では、`.reifu.jsonc` の任意セクション `worktree` と、`reifu worktree` サブコマンド群（`add` / `list` / `remove` / `open` / `sync-root`）を追加し、どのリポジトリでも 1 コマンドで一貫したワークツリー運用を再現できるようにする。

---

## 2. スコープ

### In-Scope
- `.reifu.jsonc` への任意セクション `worktree`（`copy_files` / `trust` / `post_create` / `open_command`）の追加とバリデーション
- コアパッケージ `internal/worktree`（リポジトリ解決・一覧・作成・ファイルコピー・フック実行・削除・エディタ起動）
- CLI サブコマンド `reifu worktree add` / `list` / `remove` / `open` / `sync-root`（`--dry-run` / `--json` 対応）
- `worktree add` 時の `link` / `sync` / `trust` 自動連携

### Out-of-Scope
- 既存通常リポジトリを `.bare/` 構造へ自動変換する `migrate` コマンド（別仕様として必要時に検討）
- `.env` ファイル内容の独自 DSL による自動書き換え（`post_create` スクリプトへ委譲する）
- `node_modules` 等の依存ディレクトリのシンボリックリンク共有

---

## 3. 詳細仕様

### 3.1 `.reifu.jsonc` の `worktree` 設定（`internal/model`）

`ReifuConfig` に任意フィールド `Worktree WorktreeConfig`（JSON キー `worktree`, `omitempty`）を追加する。未設定時は従来と完全互換であり、`MarshalJSON` でも空の場合は出力しない。

```jsonc
"worktree": {
  "copy_files": [".env", ".env.local"],
  "trust": true,
  "post_create": ["pwsh", "-File", "./scripts/worktree-setup.ps1"],
  "open_command": ["zed", "-n"],
  "protected_branches": ["main", "develop"]
}
```

| フィールド | 型 | 既定値 | 説明・バリデーション |
| :--- | :--- | :--- | :--- |
| `copy_files` | `[]string` | `[]` | 作成時にコピーする相対ファイルパス一覧。空文字・絶対パス・`..` を含むパス・`.git` / `.bare` 配下はエラー。重複はそのままでもコピー時に 1 回のみ処理する。 |
| `trust` | `bool` | `false` | `true` のとき、`worktree add` 時に新ワークツリーに対して `reifu trust` 相当（対象エージェントの信頼登録）を自動実行する。 |
| `post_create` | `[]string` | `[]` | `worktree add` の最後に新ワークツリーを CWD としてシェル非経由で実行するコマンド引数配列。`len > 0` で `argv[0]` が空白のみならエラー。 |
| `open_command` | `[]string` | `[]` | `worktree open` / `worktree add --open` でワークツリーを開くコマンド引数配列。`len > 0` で `argv[0]` が空白のみならエラー。起動時に末尾へワークツリーの絶対パスを 1 引数として付加する。 |
| `protected_branches` | `[]string` | `["main", "master"]` | `worktree remove` での削除を禁止するブランチ名一覧。空文字・空白のみの要素はエラー。未設定時は `main`・`master`（および bare 構成の `HEAD` 参照先ブランチ）を保護する。 |

### 3.2 リポジトリ・配置先・設定元の解決（`internal/worktree`）

1. **リポジトリ種別の判定**:
   - `git rev-parse --git-common-dir` と `git config --bool --get core.bare`（および `git worktree list --porcelain`）から共通 Git ディレクトリと bare 構成かを判定する。
   - **bare 構成**（例: `<hub>/.bare` + `<hub>/.git` + `<hub>/main`）:
     - `BareRoot` は共通 Git ディレクトリの親（`<hub>`）。共通 Git ディレクトリ名が `.bare`、または親の `.git` ファイルがその共通 Git ディレクトリを指す場合に限る。
     - ワークツリー名 `<name>` の既定配置先は `<hub>/<name>`。
     - `<hub>` 直下から実行しても、`<hub>/main` などのワークツリー内から実行しても同じ `<hub>/<name>` に作成される。
   - **通常リポジトリ（non-bare）**（例: `<parent>/<repo>`）:
     - `BareRoot` は空。
     - 既定配置先は `<parent>/<repo>-<name>`。
   - **単独の bare クローン**（例: `<parent>/<repo>.git`）では `BareRoot` は空で、`sync-root` はエラーになる。`add` の既定配置先は共通 Git ディレクトリ名の末尾の `.git` を除いた `<parent>/<repo>-<name>`。
   - `--path <dir>` が明示された場合は、そのパス（相対パスは呼び出し元 CWD 基準で絶対化）を配置先とする。

2. **設定（`.reifu.jsonc`）とコピー元の解決**:
   - コマンドをワークツリー内から実行した場合、そのワークツリーを `SourceWorktree` とする。
   - bare ルート（`<hub>`）から実行した場合、既存の非 bare ワークツリーのうち `main` / `master` ブランチを優先し、なければ先頭の非 bare ワークツリーを `SourceWorktree` とする。
   - `.reifu.jsonc` は `SourceWorktree` から読み込む（存在しない場合は空設定として続行する）。
   - `copy_files` の各相対パスは以下の優先順で探索し、最初に見つかった通常ファイルをコピーする（どちらにもなければ `skipped` として扱いエラーにしない）：
     1. `BareRoot`（bare 構成のときのみ。`.bare` の外側に共通 `.env` を置く運用に対応）
     2. `SourceWorktree`

### 3.3 `reifu worktree add`

```text
Usage: reifu worktree add <name> [-b <branch>] [--from <ref>] [--path <dir>] [--trust | --no-trust] [--no-hook] [--open] [--editor <cmd>] [--dry-run] [--json]
```

- **引数検証**:
  - `<name>` は必須。空・`.`・`..`・`/`・`\`・制御文字を含む名前は Exit 1。
  - `--trust` と `--no-trust` の同時指定は Exit 1。
  - 配置先パスが既に存在し、空でないディレクトリまたはファイルの場合は Exit 1。
- **ブランチ決定**:
  - `-b <branch>` 指定時: `git worktree add -b <branch> <dest> [<from>]`（`--from` 省略時は `HEAD` 基準）。
  - `-b` 省略時: ローカルブランチ `<name>` が既に存在する場合は `git worktree add <dest> <name>`（ただし `--from` と併用した場合は新規作成意図と矛盾するため Exit 1）。存在しない場合は `git worktree add -b <name> <dest> [<from>]`。
- **実行ステップ**（`--dry-run` 時は Git・ファイル・信頼・フック・エディタを一切実行せず計画を出力して Exit 0）：
  1. `git worktree add` でワークツリーを作成する。
  2. `worktree.copy_files` をコピーする（親ディレクトリは自動作成、コピー先に既存ファイルがあれば上書きせず `skipped`）。
  3. 新ワークツリーに `.reifu.jsonc` が存在する場合、新ワークツリーに対して `reifu link` 相当（スキルリンク／リンク構築）と `reifu sync` 相当（設定同期と `.reifu.state.json` 生成）を実行する。
  4. 実効 `trust`（`--trust` > `--no-trust` > `worktree.trust`）が `true` の場合、新ワークツリーに対して `reifu trust` 相当（対象エージェントの信頼登録）を実行する。失敗時は警告として記録し、ワークツリー自体は残す（またはエラーを返す：一部エージェントの信頼登録失敗は `trust_errors` に記録し stderr 警告で継続）。
  5. `!noHook && len(worktree.post_create) > 0` の場合、新ワークツリーを CWD として `worktree.post_create` をシェル非経由で実行する。
     - 付与する環境変数:
       - `REIFU_WORKTREE_PATH`: 新ワークツリーの絶対パス
       - `REIFU_WORKTREE_NAME`: `<name>`
       - `REIFU_WORKTREE_BRANCH`: チェックアウトしたブランチ名
       - `REIFU_WORKTREE_SOURCE`: `SourceWorktree` の絶対パス（未存在時は空）
       - `REIFU_WORKTREE_BARE_ROOT`: `BareRoot` の絶対パス（non-bare 時は空）
     - `--json` 時はフックの標準出力・標準エラーをどちらも CLI の `stderr` へ流し、`stdout` の JSON を汚染しない。
     - フックが非 0 で終了した場合は Exit 1 を返す（作成したワークツリーは調査のため削除せず残す）。
  6. `--open` 指定時、§3.6 の手順でエディタを起動する。

### 3.4 `reifu worktree list`

```text
Usage: reifu worktree list [--json]
```

- `git worktree list --porcelain` を解析して全ワークツリーを列挙する。
- 通常出力: タブ揃えテーブル（`NAME`, `BRANCH`, `HEAD`, `PATH`, `STATUS`）。`STATUS` は `bare` / `detached` / `locked` / `prunable` / `active`。
- `--json` 出力: `{"worktrees": [...]}`（0 件時も `[]`）。

### 3.5 `reifu worktree remove`

```text
Usage: reifu worktree remove <name> [--force] [--delete-branch] [--dry-run] [--json]
```

- `<name>` の解決順（非 bare ワークツリー対象）:
  1. ワークツリーパスのベース名（ディレクトリ名）完全一致
  2. ブランチ名完全一致
  3. 正規化したパス一致
  - 複数に一致する場合は曖昧エラー（Exit 1）。bare 本体・現在の作業ディレクトリ自身（その配下を含む）・保護ブランチ（`worktree.protected_branches`、既定は `main` / `master` / bare の `HEAD` 参照先）のワークツリーは誤削除防止のため Exit 1 で拒否する。
  - `--force` 未指定時は、対象ブランチ（または detached HEAD）が保護ブランチのいずれかへ取り込み済み（`git merge-base --is-ancestor`）でない場合、ワークツリー自体を削除する前に Exit 1 で拒否する。
- `git worktree remove [--force] <path>` を実行する。
- `--delete-branch` 指定時は、削除対象ワークツリーに紐付いていたブランチ（detached 以外）を削除する。`--force` 併用時と、上の確認で保護ブランチへの取り込みを確かめられたときは `git branch -D` を使う（`git branch -d` は実行中のワークツリーの `HEAD` で判定するため、別のワークツリーから実行すると取り込み済みでも失敗する）。保護ブランチが 1 つも存在せず確かめられないときは、ワークツリーを削除する前に `HEAD` への取り込み（`git merge-base --is-ancestor`）を確かめ、取り込まれていなければ Exit 1 で拒否してから `git branch -d` で削除する。

### 3.6 `reifu worktree open`

```text
Usage: reifu worktree open <name> [--editor <cmd>] [--dry-run] [--json]
```

- `<name>` を §3.5 と同じルールで非 bare ワークツリーに解決する。
- エディタコマンドの解決優先順位:
  1. `--editor <cmd>` フラグ
  2. 環境変数 `REIFU_EDITOR`
  3. `.reifu.jsonc` の `worktree.open_command`
  - いずれも未設定の場合は Exit 1 で設定方法（`--editor` / `REIFU_EDITOR` / `worktree.open_command`）を案内する。
  - `--editor` と `REIFU_EDITOR` は文字列をコマンド引数配列へ分割する（クォート対応）。
- 起動時は解決した `argv` の末尾にワークツリーの絶対パスを 1 引数として追加し、シェル非経由で `Start()`（バックグラウンド起動）する。

### 3.7 `reifu worktree sync-root`

```text
Usage: reifu worktree sync-root [--dry-run] [--json]
```

bare 構成の親ディレクトリ（`BareRoot`）からエージェントを起動して複数ワークツリーを横断管理する運用向けに、`SourceWorktree` の `.reifu.jsonc` を正本として `BareRoot` 直下へ最小限のファイル群を展開・同期する。通常リポジトリ（non-bare）で実行した場合は Exit 1。

- **展開するファイル（`BareRoot` は Git 作業ツリーでないため `git status` を汚さない）**:
  1. **薄い入口ファイル（5〜8 行程度・トークン消費最小化）**:
     - `CLAUDE.md` / `AGENTS.md` / `GEMINI.md` / `.agents/rules/reifu-agent.md`（`.reifu.jsonc` の対象エージェントに応じて生成）。
     - 記載内容: ここは Git bare + worktree 構成の親ディレクトリであり、作業対象のワークツリーが決まったら**そのワークツリー内の `CORE.md`・設定・スキルを正本として読むこと**、変更作業は `main/` を直接触らず `reifu worktree add` でワークツリーを切って行うこと。
     - 既存の長い `CORE.md` 本体はコピーしない（子ワークツリーから親を遡って読むエージェントでの二重読み込み・トークン浪費を防ぐため）。
  2. **権限ガードレール（Stop フックなし）**:
     - `.claude/settings.json` / `.codex/config.toml` / `.codex/rules/reifu.rules` / `.gemini/settings.json` を `SourceWorktree` の `.reifu.jsonc` から生成（`--no-hooks` 相当で Stop / AfterAgent 検証フックは除外し、`deny_commands` / `deny_paths` 等の安全ガードレールのみ適用する）。
  3. **スキルリンク**:
     - `SourceWorktree` の `.agents/skills/` が存在する場合、`BareRoot/.agents/skills/` および（Claude 対象時）`BareRoot/.claude/skills/` に各スキルへのディレクトリリンク（junction / symlink / copy フォールバック）を張る。
- **同期状態と排他**: `BareRoot/.reifu.state.json` に同期状態を保存し、実行中は `BareRoot/.reifu.lock` を取得する。
- **`--dry-run`**: 生成・更新予定のパス一覧を返すのみで書き込まない。

### 3.8 JSON 出力スキーマ

- `worktree list --json`:
  ```json
  {"worktrees": [{"name": "main", "path": "...", "head": "f6854fa...", "branch": "main", "bare": false, "detached": false, "locked": false, "prunable": false}]}
  ```
- `worktree add --json` / `--dry-run --json`:
  ```json
  {"dry_run": false, "name": "feat-x", "path": "...", "branch": "feat/x", "created_branch": true, "copied_files": [".env"], "skipped_files": [".env.local"], "linked": true, "synced": true, "trusted": true, "hook_command": ["pwsh", "-File", "./scripts/setup.ps1"], "hook_ran": true, "opened": false}
  ```
- `worktree remove --json` / `--dry-run --json`:
  ```json
  {"dry_run": false, "name": "feat-x", "path": "...", "branch": "feat/x", "branch_deleted": true}
  ```
- `worktree open --json` / `--dry-run --json`:
  ```json
  {"dry_run": false, "name": "feat-x", "path": "...", "command": ["zed", "-n", "..."]}
  ```
- `worktree sync-root --json` / `--dry-run --json`:
  ```json
  {"dry_run": false, "bare_root": "...", "source_worktree": "...", "written_files": ["AGENTS.md", "CLAUDE.md", "..."], "linked_skills": ["reifu"]}
  ```

### 3.9 セキュリティ制約

- `copy_files` は `..`・絶対パス・`.git` / `.bare` 配下を禁止し、探索元のファイル読み込み時も `os.Lstat` とルート境界チェックでシンボリックリンク経由の外部ファイル読み出しを拒否する。コピーもアトミック書き込み（`fsx.WriteFileAtomic`）で行う。
- コピー先の権限は `0600` で作成し、元ファイルの実行ビットは引き継がない。
- `post_create` と `open_command` はシェル非経由（`exec.Command`）で実行し、コマンドインジェクションを防ぐ。
- `worktree remove` は bare 本体・現在地ワークツリー・Git 管理外ディレクトリの誤削除を拒否する。
- `--json` 出力時は `stdout` に JSON 以外を一切混入させない。

---

## 4. 受け入れ基準

### 4.1 コア実装（Phase 40）
- [x] `internal/model` に `WorktreeConfig` とバリデーション（`copy_files` のパス境界・`post_create` / `open_command` の空コマンド検証）が実装され、`ReifuConfig.MarshalJSON` で未設定時に省略される
- [x] `internal/worktree` で bare 構成・通常リポジトリ双方の配置先解決と `git worktree list --porcelain` 解析が動作する
- [x] `Add` でワークツリー作成、`copy_files` の優先探索（bare ルート → 元ワークツリー）と非破壊コピー、シンボリックリンク・脱出パス拒否、`post_create` への `REIFU_WORKTREE_*` 環境変数渡し、`--no-hook`、`--dry-run` がテストで検証されている
- [x] `Remove` で名前・ブランチ・パス解決、bare 本体および現在地削除拒否、`--force`、`--delete-branch`、`--dry-run` がテストで検証されている
- [x] `Open` で `--editor` > `REIFU_EDITOR` > `worktree.open_command` の優先順位解決と起動コマンド組み立て（モック起動関数による非 GUI テスト）が検証されている
- [x] `SyncRoot` で bare ルートへの薄い入口ファイル・Stop フックなしガードレール設定・スキルリンク展開、通常リポジトリと単独 bare クローンの拒否、単独 bare クローンの親への書き込み防止がテストで検証されている

### 4.2 CLI 統合・ドキュメント（Phase 41）
- [x] `reifu worktree add` / `list` / `remove` / `open` / `sync-root` が CLI に登録され、ヘルプ表示・`--dry-run`・`--json`（`stdout` 非汚染）が動作する
- [x] `reifu worktree add` で新ワークツリーへの `link`・`sync`・（有効時の）`trust` 自動連携が結合テストで検証されている
- [x] `README.md`・`HOWTO.md`・`.agents/skills/reifu/SKILL.md`・`docs/design/02_data_modeling.md`・`docs/design/03_architecture.md` が最新仕様に更新されている
- [x] `gofmt -s -w . && go vet ./...`・`go test ./...`・`CGO_ENABLED=0 go build ./cmd/reifu`・`reifu scan` がすべて成功する
