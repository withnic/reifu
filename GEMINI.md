# **AGENTS.md — 霊符（reifu）**

# **1\. プロジェクト概要と参照ドキュメント**

このリポジトリは **霊符（reifu）**（複数AIエージェント対応のローカル完結型ボイラープレート＆プロジェクトローカル設定統合CLIツール）の実装である。設計の詳細・仕様・データ構造については、実装前に必ず以下のドキュメントをすべて読み込むこと。

* `docs/design/01_project_overview.md`: 目的・全体ワークフロー・MVPスコープ・非機能要件  
* `docs/design/02_data_modeling.md`: データ構造（`.reifu.jsonc` / `.reifu.state.json`）・コンパイル＆3-wayマージ仕様・状態遷移・終了コード  
* `docs/design/03_architecture.md`: アーキテクチャ・ディレクトリ構成・OS/WSL2差異吸収・リンク戦略・テスト戦略  
* `docs/specs/`: 機能追加ごとの仕様書兼タスクチェックリスト  
* `prompts/add_feature.md` / `prompts/review.md`: 機能追加・共通コードレビュー用プロンプト

**エージェント共通構成（Single Source of Truth）**: 本ファイル `AGENTS.md` をリポジトリルートの唯一のマスター定義とし、`CLAUDE.md` および `GEMINI.md` は本ファイルへのハードリンクとして配置する。そのため、特定エージェント固有のツール名・挙動に依存せず、Codex CLI / Antigravity / Gemini CLI / Claude Code（claude \-p ＋ ccw）のいずれでもそのまま機能する中立かつ自律的な行動規範を記述する。

# **2\. 自律実行における行動規範**

本プロジェクトは非対話・自律モード（Codex CLI / Antigravity / Gemini CLI / `claude -p` ＋ `ccw`）を使用して完全自律で実装・検証を行う。エージェントは以下の行動規範を最優先で遵守すること。

* **質問・確認の禁止**: 実行中にユーザーへ質問したり、選択肢を提示して判断を仰いだりしないこと。仕様の解釈に迷う場合は、まず `docs/` 配下の設計書を確認し、それでも明記されていない細部は最も安全でシンプルかつ標準的な設計判断を自律的に採用して進めること。  
* **3段階エスカレーション修復ループ（各段階3回・計9回上限）**: ビルド・Lint・テスト失敗が発生した場合、同じ箇所の微調整を延々と繰り返すことを禁止し、以下の3段階で視点を切り替えながら自律修復を行うこと。  
  * **Level 1（試行 1〜3回目：実装デバッグ）**: 該当関数・ロジック・型不整合の局所修正。3回で解決しなければ Level 2 へ移行する。  
  * **Level 2（試行 4〜6回目：周辺調査・構造変更）**: 中途半端なパッチをロールバック・整理した上で、テスト前提・モック・OS差異（Windows / WSL2 / macOS のパス・改行・ハードリンク・権限）・ファイルロック競合など別レイヤーを調査し、構造を変えて最大3回修正する。  
  * **Level 3（試行 7〜9回目：代替アプローチへのピボット）**: `docs/` の受け入れ基準を満たす別の技術アプローチ・シンプルな代替設計へ方針転換して組み直し、最大3回検証する。  
* 全3アプローチ（計9回）をやり切っても解決しない場合のみ試行を打ち切り、検証結果と根本原因を `BLOCKED_REPORT.md` にまとめて終了すること。  
* **テスト改ざんの禁止**: テストケースの削除、アサーションの緩和、スキップによって見かけ上グリーンにする行為は厳禁とする。

# **3\. 技術スタック・環境前提**

| 項目 | 設定内容・規約 |
| :---- | :---- |
| 言語 / ランタイム | Go 1.23+（`CGO_ENABLED=0` シングルバイナリビルド対応） |
| 対象OS / 環境 | Windows 11（PowerShell 7） / WSL2（Ubuntu） / macOS / Linux クロスプラットフォーム対応 |
| 依存関係ルール | **Go 標準ライブラリのみ（ゼロ外部依存）**。`go.mod` に外部サードパーティモジュールを追加しないこと |
| 文字コード / 改行 | ソースコードおよびツールが生成する全ファイルは UTF-8（BOMなし） / LF（`\n`）統一 |

# **4\. コーディング規約・設計原則**

* **仕様厳守（YAGNI）**: `docs/` に記載のない機能（グローバル設定ファイル `~/.claude/` 等への書き込み、TUI、ネットワーク通信等）や過剰な抽象化を独断で実装しないこと。  
* **堅牢なエラー処理**: エラーを握りつぶさず、`fmt.Errorf("...: %w", err)` で原因と対象ファイルパスが特定できるエラーラップを行うこと。  
* **アトミックI/Oと非破壊性**: すべてのファイル書き出しは同一ディレクトリ内の一時ファイル作成＋`Sync()`＋`os.Rename` によるアトミック書き込みで行い、失敗時の一時ファイル残骸を確実にクリーンアップすること。`init` / `sync` / `link` の書き込み系操作は `.reifu.lock`（タイムアウト 5 秒）で排他制御し、Windows の一時的なファイルハンドル競合（`ERROR_SHARING_VIOLATION` 等）に対するリトライを備えること。また `--json` 出力時は `stdout` に JSON 以外を一切混入させないこと。  
* **環境依存の隔離**: OS・WSL2判定、パス境界チェック、ハードリンク/シンボリックリンク操作は必ず `internal/sysenv` と `internal/fsx` に隔離し、ドメインロジック（`internal/jsonc`、`internal/compiler`、`internal/syncer`）に混入させないこと。  
* **テンプレートデリミタ**: テンプレート展開には `[[` と `]]` をデリミタとして使用し、ドキュメント内の `{{ }}` と衝突させないこと。

# **5\. ビルド・テスト・検証コマンド**

実装中および完了前には以下のコマンドで動作を確認すること（Claude Code 利用時は `.claude/settings.json` の `Stop` フック、Gemini CLI 利用時は `.gemini/settings.json` の `AfterAgent` フックでも自動検証される）。

* **Incremental Scope:** Run fast unit tests on the modified module/package first; reserve full-suite and race-detector runs (`-race` / sanitizers) for final verification on concurrent code.
* **Synchronous Only:** Execute tests synchronously and wait for completion; never spawn background jobs or repeatedly poll logs.
* **Zero-Output Success:** Never pass verbose flags (`-v`, `--verbose`, `--nocapture`) on initial runs; suppress all output on success (`0` chars) and emit only extracted failure/race lines with a non-zero exit code.
* **Native Tooling Only:** Use the repository's native test runner or built-in wrapper without assuming external task runners (`make`, `just`).

* **フォーマット / Lint**: `gofmt -s -w . && go vet ./...`  

* **ビルド検証**: `go build ./cmd/reifu`

* **機密保護**: コミットの前に `reifu hook verify` が秘密情報と個人情報（ホームのパス・メールアドレス・API キー）を探す。例には `C:\Users\me`・`you@example.com` のような例示用の値を使う。
* **agy（Antigravity）を動かさない**: agy 以外のエージェントは、`agy` をシェルから実行したり、`reifu run` で `agy`（`antigravity`）を実装・レビュー担当に指定したりしないこと。Antigravity の規約は、ほかの AI から個人のログインで agy を動かすことを禁じている（`reifu sync` が各エージェントの設定でも止める）。agy の担当が要るときは、人に頼むこと。

※権限ガードレール（`.env` 読み書き禁止、`git push` / `git reset --hard` / `rm -rf` 等の禁止）はグローバル設定およびプロジェクト設定で強制されている。
