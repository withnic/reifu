# Phase 40: `reifu worktree` モデル定義・コアエンジン実装（`docs/specs/033_worktree.md` Part 1/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/033_worktree.md`（本フェーズ担当: §3.1〜§3.8 のコア部分、受け入れ基準 §4.1）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * `internal/model/config.go`、`internal/model/validate.go`（`ReifuConfig`・`MarshalJSON`・バリデーション）
  * `internal/fsx/`（`ValidateWithinRoot`・`WriteFileAtomic`）
  * `internal/sysenv/`（`NormalizeProjectPath`）
  * `internal/runner/git.go`（Git コマンド実行の参考）

## 2. 今回の実装タスク

1. **設定モデル追加（`internal/model/config.go`・`internal/model/validate.go` 等）**:
   * `WorktreeConfig` 構造体を追加する：
     * `CopyFiles []string` (`json:"copy_files,omitempty"`)
     * `Trust bool` (`json:"trust,omitempty"`)
     * `PostCreate []string` (`json:"post_create,omitempty"`)
     * `OpenCommand []string` (`json:"open_command,omitempty"`)
   * `ReifuConfig` に `Worktree WorktreeConfig` (`json:"worktree,omitempty"`) を追加し、`MarshalJSON` では未設定（全フィールド空・`Trust == false`）のときに `worktree` を省略する。
   * バリデーションを追加する：
     * `copy_files`: 空文字、絶対パス、`..` を含むパス、`.git` / `.bare` 本体またはその配下を拒否。
     * `post_create` / `open_command`: 配列が非空なのに `argv[0]` が空白のみの場合はエラー。
   * `internal/model/worktree.go` に `WorktreeEntry`・`WorktreeAddResult`・`WorktreeRemoveResult`・`WorktreeOpenResult`・`WorktreeSyncRootResult` の JSON モデルを定義する（仕様 §3.8）。

2. **ワークツリーコアパッケージ作成（`internal/worktree/`）**:
   * **リポジトリ解決（`ResolveRepo(ctx, dir)`）**:
     * `git rev-parse --git-common-dir`・`git config --bool --get core.bare`・`git worktree list --porcelain` を使って、bare 構成（`BareRoot` / `.bare` の親）か通常リポジトリかを判定し、`SourceWorktree`（現在地ワークツリー、bare ルート実行時は `main` / `master` 優先の既存非 bare ワークツリー）を解決する。
     * `ParsePorcelain(output string) []model.WorktreeEntry` を実装する。
   * **一覧（`List(ctx, dir)`）**:
     * `git worktree list --porcelain` を解析して `[]model.WorktreeEntry` を返す（`Name` はパスのベース名）。
   * **作成（`Add(ctx, opts)`）**:
     * `<name>` 検証（空・`.`・`..`・`/`・`\`・制御文字拒否）。
     * 配置先パス解決（`--path` 明示 > bare 構成 `<BareRoot>/<name>` > 通常構成 `<parent>/<repo>-<name>`）。既存非空ディレクトリ・ファイルは拒否。
     * ブランチ解決（`-b <branch>` 明示 / 既存同名ブランチチェックアウト / 新規 `-b <name>`。既存ブランチ＋`--from` 併用はエラー）。
     * `--dry-run` 時は計画（作成予定パス・ブランチ・コピー予定ファイル・フックコマンド等）を返して副作用なし。
     * 実実行時は `git worktree add` → `copy_files` コピー（`BareRoot` → `SourceWorktree` の順で探索、シンボリックリンクとルート外脱出を拒否、コピー先既存時は上書きせず `skipped`、`fsx.WriteFileAtomic` で書き込み）→ 任意のセットアップコールバック（`SetupFunc`、Phase 41 で `link`/`sync`/`trust` を注入）→ `!NoHook && len(PostCreate) > 0` 時に `REIFU_WORKTREE_PATH` / `REIFU_WORKTREE_NAME` / `REIFU_WORKTREE_BRANCH` / `REIFU_WORKTREE_SOURCE` / `REIFU_WORKTREE_BARE_ROOT` を付与してシェル非経由で `post_create` 実行。
   * **削除（`Remove(ctx, opts)`）**:
     * `<name>` をベース名完全一致 → ブランチ名完全一致 → 正規化パス一致で一意解決（複数一致は曖昧エラー）。
     * bare 本体、現在地ワークツリー（またはその親）の削除を拒否。
     * `--dry-run` 対応。実実行時は `git worktree remove [--force]`、さらに `--delete-branch` 時は `git branch -d`（`--force` 時は `-D`）を実行。
   * **エディタ起動（`Open(ctx, opts)`）**:
     * `--editor` > `REIFU_EDITOR` > `worktree.open_command` の順でコマンド配列を解決（クォート対応の簡易引数分割関数を実装）。未設定時は設定方法を案内するエラー。
     * `StartFunc`（既定は `exec.Command(argv[0], argv[1:]...).Start()`、テストでモック差し替え可能）を使ってワークツリー絶対パスを末尾引数として起動する。`--dry-run` 時は起動せずコマンドのみ返す。

   * **bare ルート同期（`SyncRoot(ctx, opts)`）**:
     * bare 構成でない場合はエラー。
     * `SourceWorktree` の `.reifu.jsonc` を読み込み、`BareRoot` 直下に薄い入口ファイル（`AGENTS.md` / `CLAUDE.md` / `GEMINI.md` / `.agents/rules/reifu-agent.md`）、Stop フックなしの権限ガードレール設定（`syncer.Sync` の `NoHooks: true` 相当または専用コンパイル）、および `SourceWorktree/.agents/skills/` へのスキルリンクを展開する（`--dry-run` 対応）。

3. **チェックリスト更新**:
   * `docs/specs/033_worktree.md` の §4.1 の完了項目を `- [x]` にする。

## 3. テスト要件

* `internal/model/config_test.go`（または `worktree_test.go`）:
  * `WorktreeConfig` の JSON パース・`MarshalJSON` 省略・バリデーション（不正 `copy_files`・空 `post_create` / `open_command`）のテスト。
* `internal/worktree/worktree_test.go`:
  * `ParsePorcelain` のテスト（bare / active / detached / locked / prunable）。
  * 一時 Git リポジトリ（bare 構成・通常構成の両方）を使った `Add` / `List` / `Remove` / `Open` のテスト：
    * bare ルートから `Add`・`main` ワークツリーから `Add`・通常リポジトリから `Add`・`--path` 指定。
    * `copy_files` の優先探索（`BareRoot` > `SourceWorktree`）、未存在スキップ、既存ファイル非上書き、シンボリックリンク拒否。
    * `post_create` の実行と `REIFU_WORKTREE_*` 環境変数の受け渡し、`--no-hook`、`--dry-run`、フック失敗時のエラー返却。
    * `Remove` の名前／ブランチ解決、bare 本体および現在地拒否、`--force`、`--delete-branch`、`--dry-run`。
    * `Open` の優先順位（`--editor` > `REIFU_EDITOR` > `open_command`）、未設定エラー、モック `StartFunc` による起動引数検証（GUI を実際に起動しない）。
    * `SyncRoot` の bare ルート展開（薄い入口ファイル・Stop フックなし設定・スキルリンク・`--dry-run`）と non-bare 拒否。
* すべてのテストは実時間待機なしで高速に完了すること。

## 4. 完了条件

* まず変更パッケージ（`go test ./internal/model/ ./internal/worktree/`）を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けず、同じ全体テストを二重実行しない）。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* Phase 41 への引き継ぎ事項（あれば）
