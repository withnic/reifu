# 018_agent_trust — Codex 以外のエージェントでも、プロジェクトの信頼を確かめて登録する

## 1. 背景・目的

reifu 013 で Codex の信頼（`~/.codex/config.toml` の `trust_level`）を確かめて登録できるようにした。ほかのエージェントも、信頼していないフォルダーではプロジェクトの設定の一部を読まない。2026-11-29〜30 にこの PC で確かめた。

* **Claude Code**（2.1.332）: 信頼していないフォルダーで `claude -p` を動かすと、`.claude/settings.json` の `permissions.deny` は守られたが、`permissions.allow` は無視された（`Ignoring 1 permissions.allow entry from .claude/settings.json: this workspace has not been trusted`）。プリセットが許すコマンド（`cargo test` など）も承認待ちで止まるので、実装も検査も進まない。信頼は `~/.claude.json` の `projects["C:/…"].hasTrustDialogAccepted: true` に記録される（キーは `/` 区切り）。
* **Gemini CLI**（0.71.1）: `~/.gemini/settings.json` の `security.folderTrust.enabled` が有効なときだけ、信頼していないフォルダーの `.gemini/settings.json` を読まない。信頼は `~/.gemini/trustedFolders.json` に `{"<path>": "TRUST_FOLDER" | "TRUST_PARENT" | "DO_NOT_TRUST"}` で記録される。
* **Antigravity**（agy 1.5.20）: 初めて開いたフォルダーでは信頼するかを聞く。信頼は `~/.gemini/antigravity-cli/settings.json` の `trustedWorkspaces`（`\` 区切りの Windows のパスの配列）に記録される。

本仕様では、013 の Codex の仕組みを、ラン・Phase 0 で使う全エージェントに広げる。

## 2. スコープ

### In-Scope
* `internal/agenttrust`（エージェントごとの `Check` / `Trust`）。Codex は `internal/codextrust` をそのまま呼ぶ
* `reifu trust [dir] [--agent <name>,…] [--json] [--dry-run]`。`reifu codex trust` は今のまま残す
* `status --json` の `trust`（エージェントごと）、`run_started` / `run_plan` の `trust`
* テンプレートの `deny_commands` に `reifu trust*` を足す
* `README.md`、`HOWTO.md`、設計書の更新

### Out-of-Scope
* 信頼を自動で書くこと（必ず利用者の操作から。013 と同じ）
* Gemini CLI の `folderTrust` を有効・無効にすること
* 利用者が `runner.agents` で差し替えたコマンド（`is_custom`）の信頼

## 3. 詳細仕様

### 3.1 対象と判定

| エージェント | 対象になるとき | 記録の場所 | `trusted` の条件 |
|---|---|---|---|
| `codex` | `agents.targets` に `codex` | `$CODEX_HOME/config.toml`（013 のまま） | 013 のまま |
| `claude` | `agents.targets` に `claude` | `~/.claude.json` の `projects`（`CLAUDE_CONFIG_DIR` があれば `<dir>/.claude.json`） | 自分のキーで `hasTrustDialogAccepted: true`（Claude Code は親のフォルダーの信頼を引き継がないので、親のキーは見ない） |
| `gemini` | `agents.targets` に `gemini` | `~/.gemini/trustedFolders.json`（`GEMINI_CLI_TRUSTED_FOLDERS_PATH` があればそちら） | `~/.gemini/settings.json` の `security.folderTrust.enabled` が真でなければ `not_required`。真なら、規則ごとに効く範囲（`TRUST_FOLDER`・`DO_NOT_TRUST` はキー、`TRUST_PARENT` はキーの親フォルダー）を求め、プロジェクトを含むもののうち一番近い規則で決める（`DO_NOT_TRUST` なら `untrusted`） |
| `agy` | `--agent agy`、ランの担当が `agy`、または `~/.gemini/antigravity-cli/` がある | `~/.gemini/antigravity-cli/settings.json` の `trustedWorkspaces` | 自分か親が配列にある |

* 値は `trusted`・`untrusted`・`unknown`・`not_required`。ファイルがない・読めない・解析できないときは `unknown`。
* パスは 013 と同じく `ResolvePath` で実体にしてから比べる。比べるときは区切りを `/` にそろえ、Windows と macOS では大文字小文字を区別しない。
* 書くキー: Claude は `/` 区切り、Gemini は `/` 区切り、Antigravity は OS の区切り（Windows では `\`）。

### 3.2 `reifu trust`

* `--agent` がなければ、§3.1 で対象になるエージェントのうち、`trusted`・`not_required` でないものを全部登録する。`--agent` は `claude`・`codex`・`gemini`・`agy` をカンマで区切って渡す。ほかの名前は Exit 1。
* `untrusted`（`DO_NOT_TRUST` や Codex の明示的な `untrusted`）は書き換えず、そのエージェントを失敗にする。ほかのエージェントは続け、最後に Exit 1。
* 書き込みは 013 と同じ。それぞれの元のファイルを `<file>.reifu-backup` に写し、一時ファイルから置き換え、ロック（`<file>.reifu-lock`）を取る。
* JSON はほかのキーと並びを保ち、該当の項目だけを足す。書き出しは 2 文字の字下げ（エージェントが書く形と同じ）にそろえる。
* `~/.claude.json` は、動いている Claude Code が書き換えていることがある。書く直前に読み直して項目だけを足し、書いたあとに読み直して項目が残っているかを確かめる。消えていたら 1 回だけやり直し、それでも消えていれば失敗（「Claude Code を閉じてからやり直してください」）。
* `--json`: `{"agents":[{"agent":"claude","trust":"trusted","changed":true,"config_path":"…","backup_path":"…"}, …]}`。失敗したエージェントには `error` が入る。
* `--dry-run`: 書く先と足す項目（`addition`）を出すだけ。

### 3.3 `status` とランの記録

* `status --json` に `"trust": {"claude": "trusted", "codex": "unknown", …}` を足す（対象のエージェントだけ）。013 の `codex.trust` は残す。
* `run_started` と `run_plan` に、そのランの担当（組み込みのエージェントだけ）の `trust` を入れる。`trusted`・`not_required` でないものがあれば、診断に「<agent> がこのプロジェクトを信頼していません。`reifu trust` で登録できます」と 1 行出す。ランは止めない。Codex の今の警告は残す。

### 3.4 テンプレート

* すべてのプリセットの `deny_commands` に `reifu trust*` を足す（`reifu codex trust*` は残す）。

## 4. 受け入れ基準

- [x] Claude・Gemini・Antigravity で、§3.1 の判定が、信頼済み・親が信頼済み・未登録・明示的な拒否・ファイルなし・壊れたファイルで正しい
- [x] Gemini は `folderTrust` が無効なら `not_required` で、書き込まない
- [x] `reifu trust` は対象の未信頼のものだけを書き、ほかのキーと並びを保つ。`.reifu-backup` ができる。2 回目は `changed: false`
- [x] 明示的な拒否は書き換えず Exit 1、ほかのエージェントは登録される
- [x] `~/.claude.json` を書く間に別のプロセスが書き換えても、項目が残るか失敗になる（テストで再現）
- [x] `--dry-run` は書かない。`--json` の形が §3.2 のとおり
- [x] `reifu codex trust` が今までどおり動く
- [x] `status --json` の `trust` と、`run_started` / `run_plan` の `trust` が出る
- [x] すべてのプリセットの `deny_commands` に `reifu trust*` がある
- [x] `README.md`・`HOWTO.md`・設計書に書かれている

## 5. 未確認のこと（手動で確かめる）

* Antigravity: 信頼していないフォルダーで headless（`agy -p`）で動かしたとき、止まるのか・`.agents/` を読まないだけなのか。`trustedWorkspaces` に足すだけで聞かれなくなるか。
* Claude Code: `hasTrustDialogAccepted` を外から書いたあと、次の `claude -p` で `permissions.allow` が効くか。
