# Phase 41: `reifu worktree` CLI 統合・`link`/`sync`/`trust` 連携・ドキュメント更新（`docs/specs/033_worktree.md` Part 2/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/033_worktree.md`（本フェーズ担当: §3.3〜§3.8 の CLI 部分、受け入れ基準 §4.2）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * `internal/worktree/`（Phase 40 で実装）
  * `internal/app/app.go`、`internal/app/link_cmd.go`、`internal/app/sync_cmd.go`、`internal/app/trust_cmd.go`、`internal/app/phase_cmd.go`
  * `cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. **CLI コマンド実装（`internal/app/worktree_cmd.go`・`internal/app/app.go`）**:
   * `reifu worktree <add|list|remove|open|sync-root>` を `CLI.Run` とトップレベルヘルプ（`usage()`）に登録する。
   * サブコマンド省略時や不明サブコマンド時は usage を表示して Exit 1 を返す。
   * **`worktree add`**:
     * フラグ: `-b` (`--branch`), `--from`, `--path`, `--trust`, `--no-trust`, `--no-hook`, `--open`, `--editor`, `--dry-run`, `--json`。
     * `SetupFunc` コールバックで新ワークツリーに `.reifu.jsonc` が存在する場合に、既存の `syncer.EnsureLinks`（`link` 相当）・`syncer.Sync`（`sync` 相当）を実行し、実効 `trust` が `true` の場合は既存の trust 登録処理（`CLI.HomeDir` を使用してテスト分離可能に）を実行する。
     * `--open` 指定時は `worktree.Open` を続けて呼び出す。
     * `--json` 時は `stdout` に JSON のみ出力し、`post_create` の出力や警告は `stderr` へ送る。
     * 通常出力は作成したパス・ブランチ・コピー結果・`link`/`sync`/`trust` 状態・フック結果を簡潔に表示する。
   * **`worktree list`**:
     * フラグ: `--json`。
     * 通常出力は `NAME`, `BRANCH`, `HEAD`, `PATH`, `STATUS` のタブ揃えテーブル。
   * **`worktree remove`**:
     * フラグ: `--force`, `--delete-branch`, `--dry-run`, `--json`。
   * **`worktree open`**:
     * フラグ: `--editor`, `--dry-run`, `--json`。
   * **`worktree sync-root`**:
     * フラグ: `--dry-run`, `--json`。

2. **ドキュメント・スキル更新**:
   * `README.md`: コマンド一覧に `reifu worktree` を追記。
   * `HOWTO.md`: `reifu worktree`（bare + worktree 運用での `add` / `list` / `remove` / `open` / `sync-root`、`.reifu.jsonc` の `worktree` 設定、`post_create` の環境変数、`REIFU_EDITOR`）の使い方を追記。
   * `.agents/skills/reifu/SKILL.md`: 早見表に `reifu worktree` を追記。
   * `docs/design/02_data_modeling.md`・`docs/design/03_architecture.md`: 実装と食い違いがあれば整合させる。

3. **チェックリスト更新**:
   * `docs/specs/033_worktree.md` の §4.2 の完了項目を `- [x]` にする。

## 3. テスト要件

* `cmd/reifu/worktree_test.go`（または `internal/app/worktree_cmd_test.go`）に結合テストを追加する：
  * bare 構成（`.bare/` + `.git` + `main/`）と通常構成で `reifu worktree add` → `list` → `open --dry-run` → `sync-root` → `remove --delete-branch` の一連の流れを検証する。
  * `worktree add` で `.env` がコピーされ、新ワークツリーに `.reifu.state.json` とスキルリンクが作成され、`--trust` でテスト用 `HOME` に信頼設定が書かれ、`post_create` が `REIFU_WORKTREE_*` 環境変数付きで実行されることを確認する。
  * `--json` 出力が `post_create` で標準出力に文字を出すスクリプトであっても JSON 単一オブジェクトとしてパースできる（`stdout` 非汚染）ことを確認する。
  * `--dry-run` でファイル・ブランチ・ワークツリーが作られないこと、`--trust` と `--no-trust` の排他エラー、現在地ワークツリーの `remove` 拒否を確認する。
* すべてのテストは実時間待機・実 GUI 起動なしで高速に完了すること。

## 4. 完了条件

* まず変更パッケージ（`go test ./internal/app/ ./cmd/reifu/`）を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けず、同じ全体テストを二重実行しない）。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* 残課題や注意点（あれば）
