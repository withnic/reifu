# **03\_architecture — 霊符（reifu）**

# **1\. アーキテクチャ概要と設計原則**

霊符（reifu）は **Go 1.23+ 標準ライブラリのみ（ゼロ外部依存）** で構築するシングルバイナリ CLI アプリケーションである。

環境依存（OS種別、WSL2判定、ファイルシステム境界、パス境界検証、ハードリンク/シンボリックリンクAPI、アトミックファイル書き込み）を `internal/sysenv` および `internal/fsx` に完全に隔離し、ドメインロジック（テンプレート展開、設定コンパイラ、3-wayマージ、ドリフト検知）を純粋関数・インターフェース駆動でテスト可能に保つ。

# **2\. コンポーネント分割と依存方向**

```text
cmd/reifu/main.go               # CLIエントリーポイント・フラグ解析・終了コード制御
  └── internal/app/             # サブコマンド別ユースケース（new / init / link / sync / status / preset / hook / scan / feature / run / ps / cancel / logs / lessons / phase / version）
        ├── internal/model/     # ドメインモデル・定数・バリデーション・構造化エラー型（依存なし）
        ├── internal/proc/      # 実行中プロセスレジストリ・一覧・協調キャンセル監視（ユーザーキャッシュ配下）
        ├── internal/jsonc/     # ゼロ依存 JSONC ストリッパー・パーサー・コメント保持編集
        ├── internal/compiler/  # .reifu.jsonc <-> Claude JSON / Codex TOML / Gemini JSON 変換・3wayマージ
        ├── internal/codextrust/ # Codex 利用者設定の信頼確認・明示的な登録
        ├── internal/syncer/    # .reifu.state.json を使ったドリフト検知・--import 逆取り込みエンジン
        ├── internal/scan/      # Git 差分の機密チェック・許可リスト・結果の伏字化
        ├── internal/runner/    # `reifu run` / `reifu feature` オーケストレーター（設計Q&A・実装・レビュー差し戻し・コミット）
        ├── internal/template/  # go:embed 内蔵プリセット + カスタムデリミタ（[[ .Var ]]）展開エンジン
        ├── internal/sysenv/    # OS・WSL2・FS境界（NTFS vs ext4）自動判別アダプタ
        └── internal/fsx/       # パス境界検証・アトミック書き込み・リンク生成・inode検証・排他ロック
```

* **依存ルール**: 上位レイヤーから下位レイヤーへの単方向依存のみ許可。`internal/model`、`internal/jsonc`、`internal/compiler` は `os` パッケージへの直接依存を持たず、`io.Reader` / `io.Writer`・純粋引数（例: `targetOS string`）・抽象インターフェース経由で動作する。
* **設定ディレクトリの DI**: `internal/template` におけるユーザーカスタムプリセットの解決先（デフォルトは `os.UserConfigDir()/reifu/presets/`）はコンストラクタ／オプションで差し替え可能にし、テストやサンドボックス環境（Codex `workspace-write` 等）では必ず `t.TempDir()` を注入してホスト側ユーザー設定ディレクトリへ書き込まないこと。

# **3\. ディレクトリ構成**

```text
reifu/
├── .github/
│   └── workflows/
│       └── ci.yml                      # Windows / macOS / Linux マトリクス CI
├── README.md                           # 概要・インストール・クイックスタート
├── HOWTO.md                            # 詳細ガイド・カスタムプリセット作成・セキュリティ仕様
├── CORE.md                             # 【単一ソース】全AIエージェント共通行動規範
├── CLAUDE.md                           # 入口: @CORE.md ＋ Claude Code だけへの指示
├── AGENTS.md                           # 入口: CORE.md を読む指示 ＋ Codex CLI だけへの指示
├── GEMINI.md                           # 入口: @CORE.md ＋ Gemini CLI だけへの指示
├── docs/agents/agy.md                  # Antigravity だけへの指示（reifu sync で .agents/rules/reifu-agent.md へ）
├── .agents/
│   ├── agents/
│   │   └── neon-specialist.md          # Antigravity 用専門サブエージェント（Go / reifu 向け）
│   └── rules/
│       └── reifu-agent.md              # docs/agents/agy.md から生成（trigger: always_on）
├── .claude/
│   └── settings.json                   # Claude Code 用設定（Stopフック・権限ガードレール）
├── .codex/
│   ├── config.toml                     # Codex CLI 用設定（workspace-write & プリセットでは network_access=true）
│   └── rules/
│       └── reifu.rules                 # Codex CLI Execpolicy 禁止コマンドルール（deny_commands から生成）
├── .gemini/
│   └── settings.json                   # Gemini CLI 用設定（GEMINI.md読込 & AfterAgentフック）
├── .gitignore
├── .reifu.jsonc                        # プロジェクト設定マスター（ドッグフーディング）
├── go.mod                              # module github.com/withnic/reifu (go 1.23, 外部requireなし)
├── cmd/
│   └── reifu/
│       ├── main.go
│       └── main_test.go
├── internal/
│   ├── app/
│   │   ├── app.go
│   │   ├── init_cmd.go
│   │   ├── link_cmd.go
│   │   ├── sync_cmd.go
│   │   ├── status_cmd.go
│   │   ├── preset_cmd.go
│   │   ├── hook_cmd.go
│   │   ├── feature_cmd.go
│   │   ├── spec_cmd.go                 # `reifu spec review` の CLI（引数・JSON/NDJSON 出力・シグナル）
│   │   ├── subagent_cmd.go
│   │   ├── run_cmd.go
│   │   ├── proc_cmd.go                 # `reifu ps` / `reifu cancel` の CLI と長時間コマンドのプロセス登録
│   │   ├── logs_cmd.go
│   │   ├── lessons_cmd.go
│   │   ├── phase_cmd.go
│   │   ├── worktree_cmd.go             # `reifu worktree`（add / list / remove / open / sync-root）の CLI
│   │   └── version_cmd.go
│   ├── runner/
│   │   ├── runner.go                   # フェーズ実行→レビュー（差し戻し/--fix）→コミット自動ループ・中断再開・レポート生成
│   │   ├── feature.go                  # `reifu feature` 設計Q&A→仕様/フェーズ生成→設計レビュー→スキャン→コミット
│   │   ├── spec_review.go              # `reifu spec review` 未完了フェーズ紐づき仕様・設計の単独レビュー＆差し戻し修正
│   │   ├── lessons.go                  # レビュー知見の読み込み・自動注入・履歴収集
│   │   ├── lessons_extract.go          # 過去レビューからの知見抽出・検証・コミット
│   │   ├── steps.go                    # 実装・レビュー各ステップ、子プロセス起動・ストリーミング・ハートビート
│   │   ├── agents.go                   # claude / codex / gemini / agy 起動コマンド解決（読み取り専用レビュー対応）
│   │   ├── agy_output.go               # agy stream-json / json 解析・失敗判定・コマンド履歴抽出
│   │   ├── git.go                      # ローカル git status / add(除外pathspec付き) / commit / diff --stat
│   │   ├── logs.go                     # `reifu logs` 用読み取り専用ログ・レビュー・追従リーダー
│   │   ├── ledger.go                   # `prompts/phases/completed.json` 台帳の読み書き・検証・完了判定
│   │   ├── phase.go                    # `reifu phase`（list / mark / unmark）実装・台帳単独コミット
│   │   ├── ledger_test.go
│   │   └── runner_test.go
│   ├── model/
│   │   ├── config.go
│   │   ├── state.go
│   │   ├── run_state.go                # RunnerConfig / RunState / PhaseRunRecord / ValidateRunID
│   │   ├── feature_state.go            # FeatureSession / FeaturePlan / FeatureEvent / FeatureTurn
│   │   ├── spec_review_state.go        # SpecReviewPlan / SpecReviewRecord / SpecReviewEvent
│   │   ├── phase_ledger.go             # PhaseLedger / PhaseListReport / PhaseMarkReport
│   │   ├── errors.go
│   │   └── model_test.go
│   ├── proc/
│   │   ├── store.go                    # 実行中プロセス登録・生存確認・stale 掃除・協調キャンセル・`--wait`/`--force`
│   │   └── store_test.go
│   ├── jsonc/
│   │   ├── strip.go
│   │   ├── edit.go                     # コメント保持配列要素挿入＋Unmarshal 自己検証
│   │   └── strip_test.go
│   ├── compiler/
│   │   ├── agy.go
│   │   ├── claude.go
│   │   ├── codex.go
│   │   ├── codex_rules.go
│   │   ├── gemini.go
│   │   └── compiler_test.go
│   ├── syncer/
│   │   ├── drift.go
│   │   ├── importer.go                 # 危険コマンドガード＋jsonc.edit 呼び出し
│   │   └── syncer_test.go
│   ├── template/
│   │   ├── engine.go
│   │   ├── presets.go
│   │   ├── engine_test.go
│   │   └── embedded/                   # go:embed 対象テンプレート群
│   │       ├── common/
│   │       │   ├── CORE.md.tmpl             # 共通の行動規範（Development commands を含む）
│   │       │   ├── CLAUDE.md.tmpl           # 入口のファイル（フックの有無で検証の指示を出し分け）
│   │       │   ├── AGENTS.md.tmpl
│   │       │   ├── GEMINI.md.tmpl
│   │       │   ├── agy.md.tmpl              # docs/agents/agy.md
│   │       │   ├── neon-specialist.md.tmpl
│   │       │   ├── subagent_rules.md.tmpl
│   │       │   ├── gitattributes.tmpl
│   │       │   ├── reifu.jsonc.tmpl
│   │       │   └── gitignore.tmpl
│   │       ├── docs/
│   │       │   ├── 01_project_overview.md.tmpl
│   │       │   ├── 02_data_modeling.md.tmpl
│   │       │   └── 03_architecture.md.tmpl
│   │       ├── specs/
│   │       │   └── README.md.tmpl
│   │       ├── adr/
│   │       │   └── README.md.tmpl           # docs/adr/README.md（ADR の書き方・命名・テンプレート）
│   │       ├── prompts/
│   │       │   ├── README.md.tmpl
│   │       │   ├── phase0.md.tmpl
│   │       │   ├── add_feature.md.tmpl
│   │       │   ├── spec_review.md.tmpl
│   │       │   ├── review.md.tmpl
│   │       │   └── phases/
│   │       │       └── .gitkeep
│   │       └── presets/
│   │           ├── go-cli.jsonc
│   │           ├── ts-web.jsonc
│   │           ├── ts-electron.jsonc
│   │           ├── rust-cli.jsonc
│   │           ├── python-uv.jsonc
│   │           ├── kotlin-android.jsonc
│   │           └── minimal.jsonc
│   ├── sysenv/
│   │   ├── detect.go
│   │   ├── detect_windows.go
│   │   ├── detect_unix.go
│   │   ├── process_windows.go          # 子プロセスツリー終了（taskkill /T /F）
│   │   ├── process_unix.go             # 子プロセスツリー終了（プロセスグループ SIGKILL）
│   │   ├── notify.go                   # 完了・停止通知（CI/REIFU_NO_NOTIFY抑止・サニタイズ）
│   │   ├── notify_windows.go           # Windows MessageBeep + OSC 9 通知
│   │   ├── notify_darwin.go            # macOS osascript + ベル通知
│   │   ├── notify_linux.go             # Linux/WSL2 notify-send + ベル通知
│   │   └── detect_test.go
│   └── fsx/
│       ├── pathguard.go                # プロジェクトルート境界・シンボリックリンク脱出検証
│       ├── directory.go                # 出力ルート親探索・安全ディレクトリ作成
│       ├── link_paths.go               # リンク先と保護ファイル間の衝突・エイリアス検証
│       ├── atomic.go
│       ├── lock.go
│       ├── link.go
│       ├── link_windows.go
│       ├── link_unix.go
│       ├── dirlink.go                  # スキルディレクトリ単位のリンク作成・検証・安全削除
│       ├── dirlink_windows.go          # Windows 管理者不要 NTFS ジャンクション作成・判定
│       ├── dirlink_unix.go
│       └── fsx_test.go
├── docs/
│   ├── assets/
│   │   └── reifu.jpg
│   ├── design/
│   │   ├── 01_project_overview.md
│   │   ├── 02_data_modeling.md
│   │   └── 03_architecture.md
│   └── specs/
│       └── README.md
└── prompts/
    ├── README.md
    ├── add_feature.md
    ├── spec_review.md
    ├── review.md
    └── phases/
        └── .gitkeep
```

# **4\. OS / 環境差異の吸収・セキュリティ基盤（`internal/sysenv` & `internal/fsx`）**

## **4.1 実行環境（OS・WSL2・ファイルシステム境界）の自動判別**

`reifu init` / `reifu link` / `reifu status` 実行時、対象ディレクトリの絶対パス（`filepath.EvalSymlinks` 解決後）に対して以下を判別する。

1. **Windows ネイティブ (`EnvWindows`)**: `runtime.GOOS == "windows"`。NTFS ボリューム上では管理者権限不要でハードリンク（`os.Link`）が作成可能（隔離サンドボックス等で権限拒否された場合はフォールバック）。
2. **WSL2 ネイティブ Linux FS (`EnvWSL2LinuxFS`)**: `runtime.GOOS == "linux"` かつ環境変数 `WSL_DISTRO_NAME != ""` または `/proc/version` に `microsoft` / `WSL` を含み、対象パスが `/mnt/[a-zA-Z](/|$)` 配下**ではない**（ext4 等の上にある）。`os.Link` でハードリンク作成可能。
3. **WSL2 Windows マウント境界 (`EnvWSL2DrvFS`)**: WSL2 上で対象パスが `/mnt/[a-zA-Z](/|$)`（9P/DrvFs 経由の Windows NTFS）配下にある場合。ファイルシステム仕様上 `os.Link` が `EXDEV` または `EPERM` で失敗するため、`mode == "auto"` の場合は警告メッセージを stderr に出力しつつ **シンボリックリンク（失敗時はファイルコピー）へ自動フォールバック** する。
4. **macOS (`EnvDarwin`) / ネイティブ Linux (`EnvLinux`)**: 同一デバイス内であれば `os.Link` でハードリンク作成可能。

## **4.2 プロジェクトルート境界・シンボリックリンク脱出検証（`fsx.ValidateWithinRoot`）**

すべてのファイル書き込み・リンク作成・削除の前に、対象パスがプロジェクトルート配下に収まっていることを検証する。

1. ルートディレクトリを絶対パス化し、`filepath.EvalSymlinks` で正規化する。
2. 対象パスに絶対パスや `..` によるルート外脱出が含まれないことを `filepath.Rel` で検証する。
3. 対象ファイルおよびその既存親ディレクトリについて `os.Lstat` および `filepath.EvalSymlinks` を確認し、**プロジェクト外を指すシンボリックリンク**（例: `.claude -> ~/.claude`）が途中に存在する場合は即座にエラーを返して書き込み・リンク操作を拒否する。

## **4.3 ハードリンク生成と同一性検証（`os.SameFile`）**

※ `AGENTS.md` からのリンクは古い構成（`links.targets` が空でないプロジェクト）のためだけに残す。CORE.md 構成（仕様 032・ADR-027）では入口のファイルが独立しているので使わない。スキルのリンクは構成によらず使う。`reifu link` は `links.targets` が空なら `AGENTS.md` を読まずにスキルのリンクだけを検証・再構築し、`links.targets` があるときだけ `AGENTS.md` を必須にする。`links.targets` の検証（`CORE.md` などの保護ファイルの拒否）は `--check` でも行う。

* **リンク作成 (`fsx.EnsureLink`)**:
  1. `ValidateWithinRoot` でソース（`AGENTS.md`）およびターゲット（`CLAUDE.md` / `GEMINI.md` 等）がルート配下かつ外部シンボリックリンクでないことを確認する。
  2. ソースファイル（`AGENTS.md`）の存在を確認する。
  3. ターゲットファイルが既に存在する場合、`os.Lstat` および `os.Stat` と `os.SameFile(srcInfo, dstInfo)` で既に同一実体を指しているか検証する。
  4. 既にリンク済みであれば No-op（冪等）として成功を返す。
  5. 別実体ファイルが存在し `--force` が未指定の場合は上書きせずエラーを返す。`--force` 指定時は一時ファイルへのリンク作成＋`os.Rename`（またはバックアップ退避後のリンク作成）で安全に差し替える。
  6. `mode == "auto"` で `os.Link` がクロスデバイスエラー（`EXDEV`）または非対応・権限エラー（`ENOTSUP` / `EPERM` / `EACCES`）を返した場合、自動的に `os.Symlink`（相対パス `"AGENTS.md"`）へフォールバックし、それも権限不足（Windows開発者モード無効等）で失敗した場合はファイルコピーへフォールバックする。

スキルディレクトリはスキルごとにリンクする。 `auto` / `hard` では相対シンボリックリンクを試し、Windows では NTFS ジャンクション、さらにディレクトリコピーへフォールバックする。 `internal/syncer` が計画と管理履歴を扱い、`internal/fsx` がパス境界の検証とリンク自体の作成・削除を担当する。

## **4.4 アトミック書き込み・リトライ・排他ロック（`fsx.WriteFileAtomic` / `fsx.WithFileLock`）**

* **アトミック書き込み (`fsx.WriteFileAtomic`)**:
  * 同一ディレクトリ内に `os.CreateTemp`（暗号論的または十分なランダム性を持つ一時ファイル `.reifu.tmp.<pid>.*`、作成パーミッション `0600`）を作成し、改行コードを LF（`\n`）へ正規化した UTF-8 バイト列を書き込み、`Sync()` 後に `Close()` して `os.Rename` で目的パスへ置換する。エラー発生時は `defer` で一時ファイルを確実に `os.Remove` する。
  * 既存ファイルがある場合はそのパーミッション（`0644` 等）へ `Chmod` してから置換する（新規ファイルは `0644`）。
* **Windows 共有違反リトライ**: Windows 環境でウイルス対策ソフトやエディタ（VS Code / Zed）が一時的にファイルハンドルを保持している場合を考慮し、`os.Rename` および `os.Link` が `ERROR_ACCESS_DENIED` / `ERROR_SHARING_VIOLATION` を返した場合は、初回 20ms から最大 5 回（20ms, 40ms, 80ms, 160ms, 320ms）の指数バックオフリトライを行う。ランナーの状態ファイル・ログの読み取り（`fsx.OpenRegular`）も、置換中の一時的な共有違反に対して同じリトライを行う。
* **プロセス間排他ロック (`fsx.WithFileLock`)**: 複数エージェントの同時実行による書き込み競合を防ぐため、`init` / `sync` / `link` 実行時はプロジェクトルートの `.reifu.lock` を `O_CREATE|O_EXCL` で取得し、自身の PID と UTC タイムスタンプを書き込む（タイムアウト 5 秒）。5 秒以上経過した古いロックファイルは異常終了の残骸とみなして回収するが、他プロセスとの TOCTOU 競合を避けるため回収直後に再度 `O_CREATE|O_EXCL` で排他取得を試行するループとする。`.reifu.lock` と `.reifu.tmp.*` は `.gitignore` に自動登録する。
* **I/O ストリーム分離**: `--json` フラグ指定時、標準出力（`stdout`）には単一の JSON 値を出力する。`sync` とセットアップの警告はレポートの `warnings` に格納し、その他の診断テキストは標準エラー出力（`stderr`）へ送る。

`reifu worktree sync-root` では bare ルート直下の `.reifu.lock` を取得し、生成した設定の同期状態を同じルートの `.reifu.state.json` に保存する。

`worktree add` は CLI から `internal/worktree` に設定処理をコールバックとして渡す。新ワークツリーで既存のリンク構築と設定同期を使い、信頼が有効なら `reifu trust` と共通の登録処理を呼ぶ。Git 操作、コピー、フックとエディタの起動は `internal/worktree` が担当する。

## **4.5 テンプレートデリミタの衝突回避とデータ制約**

* 生成対象の Markdown や JSON/TOML テンプレート内には `{{ ... }}`（GitHub Actions や Go template のサンプルコード）が含まれるため、`text/template` のデリミタを **`[[` と `]]`** に変更してパースする（例: `[[ .ProjectName ]]`、`[[ .Year ]]`）。
* テンプレートへ渡すコンテキストはファイル操作や環境参照などのメソッドを持たないプレーンなデータ構造体（`TemplateData`）のみに限定する。
* ADR の README は `RenderWithOptions` の `Docs` が有効なときだけ固定の相対パスで生成対象に含め、ほかの雛形と同じリンク衝突・ルート境界・既存ファイルの事前検査を通す。プロジェクト名は見出しにデータとして展開する（仕様 036）。
* **`CORE.md.tmpl` の標準コマンド一覧**: `Makefile` 等の外部タスクランナーに依存せず人間と AI が共通手順を参照できるよう、`CORE.md.tmpl`（`## Development commands`）にはプリセット別（`go-cli` / `ts-web` / `minimal`）の **セットアップ（インストール）→ 実行 → Lint/フォーマット → テスト → ビルド** コマンド一覧を言語標準コマンドで必ず展開し、各プリセットの `.reifu.jsonc`（`allow_commands` / `verify_command`）と整合させる。

## **4.6 `reifu run` の子プロセス・ロック・再開の制約**

* **ロック**: `reifu run` は `.reifu/run.lock`（`fsx.WithNamedFileLock`）を使い、`.reifu.lock` とは独立させる。子エージェント内の `reifu sync` / `reifu hook verify` は `.reifu.lock` を取るので競合しない。ラン実行中のロックは OS ロックで生存判定されるため、5 秒を過ぎても他プロセスに回収されない。`reifu phase mark` / `unmark` も同じ `.reifu/run.lock`（短いタイムアウト）を取得してラン実行中の競合を拒否し、読み取り専用の `reifu phase list` はロックを取らずに動作する。
* **子プロセスツリーの終了**: タイムアウトや Ctrl+C では、直下の子だけでなくプロセスツリー全体を止める（`sysenv.KillTreeOnCancel`）。Windows では `claude` / `codex` / `gemini` が `.cmd` シム（`cmd.exe` → `node`）であることが多く、直下の子だけを止めると本体が作業ツリーの編集を続けてしまう。Windows は `taskkill /T /F`、Linux / macOS はプロセスグループ（`Setpgid`）への `SIGKILL` で止める。制限付きアカウント（サンドボックス用ユーザー等）では、自分が起動したプロセスでも `taskkill` がアクセス拒否になることがあるため、失敗時は Toolhelp スナップショットで子孫を辿って `TerminateProcess` し、最後に直下の子を止める。PID 再利用で無関係なプロセスを止めないよう、親より前に作成されたプロセスは子孫とみなさない。
* **エージェントのパス解決**: `runner.agents` の先頭要素は、名前だけなら `PATH` から探す。相対パス（`./scripts/agent` 等）は、エージェントの作業ディレクトリと同じプロジェクトルートを基準に解決する。
* **再開時の作業ツリー**: `--resume` でも未コミット変更の検査は省かない。失敗したステップが残した変更をそのままコミットしないよう、確認した上で `--allow-dirty` を付けて再開する。再開時の `no_review` / `no_commit` は `.reifu.run.json` に記録した値を使う。
* **実行対象の選択と台帳更新**: 既定の `reifu run`（`selectPendingPhases`、`--force` なし）、`status --json`（`InspectStatus` の `runner.pending_phases`）、および `reifu phase list`（`ListPhases`）は共通の判定処理（`decidePhases`）を使い、Git 管理の台帳 `prompts/phases/completed.json`（時刻 `at`）と全ラン履歴（`.reifu.run.json` および `.reifu/runs/<run_id>/run.json`、同一 `run_id` はチェックポイント優先、`started_at` 降順・同値は `run_id` 降順）のうち新しい方で各フェーズの完了状態を決定する（大文字小文字非区別、同値は台帳優先）。破損した `run.json` は停止せずスキップする（`run` は stderr に 1 行ずつ警告、`status` は無警告）。破損した台帳は `status` では飛ばし、`run` と `phase` は上書き防止のため Exit 1 とする。既定の `reifu run` は選んだ範囲の未完了フェーズだけを実行・記録し、`--force` 指定時のみ完了済みフェーズも再実行する。ランの各出力と終了コマンドは、その記録を共通の集計元とする。フェーズ完了時は `prompts/phases/completed.json` をアトミック更新し（台帳未存在時は先にラン履歴から `source: "history"` を取り込む）、そのフェーズの最後のコミット（レビュー修正コミット、`--no-review` 時は実装コミット）に含める。`reifu phase mark` / `unmark` は `git commit -- prompts/phases/completed.json` で台帳ファイルのみを単独コミットし、作業ツリー内の他変更には触れない。
* **コミット済みチェックポイント**: コミット直前に `commit_base`（その時点の HEAD）を保存する。コミット後・状態保存前に中断された場合、再開時に HEAD の親とコミット件名が一致すればそのコミットを再利用し、二重コミットしない。
* **通知** — ランナーは `--notify` と `runner.notify` から通知のタイミングを決め、`internal/sysenv` が本文をサニタイズして OS ごとの通知を送る。Windows は MessageBeep と OSC 9、macOS は端末ベルと `osascript`、Linux / WSL2 は端末ベルと `notify-send` を使う。端末向けの出力は標準エラーが端末の場合に限る。Windows の OSC 9 は、コンソールの VT 処理（`ENABLE_VIRTUAL_TERMINAL_PROCESSING`）を有効にできた場合だけ書き込み、書き込み後に元のモードへ戻す（旧コンソールにエスケープが生のまま表示されるのを防ぐ）。通知処理はベストエフォートで、外部コマンドは最大 3 秒で打ち切る。`--dry-run`、`CI`、`REIFU_NO_NOTIFY` は通知を抑止する。

* **終了コマンド** — CLI が `--on-finish` を `REIFU_ON_FINISH` より優先し、ラン開始前に引数と実行ファイルを検査する。ランナーは開始済みのランについて結果を確定し、CLI が最終出力を書いたあとにプロジェクトルートでコマンドを 1 回実行する。Windows のバッチ起動とプロセスツリーの停止は `internal/sysenv` が担う。終了コマンドの出力と警告は標準エラーへ送り、最大 60 秒または待機中の割り込みで打ち切る。ランを中止する最初の割り込みのあと、コマンドの起動までに重ねて来た割り込みは無視する（中止したランでもコマンドを実行するため）。完了コマンドの成否にかかわらず reifu はランの終了コードを返す。

## **4.7 ADR（アーキテクチャ決定記録）**

### ADR-001: 引数プロンプト差し込み（`{prompt}`）と長文プロンプトのファイル退避

* **背景**: Antigravity CLI（`agy` 1.5.18）の `--print` / `-p` / `--prompt` はフラグ値としてプロンプト文字列を受け取り、標準入力（`stdin`）から生 Markdown を読まない（`--input-format stream-json` は独自 NDJSON を要求する）。一方、Windows の `CreateProcessW` にはコマンドライン全体で 32,767 UTF-16 コード単位の上限があり、レビュープロンプト（`prompts/review.md`＋差分サマリー）や長大なフェーズ仕様書は上限に達しうる。Linux でも 1 引数あたり `MAX_ARG_STRLEN`（128 KiB）の制約がある。
* **決定**:
  1. `runner.agents` の `argv[1:]` に `{prompt}` を含む場合、シェルを介さず `exec.CommandContext` の引数要素へプロンプト本文（BOM 除去・LF 正規化）を展開し、`cmd.Stdin` は `nil` とする。`argv[0]` への `{prompt}` 配置はバリデーションで拒否する。
  2. Windows 互換エスケープ後のコマンドライン長（UTF-16 コード単位、NUL 終端含む）を全 OS 共通で算出し、**24,000 UTF-16 コード単位**を超える場合は本文を `.reifu/runs/<run-id>/<phase>_<step>_prompt.md` へアトミック書き出しした上で、`Read the full instructions from <path> and follow them completely.` という短い指示文を `{prompt}` へ展開する。退避後なお 32,767 単位を超える場合のみ明確なエラーとする。
* **採用理由**: 上限超過時にエラー停止する案に比べ、規模の大きいフェーズやレビュー差分でも自動実行が途中で破綻せず完走できる。`.reifu/runs/<run-id>/` はプロジェクトワークスペース配下かつ Git コミット対象外であり、`.gitignore` 配下であっても `agy` から追加権限なしで読み取れることを実機で確認済みである。また全 OS 共通のしきい値（24,000 UTF-16 単位 ≒ 最大約 72 KiB UTF-8）にすることで、Windows の 32,767 上限と Linux の 128 KiB 引数上限の双方を余裕をもって回避しつつ、CI 上でのテスト挙動を決定的に保てる。

### ADR-002: `agy` のヘッドレス実行モード（`--mode accept-edits`）と `--settings` によるセッション権限適用

* **背景**: 公式仕様および `agy` 1.5.18 実機検証の結果、`agy` はプロジェクト内の `.gemini/settings.json` を読み込まず、永続設定はグローバルの `~/.gemini/antigravity-cli/settings.json`（および `~/.gemini/config/projects/`）のみである。また `--mode auto` はビジネス／エンタープライズアカウントやターミナルサンドボックス非対応環境では利用できず `default` モードへフォールバックする。さらにヘッドレス実行では `permissions.allow` に合致しないコマンド実行が自動拒否される。
* **決定**:
  1. 内蔵 `agy` の既定起動引数を `["agy", "--mode", "accept-edits", "--print={prompt}"]` とする（`--dangerously-skip-permissions` は既定にしない）。
  2. `.reifu.jsonc` の `permissions` にルールが存在する場合、`reifu run` が `internal/compiler.CompileAgySettings` で `.reifu/runs/<run-id>/agy-settings.json` を生成し、`--settings <path>` で当該セッションにのみ渡す（`runner.agents.agy` でカスタム定義した場合はユーザー指定引数を改変しない）。
  3. コマンドルールは `agy` の POSIX 語プレフィックス一致と Windows 行全体 `regex:` 一致の双方で機能するよう `command(...)` と `command(regex:...)` へ変換し、`deny_commands` が `Deny > Ask > Allow` の優先順位で確実に効くようにする。`deny_paths` は `read_file(...)` がパスプレフィックス一致であるためリテラルパスのみ出力する。
* **採用理由**: `reifu` の「薄いグローバル・自己完結型ローカル」原則を厳守して `~/.gemini/` を一切書き換えず、`reifu sync` の管理対象ファイルやドリフト面も増やさずに `.reifu.jsonc` の `allow_commands` / `deny_commands` / `deny_paths` をそのまま `agy` のヘッドレス実行へ反映できるため。また `--mode accept-edits` を採用することで、アカウント種別やサンドボックス有無に依存せずワークスペース内のファイル編集を自動承認しつつ、コマンド実行は明示的な `allow` / `deny` ルールで安全に制御できる。

### ADR-003: `agy` の `--output-format stream-json` 解析によるサイレント失敗検知とエージェント非依存の空実行ガード

* **背景**: `agy` 1.5.18 のヘッドレスモードでは、未許可コマンドが自動拒否されて何も作業せずに終了しても、プロセス終了コードが `0` かつ `status: "SUCCESS"`（`response: ""`・`denied_actions` あり）で返るため、終了コードのみの監視では空のフェーズがすべて `completed` と誤認される。
* **決定**:
  1. 内蔵 `agy` の既定引数に `--output-format stream-json` を付与し、`internal/runner/agy_output.go` で `stdout` の NDJSON をリアルタイム解析する（`--output-format json` のカスタム指定も同様に終端エンベロープを解析する）。人間向けログ（`<phase>_implement.log`・`<phase>_review.md`・進捗表示・`--stream-json` の `log` イベント）には生 JSON を流さず、`[tool] ...` の 1 行要約と `text_delta` / `response` 本文のみを出力する。
  2. プロセス終了コードが `0` であっても、次のいずれかに該当する場合はステップを `failed` にして停止する（既存の `--resume` で同一ステップからやり直し可能）:
     * 終端の `result` イベントが欠落している（途中切断・壊れた JSON のみ等）
     * `result.status != "SUCCESS"`
     * `result.denied_actions` が非空、または `step_update` でヘッドレス自動拒否（`headless_auto_deny`）が検出された
     * `result.response` が空白のみ（空レスポンス）
     * ※ `deny_commands` による明示拒否（`Matches user-configured deny rule.`）は `result.denied_actions` に含まれず、エージェントが拒否に従って正常完走（`status == "SUCCESS"` かつ非空 `response`）した場合は失敗扱いしない。
  3. 壊れた JSON 行・途中切断・未知のイベント種別でもパニックせず安全に処理する（未知イベントは無視、終端 `result` 欠落時は明確なエラー）。
  4. **エージェント非依存の安全策**: Git リポジトリ上の実装ステップ（`implement`）において、エージェントが終了コード `0` で終了したにもかかわらず「作業ツリー差分なし・HEAD 未更新・エージェント出力も完全空（空白のみ）」のすべてを満たす場合は `failed` とする。一方、正当な差分ゼロフェーズ（既に要件充足・確認のみ等）ではエージェントが応答テキストを返すため、出力が非空であれば正常完了を許容する。
* **採用理由**: `--output-format json` と比較して `stream-json` は終端 `result` に加えてリアルタイムの `step_update`（ツール名・`CommandLine`・成功/拒否状態・`text_delta`）を得られるため、進捗可視化・ハートビート維持・正確なコマンド抽出を同時に満たせる。また差分ゼロ＋出力ゼロの組み合わせのみを全エージェント共通の失敗条件とすることで、正当な差分ゼロフェーズの誤停止を避けつつサイレント異常終了を捕捉できる。

### ADR-004: フェーズ別コマンド履歴（`<phase>_commands.json`）の記録と拒否コマンド提示

* **背景**: ヘッドレス実行が権限不足で止まった際、`agy` の `--output-format json` の `denied_actions` にはツール種別（`command` / `Bash`）しか含まれず、どのコマンドを `.reifu.jsonc` の `permissions.allow_commands` に追加すべきか利用者が判別できない。
* **決定**:
  1. `agy` の `stream-json` `step_update`（`tool_info.parameters.CommandLine` 等）から実行・拒否されたコマンドを抽出し、フェーズごとに `.reifu/runs/<run-id>/<phase>_commands.json` へアトミック保存する（`--output-format json` 等でコマンド文字列が取れない場合は `result.denied_actions` のツール名／アクション名をフォールバック記録する）。
  2. `denied_by` で許可不足の自動拒否（`headless_auto_deny`）と明示拒否ルール（`deny_rule`）を区別し、`headless_auto_deny` に該当したコマンドのみを `PhaseRunRecord.denied_commands`・`RunEvent.denied_commands`（`phase_failed` / `run_failed`）・`summary.md`・`reifu logs` / `reifu logs --json` および停止時エラーメッセージへ「`permissions.allow_commands` に足す候補」として表示する（`deny_commands` で意図的にブロックしたコマンドは許可候補に出さない）。
  3. 記録をもとに `.reifu.jsonc` へ許可を自動追記することはしない（追加判断はユーザーに委ねる）。
  4. **他エージェントのスコープ**: 内蔵の `claude` / `codex` / `gemini` は既定でプレーンテキスト出力のためコマンド抽出は現時点では `agy` のみ対象としつつ、`<phase>_commands.json` のスキーマは `agent` フィールドを持つ汎用構造として将来の拡張に備える。
* **採用理由**: `--log-file` 等の外部ログ解析に依存せず、`agy` 公式仕様の `stream-json` `tool_info.parameters.CommandLine` からゼロ外部依存かつクロスプラットフォームで正確なコマンドを取得できるため。また許可の自動昇格を行わないことで `reifu` のセキュリティ境界を維持しつつ、`reifu logs` → `.reifu.jsonc` 追記 → `reifu run --resume` の最短復旧ループを実現できる。

### ADR-005: プリセット既定の権限方針（`allow_commands: ["*"]`＋強化 `deny_commands`）と `--strict` 切替

* **背景**: ヘッドレス連続実行（`reifu run`）ではビルド・テスト以外にも `ls` / `mkdir` / `rg` / `git status` 等の補助コマンドが多用されるため、厳格ホワイトリストを既定にすると `agy` や Gemini CLI で頻繁に停止・調整が必要になり実用性を損なう。一方で高リスクな不可逆操作（`git push`・`git reset --hard`・`git clean`・`git checkout --`・`git branch -D`・`rm -rf`・Windows の `Remove-Item -Recurse` / `rd /s` / `rmdir /s` / `del /s`）は全環境で確実に抑止したい。
* **決定**:
  1. 全内蔵プリセットの既定を `"allow_commands": ["*"]`＋クロスプラットフォーム強化 `deny_commands`（Git 破壊系＋Unix `rm -rf`＋Windows 再帰削除系）とする。
  2. 各プリセットに従来の個別コマンド許可リストを `permissions.strict_allow_commands` として保持し、`reifu new --strict` / `reifu init --strict` 指定時のみ `allow_commands` へ展開する（生成される `.reifu.jsonc` には `strict_allow_commands` を出力せず `version: 1` スキーマを維持）。
  3. `agy` 向け `deny_commands` コンパイル（`internal/compiler/agy.go`）では、Windows の大文字小文字非区別コマンド（`Remove-Item` / `rd` / `rmdir` / `del` / `erase`）にトークン単位の `(?i)` を付与し、`remove-item -recurse` や `RD /S` のような表記揺れも確実に拒否する（`git branch -D` は安全な `-d` と区別するため大文字小文字を維持）。
* **既知の制約**: Windows の `agy` では `echo hi && git push` のように連結されたコマンドが単一行マッチへフォールバックする場合があり、先頭一致の `deny` ルールだけではすり抜けうる。不可逆なリモート反映を防ぐにはリモート未設定・認証分離・`--strict` の併用を推奨する。

### ADR-006: 完了済みフェーズの判定を全ラン履歴へ拡大（2026-11-29）

* **背景**: 005 実装時点では `run --skip-completed` と `status --json` の `runner.pending_phases` が最新チェックポイント（`.reifu.run.json`）のみを参照していたため、`--from` や `--phase` で一部フェーズだけを実行したあとに過去のランで完了済みのフェーズまで未完了扱いになり、コンパニオン（shikiban）の既定実行で過去フェーズが再実行される問題が起きた。
* **決定**:
  1. `internal/runner` に共通の履歴解決処理（`loadRunHistory` / `completedPhasesFromHistory`）を設け、`.reifu.run.json` と `.reifu/runs/<run_id>/run.json` の全記録を集約する。同一 `run_id` はチェックポイントを優先し、`started_at` 降順・同値は `run_id` 降順（`ListRuns` と同一順序）で並べ、各フェーズを含む最も新しいランの `status == completed` のみを完了済みと判定する（大文字小文字非区別、全フェーズ確定時点で走査終了）。
  2. 006 の実装当時の `carryCompleted`（`run --skip-completed`、009 で廃止）と `InspectStatus`（`runner.pending_phases`）の双方をこの共通処理へ統一する。`runner.latest_run` の決め方は変えない。
  3. 読めない・壊れた `run.json` で停止せずスキップし、呼び出し側で警告出力の有無を切り替えられるようにする（`run` は stderr に 1 行ずつ警告、`status` は無警告のベストエフォート）。初回保存前の `run.json` 未作成は警告なしで飛ばす。既存の `ListRuns` は厳格エラーのまま変更しない。
* **採用理由**: 既存のフラグ・終了コード・JSON スキーマを保ちながら、`--from` / `--phase` と `--skip-completed` を混在させた運用でも正確な未完了フェーズ一覧と引き継ぎを実現できる。また判定ロジックを 1 箇所に集約することで `status` と `run` の挙動の不一致を防げる。

### ADR-007: フェーズ完了台帳（`prompts/phases/completed.json`）の設計とコミット方針（2026-11-29）

* **背景**: 006 で全ラン履歴（`.reifu.run.json`・`.reifu/runs/<run_id>/run.json`）から完了済みフェーズを判定できるようにしたが、ランの記録はログが大きいため Git 管理外としている。その結果、`git clone` し直した環境や別 PC ではランの記録が空になり全フェーズが未完了扱いになるほか、ランナー導入前や手動実装したフェーズを完了扱いにする手段・誤操作を取り消す手段もなかった。
* **決定**:
  1. **台帳を Git に入れる**: `prompts/phases/completed.json` に各フェーズの `status`（`completed` / `pending`）・`at`（UTC 秒精度）・`source`（`run` / `manual` / `history`）・任意の `run_id` のみを記録し、Git の追跡対象とする（`runtimePaths` に含めない）。フェーズ一覧は `prompts/phases/*.md` のみから読むため台帳がフェーズとして誤認されることはない。
  2. **コミット SHA やログパスを台帳に書かない**: 台帳は完了・未完了の判定に必要な最小限の情報だけを持ち、コミット SHA や `.reifu/runs/` 配下のログパスは記録しない。
  3. **ラン時の台帳書き込みをフェーズの最後のコミットに含める**: ランでフェーズが完了したら、台帳更新をレビュー修正コミット（`--no-review` 時は実装コミット）に含めてコミットする。レビューでのコード修正がなくても台帳の更新によりそのコミットが作られる。
  4. **手動操作と初回取り込み**: `reifu phase list / mark / unmark` を追加し、`mark` / `unmark` は `git commit -- prompts/phases/completed.json` で台帳ファイルのみを単独コミットする。台帳未存在時の初回書き込みではラン履歴から完了済みフェーズを `source: "history"` で自動取り込みし、同じコミットに含める。
* **採用理由**:
  * **台帳を Git に入れる理由**: リポジトリの clone 直後や別 PC でも完了状態がそのまま引き継がれ、`run --skip-completed` や `status --json` の `pending_phases` が既存フェーズを誤って再実行しなくなるため。また手動実装フェーズの記録や `unmark` による訂正もチーム／環境間で共有できる。
  * **コミットの SHA を書かない理由**: 自身のコミットに自分の SHA を入れることは循環参照で不可能であり、実装コミット SHA だけを書いても rebase・cherry-pick・amend のたびに不整合が生じる。さらに Git に入れる中身を最小限かつキー昇順に保つことで、差分とマージコンフリクトを最小化できるため（詳細なコミットやログの参照はローカルのラン記録に委ねる）。
  * **フェーズの最後のコミットに含める理由**: フェーズ完了のたびに台帳専用の余分なコミットを増やさず、そのフェーズの最終成果物と完了記録を 1 コミットにまとめられるため。これにより Git 履歴が簡潔になり、`git revert` や履歴追跡もフェーズ単位で自然に対応する。

### ADR-008: ラン終了コマンドの指定元と実行順序（2026-11-29）

* **指定元** — 利用者が起動時に指定する `--on-finish` と `REIFU_ON_FINISH` に限定する。リポジトリに保存される `.reifu.jsonc` で指定できると、clone したプロジェクトの作者が選んだコマンドが利用者の環境で実行されるため。
* **実行順序** — 状態の保存、終端イベントまたは最終 JSON の書き出し、終了コマンドの順に処理する。コマンドが遅くてもコンパニオンは終端イベントを受け取った時点で結果を表示でき、保存済みの状態を参照できる。

### ADR-009: ランの記録を実行対象に限定（2026-11-29）

* 完了済みフェーズの書き写しを廃止する。書き写しただけのランが履歴上の最新実行になり、台帳への取り込みやフェーズ一覧の `run_id` と時刻が実際の実行元を指さなくなるため。
* プロジェクト全体は `reifu phase list` で確認する。台帳と全ラン履歴から完了状態を判定し、完了と判定されたフェーズについて、最新の実行記録も完了なら実装・レビューコミットを表示する。ラン単位の件数はそのランの記録から集計する。
* 1.0 より前のため既存のランと台帳は自動移行せず、必要な場合の手動修正手順を HOWTO に記載する。

### ADR-010: コミット前と未 push 履歴の機密チェック（2026-11-29）

* Git の差分と Go 標準ライブラリで検査を実装し、各 OS で別のスキャナーの導入や更新を必要とせず、検査データをローカルに保つ。
* 追加行と追加ファイル名を対象とし、既存の内容や削除された行が今回のコミットを妨げるのを避ける。履歴検査では各コミットを第一親と比較する。後続のコミットで削除された値も追加時点の差分に残る。
* ランとフックでは `scan` を変更すると停止する。利用者がラン外で変更を確認してコミットした許可リストを使うことで、エージェントが同じ差分で検査対象を除外できなくする。
* CLI 出力、ログ、コンパニオンに渡す結果では値を伏せる。検査結果の保存や共有で秘密情報が再露出するのを防ぐ。ランの `secret_scan_failed` イベントには件数だけを渡す。

### ADR-011: 内蔵プリセットのネットワークを既定で許可（2026-11-29）

* 依存キャッシュのない環境でも初回ランでパッケージを取得できるよう、全内蔵プリセットで `sandbox.network_access: true` を明示する。破壊コマンドは `deny_commands` で制限し、Codex の書き込み範囲は `workspace-write` で制限する。
* 既存プロジェクトのネットワーク方針を維持するため、正本の自動移行は行わず、キー省略時は `false` のままにする。利用者が `reifu sandbox network on|off` で明示的に切り替える。
* 正本の更新と通常の同期を同じプロジェクトロック内で行う。ドリフトや衝突で同期が止まっても利用者が指定した値を正本に残し、通常の同期と同じ方法で解消できるようにする。

### ADR-012 — 版の確認と手動更新（2026-11-29）

* 実行ファイルの交換は利用者が明示した `reifu update` に限る。ラン中にエージェントが呼ぶ `reifu hook verify` の挙動が変わるのを防ぎ、利用者が更新時点を把握できるようにする。内蔵プリセットでは `reifu update*` を拒否する。
* shikiban の初回導入と同じく、配布物は同じ Release の `checksums.txt` にある SHA-256 と照合する。配布済みのチェックサムで取り違えや破損を検知でき、署名用の鍵配布や信頼設定を導入せずに初回導入と検証方式をそろえられる。検証範囲は同じ Release 内のチェックサムとの一致までとする。
* 通知は `run`、`status`、`sync`、`new`、`init` の対話実行終了時に限る。機械出力（`--json`、`--stream-json`、`status --quiet`）、`hook`、`CI` が空でない場合、`REIFU_NO_UPDATE_CHECK=1`、比較不能な版、stderr が端末以外の場合は通信も通知も省く。失敗を含む確認結果と時刻を `os.UserCacheDir()/reifu/update-check.json` に保存し、次の確認まで 24 時間空ける。
* Windows の `reifu.exe.old` は次回起動時の削除に失敗すると残る（古い reifu のプロセスが動いている間など）。残ったままだと次の更新の名前の変更が失敗し続けるため、`reifu update` は交換の前に残っている `.old` を消し、消せなければ何も置き換えずに「動いている reifu を終了して再実行」を案内する。
* HTTP とアーカイブ処理は `internal/app`、実行ファイルの交換・復元および Windows の次回起動時のバックアップ削除は `internal/fsx`、端末と導入元の判定は `internal/sysenv` が担当する。取得先と HTTP クライアント、通知の時計とキャッシュ位置を差し替え、ローカルの HTTP サーバーと一時ディレクトリだけで検証する。
* Release の取得は HTTPS に限定し、Go 標準のプロキシ設定に従う。Release JSON の上限は 1 MiB、待ち時間は明示確認で 10 秒、対話実行の通知で 3 秒とする。

### ADR-013 — Codex の起動設定とプロジェクトの信頼（2026-11-29）

* Codex は未信頼のプロジェクトの `.codex/config.toml` を読み飛ばす。組み込みランナーは正本のサンドボックスモード、ネットワーク可否、承認ポリシーを `-s` と `-c` で直接渡し、信頼状態にかかわらずランに適用する。
* プロジェクトの rules は同じ起動引数で渡せないため、未信頼時は stderr で適用されないことと信頼登録の手順を知らせる。
* 信頼登録は利用者の設定に残り、以後の Codex セッションにも影響する。書き込みは明示的な `reifu codex trust` に限定し、既存設定のバックアップを取る。明示的な `untrusted` は利用者が Codex の設定で変更する。
* `internal/codextrust` は `CODEX_HOME` または利用者のホームから設定を解決し、パス解決とアトミック書き込みに `sysenv` と `fsx` を使う。設定パス、読み取り、書き込みはテストで差し替えられる。
* 通常は設定の末尾にプロジェクト表を追加する。対象の表がすでにあり `trust_level` がない場合は、TOML の表を重複させないよう既存の表にキーを追加する。

# **5\. エージェントディレクトリ存在判定ポリシー**

* `reifu sync` 実行時、`.reifu.jsonc` の `agents.targets` に含まれる各エージェント（`claude`, `codex`, `gemini`）について、プロジェクト直下の対応ディレクトリ（`.claude/`, `.codex/`, `.gemini/`）の存在を確認する。
* ディレクトリが存在しない場合:
  * `agents.create_missing == false`（デフォルト）かつ `--create` フラグ未指定であれば、**未導入・不要エージェントとみなしてエラーにせず静かにスキップ**する（`status` では `SKIPPED` と表示）。
  * `reifu init` 実行時は `--no-settings` が指定されない限り、指定されたターゲットのディレクトリと設定ファイルを初期生成する。

# **6\. テスト戦略**

1. **ユニットテスト（メモリ・一時ディレクトリ駆動）**:
   * `internal/model`: 全バリデーション（`version`、`preset` パストラバーサル拒否、`links.targets` 境界、`danger-full-access` × `approval_policy=never` 拒否、改行・制御文字拒否）の網羅テスト。
   * `internal/jsonc`: コメント（行・ブロック・文字列内の擬似コメント）、トレイリングカンマ、不正構文エラー行番号、および `edit.go` のコメント保持配列挿入（空配列・末尾カンマ・インラインコメント・1行配列・特殊文字エスケープ）の網羅テスト。
   * `internal/compiler`: `.reifu.jsonc` から Claude JSON / Codex TOML / Gemini JSON への変換、既存カスタムキー・TOML コメント保持、3-way diff による `allow` / `deny` / `deny_paths`（`Read`/`Edit`、旧 `Write` の移行除去含む）/ `hooks` の追加・更新・削除反映、OS 別 `verify_command` 解決、TOML インジェクション耐性のテスト。
   * `internal/syncer`: 全状態（`STATE_MISSING`, `IN_SYNC`, `MASTER_UPDATED`, `DRIFTED`, `CONFLICT`, `SKIPPED`）の判定、`--import` 逆取り込みラウンドトリップ、危険コマンドおよび `deny_commands` 衝突ガードのテスト。
2. **ファイルシステム・リンク結合テスト (`t.TempDir()`)**:
   * `os.SameFile` を使ったハードリンク作成・冪等再実行・異なるファイル存在時の非破壊保護・`--force` 上書きの検証。
   * 擬似 `EXDEV` エラー注入による `auto` モードのフォールバック挙動の検証。
   * `ValidateWithinRoot` による `..` パストラバーサルおよびプロジェクト外シンボリックリンク追従の拒否検証。
3. **CLI E2E テスト（全テスト `t.TempDir()` 完結）**:
   * `init` → `status`（通常・`--json`・`--quiet`）→ 外部編集シミュレート → `sync`（Exit 2 検証）→ `sync --import` → `.codex` / `.gemini` への反映確認 → `CLAUDE.md` ハードリンク破壊後の `link --check`（Exit 3）→ `link --force` 修復までの一連ワークフローテスト。
   * `.reifu.state.json` 削除状態（`git clone` 直後シミュレート）からの `status --quiet`（Exit 2）および `reifu sync` ベースライン復元テスト、ならびに `.reifu.jsonc` 内の `//` コメントが `reifu sync --import` 後も保持されることの検証。
   * `preset list` / `preset export` の DI された一時設定ディレクトリ上での動作確認。
   * `CGO_ENABLED=0 go build ./cmd/reifu` および `go test -race ./...` によるデータ競合ゼロ検証。

## コンパニオンとのプロセス連携

コンパニオンは `reifu` をサブプロセスとして起動し、標準入出力と終了コードを扱う。`preset list`、`sync`、`link`、`new`、`init`、`status`、`logs`、`run`、`phase`、`scan`、`version`（`--check` を含む）、`update` の `--json` は標準出力に単一の JSON 値を返す。`sync` とセットアップの警告は JSON の `warnings` で取得できる。`link --check --json` の Exit 3 でも検査結果を読める。`sandbox network --json` はネットワークの現在値と、正本の変更および同期の有無を返す。ダッシュボードは `status --json` の `sandbox` と、`run_started` / `run_plan` の `network_access` を参照できる。`status --json` の `runner` からは Git 状態、フェーズ、エージェントの検出結果、最新ランを取得する。Git 検査の上限は 5 秒で、最新ランは読み取りに成功した場合に返す。

shikiban は `version --check --json` で版を確認し、利用者が選んだ場合に `update --json` で更新する。ラン中は更新を呼ばず、ランのプロセス終了を待つ。レスポンスと終了コードは [コンパニオン API](02_data_modeling.md#コンパニオン-api-のレスポンス) を参照。

Codex の信頼表示には `status --json` の `codex.trust` と、`run_started`、dry-run の `run_plan` の `codex_trust` を使う。信頼登録が選ばれたときは `codex trust --json` を起動する。

`run --stream-json` は `--json` と排他で、進捗と正規化済みエージェント出力を NDJSON で送る。ログファイルへの保存は継続する。イベント書き出しを直列化し、ロック取得順は `agentStream.mu` → `execution.eventMu` とする。標準出力の読み手が止まると、エージェント出力の書き込みにも背圧がかかる。親プロセスは標準出力と標準エラーを並行して読み続ける。端末通知のフォールバックは標準エラーに送り、ランサマリ書き込み失敗などの警告テキストはストリーム時に破棄する。

終端イベントは 1 ラン 1 行で、ランナーが送出前に失敗したときは CLI が `run_failed` を補う。フォールバックはブロックによる Exit 2 で `blocked`、それ以外で `failed`。各行に `elapsed_ms` があり、`heartbeat`、`step_completed`、`phase_completed`、`phase_failed` 以外では `0` になる。`implement_commit` / `review_commit` から再開したステップは `commit` / `step_completed` のみを発行する。フィールドの詳細は [データモデル](02_data_modeling.md) を参照。

`--cancel-on-stdin-eof` を有効にする親プロセスは、実行開始時に stdin のパイプを開いたままにする。親が書き込み側を閉じると、ランのコンテキストがキャンセルされ、子プロセスツリーを停止してチェックポイントを保存する。開始前に stdin が閉じていれば即キャンセルされ `run_failed` が出る。このフラグは dry-run では無効。ラン完了後、stdin の読み取り goroutine は `Read` が戻るか CLI プロセスが終了するまで残る。キャンセルとタイムアウトはともに `failed` で、`error` はそれぞれ `context canceled` / `context deadline exceeded` を含む。

Windows では、状態ファイル（`.reifu.run.json` / `run.json`）のアトミック置換中に読み取ると、一時的な共有違反（`ERROR_SHARING_VIOLATION`）やアクセス拒否が起こる（Phase 6 の race テストで `TestFollowLog` が一度失敗した原因の候補）。ランナーの読み取りは `fsx.OpenRegular` を通し、書き込み側と同じ指数バックオフ（最大 5 回）で再試行する。実行中のランを `status --json` や `logs -f` で読んでも、`runner.latest_run` が一時的に抜けにくい。再試行を使い切った場合だけ、ベストエフォートとして `latest_run` を省略する。

### ADR-014 — プリセットは Phase 0 のあとで利用者が切り替える（2026-11-29）

* 作る時点では何を作るかが決まっていないので、`minimal` で作って Phase 0 で決める流れを用意する。勧めは `docs/design/01_project_overview.md` の `<!-- reifu:preset=<name> -->` に残し、設計書と一緒にレビュー・コミットできるようにする。
* プリセットは許可コマンドと検査のコマンドを決めるので、エージェントには切り替えさせない（`reifu preset apply*` を全プリセットの `deny_commands` に入れる）。切り替えは利用者が `reifu preset apply` で行う。
* 切り替えで変えるのはプリセットで決まるキーだけにし、利用者が決めた `sandbox`・`scan`・`runner`・エージェント・リンクは残す。`deny_commands` は安全側に合わせる。整形し直すとコメントが消えるので、元の設定を `.reifu.jsonc.bak` に保存する。
* `CORE.md`（古い構成では `AGENTS.md`）は Phase 0 以降に利用者やエージェントが書き足すので、`## Development commands` の節だけを置き換える（ADR-027）。プロンプトは生成したときと同じ中身のときだけ描き直す。

### ADR-015 — 共通の決まりにエージェントごとの追加を足す（2026-11-29）

* Codex の Windows サンドボックスの中では Electron の `sandbox: true` が起動できず、サンドボックスのない Claude Code では起動できる。エージェントの違いに合わせるため、共通の `AGENTS.md`・`.reifu.jsonc` は変えずに、`docs/agents/<agent>.md`（命令）と `agents.overrides`（制限）を足す。`CLAUDE.md`・`GEMINI.md` のハードリンクは変えない。
* 2026-11-29 にこの PC で確かめた書き出し先: Claude Code 2.1.332 は `.claude/rules/*.md` を `claude -p` でも、信頼していないフォルダーでも読んだ。Antigravity 1.5.20 は `.agents/rules/*.md` を、front matter の `trigger: always_on` があるときだけ headless で読んだ（ないと読まない）。
* Codex は `.codex/config.toml` の `developer_instructions` で足せるが、プロジェクトを信頼していないと読まれず（ADR-013）、64 KiB までの文字列を TOML に埋めて管理することになる。Gemini CLI 0.71.1 はこの PC では Gemini Code Assist の終了で動かず確かめられなかった。このため Codex と Gemini CLI は、ランのプロンプトの最後に足す。対話で起動したときには効かない。
* 上書きは追加を基本にし、共通の deny は外せないようにする。許可を外す（`remove_allow_commands`）のは、そのエージェントに危ないコマンドを止めたいときの補助に限る。
* 書き出したファイルは skills・Codex の rules と同じく、記録した SHA-256 と違えばドリフトとして止める。`docs/agents/` は利用者の文書なので、`reifu init --force` でも上書きしない。
* Gemini CLI 0.71.1 は、信頼していないフォルダーでは headless の起動を拒否した（`Gemini CLI is not running in a trusted directory`）。信頼は別の仕様で扱う。

### ADR-016 — 利用の上限はアカウントごとに 1 か所に残す（2026-11-30）

* 上限はプロジェクトではなくアカウントのものなので、プロジェクトの `.reifu/` ではなく、更新の確認と同じユーザーのキャッシュのフォルダー（`reifu/agent-limits.json`）に残す。ほかのプロジェクトやコンパニオンからも同じ値が見える。
* 各サービスに残りの量を問い合わせず、エージェントが出すメッセージから読む。手元のログで確かめた 3 つの形だけを読み、確かめていない形（日付の付いた週の上限など）は時刻の分からない上限にして、利用者が `reifu limits clear` で解除する。課金でリセットしたときも同じコマンドを使う。
* Claude Code は IANA の時間帯の名前を出すが、Windows には時間帯のデータベースがないので、`time/tzdata` を埋め込む（バイナリが約 450 KB 増える）。
* 上限で止まったフェーズは普通の失敗と同じ扱い（Exit 1・同じ手順から再開）にし、ほかのエージェントへの自動の切り替えはしない。始めるときに断るのは、同じところで止まるのが分かっているため。
* エージェントに解除させないため、全プリセットの `deny_commands` に `reifu limits clear*` を入れる。

### ADR-030 — 生成する CORE.md にコメントのルールを置き、判断は docs/adr/ に分ける（2026-12-09）

* **背景**: 生成したプロジェクトのエージェントは、関数の上の長い説明・書き方の説明・変更前後の説明をコメントに残しがちで、コードと食い違いやすい。判断の理由を残す場所がなく、コメントや `03_architecture.md` の「設計判断・ハマりどころメモ（ADR）」に混ざっていた。
* **決定**: `CORE.md.tmpl` の §4 と `## Development commands` の間に `## 5. コードのコメント`（関数の上は 2 行まで・補足は直上に 1 行・変更前後や書き方の説明を書かない・古いコメントを同じ変更で直す・マジックナンバーを定数にする・判断は ADR へ）を置く。`--no-docs` でないとき `docs/adr/README.md`（命名 `NNN_<topic>.md`・置き換えの運用・テンプレート）を生成する。`03_architecture.md` は今の構成（結果）と §6 の落とし穴・環境制約だけにし、判断は ADR に書いて番号で参照する。
* **節の位置**: `preset apply` と `subagent init` は次の `## ` 見出しまでを節とみなすので、§5 を `## Development commands` の前に置き、Development commands を最後の節のまま保つ。
* **既存プロジェクト**: `preset apply` は §5 を足さず、`docs/adr/` も作らない。`init --force` は利用者の文書を消すので勧めず、同じプリセットで作った雛形から写す手動の手順を `HOWTO.md` に書く（ADR-027 の移行と同じ考え方）。
* **ADR の形式と reifu 自身**: ADR は一般的な Michael Nygard の形式（Status / Context / Decision / Consequences）にそろえる。reifu 自身の ADR-001〜030 も本ファイルから `docs/adr/` に番号のまま 1 件 1 ファイルで移し、生成物と置き方をそろえる（仕様 036 §2.8）。

### ADR-029 — Android プリセット（`kotlin-android`）と `hook verify` 相対ラッパー解決（2026-12-06）

* **背景**: Android（Kotlin + Jetpack Compose + Gradle Kotlin DSL）プロジェクトを `reifu new` / `init` で立ち上げる内蔵プリセットがなく、また Gradle Wrapper（`./gradlew`）は Windows では `gradlew.bat` として存在するため、`reifu hook verify` でそのまま `exec.Command("./gradlew", ...)` を呼ぶと Windows で起動できない。
* **決定**:
  1. `kotlin-android` プリセット（`step_timeout: "60m"`、`require_files: ["settings.gradle.kts", "gradlew"]`、`verify_steps: [["./gradlew", "testDebugUnitTest"], ["./gradlew", "lintDebug"]]`）を追加し、Android 固有のローカル設定・署名鍵（`local.properties`・`keystore.properties`・`*.jks`・`*.keystore`・`google-services.json`）を `deny_paths` と `gitignore` に含める（仕様 035）。エミュレータ／実機不要な単体テストと Android Lint に絞るため `gate_steps` は設定しない。
  2. `reifu hook verify` は `verify_steps` 先頭要素に `/`・`\`・`:` を含む相対パスが指定された場合、`fsx.ValidateWithinRoot` でプロジェクトルート境界とシンボリックリンク脱出・ドライブ相対パスを検証したうえで `root` 基準に解決し、Windows では拡張子省略時に `.bat` / `.cmd` / `.exe` を検証付きで補完して `sysenv.PrepareCommand` 経由で起動する。

### ADR-028 — Python の内蔵プリセット `python-uv` と重いテストの分離（2026-12-06）

* Python の内蔵プリセットには `python-uv` を採用し、`hooks.verify_command: "reifu hook verify"` と argv 配列の `workflow.verify_steps` を使う。OS 共通の実行と既存の機密スキャンを利用する（仕様 034）。
* ユーザー確認に基づき、既存の内蔵プリセットと同じ `network_access: true` と `allow_commands: ["*"]` を既定とする（仕様 011、ADR-005）。限定運用は `new` / `init --strict` で選べる。`preset apply` は既存の限定リストも `["*"]` に置き換え、既存の `sandbox` と `deny_paths` は保持する。限定運用の復元手順は仕様 034 §3.7 と HOWTO に記載する。
* 最初の Ruff から uv の同期が走るため、全検証ステップは `--project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify` を指定する。プロジェクト本体・通常依存と明示した検証グループを同期し、手動テスト専用の重い依存は `slow` extra に置く。既存の既定グループは維持する。隔離実行は共有環境を同期しない。pytest の収集はマーカー選別より先なので、重い import やモデル・GPU の処理は `slow` テスト本体または専用 fixture まで遅らせる。
* Python の決まりとセットアップは `python-uv` の Development commands に描く。Phase 1 の同じ作業単位で初期化、依存・マーカー登録、依存方向テスト、`__main__.py` からの起動確認を行う。`pyproject.toml` ができるとフックのスキップが解除され、pytest のテスト 0 件による Exit 5 は reifu の Exit 2 になる。
* 新規作成では Phase 0 から Phase 1 にセットアップを転記する。切り替え時は `preset apply` で更新された `CORE.md`（旧構成では `AGENTS.md`）から作成済みの Phase 1 に取り込む。設計書 04 に D 節がなければ Development commands の最小要件と仕様 034 §3.4 を使う。導入済みで未編集の委譲節とサブエージェント定義は従来どおり更新する。
* 機密保護はファイルツールの誤操作防止に既存変換を使う。Claude Code は設定元を基準とする `Read`・`Edit` でルート直下とネストを保護し、組み込みの `Write` にも効く。ネストを主作業ディレクトリにして起動する場合はルート直下の設定コピーを `--settings` で明示する。内蔵 `agy` の実装・レビューセッションはルート相対リテラル 3 種を `read_file` の拒否に変換し、同じパスの `write_file` も拒否する。glob は対象外。Gemini CLI・Codex には変換先がなく、Python サブプロセス等の間接経路も範囲外とする。ユーザー確認に基づき、保護にはこの既存の権限変換を使う。Git の無視設定と機密スキャンの範囲は仕様 034 §3.9 に従う。

### ADR-027 — 行動規範を CORE.md に置き、エージェントごとの入口のファイルを分ける（2026-12-04）

* **背景**: `AGENTS.md` を正本に `CLAUDE.md`・`GEMINI.md` をハードリンクすると、エージェントごとに違う指示（Claude Code と Gemini CLI には検証フックがあり、Codex CLI と Antigravity にはない）を書けない。Git はハードリンクを保持しないので、`git clone` のたびに `reifu link` も要る。reifu リポジトリ自身はコミット 5470d44 で CORE.md 構成に移した。
* **決定**: `reifu new` / `reifu init` は `CORE.md`（共通の行動規範）と入口のファイル `CLAUDE.md`（`@CORE.md`）・`AGENTS.md`（読む指示だけ。Codex は `@` を展開しない）・`GEMINI.md`（`@CORE.md`）・`docs/agents/agy.md` を生成し、`.reifu.jsonc` を `links.targets: []`・`agents.gemini_context_file: "GEMINI.md"` にする。入口のファイルは `agents.targets` に関係なく常に作る。検証の指示はフックの有無（`--no-hooks`・`--no-settings`・どの OS でもフックが作られるか（`verify_command`、または OS 別の 2 つの両方）・対象エージェント）で出し分け、判定が外れるときは「自分で回す」側に倒す（「自動検証」と書いてフックがないと検証が抜けるため）。文面は検証コマンドを決め打ちせず `hooks.verify_command` を指す。
* **Antigravity**: 2026-12-04 に Antigravity 1.5.22 で確かめた。`AGENTS.md` と `GEMINI.md` の両方を読み、`@CORE.md` は展開しない。`.agents/rules/*.md`（`trigger: always_on`）は読む。このため ADR-015 の `docs/agents/agy.md` → `.agents/rules/reifu-agent.md` で「`CORE.md` を自分で読む」「ほかのエージェント向けの節より本ファイルを優先する」「自分で検証する」を伝える。
* **書き換え先**: `reifu preset apply`（Development commands の節と、前の描画のままの委譲ルール）と `reifu subagent init`（委譲ルール）は `CORE.md` を書き換える。`CORE.md` がない（または節がない）古い構成では今までどおり `AGENTS.md` を書き換えてリンクを張り直す。新しい節は書き換え先に関係なく新しく描いた `CORE.md` から取り出し、取り出せなければ書き換えない（空の節で置き換えて既存の節を消さないため）。テンプレートの分割と書き換え先の変更は同じフェーズで行う。
* **既存の `.agents/rules/reifu-agent.md`**: `reifu init` は `docs/agents/agy.md` を必ず用意するので、利用者が置いた中身の違うファイルはドリフトになる。雛形を書いたあとに止まらないよう、書く前の事前確認の同期に書き込み後の `agy.md` の中身を渡し、`--force` なしなら他の既存ファイルと同じく `file exists (use --force)` で止める。`preset apply` は共通の `docs/agents/agy.md` を足さない（`CORE.md` のないプロジェクトに読めない指示を足さないため）。
* **互換と移行**: 古い構成は書き換えず、そのまま動かす。`agents.gemini_context_file` の省略時の既定は `AGENTS.md` のまま。`reifu link` はスキルのリンクと古い構成のリンクのために残す。`AGENTS.md` に書き足された内容の振り分けは機械で決められないので、自動移行のコマンドは作らず `HOWTO.md` に手動の手順を書く。旧内蔵プリセットを書き出したカスタムプリセット（`links.targets` に `CLAUDE.md` など）は、黙って外さずに `new` / `init` をエラーにして対処を示す。
* **ランナーのプロンプト**: レビュー・知見抽出の指示は古い構成でも使うので「`CORE.md`（ない場合は `AGENTS.md`）」と書く。生成するプロンプトは `CORE.md` を指す（`prompts/` のない古いプロジェクトでも使う `add_feature`・`spec_review` は両方を書く）。

### ADR-026 — レビュー知見の Git 管理蓄積・自動注入と `reifu lessons`（2026-12-01）

* **背景**: `.reifu/runs/` や `.reifu/features/` のレビューレポートは Git 管理外のローカルログであり、次フェーズ・次機能や別 PC へ知見が引き継がれない。また、レビュープロンプトだけに観点を書くとレビューワーしか見ず、実装・設計の最初から同じ指摘を回避できない。
* **決定**:
  1. コードレビュー用の `docs/lessons/code_review.md` と仕様・設計レビュー用の `docs/lessons/spec_review.md`（Git 管理・各 64 KiB 上限）を設け、存在すれば `reifu run` / `reifu feature` の担当エージェントとレビューワー双方のプロンプトへ自動注入する。
  2. 差し戻し修正（`review_fix`）および `--fix` 時に、今後の再発防止に効く一般的なルールだけを 1〜2 行で重複統合しつつ追記させる（個別バグや秘密情報は書かせない）。
  3. 既に溜まっている過去レビュー履歴から振り返り抽出できるよう `reifu lessons`（`show` / `extract`）を設け、1 ファイル 8 KiB・種別合計 128 KiB・直近 20 件（`--limit` 変更可）の上限付きで安全に収集・整理・機密スキャン・自動コミットする。
* **採用理由**: 実装・設計の最初から過去の学びを踏まえることで差し戻し回数自体を減らしつつ、既存のローカルレビュー履歴も無駄なくプロジェクトの共有資産へ昇格できるため。

### ADR-025 — `reifu feature` による機能追加の一本化・`agent` 統一・差し戻し既定レビュー（2026-12-01）

* **機能追加の保守一本化**: CLI 対話とコンパニオン（shikiban）で機能追加の実行経路を分けず、`reifu feature` 単一エンジンへ統一する。各エージェント固有の対話 TUI に依存せず、既存の非対話呼び出し基盤の上でターン制 Q&A（`REIFU_FEATURE: need_input` / `ready` / `incomplete`）を回すことで、`claude` / `codex` / `gemini` / `agy` およびカスタムエージェントすべてで同一の挙動・テスト容易性・セッション永続化（`.reifu/features/`）を実現する。コンパニオンは `--stream-json`（または `--json`）で `waiting_input` を受けて回答を集め、`--resume --reply` で再開する 1 ターン往復モデルにより、`reifu run` と同じプロセス連携方式で扱える。
* **ロール名称の統一（`implementer` → `agent`）**: 実装だけでなく設計（`reifu feature`）にも使う主担当を `agent`、レビュー担当を `reviewer` に統一する。`reifu run` の CLI（`--implementer`）と `.reifu.jsonc`（`runner.implementer`）ではエイリアスを残して既存利用者の設定を壊さず、JSON 出力は `agent` へ置き換える（旧チェックポイント読み込み時のみフォールバック受理）。
* **レビューは既定で指摘のみ＆差し戻しリトライ、`--fix` で直接修正**: レビューワーに無条件でファイル編集させると設計意図とずれた修正や権限問題が起きやすいため、既定では組み込みレビューワーを読み取り専用方針（`claude` は `acceptEdits` なし、`codex` は `-s read-only`、`agy` は `accept-edits` なし）で起動して指摘のみを返し、不合格時は担当エージェント（`--agent`）へ差し戻して最大 3 回（`--review-retries` で変更可）まで修正・再レビューする。`reifu run` では修正後にゲートも実行する。従来の直接修正が必要な場合のみ `--fix`（または `runner.review_fix: true`）を明示する。
  * カスタムエージェントや gemini の編集は引数で止められず、停止中に人が手で直すこともある。差し戻しの回数だけで判断せず、レビュー開始時からの差分があれば（再開時も）コミット前にゲートを通す。合格後のゲートはエージェントに直させない。
  * 差し戻し修正は合格までコミットしないので、再レビューのプロンプトには未コミットの変更を含む差分の一覧を入れる。
* **レビュープロンプトの分離（`prompts/review.md` と `prompts/spec_review.md`）**: `prompts/review.md` はコード実装レビュー専用（`reifu run`）として維持し、仕様書・設計書・フェーズ計画レビュー専用に `prompts/spec_review.md`（テンプレート: `spec_review.md.tmpl`）を新設して `reifu feature` から読み込む（未存在時は内蔵フォールバック）。これにより、利用者がコードレビューと仕様レビューそれぞれの独自観点を独立して追記・管理できる。
* **質問はログではなく返答から読む**: `codex exec` は、渡したプロンプトとコマンドの出力を標準エラーに出し、最後の返答を標準エラーと標準出力の両方に出す。まとめたログを読むと、プロンプトの箇条書きが質問になり、ログの全文が履歴と次のプロンプトに入る。そのため `reifu feature` は標準出力を分けて読む（`reifu run` の出力のまとめ方は変えない）。`claude`・`agy` では `result` の返答を優先し、そこに `REIFU_FEATURE:` がなければ途中の返答から探す。
* **止まっている間に HEAD が進んだとき**: 設計を受け取る前（設計中・回答待ち）なら、再開時に今の HEAD を基準にする。レビュー以降は、見たものと違う内容をコミットしないよう止める。コミット直後に結果を保存できなかったときだけ、親が基準のコミットで件名が `docs(feature): add ` で始まる HEAD を自分のコミットとみなして完了にする。設計をやり直したときとレビューを始めるときは、前の判定を消す（残すとレビューせずにコミットするため）。

### ADR-024 — ほかの AI から agy を動かす防止をやめる（2026-12-01）

* ADR-021 の防止（agy 以外の設定への deny、既定の担当が agy のときの `reifu run` の deny、`AGENTS.md` の「agy を動かさない」、ほかの AI の中から agy を使うランを始めたときの警告）は、Antigravity の規約が変わり、ほかのエージェントからの起動が禁止でなくなったので取り除いた。残すと、要らない deny と警告が各プロジェクトに残り続けるため。
* 既存のプロジェクトの設定に書かれた deny は、新しい reifu で `reifu sync` すると消える（適用した deny が変わると設定を書き直す）。`AGENTS.md` の決まりは reifu が上書きしないので、要らなければ手で消す。

### ADR-023 — Claude は acceptEdits と stream-json で動かし、拒否で止める（2026-11-30）

* `claude -p` だけでは、`.claude/settings.json` の許可が `Bash(*)` だけなので Edit・Write が拒否される。`workspace-write` は「作業ツリーを書いてよい」という意味なので、`--permission-mode acceptEdits` を付ける。`read-only` では付けない（編集は拒否され、ステップが失敗する）。
* `danger-full-access` でも `acceptEdits` にとどめ、`bypassPermissions` は使わない。確認なしで許可リストの外のコマンドまで動くようになり、Bash の範囲は `permissions.allow_commands` で決める、という reifu の前提が崩れるため。Codex の `danger-full-access` が外すのはサンドボックスで、許可の確認とは別のもの。
* `claude -p` は最後の返答しか出さないので、`--output-format stream-json --verbose`（`--verbose` がないと Claude Code が受け付けない）で途中の文とツールの結果をログに出す。2026-11-30 に Claude Code 2.1.332 で確かめた形: 拒否は `{"type":"system","subtype":"permission_denied","tool_name","tool_use_id","decision_reason_type","message"}` と、最後の `result` の `permission_denials`。deny のルールに当たると `message` が `... has been denied.`、確認が要ったものは `requires approval`・`requested permissions to ...`。Stop フックのあとにもう一度返答すると `result` が複数出るので、最後のものを使う。
* 拒否の扱いは agy の読み手（`agy_output.go`）にそろえ、確認が要って拒否されたものは失敗にする。続けても、作業が欠けたまま次のステップに進むだけだから。deny のルールは意図した禁止なので記録だけにする。

### ADR-022 — レビューの判定は決まった行で読み、pass だけを完了にする（2026-11-30）

* 実地テストで、レビュー担当が「未完了のまま次に進まないで」と書いたのに、ゲートと検査が通ったのでフェーズが completed になった。終了コードは「エージェントが動き終わった」ことしか表さないので、結論は出力から読む。
* reifu はレビューの指示の後ろに判定の書き方を足し、出力の中の `REIFU_REVIEW:` で始まる最後の行を読む。`pass` だけが合格で、`fail`・ほかの値・行がないときは、レビューのコミットと台帳の前で止める（`failure_kind: "review_failed"`、再開はレビューから）。判定の行がないときに通すと、指示を読まないエージェントで今回と同じことが起きるので、止めるほうに倒す。
* 最後の行で決めるのは、Stop フックなどのあとの返答で判定を書き直せるようにするため。書き直さなかった返答は前の判定を消さない。文の途中の `REIFU_REVIEW:` は判定にしない。
* 実装担当は、終わらなかったときだけ `REIFU_IMPLEMENT: incomplete` を書く（書かなければ今までどおり進み、ゲートと検査で止める）。実装は「終わった」を毎回書かせると、書き忘れで止まるランが増えるため。
* 利用者が差し替えたコマンド（`runner.agents`）にも同じ指示を渡し、同じく判定を求める。プロジェクトの `prompts/review.md` は変えない（作ってあるプロジェクトも `reifu sync` なしで効く）。

### ADR-019 — ts-electron の起動とインストーラーをプリセットで決める（2026-11-30）

* 開発者モード（`npm run dev`）とは別に、配るときと同じ読み込み方で起動する `npm start`（`npm run build` のあと `electron .`）を `workflow.commands` の `Start` に置く。shikiban は `Run`・`Start`・`Package` を「開発者モードで起動」「起動」「インストーラーを作る」のボタンにする（shikiban 016）。
* `npm run package` の中身は electron-builder の NSIS にそろえ、`release/` に `<productName> Setup <version>.exe` を作らせる（Windows でよく使われ、`release/` はもともと `.gitignore` にある）。コード署名は利用者ごとに違うので決めない。
* アイコンは `build/icon.png`（256×256 以上の正方形の PNG）に決める（reifu 020）。electron-builder が `build/` から exe とインストーラーのアイコンを作り、開発者モードと `npm start` のウィンドウには、あるときだけ `BrowserWindow` の `icon` に渡す。shikiban が差し替えるので、コードに埋め込まない。
* `npm start` も Electron を起動するので、`npm run dev` と同じく Codex には止める（ADR-015）。作ってあるプロジェクトの `.reifu.jsonc` は書き換えない。

### ADR-018 — どのエージェントの信頼も、人の操作でだけ書く（2026-11-30）

* Claude Code は信頼していないフォルダーで `permissions.allow` を無視し、Gemini CLI（`folderTrust` が有効なとき）は `.gemini/settings.json` を読まない。Codex（ADR の 013）と同じく、reifu は信頼を確かめて注意を出し、書くのは `reifu trust` を人が実行したときだけにする。全プリセットの deny に `reifu trust*` を入れる。
* 信頼はエージェントの利用者ごとの JSON にある。ほかのキーと並びを保ち、該当の項目だけを足して、2 文字の字下げで書き直す（エージェントが書く形と同じ）。`~/.claude.json` は動いている Claude Code が自分の内容で書き戻すので、書いたあとに読み直し、消えていれば 1 回だけやり直して、それでも消えていれば Claude Code を閉じるよう伝えて失敗にする。
* パスは区切りを `/` にそろえ、Windows と macOS では大文字小文字を区別せずに比べる。親フォルダーの信頼も効く。Gemini CLI は、近いほうの規則（`TRUST_PARENT` はキーの親フォルダー）を優先する。
* ランの担当のうち、利用者が差し替えたコマンド（`is_custom`）は確かめない。どの設定を読むかが分からないため。

### ADR-017 — サンドボックスの外の検査は reifu が動かし、コマンドは人が承認する（2026-11-30）

* Codex の Windows サンドボックスの中では Electron を起動できない（ADR-015）。E2E をエージェントに任せず、サンドボックスの外で動いている reifu がコミットの前に動かし、失敗したら同じ担当に直させる。担当は自分で E2E を動かせないので、出力の最後の 16 KiB を渡す。
* 直す回数は `AGENTS.md` の段階的エスカレーション修復に合わせて 3 段階 × 最大 3 回（既定 9 回）とし、プロジェクト内の `docs/prompts/stage1_local.md`〜`stage3_pivot.md`（未存在時は内蔵テンプレートへフォールバック）へ `{{TASK_SPEC}}`・`{{TARGET_FILES}}`・`{{NG_HISTORY}}`・`{{ERROR_LOG}}` を展開して渡す。エージェントが最終行に `FAIL_REASON:` を出力したか同一エラーが続いた場合は失敗履歴を引き継いで即座に次 Level へ昇格し、Level 3 で `FAIL_REASON:` が出た場合は早期打ち切りする。直しきれないときは失敗にして作業ツリーを残す。reifu は `BLOCKED_REPORT.md` を書かない（書くと `--resume` で再開できなくなる）。
* ゲートはサンドボックスの外で動くので、エージェントが `.reifu.jsonc` を書き換えればサンドボックスを抜けられる。`reifu sync` はエージェントも使うので禁止せず、承認の記録をプロジェクトの外（利用者のキャッシュのフォルダー）に置き、記録と違うゲートではランを始めない。サンドボックスの中のエージェントはプロジェクトの外に書けない。サンドボックスのないエージェントはもともと何でも動かせるので、全プリセットの deny に `reifu gate approve*` を入れ、Claude Code には記録のフォルダーの `Edit` の deny を OS ごとに書き出すにとどめる。記録のフォルダーは利用者ごとに場所が違うので、正本の `deny_paths` には入れない。
* プリセットを選ぶのは人なので、`new`・`init`・`preset apply` で入ったゲートは承認済みにする。設定はランを始めたときの値を使い、途中の書き換えは次のランの承認で止める。
* エージェントの 1 回の呼び出しの制限時間は、プリセットごとに `workflow.step_timeout` で決める（minimal・go-cli・rust-cli・python-uv 30m、ts-web 45m、ts-electron・kotlin-android 60m）。これまでのランの実装とレビューは合わせて 6〜27 分だった。Electron はビルドと E2E の直しで、Android は Gradle 初回依存解決とビルドで長くなる。CLI の `--timeout` が優先し、`--timeout 0` で無制限のまま。フェーズがこの時間に収まるよう、Phase 0・add_feature のプロンプトに制限時間とゲートを入れて分け方を指示する。
