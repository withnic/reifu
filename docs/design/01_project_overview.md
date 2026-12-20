# **01\_project\_overview — 霊符（reifu）**

# **1\. プロジェクト概要と目的**

**霊符（reifu）** は、複数の自律型AIコーディングエージェント（Claude Code、Codex CLI、Gemini CLI、Antigravity）を併用する開発者のための、**ローカル完結型AIボイラープレート＆マルチエージェント設定統合CLIツール**である。

## **解決する課題**

1. **プロジェクト立ち上げ時の反復作業の自動化**: 新規リポジトリ作成のたびに `CORE.md`（共通の行動規範）と各エージェントの入口のファイル（`CLAUDE.md`、`AGENTS.md`、`GEMINI.md`）、各エージェントの設定ファイル、設計ドキュメント雛形（`docs/`）、`.gitignore` を手作業または他者依頼で用意する手間をなくし、コマンド一発で展開する。
2. **「薄いグローバル・自己完結型ローカル」原則の実現**: グローバル設定（`~/.claude/` や `~/.codex/`）に強い禁止ルールや個別権限を溜め込むと、プロジェクトごとに「意図しないブロック」が発生しデバッグが困難になる。霊符はグローバル環境を一切汚さず、すべての規範・権限・フックをプロジェクトローカルに明示的かつ自己完結した形で配置する。
3. **プロジェクトローカルにおける「設定マスター不明（ドリフト）」の解消**: `CORE.md`（行動規範の正本）だけでなく、プロジェクト直下の **`.reifu.jsonc`（設定の正本）** を単一ソース（SSOT）とすることで、形式の異なる3エージェントの設定ファイル（`.claude/settings.json`、`.codex/config.toml`、`.gemini/settings.json`）を一元管理する。作業中にClaude Code等で「常に許可」を押して個別ファイルが書き換わった場合も、差分検知（ドリフト検知）と逆取り込み（`reifu sync --import`）により他のエージェントへ即座に横展開できる。
4. **実行環境（Windows / WSL2 / macOS）に応じた自動最適化**: `reifu init` 実行時に OS およびファイルシステム境界（NTFS vs ext4）を自動判別し、最適なリンク方式（ハードリンク / シンボリックリンク / コピーフォールバック）とOS固有のフックコマンドを自動選択する。

# **2\. 全体ワークフロー**

## **2.1 新規プロジェクト立ち上げ（`reifu new` / `reifu init`）**

1. 新規フォルダから立ち上げる場合は `reifu new my-app --preset go-cli`（フォルダ名必須・既存フォルダは拒否）を実行する。既存の空フォルダまたは `git init` 済みディレクトリに導入する場合は `reifu init --preset go-cli` を実行する（`[dir]` 省略時に空でなく `.git` も `.reifu.jsonc` もないディレクトリは `--force` なしでは拒否し、ホームディレクトリ直下は `--force` の有無にかかわらず無条件拒否する）。
2. 霊符が実行環境（`windows` / `wsl2-ext4` / `wsl2-ntfs` / `linux` / `darwin`）を自動判別する。
3. 内蔵テンプレート（またはユーザーカスタムプリセット）を展開し、以下を生成する:
   * `CORE.md`（全エージェント共通の行動規範の正本）＋入口のファイル `CLAUDE.md`（`@CORE.md`）/ `AGENTS.md`（Codex CLI）/ `GEMINI.md`（`@CORE.md`）/ `docs/agents/agy.md`（Antigravity。`reifu sync` で `.agents/rules/reifu-agent.md` に書き出す）。各入口のファイルは `CORE.md` を読ませたうえで、フックの有無などそのエージェントだけへの指示を書く（仕様 032）
   * `.agents/skills/`（存在する場合、Skills の正本として `.claude/skills/<name>` へスキル単位リンク同期）
   * （オプトイン）`reifu subagent init [dir]` 実行時、`.agents/agents/neon-specialist.md`（プリセット別・既定 `model: pro`）と `CORE.md`（古い構成では `AGENTS.md`）の委譲ルールを配置・追記
   * `.reifu.jsonc`（プロジェクトローカル設定マスター）
   * `.claude/settings.json`、`.codex/config.toml`（＋`.codex/rules/reifu.rules`）、`.gemini/settings.json`（`.reifu.jsonc` からコンパイル生成）
   * `.reifu.state.json`（同期状態スナップショット：`.gitignore` に自動追加）
   * `.gitignore`（AI作業用一時ファイル・ロックファイル除外済み）および `.gitattributes`（LF統一・Windows バッチのみ CRLF 例外。既存時は非破壊で保持）
   * `docs/design/01_project_overview.md` 〜 `03_architecture.md`（全体設計正本雛形）
   * `docs/specs/README.md`（機能仕様書兼チェックリスト保管場所）
   * `docs/adr/README.md`（設計判断の記録（ADR）の置き場所と書き方・命名・テンプレート。`CORE.md` §5 のコメントのルールが「判断はコメントではなく ADR に残す」と指す。`--no-docs` では README を省略し、共通規範のコメントの節は生成する。仕様 036）
   * `prompts/phase0.md` / `add_feature.md` / `spec_review.md` / `review.md`（初回設計・機能追加・仕様/設計レビュー・コード実装レビュー用プロンプト）
4. Phase 0 で作成した仕様書・設計書・フェーズ計画をコミットし、`reifu spec review` でレビューしてから `reifu run` で実装する。機能追加後に単独でレビューする場合も、既定では未完了フェーズとその参照先の仕様書が対象になる。

`python-uv` では Phase 1 の同じ作業単位で Python の初期化、軽量依存の同期、エントリーポイントの起動確認、軽量テストの作成を行う。Phase 0 の後で `minimal` から切り替えた利用者は、更新された Development commands の手順を作成済みの Phase 1 に取り込む。詳細は [仕様 034](../specs/034_python_uv_preset.md) §3.3・§3.7 を参照する。

## **2.2 日常開発と設定ドリフト同期（`reifu status` / `reifu sync`）**

1. 開発者が Claude Code / Codex CLI / Gemini CLI を切り替えながら開発を進める。
2. 対話操作で `.claude/settings.json` に `Bash(go get *)` 等が追記された場合、`reifu status` または `reifu sync` 実行時に `.reifu.state.json` とのハッシュ・管理項目比較により外部変更（DRIFT）を検知する。
3. `reifu sync` はデフォルトで上書きをブロックして警告を表示し、`reifu sync --import` で外部追加された安全な許可ルールを `.reifu.jsonc` へ逆取り込みした上で、他のエージェント設定へ自動展開する。

## **2.3 クローン後のリンク再構築（`reifu link`）**

1. CORE.md 構成（仕様 032 以降に作ったプロジェクト。`links.targets: []`）では、入口のファイルは独立したファイルなので `git clone` 後に作り直すものはない。`reifu link` はスキルのリンクだけを検証・再構築する。
2. ハードリンク構成の既存プロジェクト（`links.targets: ["CLAUDE.md", "GEMINI.md"]`）では、`git clone` すると Git の仕様上 `CLAUDE.md` と `GEMINI.md` が `AGENTS.md` と切り離された独立ファイルとして展開される。`reifu link` で `AGENTS.md` を正本としてリンクを再構築する。自動移行はせず、`HOWTO.md` の手動の移行手順で CORE.md 構成に移せる。

共有スキルは `.agents/skills/<name>/SKILL.md` を正本とする。`reifu link` と `reifu sync` は Claude Code 向けにスキル単位のリンクを作成し、`reifu status` はリンク状態を報告する。

# **3\. MVPスコープ定義**

| 区分 | 項目 | 内容・仕様 |
| :---- | :---- | :---- |
| **In-Scope** | サブコマンド (10種+) | **`reifu new <dir>`**: 新規ディレクトリを作成して雛形生成・リンク生成・初期コンパイル（`<dir>` 必須・既存ディレクトリ拒否）<br>**`reifu init [dir]`**: 既存ディレクトリへの導入・OS/FS自動判別・リンク生成・初期コンパイル<br>**`reifu link [dir]`**: スキルのリンクと `links.targets`（古い構成の `AGENTS.md` からのリンク）の検証・再構築<br>**`reifu sync [dir]`**: 各設定への非破壊コンパイル出力・`--import` による逆取り込み<br>**`reifu status [dir]`**: 状態・ドリフト診断レポート出力（`--quiet` / `--json` 対応）<br>**`reifu preset list / export / apply`**: プリセット一覧表示・ローカル書き出し・既存プロジェクトへの適用<br>**`reifu hook verify [dir]`**: クロスプラットフォーム検証フックのシェル非経由実行<br>**`reifu feature [request...]`**: 機能追加の対話 Q&A → 仕様書（`docs/specs/`）・設計書更新・フェーズ計画（`prompts/phases/`）生成 → レビュー（既定は差し戻しリトライ、`--fix` で直接修正）→ 自動コミット（テキスト引数・`--file`・TTY 対話・パイプ入力・コンパニオン向け `--json` / `--stream-json` 対応）<br>**`reifu spec review [dir]`**: 未完了フェーズ（`pending`）に紐づく仕様書（`docs/specs/*.md`）・設計書・フェーズ計画を `prompts/spec_review.md` で単独レビュー（既定は読み取り専用指摘＆差し戻しリトライ、`--fix` で直接修正、修正時のみスキャン＆自動コミット、`--phase` / `--spec` 絞り込み対応）<br>**`reifu run [dir]`**: `prompts/phases/*.md` の実装 → コミット → `prompts/review.md` レビュー（既定は指摘のみ＆差し戻しリトライ、`--fix` でレビューワー直接修正）→ コミットを複数エージェント間で自動オーケストレーション実行（`--agent` / `--reviewer`、`claude` / `codex` / `gemini` / `agy` 対応、`--resume`・リアルタイム進捗＆ハートビート・ログ／レビュー履歴保存対応）<br>**`reifu logs [dir]`**: `reifu run` の進捗サマリー・実装ログ・レビューレポートの安全な読み取り専用閲覧（`--list` / `--run` / `--phase` / `--review` / `-f` 追従 / `--json` 対応）<br>**`reifu ps [dir]` / `reifu cancel [id|pid|dir]`**: 実行中の `reifu` 長時間プロセス（`run` / `feature` / `spec review` / `lessons extract`）の一覧表示（ディレクトリ・経過時間・状態）および別端末からの協調キャンセル・強制終了（`--all` / `--wait` / `--force` / `--json` 対応）<br>**`reifu lessons [show|extract] [dir]`**: コードレビュー・仕様レビューの再発防止知見（`docs/lessons/code_review.md`・`spec_review.md`）の表示、および過去レビュー履歴（`.reifu/runs/`・`.reifu/features/`）からの振り返り抽出・自動コミット |
|  | 内蔵プリセット | `minimal`（標準・言語非依存）、`go-cli`、`ts-web`、`ts-electron`、`rust-cli`、`python-uv`（uv / ruff / pytest）、`kotlin-android`、`go-library`（Go ライブラリ）、`go-wails`（Wails v3）、`rust-tauri`（Tauri 2）、`rust-rune`（Rune） |
|  | アーキテクチャ | Go 1.23+ 標準ライブラリのみで完結（外部依存なし、JSONC/簡易TOML実装を内製） |
|  | プラットフォーム | Windows 11（PowerShell 7）、WSL2（Ubuntu）、macOS、Linux |
| **Out-of-Scope** | グローバル管理 | `~/.claude/` 等のホームディレクトリ配下設定の書き換え・管理非対応 |
|  | リモート依存 | クラウド同期やリモートリポジトリからの自動ダウンロード非対応 |
|  | UI形態 | TUI（フルスクリーン画面）やGUI非対応（CLIフラグ・設定ファイル編集のみ） |

# **4\. 非機能要件・セキュリティ原則**

## **4.1 性能と応答性**

* **起動・実行速度**: 全サブコマンドが **50ms 以内** に完了すること（シェルプロンプトやフックからの呼び出しに耐えうる高速性）。※テストでは環境負荷によるフレークを避けるため厳格なミリ秒アサーションは行わない。

## **4.2 安全性・非破壊性・セキュリティ境界**

* **非破壊原則**: 既存ファイルの上書きは `--force` 明示時を除き原則禁止（新規追加または非破壊マージのみ）。
* **アトミック書き込み**: ファイル書き込みはすべて同一ディレクトリ内の一時ファイル経由のアトミックリネーム（`Sync()` 後の `os.Rename`）で行い、途中中断による設定ファイル破損を防止する。
* **管理外フィールドの保持**: 設定ファイル内の霊符管理外フィールド（各ツール固有のUI設定やローカル状態）は削除・破壊せず保持する。
* **プロジェクト境界の厳守**: `links.targets` や設定ファイルの書き込み先について、パストラバーサル（`..`・絶対パス）およびプロジェクト外を指すシンボリックリンク追従を禁止し、グローバル環境や他プロジェクトへの書き込みを完全に遮断する。
* **信頼境界とフック警告**: `.reifu.jsonc` はソースコードと同等の信頼境界として扱う。未信頼リポジトリの初回同期（`STATE_MISSING`）や `hooks.verify_command` 変更時には実行されるフックコマンドを `stderr` に明示警告し、`--no-hooks` でフック反映を抑止できるようにする。
* **逆取り込みガード**: `reifu sync --import` で過度に広範または危険なコマンドパターン（`*`、シェル起動系、`rm -rf *`、`git push *` 等）や `deny_commands` と矛盾するパターンを自動昇格させないガードを設ける。
* **`deny_paths` の位置づけ**: `deny_paths`（`.env` 保護等）はエージェントのファイル操作ツールに対する補助防御であり、Gemini CLI / Codex CLI やシェル経由の読み取りまでは完全には防げないため、機密ファイルは原則ワークスペース外に置く運用を前提とする。

## **4.3 規格・標準化**

* **文字コード・改行コード**: 生成・出力するすべてのテキストファイル（Markdown / JSON / JSONC / TOML）は **UTF-8（BOMなし）・LF（`\n`）** に統一する。
* **シングルバイナリ配布**: `CGO_ENABLED=0` でクロスコンパイル可能な単一バイナリとしてビルドできること。
