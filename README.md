![霊符（reifu）](docs/assets/reifu.jpg)

# 霊符（reifu）

[![CI](https://github.com/withnic/reifu/actions/workflows/ci.yml/badge.svg)](https://github.com/withnic/reifu/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/withnic/reifu)](https://github.com/withnic/reifu/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

> 複数 AI コーディングエージェント（Claude Code / Codex CLI / Gemini CLI / Antigravity）向けの、ローカル完結型ボイラープレート＆プロジェクト設定統合 CLI ツール

- **Single Source of Truth（SSOT）**: 全エージェント共通の行動規範は `CORE.md`、エージェントごとの指示は入口のファイル（`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`・`docs/agents/agy.md`）、権限・サンドボックス・フック設定は `.reifu.jsonc` の 1 ファイルで一元管理。
- 生成される `CORE.md` §5 にコードのコメントのルールをまとめ、設計判断は `docs/adr/` に記録します（書き方は `docs/adr/README.md`）。既存プロジェクトへの取り込みは [HOWTO の移行手順](HOWTO.md#既存プロジェクトにコメントのルールと-adr-を取り込む)を参照してください。
- **マルチエージェント Skills & Antigravity サブエージェント（オプトイン）**: `.agents/skills/` を正本として `.claude/skills/` へスキル単位でリンク（`reifu link` / `reifu sync` / `reifu status`）。必要なプロジェクトだけ `reifu subagent init` でプリセット別の `.agents/agents/neon-specialist.md`（既定 `model: pro`）と `CORE.md`（古い構成では `AGENTS.md`）の委譲ルールを導入可能。
- **薄いグローバル・自己完結型ローカル**: `~/.claude/` 等のグローバル設定を一切書き換えず（ホームディレクトリ直下での実行も無条件で拒否）、プロジェクトローカルで完結。
- **非破壊 3-way マージ＆ドリフト検知**: 外部ツールで追記された許可ルールを検知し、危険コマンドガード付きで `reifu sync --import` による逆取り込み・横展開が可能。
- **クロスプラットフォーム検証フック（`reifu hook verify`）**: Windows（PowerShell / cmd / Git Bash）・WSL2・macOS・Linux で同一動作し、`stop_hook_active` 無限ループ防止と未初期化スキップを内蔵。
- **マルチエージェント自動フェーズ実行（`reifu run` / `reifu logs`）**: `claude` / `codex` / `gemini` / `agy`（Antigravity）から担当エージェント（`--agent`）とレビュー担当（`--reviewer`）を指定し、全フェーズの「実装 → コミット → レビュー（既定は指摘のみ＆差し戻しリトライ、`--fix` で直接修正）→ コミット」を一気に自動完走（中断再開・レビュー履歴の読み取り専用閲覧・`{prompt}` 引数展開＆`agy` セッション権限適用対応）。
- **ゼロ外部依存・シングルバイナリ**: Go 1.23+ 標準ライブラリのみ（`CGO_ENABLED=0` ビルド対応）。
- **JSONC 1 ファイルでプリセット拡張**: Rust / Electron / C++ 等の新しいスタックも Go コード変更なしで追加可能。

---

## インストール

### ビルド済みバイナリ（Go 不要）

[GitHub Releases](https://github.com/withnic/reifu/releases) からお使いの OS / アーキテクチャ（Windows / macOS / Linux）向けアーカイブをダウンロードし、展開した `reifu` を PATH の通ったディレクトリへ配置してください。

### `go install`（Go 1.23+）

```sh
go install github.com/withnic/reifu/cmd/reifu@latest
```

リポジトリをクローンしてローカルからビルド・インストールする場合：

```sh
git clone https://github.com/withnic/reifu.git
cd reifu
go install ./cmd/reifu
```

インストール確認：

```sh
reifu version
reifu help
```

---

## クイックスタート

プロジェクト作成から設計・全フェーズの自動実装＆レビュー完了まで、次の流れで完結できます。

```sh
# 1. 新規プロジェクトを作成して Git 初期化（内蔵プリセット: minimal / go-cli / ts-web / ts-electron / rust-cli / python-uv / kotlin-android / go-library / go-wails / rust-tauri / rust-rune）
#    既定は allow_commands: ["*"] ＋破壊コマンド deny 構成。厳格ホワイトリスト運用にしたい場合は --strict を付与
reifu new my-app --preset go-cli
cd my-app && git init

# 2. 生成された prompts/phase0.md を AI エージェントへ渡して設計書と prompts/phases/01_*.md〜 を作成
#    設計・フェーズが揃ったらコミット
git add -A && git commit -m "docs: add design and phases"
reifu spec review --agent codex --reviewer claude

# 3. 実装担当とレビュー担当を指定し、全フェーズを自動完走（実装 → コミット → レビュー＆差し戻し → コミット）
#    対応エージェント: claude / codex / gemini / agy（antigravity）
#    ※ --reviewer は省略可（省略時は --agent と同一エージェントの新規セッションでレビュー、--no-review で省略可）
#    ※ 既定はレビューワーが指摘のみを返して担当へ差し戻し（最大 3 回）。--fix でレビューワーが直接修正
#    ※ --notify（完了・停止時）または --notify=phase（フェーズ完了ごと）でサウンド・デスクトップ通知
reifu run --agent claude --notify                         # 1 ツールだけで実装＋別セッションレビュー
reifu run --agent codex --reviewer claude --notify=phase  # 異種クロスレビュー＋フェーズごとに通知

# 4. 進捗やレビュー結果を読み取り専用コマンドで確認（別ターミナルからの追従も可）
reifu logs             # 各フェーズの進捗とコミット一覧
reifu logs --review    # レビュアーの指摘・修正内容を確認
reifu logs -f          # 実行中の実装ログを追従表示

# 5. 途中停止した場合は原因解消後に中断ステップから再開
reifu run --resume --allow-dirty

# 6. 機能追加でフェーズを足したら、そのまま実行（既定で未完了フェーズだけを実行・記録。完了済みも再実行する場合は --force）
reifu run --agent codex --reviewer claude

# 7. .reifu.jsonc を編集したら各エージェント設定へ反映
reifu sync

# 8. （Windows 11 Pro 以上 / Windows 向け 6 プリセット）ビルド成果物を Windows Sandbox で隔離検証
pwsh ./scripts/sandbox/launch.ps1
```

既存リポジトリへの導入（`reifu init`）、仕様書取り込み（`--spec`）、ドリフト逆取り込み（`reifu sync --import`）、`git clone` 後のスキルのリンク修復（`reifu link --force`）、古い構成からの移行、`reifu run` / `reifu logs` の詳細、Windows Sandbox での隔離検証（[概要](#windows-sandbox-での隔離検証)）、カスタムプリセット作成は **[HOWTO.md](HOWTO.md)** を参照してください。

---

## コマンド一覧

| コマンド | 概要 |
| :---- | :---- |
| `reifu new <dir>` | 新規ディレクトリを作成し、雛形・リンク・各エージェント設定を生成 |
| `reifu init [dir]` | 既存の空フォルダ／Git リポジトリに `reifu` を導入 |
| `reifu sandbox network [on\|off] [dir]` | ネットワーク設定を照会・変更し、変更時に同期（`--json` 対応） |
| `reifu codex trust [dir]` | Codex の利用者設定にプロジェクトの信頼を登録（`--dry-run`、`--json` 対応） |
| `reifu trust [dir]` | Claude Code・Codex・Gemini CLI・Antigravity の利用者設定にプロジェクトの信頼を登録（`--agent`、`--dry-run`、`--json` 対応） |
| `reifu worktree <add\|list\|remove\|open\|sync-root>` | Git ワークツリーの作成と初期設定、一覧、削除、エディタ起動、bare ルートの同期（`STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` 含む） |
| `reifu limits [clear <agent>]` | 利用の上限中のエージェントと復帰する時刻を表示・上限を解除（`--json` 対応） |
| `reifu gate [approve]` | コミットの前に reifu が動かす検査（ゲート）と承認の状態を表示・承認（`--json` 対応） |
| `reifu sync [dir]` | `.reifu.jsonc` を各エージェント設定へ非破壊コンパイル（`--import`, `--dry-run`, `--no-hooks` 対応） |
| `reifu status [dir]` | 環境・リンク・同期状態を診断（`--json`, `--quiet` 対応） |
| `reifu feature [request...]` | 要件から仕様書・設計書・実装フェーズを作成し、設計レビュー後にコミット（`--file`, `--resume`, `--stream-json` 対応） |
| `reifu spec review [dir]` | 未完了フェーズに紐づく仕様書と設計書をレビュー（`--phase`, `--spec`, `--fix`, `--dry-run` 対応） |
| `reifu run [dir]` | フェーズを順番に実装・レビューし、ローカルにコミット（`--resume`, `--skip-completed` 対応） |
| `reifu ps [dir]` | 実行中の `reifu` プロセス一覧（ID・PID・コマンド・経過時間・状態・進捗・オプション・ディレクトリ）を表示（`--json` 対応） |
| `reifu cancel [id\|pid\|dir]` | 実行中の `reifu` プロセスを別端末から安全にキャンセル（`--all`, `--force`, `--wait`, `--timeout`, `--json` 対応） |
| `reifu logs [dir]` | 実行履歴・実装ログ・レビューレポートを閲覧（`-f` で追従） |
| `reifu lessons [show] [dir] [--json]` | レビュー知見の本文・項目数・履歴件数を表示 |
| `reifu lessons extract [dir]` | 過去のレビュー履歴から再発防止ルールを抽出・整理 |
| `reifu phase list / mark / unmark` | プロジェクト全体のフェーズ完了状態・実装とレビューのコミット一覧、および台帳 `prompts/phases/completed.json` の手動更新（`--no-commit`, `--dry-run`, `--json` 対応） |
| `reifu link [dir]` | スキルのリンク（`.agents/skills/` → `.claude/skills/`）と、古い構成の `links.targets`（`AGENTS.md` からのリンク）の検証（`--check`）および再構築（`--force`） |
| `reifu preset list / export` | 内蔵・カスタムプリセットの一覧表示および書き出し |
| `reifu preset apply <name> [dir]` | プリセットで決まる設定・`CORE.md`（古い構成では `AGENTS.md`）の Development commands・`.gitignore` だけを切り替え（`--dry-run`、`--json` 対応） |
| `reifu subagent init [dir]` | オプトインで Antigravity サブエージェント（`.agents/agents/neon-specialist.md`）配置と `CORE.md`（古い構成では `AGENTS.md`）への委譲ルール追記（`--model`, `--effort`, `--force`, `--dry-run`, `--json` 対応） |
| `reifu hook verify [--force] [--size <small\|medium\|large\|full>] [dir]` | `.reifu.jsonc` の `workflow.verify_steps` と、続けて `workflow.test_sizes` から選んだ大きさのコマンド（`--size` → `REIFU_TEST_SIZE` → `full` の順で解決。`full` は `medium` までで、`large` は `--size large` 明示時のみ）をシェル非経由で検証実行。同じ大きさで前回の合格から変更がなければ飛ばす（`--force` または `REIFU_VERIFY_FORCE` で必ず検証。`reifu run` のゲートでは必ず検証） |
| `reifu scan [dir]` | 作業ツリーや未 push のコミットの秘密情報・個人情報を検査（`--unpushed` / `--range` / `--json` / `--strict`） |
| `reifu version` | バージョン・コミットハッシュ・ビルド情報を表示（`--json`、`-v` / `--version` 対応） |
| `reifu version --check` | GitHub Releases で最新版を確認（`--json` 対応） |
| `reifu update` | 手動で最新版を導入（`--dry-run` / `--json` 対応） |
| `reifu help [cmd]` | 全体またはサブコマンド別のヘルプを表示 |

`reifu run --notify` は完了・停止時に通知します。`reifu run --notify=phase` では途中のフェーズ完了時にも通知します。プロジェクトの既定値は `.reifu.jsonc` の `runner.notify`（`off` / `end` / `phase`）で設定できます。未設定時は `off` です。

`reifu run --on-finish '<command>'` はラン終了後に指定コマンドを 1 回実行します。CLI 指定がなければ `REIFU_ON_FINISH` を使い、`--on-finish=""` で無効にできます。コマンドはプロジェクトルートで起動し、結果の JSON を標準入力から受け取ります。PowerShell 通知と Slack 投稿の例は [HOWTO](HOWTO.md#終了コマンド) を参照してください。

---

## 機能を追加する

```sh
reifu feature --agent codex --reviewer claude "キャッシュの有効期限を設定できるようにする"
reifu feature --agent codex --file requirements.md
reifu feature --agent codex
reifu run --agent codex --reviewer claude --skip-completed
```

引数を省略すると端末で要件を入力でき、パイプからは標準入力を読みます。端末では設計エージェントの質問にその場で回答できます。複数行の入力は単独の `.`、空行 2 回、または EOF で確定します。設計・レビュー後は仕様書とフェーズがコミットされ、実装は `reifu run` で始めます。

`reifu feature` の仕様・設計レビューには `prompts/spec_review.md`、`reifu run` のコードレビューには `prompts/review.md` を使います。各ファイルにプロジェクト固有の観点を追記できます。既定ではレビューワーが指摘を返し、担当エージェントが修正して再レビューを受けます。回数は `--review-retries`（既定 3、範囲 0〜9）で調整でき、`--fix` でレビューワーが直接修正します。

主担当は両コマンドで `--agent` または `runner.agent` で設定します。`reifu run --implementer` と設定の `runner.implementer` は互換エイリアスです。**JSON の破壊的変更**として、出力の `implementer` と `implement_agent` は `agent` に変わりました。

## 仕様・設計を単独でレビューする

Phase 0 で設計書・仕様書・実装フェーズを作成してコミットしたら、実装前に `reifu spec review` を実行します。手動での仕様追加や `reifu feature --no-review` の後にも使えます。既定では未完了フェーズと、その本文から参照される仕様書が対象です。設計書もレビューの資料に含まれます。

```sh
reifu spec review --agent codex --reviewer claude --dry-run
reifu spec review --agent codex --reviewer claude
reifu spec review --reviewer claude --phase 02_cache --spec docs/specs/002_cache.md --fix
```

`--dry-run` はエージェントを起動せず計画を表示します。`--phase` では完了済みフェーズも明示でき、`--spec` は自動抽出した仕様書一覧を置き換えます。どちらも繰り返し指定とカンマ区切りに対応します。`--fix` を付けるとレビューワーが直接修正します。既定では指摘を担当エージェントへ差し戻し、修正後に再レビューします。

## レビュー知見を引き継ぐ

`reifu run` は `docs/lessons/code_review.md` を実装担当とレビューワーに、`reifu feature` は `docs/lessons/spec_review.md` を設計担当とレビューワーに自動で渡します。レビューの差し戻しや `--fix` では、再発防止に使えるルールを対応するファイルに追記・統合するようエージェントに指示します。

`reifu lessons` で現在の知見と履歴件数を確認できます。`reifu lessons extract --dry-run` で抽出計画を確認し、`reifu lessons extract` で履歴を整理できます。既定では、更新後に機密スキャンを通過すると Git にコミットします。 [抽出の手順とオプション](HOWTO.md#レビュー知見を確認し過去の履歴から抽出する)

## reifu 本体の更新

`reifu version --check` で最新版を確認できます。GitHub Releases の配布物から導入した場合は、`reifu update --dry-run` で対象を確認し、ランが終わってから `reifu update` を実行してください。更新時は配布物を SHA-256 で照合します。winget、Homebrew、`go install` で導入した場合は同じ方法で更新してください。

対話実行では、対象コマンドの終了時に新しい版を最大 24 時間に 1 回お知らせします。`REIFU_NO_UPDATE_CHECK=1` でこの通知を止められます。詳しくは [HOWTO](HOWTO.md#reifu-本体の更新) を参照してください。

## エージェントのネットワーク

全内蔵プリセットは、依存を取得できるように Codex の `workspace-write` でネットワークを既定で許可します。既存プロジェクトで切り替えるには `reifu sandbox network on` または `reifu sandbox network off` を実行します。引数なしの `reifu sandbox network` で現在値を確認できます。

組み込みの Codex を `reifu run` で使うと、プロジェクトの信頼状態にかかわらず、正本のネットワークと承認の設定を起動引数で渡します。Codex が未信頼のプロジェクトの `.codex/` と rules を読み飛ばす場合は、ランの冒頭に注意を表示します。内容を確認してから、そのフォルダーで Codex を開いて信頼するか、`reifu codex trust` を実行してください。明示的な `untrusted` を解除するには、Codex の設定を利用者自身で変更します。

Claude Code・Gemini CLI・Antigravity も、信頼していないフォルダーではプロジェクトの設定の一部を読みません（Claude Code は `permissions.allow` を無視するので、プリセットが許すコマンドでも承認待ちになります）。ランで使うエージェントが信頼していなければ、ランの冒頭に注意が出ます。`reifu trust` で、プロジェクトで使うエージェントの信頼をまとめて登録できます（[HOWTO](HOWTO.md#エージェントでプロジェクトを信頼する)）。

組み込みのエージェントが利用の上限で止まると、reifu は復帰する時刻を残して、それまでそのエージェントでランを始めません。`reifu limits` で確認でき、課金でリセットしたときは `reifu limits clear <agent>` で解除します（[HOWTO](HOWTO.md#エージェントの利用の上限)）。

Claude は `--permission-mode acceptEdits`（`read-only` のときは付けません）と `--output-format stream-json` で動かし、途中の様子をログに出して、確認の要るツールを拒否されたらそのステップを止めます。

レビュー担当が返答の最後に `REIFU_REVIEW: pass` と書いたときだけ、そのフェーズを完了にして次へ進みます。`fail` や判定がないときは、コミットせずに止まります（[HOWTO](HOWTO.md#レビューの判定で止める)）。

`.reifu.jsonc` の `workflow.gate_steps` やテストの大きさごとの `workflow.gate_test_sizes` に書いたコマンド（ゲート）は、実装・レビューのあと、コミットの前に reifu がサンドボックスの外で動かし、失敗したら `docs/prompts/stage1_local.md`〜`stage3_pivot.md` の段階的エスカレーションテンプレートと `FAIL_REASON:` 履歴を使って同じエージェントに直させます。`ts-electron` では `workflow.gate_test_sizes.medium` に `npm run test:e2e` が入り、`medium` 以上のフェーズと最後のフェーズで回ります（`small` のフェーズでは回りません）。ゲートを変えたら、中身を確かめて `reifu gate approve` で承認してください。フェーズごとのテストの大きさ（`workflow.test_sizes`・フェーズファイルの `* **テスト**:`）は `reifu hook verify` とゲートに引き継がれ、後ろに未完了のフェーズがない最後のフェーズで全体（`large` を除く）を回します（[HOWTO](HOWTO.md#テストの大きさ)）。エージェントの 1 回の呼び出しの制限時間は `workflow.step_timeout` で、プリセットごとに決まっています（[HOWTO](HOWTO.md#コミットの前に-reifu-が検査するゲート)）。

エージェントごとの違いに合わせたいときは、入口のファイル（`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`）か `docs/agents/<agent>.md` にそのエージェントだけへの命令を、`.reifu.jsonc` の `agents.overrides.<agent>` にそのエージェントだけの制限を書きます（[HOWTO](HOWTO.md#エージェントごとに命令と制限を足す)）。`ts-electron` では、Codex に Electron を起動させない設定が最初から入ります。`go-wails`・`rust-tauri`・`rust-rune` にも、Codex に GUI を起動させない設定が同じように入ります（始め方は [HOWTO](HOWTO.md#ライブラリと-gui-のプリセットで作る)）。`ts-electron` のコマンドは、開発者モードの `npm run dev`、起動の `npm start`、インストーラーを作る `npm run package`（electron-builder の NSIS で `release/` に作る）、アイコンは `build/icon.png` です。

何を作るかが決まっていないときは `minimal` で作ります。`minimal` の Phase 0 では、エージェントが技術の方針に合う組み込みプリセットを勧め、決めた名前を `docs/design/01_project_overview.md` に `<!-- reifu:preset=<name> -->` として記録します。`reifu status` に勧めのプリセットが表示されたら、内容を確認してから `reifu preset apply <name>` で切り替えます。名前・エージェント・リンク・`sandbox`・`scan`・`runner` は残り、元の設定は `.reifu.jsonc.bak` に保存されます。

## reifu コマンドの実行を AI に任せる

Codex に reifu の実行・監視・エラー対応を任せるときは、対話用の Codex を `codex --sandbox workspace-write --ask-for-approval on-request` で起動します。reifu の実行に追加の権限が要るときは、その場で承認してください。reifu が起動するヘッドレス側のエージェントは、これまでどおりの設定で動きます。

## コミット・push 前の機密チェック

`reifu scan` はステージ済み・未ステージ・未追跡の変更を、`reifu scan --unpushed` は未 push の各コミットを検査します。`--range main..HEAD` で範囲を指定できます。結果にはルール、場所、伏せた値が出ます。エラーは終了コード `2` です。警告だけの場合は `0` を返し、`--strict` で `2` にできます。

`reifu hook verify` と `reifu run` の自動コミット前にも検査が入り、エラーで停止します。検出対象と許可設定は [機密チェックの仕様](docs/specs/010_secret_scan.md) を参照してください。

## コンパニオンアプリ・スクリプト連携

```sh
reifu feature --dir ./my-app --agent codex --stream-json --file requirements.md
reifu feature --dir ./my-app --stream-json --resume --reply "既定は 24 時間です"
```

`feature_waiting_input` は Exit 0 で終了します。質問への回答を集めてから再開し、対象を固定する場合はイベントの `session_id` を `--session` で指定します。回答は `--reply-file` からも渡せます。

```sh
reifu preset list --json
reifu new my-app --preset go-cli --dry-run --json
reifu init ./my-app --json
reifu sync ./my-app --dry-run --json
reifu link ./my-app --check --json
reifu status ./my-app --json
reifu phase list ./my-app --json
reifu run ./my-app --agent codex --reviewer claude --stream-json --cancel-on-stdin-eof
```

操作コマンドは単一 JSON 値を標準出力に返す。`link --check` はリンクに問題があると JSON を出して Exit 3 になる。`status` の `runner` で Git、フェーズ、未完了フェーズ（`pending_phases`）、エージェント、最新ランを確認できる。`pending_phases` と `run --skip-completed` は、Git 管理されるフェーズ完了台帳 `prompts/phases/completed.json`（時刻 `at`）と、`.reifu.run.json`・`.reifu/runs/<run_id>/run.json` の全ラン履歴（同一 `run_id` はチェックポイント優先・`started_at` 降順・同値は `run_id` 降順で各フェーズを含む最も新しいラン）のうち新しい方で完了／未完了を判断する（大文字小文字非区別、同時刻は台帳優先、壊れた `run.json` は飛ばす）。`run --skip-completed` のラン記録と件数は実行対象のフェーズだけを含む。プロジェクト全体の完了状態とコミットは `reifu phase list --json` で確認し、手動切替には `reifu phase mark / unmark` を使う。同期とセットアップの警告は `warnings` に入る。

`status --json` の `sandbox` に `mode` と `network_access` が入ります。`sandbox network on --json` は `network_access`、`changed`、`synced` を返します。ドリフト・衝突で同期が止まると Exit 2 になり、正本の変更は残ります。

`run --stream-json` の `run_started` と dry-run の `run_plan` に `network_access` が入ります。

`status --json` の `codex.trust` と `run --stream-json` の `codex_trust` は `trusted`、`untrusted`、`unknown` のいずれかです。信頼登録のレスポンスと終了コードは [コンパニオン API](docs/design/02_data_modeling.md#コンパニオン-api-のレスポンス) を参照してください。

`run --stream-json` は 1 行 1 イベントで、各行に `elapsed_ms` が入る。所要時間を報告するのは `heartbeat`、`step_completed`、`phase_completed`、`phase_failed` で、それ以外では `0` になる。終端は `run_plan` / `run_completed` / `run_failed` のいずれか 1 行で、早期エラーでは CLI が `run_failed` を補う。ブロックによる Exit 2 は `blocked`、それ以外のフォールバックは `failed`。`agy` のヘッドレス自動拒否で停止した場合は `phase_failed` / `run_failed` に `denied_commands` が含まれ、`reifu logs` および `.reifu/runs/<run-id>/<phase>_commands.json` でも確認できる。`implement_commit` / `review_commit` から再開したステップは `commit` / `step_completed` のみを発行する。端末通知のフォールバックは標準エラーに出力され、ストリーム時のランサマリ書き込み警告などは破棄される。

キャンセルするまで stdin のパイプを開いたまま、標準出力と標準エラーを読み続ける。読み手が止まるとエージェント出力にも背圧がかかる。開始前から stdin が閉じている場合は即キャンセルになり、dry-run では stdin を監視しない。通常実行の stdin 監視は `Read` が戻るかプロセスが終了するまで続く。キャンセルとタイムアウトはいずれも `failed` で、`error` の `context canceled` / `context deadline exceeded` で区別できる。詳しくは [HOWTO](HOWTO.md) と [イベントスキーマ](docs/design/02_data_modeling.md) を参照。

---

## ドキュメント

- **[HOWTO.md](HOWTO.md)** — 実践ワークフロー・フラグ一覧・カスタムプリセット作成・OS 別セキュリティガード＆終了コード
- **[docs/design/01_project_overview.md](docs/design/01_project_overview.md)** — プロジェクト概要・MVP スコープ・セキュリティ原則
- **[docs/design/02_data_modeling.md](docs/design/02_data_modeling.md)** — `.reifu.jsonc` / `.reifu.state.json` スキーマ・マージ＆ドリフト仕様
- **[docs/design/03_architecture.md](docs/design/03_architecture.md)** — アーキテクチャ・OS/WSL2 吸収・テスト戦略

---

## 開発・テスト

```sh
gofmt -s -w . && go vet ./...
go test ./...
CGO_ENABLED=0 go build ./cmd/reifu
```

### Windows Sandbox での隔離検証

Windows 11 Pro / Enterprise 以上で仮想化が有効な環境では、`reifu` 本体や生成プロジェクトの成果物をホスト環境から隔離して検証できます（既定はネットワーク・クリップボード・オーディオ・カメラ・プリンター無効、`ProtectedClient=Enable`、`ReadOnly=true`、成果物ディレクトリのみマウント）。

```powershell
# 初回のみ（管理者 PowerShell で実行し再起動）
Enable-WindowsOptionalFeature -FeatureName "Containers-DisposableClientVM" -All -Online

# reifu 本体をビルドして隔離検証
pwsh ./scripts/sandbox/launch.ps1 -Build

# ネットワークが必要な場合のみ明示的に有効化
pwsh ./scripts/sandbox/launch.ps1 -Build -EnableNetwork

# 起動せず生成される .wsb XML のみ確認
pwsh ./scripts/sandbox/launch.ps1 -Build -DryRun
```

Windows 向けの実行可能バイナリ／アプリを生成する 6 プリセット（`ts-electron` / `go-wails` / `rust-tauri` / `rust-rune` / `go-cli` / `rust-cli`）には、同じ方針の `scripts/sandbox/sandbox.wsb.tmpl` と `scripts/sandbox/launch.ps1` が自動で生成されます。詳細は [HOWTO](HOWTO.md#windows-sandbox-で成果物を隔離検証する) を参照してください。

### リリース

`main` で `release.ps1` を実行すると、最新のタグから次の版を決め、タグ `v<バージョン>` を打って push します。版はタグだけで決まるので、書き換えるファイルはありません。

```sh
pwsh ./release.ps1 minor -DryRun   # 次の版と、前の版からのコミットを表示するだけ
pwsh ./release.ps1 patch           # 例: v0.19.1 → v0.19.2（minor / major も可）
```

タグの push で Release ワークフローが動き、GitHub Releases に**すぐ公開されます**（下書きにはなりません）。未コミットの変更がある、`main` 以外にいる、`origin/main` とずれている、そのコミットの CI が通っていない、のどれかなら、タグを打たずに止まります。CI の確認に GitHub CLI（`gh`）を使います。

---

## ライセンス

[MIT License](LICENSE)
