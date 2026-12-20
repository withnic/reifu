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
        ├── internal/verifycache/ # `hook verify` の作業ツリーの指紋（固定引数の Git・未追跡ファイルの上限付き読み込み）と `.reifu/verify-state.json` の保存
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
│   │   ├── review_mode.go              # レビューモードの見直し（要求の採用規則・差分の行数と保護パスの事実確認。仕様 037）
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
│   │   ├── test_sizes.go               # テストの大きさ（`test_sizes`・`gate_test_sizes` の検証・`ResolveTestSize`・`EffectiveTestSize`。仕様 043）
│   │   ├── errors.go
│   │   └── model_test.go
│   ├── proc/
│   │   ├── store.go                    # 実行中プロセス登録・生存確認・stale 掃除・協調キャンセル・`--wait`/`--force`
│   │   └── store_test.go
│   ├── verifycache/
│   │   ├── fingerprint.go              # 作業ツリーの指紋（HEAD・status・差分・未追跡ファイル・設定・版。仕様 038）
│   │   ├── store.go                    # `.reifu/verify-state.json` の読み込み・アトミック保存・消去
│   │   ├── fingerprint_test.go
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
│   │           ├── go-library.jsonc
│   │           ├── go-wails.jsonc
│   │           ├── rust-tauri.jsonc
│   │           ├── rust-rune.jsonc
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

**エージェントの sandbox に書き込みを許すプロジェクト外のディレクトリ（`fsx.ValidateExternalWritableDir`、仕様 042）**: `workflow.cache_dirs` の名前ごとに固定の表のコマンド（`go env <名前>`）で調べた言語のキャッシュの場所を Codex の sandbox に渡す前に、存在するディレクトリであること、`filepath.EvalSymlinks` で解決した絶対パスであること、ボリュームのルートでないこと、ホームと同じでなくホームを中に含まないこと、機密の場所（`sysenv.AgentSensitiveDirs` が `[]sysenv.SensitiveDir{Path, Label}`（`Label` はパスを含まない種類の名前で、拒否の理由 `overlaps a sensitive directory (<Label>)` に出す）で返す Codex のホーム（`CODEX_HOME` または `~/.codex`）・`~/.claude`・`~/.gemini`・`~/.ssh`・`~/.config`・`os.UserConfigDir()`（Windows のスタートアップと Go の `go/env` を含む）・macOS の `~/Library/LaunchAgents`・Windows の PowerShell のプロファイル（`~/Documents/PowerShell`・`~/Documents/WindowsPowerShell`。OneDrive で移したドキュメントは求めない）・`PATH` を `filepath.SplitList` で分けた絶対パスの各項目（相対・空は無視。reifu は次のランで sandbox の外から `exec.LookPath` で `go` などを探すので、PATH を信頼できるのは sandbox が PATH の項目に書けないときだけ）。ここに書けると sandbox の設定の書き換え・ログオン時やシェルの起動時の実行・次のランの実行ファイルの差し替えで sandbox の外に出られるため）と重ならない（同じ・祖先・中のいずれでもない）こと、プロジェクトルートと重ならないこと、最後に今の利用者が sandbox の外ですでに書けること（そのディレクトリに `os.CreateTemp` で一時ファイルを作ってすぐ消す。禁止する場所の一覧だけでは、設定の誤りで返ったシステムやほかの利用者のディレクトリを拒めず、Windows の elevated sandbox が渡したディレクトリに ACL を残すため。管理者・root で動かすと効かない）を確かめ、解決したパスを返す。Windows と macOS では大文字小文字を区別せずに比べる（OS の判定は `internal/sysenv`）。ホーム・ルート・機密の場所は引数で受け取り、テストでは一時ディレクトリで差し替える。調べるコマンドの実行ファイルは、PATH の相対の項目（`exec.ErrDot`）やプロジェクトルートの中で見つかったら起動せず、`GOTOOLCHAIN=local` を足してホームを作業ディレクトリに起動する（`go.mod` の `toolchain` の行で、sandbox が書ける `GOMODCACHE` のツールチェーンを sandbox の外で動かさないため）。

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

* **ロック**: `reifu run` は `.reifu/run.lock`（`fsx.WithNamedFileLock`）を使い、`.reifu.lock` とは独立させる。子エージェント内の `reifu sync` は `.reifu.lock` を取るので競合しない。`reifu hook verify` はロックを取らない（`.reifu/verify-state.json` は 1 つの値をアトミックな置き換えで書くだけのため。仕様 038 §2.4）。ラン実行中のロックは OS ロックで生存判定されるため、5 秒を過ぎても他プロセスに回収されない。`reifu phase mark` / `unmark` も同じ `.reifu/run.lock`（短いタイムアウト）を取得してラン実行中の競合を拒否し、読み取り専用の `reifu phase list` はロックを取らずに動作する。
* **子プロセスツリーの終了**: タイムアウトや Ctrl+C では、直下の子だけでなくプロセスツリー全体を止める（`sysenv.KillTreeOnCancel`）。Windows では `claude` / `codex` / `gemini` が `.cmd` シム（`cmd.exe` → `node`）であることが多く、直下の子だけを止めると本体が作業ツリーの編集を続けてしまう。Windows は `taskkill /T /F`、Linux / macOS はプロセスグループ（`Setpgid`）への `SIGKILL` で止める。制限付きアカウント（サンドボックス用ユーザー等）では、自分が起動したプロセスでも `taskkill` がアクセス拒否になることがあるため、失敗時は Toolhelp スナップショットで子孫を辿って `TerminateProcess` し、最後に直下の子を止める。PID 再利用で無関係なプロセスを止めないよう、親より前に作成されたプロセスは子孫とみなさない。
* **エージェントのパス解決**: `runner.agents` の先頭要素は、名前だけなら `PATH` から探す。相対パス（`./scripts/agent` 等）は、エージェントの作業ディレクトリと同じプロジェクトルートを基準に解決する。
* **再開時の作業ツリー**: `--resume` でも未コミット変更の検査は省かない。失敗したステップが残した変更をそのままコミットしないよう、確認した上で `--allow-dirty` を付けて再開する。再開時の `no_review` / `no_commit` は `.reifu.run.json` に記録した値を使う。
* **実行対象の選択と台帳更新**: 既定の `reifu run`（`selectPendingPhases`、`--force` なし）、`status --json`（`InspectStatus` の `runner.pending_phases`）、および `reifu phase list`（`ListPhases`）は共通の判定処理（`decidePhases`）を使い、Git 管理の台帳 `prompts/phases/completed.json`（時刻 `at`）と全ラン履歴（`.reifu.run.json` および `.reifu/runs/<run_id>/run.json`、同一 `run_id` はチェックポイント優先、`started_at` 降順・同値は `run_id` 降順）のうち新しい方で各フェーズの完了状態を決定する（大文字小文字非区別、同値は台帳優先）。破損した `run.json` は停止せずスキップする（`run` は stderr に 1 行ずつ警告、`status` は無警告）。破損した台帳は `status` では飛ばし、`run` と `phase` は上書き防止のため Exit 1 とする。既定の `reifu run` は選んだ範囲の未完了フェーズだけを実行・記録し、`--force` 指定時のみ完了済みフェーズも再実行する。ランの各出力と終了コマンドは、その記録を共通の集計元とする。フェーズ完了時は `prompts/phases/completed.json` をアトミック更新し（台帳未存在時は先にラン履歴から `source: "history"` を取り込む）、そのフェーズの最後のコミット（レビュー修正コミット、`--no-review` 時は実装コミット）に含める。`reifu phase mark` / `unmark` は `git commit -- prompts/phases/completed.json` で台帳ファイルのみを単独コミットし、作業ツリー内の他変更には触れない。
* **レビューモードの見直し**（仕様 037・ADR-031）: フェーズのレビューモード（`full` / `light` / `none`、`（固定）`）は新しいランの開始時に読む。実装担当の `REIFU_REVIEW_MODE:` は `implement_commit` の手順でゲートとコミット前スキャンを通ったあと、台帳の記録と実装のコミットの前に 1 回だけ判断する（採用が `none` なら台帳を実装のコミットに入れるため）。要求はエージェント自身の返答（`agentAnswer`）から読み、標準エラーにエコーされたプロンプトからは読まない。下げる要求は `base_commit` から作業ツリーまでの差分（textconv・外部 diff・replace refs を無効にした `git --no-replace-objects diff --numstat` と、上限を超えた時点で読むのをやめる未追跡ファイル）の行数・バイナリの有無・保護パスで確かめ、`base_commit` が進まない `--no-commit` のランでは下げない。判断は `review_mode_decision` に保存して再開で使い回す。採用規則と保護パスの照合は Git に依存しない純粋な関数にし、Git からの事実の取得と分けてテストする。
* **ゲートと検証の省略**（仕様 038・ADR-032）: `reifu hook verify` は、前回の合格時と作業ツリーの指紋が同じなら検証を飛ばす。ゲートはコミットの前の検査なので、`runGateCommand` が起動するコマンドの環境に `REIFU_VERIFY_FORCE=1`（と仕様 043 の `REIFU_TEST_SIZE`）を足し（`cmd.Environ()` から作り、非 Windows の `PWD` を保つ）、`gate_steps` に書いた `reifu hook verify` を必ず検証させる。reifu 自身のプロセスとエージェントの環境には足さない（ラン中のエージェントのフックでは飛ばせる）。指紋の省略は自己検査を速くするためのもので、作業ツリーに書けるエージェントへの強制ではない（強制はゲートと `scanBeforeCommit`）。指紋の Git は `--no-optional-locks --no-replace-objects -c core.fsmonitor=false` と `--no-textconv --no-ext-diff` の固定の引数で、`GIT_OPTIONAL_LOCKS=0` を付けて起動し、全体を 10 秒で打ち切る。作業ツリーの差分は `git diff` ではなく `git diff-files -p` で取る（`git diff` はこれらを付けてもインデックスを書き直し、計算そのものが状態を変えるため）。指紋の範囲を機密スキャン（Git の最上位でリポジトリ全体を見る）と揃えるため、プロジェクトルートが `git rev-parse --show-toplevel` と同じディレクトリ（`os.SameFile`）でなければ指紋を取らない（毎回検証する）。`.reifu/verify-state.json` の読み込み・保存・消去はパスの途中のリンクを辿らない。未追跡ファイルは機密スキャンと同じく親ディレクトリだけを `fsx.ValidateWithinRoot` で確かめ（外を指すなら指紋を取らない）、最後の要素がシンボリックリンクならリンク先を辿らずにリンク先の文字列だけを入れ、合計 64 MiB を超えたら指紋を取らない（毎回検証する）。
* **テストの大きさ**（仕様 043・ADR-035）: フェーズの `* **テスト**:`（`small` / `medium` / `full`）は新しいランの開始時に読み、後ろに未完了のフェーズがない最後のフェーズは `full` に固定して記録する（再開では読み直さない。実装担当からの見直しはない）。大きさは環境変数 `REIFU_TEST_SIZE` でフェーズの手順のエージェントとゲートのコマンドに渡し（`agentEnvironment` で継承した値を除いてから足す。フェーズの外の起動では除くだけ）、エージェントのフックと Codex が回す `reifu hook verify` が `workflow.test_sizes` から累積のコマンドを選ぶ。ゲートは `gate_steps` のあとに `gate_test_sizes` から選んだコマンドを回し、`gate_test_sizes` は承認の対象（`model.Gate`。空のマップは nil と同じ）。reifu 自身のテストは、エージェント・ゲートの環境から `REIFU_TEST_SIZE` を受け継ぐので、大きさ・環境に関わるテストは先頭で `t.Setenv("REIFU_TEST_SIZE", "")` で消す（空の値は警告なしで `full`）。`test_sizes` は `verify_steps` と同じく承認しない自己検査で、`.reifu.jsonc` の組み込みの保護パス・同期の警告・レビューの観点で変更を見えるようにする。大きさの解決は Git やプロセスに依存しない純粋な関数（`internal/model`）にする。`hook verify` の指紋は解決した大きさを含む（小さい大きさの合格で全体の検証を飛ばさない）。実装・レビューのプロンプトに足す大きさの節は、解決した名前・コマンドから組み立てる（`small` と決め打ちしない）。`--dry-run` の人向けの出力（`internal/app/run_cmd.go`）は、`test_sizes`・`gate_test_sizes` のどちらかがあるかフェーズが大きさを宣言したときだけフェーズごとの `Test size:` の行を（どれもない既存のプロジェクトでは出力は今と同じ）、`Gate:` の行のあとに `gate_test_sizes` の大きさごとの `Gate (<size>): <コマンド>` の行を出す。
* **コミット済みチェックポイント**: コミット直前に `commit_base`（その時点の HEAD）を保存する。コミット後・状態保存前に中断された場合、再開時に HEAD の親とコミット件名が一致すればそのコミットを再利用し、二重コミットしない。
* **通知** — ランナーは `--notify` と `runner.notify` から通知のタイミングを決め、`internal/sysenv` が本文をサニタイズして OS ごとの通知を送る。Windows は MessageBeep と OSC 9、macOS は端末ベルと `osascript`、Linux / WSL2 は端末ベルと `notify-send` を使う。端末向けの出力は標準エラーが端末の場合に限る。Windows の OSC 9 は、コンソールの VT 処理（`ENABLE_VIRTUAL_TERMINAL_PROCESSING`）を有効にできた場合だけ書き込み、書き込み後に元のモードへ戻す（旧コンソールにエスケープが生のまま表示されるのを防ぐ）。通知処理はベストエフォートで、外部コマンドは最大 3 秒で打ち切る。`--dry-run`、`CI`、`REIFU_NO_NOTIFY` は通知を抑止する。

* **終了コマンド** — CLI が `--on-finish` を `REIFU_ON_FINISH` より優先し、ラン開始前に引数と実行ファイルを検査する。ランナーは開始済みのランについて結果を確定し、CLI が最終出力を書いたあとにプロジェクトルートでコマンドを 1 回実行する。Windows のバッチ起動とプロセスツリーの停止は `internal/sysenv` が担う。終了コマンドの出力と警告は標準エラーへ送り、最大 60 秒または待機中の割り込みで打ち切る。ランを中止する最初の割り込みのあと、コマンドの起動までに重ねて来た割り込みは無視する（中止したランでもコマンドを実行するため）。完了コマンドの成否にかかわらず reifu はランの終了コードを返す。

## **4.7 ADR（アーキテクチャ決定記録）**

設計判断は `docs/adr/` に 1 件 1 ファイルで残す（書き方は `docs/adr/README.md`）。

# **5\. エージェントディレクトリ存在判定ポリシー**

* `reifu sync` 実行時、`.reifu.jsonc` の `agents.targets` に含まれる各エージェント（`claude`, `codex`, `gemini`）について、プロジェクト直下の対応ディレクトリ（`.claude/`, `.codex/`, `.gemini/`）の存在を確認する。
* ディレクトリが存在しない場合:
  * `agents.create_missing == false`（デフォルト）かつ `--create` フラグ未指定であれば、**未導入・不要エージェントとみなしてエラーにせず静かにスキップ**する（`status` では `SKIPPED` と表示）。
  * `reifu init` 実行時は `--no-settings` が指定されない限り、指定されたターゲットのディレクトリと設定ファイルを初期生成する。

# **6\. テスト戦略**

1. **ユニットテスト（メモリ・一時ディレクトリ駆動）**:
   * `internal/model`: 全バリデーション（`version`、`preset` パストラバーサル拒否、`links.targets` 境界、改行・制御文字拒否）の網羅テスト。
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
4. **テスト結果キャッシュを使わない（環境制約）**: reifu のテストは `t.TempDir()` などで毎回別の一時ディレクトリを使うため、Go のテスト結果キャッシュは必ず外れる。それでも `go test` は、前回のテストが触れたファイル（`cmd/reifu` だけで約 68 万件の `stat`）を毎回確かめ直す。Windows ではこの判定だけで 10 分を超え、テストが始まらないことがある。そのため reifu 自身は `workflow.test_sizes` の各コマンドに `-count=1` を付けている（全体で約 4〜5 分。仕様 040・043）。go-cli プリセットの既定は変えない。
5. **テストの大きさ（仕様 043）**: 子プロセス（Git・偽のエージェントのスクリプト・ビルドした `reifu`・シェル）を起動するテストは Medium とし、先頭（または共通の補助関数の中）で `if testing.Short() { t.Skip("medium: starts processes") }` を呼ぶ。1 プロセスの中でメモリと `t.TempDir()` だけを使うテストは Small。実際のエージェント・ネットワークを使う確認は Large（自動テストにせず手動確認）。reifu 自身の `workflow.test_sizes` は `small` が `go test -short -count=1 ./...`、`medium` が `go test -count=1 ./...`。作業中は `go test -short ./internal/<pkg>/` で Small だけを回せる。

## コンパニオンとのプロセス連携

コンパニオンは `reifu` をサブプロセスとして起動し、標準入出力と終了コードを扱う。`preset list`、`sync`、`link`、`new`、`init`、`status`、`logs`、`run`、`phase`、`scan`、`version`（`--check` を含む）、`update` の `--json` は標準出力に単一の JSON 値を返す。`sync` とセットアップの警告は JSON の `warnings` で取得できる。`link --check --json` の Exit 3 でも検査結果を読める。`sandbox network --json` はネットワークの現在値と、正本の変更および同期の有無を返す。ダッシュボードは `status --json` の `sandbox` と、`run_started` / `run_plan` の `network_access` を参照できる。`status --json` の `runner` からは Git 状態、フェーズ、エージェントの検出結果、最新ランを取得する。Git 検査の上限は 5 秒で、最新ランは読み取りに成功した場合に返す。

shikiban は `version --check --json` で版を確認し、利用者が選んだ場合に `update --json` で更新する。ラン中は更新を呼ばず、ランのプロセス終了を待つ。レスポンスと終了コードは [コンパニオン API](02_data_modeling.md#コンパニオン-api-のレスポンス) を参照。

Codex の信頼表示には `status --json` の `codex.trust` と、`run_started`、dry-run の `run_plan` の `codex_trust` を使う。信頼登録が選ばれたときは `codex trust --json` を起動する。

`run --stream-json` は `--json` と排他で、進捗と正規化済みエージェント出力を NDJSON で送る。ログファイルへの保存は継続する。イベント書き出しを直列化し、ロック取得順は `agentStream.mu` → `execution.eventMu` とする。標準出力の読み手が止まると、エージェント出力の書き込みにも背圧がかかる。親プロセスは標準出力と標準エラーを並行して読み続ける。端末通知のフォールバックは標準エラーに送り、ランサマリ書き込み失敗などの警告テキストはストリーム時に破棄する。

終端イベントは 1 ラン 1 行で、ランナーが送出前に失敗したときは CLI が `run_failed` を補う。フォールバックはブロックによる Exit 2 で `blocked`、それ以外で `failed`。各行に `elapsed_ms` があり、`heartbeat`、`step_completed`、`phase_completed`、`phase_failed` 以外では `0` になる。`implement_commit` / `review_commit` から再開したステップは `commit` / `step_completed` のみを発行する。フィールドの詳細は [データモデル](02_data_modeling.md) を参照。

`--cancel-on-stdin-eof` を有効にする親プロセスは、実行開始時に stdin のパイプを開いたままにする。親が書き込み側を閉じると、ランのコンテキストがキャンセルされ、子プロセスツリーを停止してチェックポイントを保存する。開始前に stdin が閉じていれば即キャンセルされ `run_failed` が出る。このフラグは dry-run では無効。ラン完了後、stdin の読み取り goroutine は `Read` が戻るか CLI プロセスが終了するまで残る。キャンセルとタイムアウトはともに `failed` で、`error` はそれぞれ `context canceled` / `context deadline exceeded` を含む。

Windows では、状態ファイル（`.reifu.run.json` / `run.json`）のアトミック置換中に読み取ると、一時的な共有違反（`ERROR_SHARING_VIOLATION`）やアクセス拒否が起こる（Phase 6 の race テストで `TestFollowLog` が一度失敗した原因の候補）。ランナーの読み取りは `fsx.OpenRegular` を通し、書き込み側と同じ指数バックオフ（最大 5 回）で再試行する。実行中のランを `status --json` や `logs -f` で読んでも、`runner.latest_run` が一時的に抜けにくい。再試行を使い切った場合だけ、ベストエフォートとして `latest_run` を省略する。
