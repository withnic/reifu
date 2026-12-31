# HOWTO — 霊符（reifu）詳細ガイド

このドキュメントでは、`reifu` の実践的な使い方、日常運用、カスタムプリセットの作成方法、セキュリティ機能の仕組みを詳しく説明します（インストール方法やコマンド一覧は [README.md](README.md) を参照してください）。

---

## 1. プロジェクト立ち上げパターン

### パターン A: ゼロから新規プロジェクトを作る

```sh
reifu new my-app --preset go-cli
cd my-app
git init
```

生成される主なファイル：

```text
my-app/
├── CORE.md                     # 全エージェント共通の行動規範の正本
├── CLAUDE.md                   # Claude Code の入口（@CORE.md ＋ Claude Code だけへの指示）
├── AGENTS.md                   # Codex CLI の入口（CORE.md を読む指示 ＋ Codex CLI だけへの指示）
├── GEMINI.md                   # Gemini CLI の入口（@CORE.md ＋ Gemini CLI だけへの指示）
├── .reifu.jsonc                # 全エージェント設定の正本（SSOT）
├── .reifu.state.json           # 同期スナップショット（.gitignore 済み）
├── .gitattributes              # 改行コード LF 統一（既存リポジトリでは非破壊で保持）
├── .claude/settings.json       # Claude Code 設定
├── .codex/config.toml          # Codex CLI 設定
├── .codex/rules/reifu.rules    # Codex CLI 禁止コマンドルール（deny_commands から生成）
├── .gemini/settings.json       # Gemini CLI 設定（context.fileName は GEMINI.md）
├── .agents/rules/reifu-agent.md # docs/agents/agy.md から書き出す Antigravity 用の指示
├── docs/
│   ├── agents/
│   │   └── agy.md              # Antigravity だけへの指示（reifu sync で書き出す）
│   ├── adr/                    # 設計判断の記録（ADR）
│   │   └── README.md           # ADR の書き方・命名・テンプレート
│   ├── design/                 # 【常に最新】全体設計（ファイル / DB 含む）
│   │   ├── 01_project_overview.md
│   │   ├── 02_data_modeling.md
│   │   ├── 03_architecture.md
│   │   └── 04_architecture_rules.md
│   ├── prompts/                # 段階的エスカレーション修復テンプレート（Level 1〜3）
│   │   ├── stage1_local.md
│   │   ├── stage2_expand.md
│   │   └── stage3_pivot.md
│   └── specs/                  # 【機能ごとに増える】仕様書兼チェックリスト
│       └── README.md
└── prompts/
    ├── README.md               # 【人間用】実行ガイド・ヘッドレス連続実行コマンド例
    ├── phase0.md               # 【AI用・対話】全体設計＋prompts/phases/01〜NN 生成
    ├── spec_review.md          # 仕様・設計・実装フェーズのレビュー
    ├── add_feature.md          # 【AI用・対話】docs/specs/NNN_xxx.md 作成 → design 更新 → 追加フェーズ生成
    ├── review.md               # 【AI用】共通レビュー＋ドメイン知見を docs/design/ へ還元
    └── phases/                 # 【自動実行キュー】実装フェーズ（01_xxx.md ...）専用
        └── .gitkeep
```

その後、好きな AI エージェントに `prompts/phase0.md` を渡して以下を進めます：
1. 対話による要件整理と `docs/design/01〜03`・`docs/specs/001_initial_mvp.md` の作成
2. 規模に応じた最適なフェーズ数（`prompts/phases/01_*.md` 〜 `NN_*.md`）の協議・生成
3. 設計・フェーズファイルをコミットし、`reifu spec review --agent codex --reviewer claude` で初回の仕様・設計レビューを実行
4. `reifu run --agent codex --reviewer claude` で各フェーズの実装・コミット・コードレビューを実行。進捗や結果の確認は「[6. フェーズの自動実行・台帳管理・ログ閲覧](#6-フェーズの自動実行台帳管理ログ閲覧reifu-run--reifu-phase--reifu-logs)」を参照
5. MVP 完了後は `reifu feature` で仕様と追加フェーズを作成し、`reifu run` で実装を継続

### パターン B: 自前の仕様書ファイルから始める（`--spec`）

すでに要件メモや設計案の Markdown / テキストファイルがある場合は `--spec` で渡せます。

```sh
reifu new my-app --preset go-cli --spec ./draft-spec.md
```

* 指定ファイルが `docs/specs/000_source_spec.md`（UTF-8 / LF 正規化済み）として取り込まれます。
* `prompts/phase0.md` が自動的に「`docs/specs/000_source_spec.md` を読み解き、不足・曖昧な点だけ確認して `docs/design/01〜03` と `prompts/phases/01_*.md〜` を作るモード」に切り替わります。

### パターン C: 既存リポジトリへ導入する（`reifu init`）

```sh
cd existing-repo
reifu init --preset ts-web
```

* 誤爆防止のため、`reifu init` で `[dir]` を省略したときに「非空かつ `.git` も `.reifu.jsonc` もないディレクトリ（例: `projects/` のような親フォルダ）」だった場合は `--force` なしでは拒否されます。
* ホームディレクトリ直下への `new` / `init` / `sync` / `link` は `--force` を付けても無条件で拒否されます。

### よく使うフラグ（`new` / `init`）

| フラグ | 説明 |
| :---- | :---- |
| `--preset <name>` | プリセット名（省略時: `minimal`、内蔵: `minimal` / `go-cli` / `ts-web` / `ts-electron` / `rust-cli` / `python-uv` / `kotlin-android` / `go-library` / `go-wails` / `rust-tauri` / `rust-rune`） |
| `--name <str>` | プロジェクト名（省略時はディレクトリ名） |
| `--spec <file>` | 既存仕様書を `docs/specs/000_source_spec.md` へ取り込む（`--no-docs` と併用不可） |
| `--agents <csv>` | 対象エージェントを絞る（例: `--agents claude,codex`） |
| `--link-mode <mode>` | リンク方式を指定（`auto` / `hard` / `symlink` / `copy`） |
| `--no-docs` | `docs/` および `prompts/` の生成を省略 |
| `--no-settings` | 各エージェント設定と `.reifu.state.json` の初期生成を省略 |
| `--no-hooks` | 完了検証フックの出力を省略 |
| `--strict` | 既定の「`*` 許可＋強化 `deny_commands`」の代わりに、プリセット別の厳格なコマンド許可リスト（`strict_allow_commands`）を `.reifu.jsonc` に書き出す |
| `--dry-run` | ファイルを書き込まずに変更予定だけ表示 |
| `--force` | 既存ファイルの上書きを許可（`init` のみ） |

---

## 2. 日常開発と設定ドリフト運用

### 機能を追加・仕様変更する（`reifu feature` → `reifu run`）

```sh
reifu feature --agent codex --reviewer claude "キャッシュの有効期限を設定できるようにする"
reifu feature --agent codex --file requirements.md
reifu feature --agent codex
```

位置引数・`--file`・標準入力のいずれかで要件を渡します。端末で要件を省略すると入力案内が出ます。質問にも続けて回答でき、単独の `.`、空行 2 回、または EOF で複数行の入力を確定します。回答前に終了したときは `reifu feature --resume` で質問に戻れます。要件・回答ファイルは 256 KiB 以下の UTF-8 テキストを使用してください。`--dir` で別のプロジェクトを指定しても、ファイルの相対パスは呼び出し元のディレクトリを基準に解決します。

設計担当は `prompts/add_feature.md` をもとに `docs/specs/` の仕様書、`docs/design/` の更新、`prompts/phases/` の実装フェーズを作成します。仕様書には受け入れ基準とテストを `T1` などの ID で対応づけた「テスト設計」を含め、各フェーズの完了条件はそのフェーズで書くテストの ID を引きます。`prompts/spec_review.md` に仕様・設計の観点を、`prompts/review.md` に実装コードの観点を追記できます。既定ではレビューの指摘が設計担当または実装担当へ差し戻されます。`--review-retries` で回数を指定でき、`--fix` を付けるとレビューワーが直接修正します。

`reifu feature` は設計レビュー合格後に成果物をコミットします（手動でコミットする場合は `--no-commit`）。作成したフェーズは `reifu run --agent codex --reviewer claude` で実装します（既定で完了済みフェーズはスキップされます）。`--phase` で 1 件、`--from` で指定フェーズ以降を選べ、完了済みフェーズを強制的に再実行したい場合は `--force` を付けます。進捗やコードレビューの結果は `reifu logs` と `reifu logs --review` で確認できます。

主担当の設定は `--agent` / `runner.agent` に統一されています。`reifu run --implementer` と `runner.implementer` は互換エイリアスです。それぞれ新旧の名前を同時に指定するとエラーになります。**JSON の破壊的変更**として、従来の `implementer` / `implement_agent` は `agent` に置き換わりました。

### 仕様・設計を単独でレビューする

Phase 0 で設計書・仕様書・実装フェーズを作成してコミットしたら、実装前に `reifu spec review` を実行します。手動での仕様追加や `reifu feature --no-review` の後にも使えます。既定では未完了フェーズと、その本文から参照される仕様書が対象です。設計書もレビューの資料に含まれます。

```sh
reifu spec review --agent codex --reviewer claude --dry-run
reifu spec review --agent codex --reviewer claude
reifu spec review --reviewer claude --phase 02_cache --spec docs/specs/002_cache.md --fix
```

`--dry-run` はエージェントを起動せず計画を表示します。`--phase` では完了済みフェーズも明示でき、`--spec` は自動抽出した仕様書一覧を置き換えます。どちらも繰り返し指定とカンマ区切りに対応します。`--fix` を付けるとレビューワーが直接修正します。既定では指摘を担当エージェントへ差し戻し、修正後に再レビューします。

合格時に変更があれば機密スキャンを行い、`--no-commit` の指定がなければコミットします。レポートは `.reifu/spec-reviews/<review-id>/review.md` に保存します。`--json` は計画または結果を単一の JSON で、`--stream-json` は進捗を NDJSON で出力します。

### レビュー知見を確認し過去の履歴から抽出する

`reifu run` は `docs/lessons/code_review.md` を実装担当とレビューワーに、`reifu feature` は `docs/lessons/spec_review.md` を設計担当とレビューワーに自動で渡します。次の実行ステップで最新の内容を読み込みます。差し戻し修正や `--fix` では、再発しうる具体的なルールだけを対応するファイルに追記・統合するよう指示します。繰り返し使える知見が見つかったときに作成し、Git で管理します。

```sh
reifu lessons
reifu lessons show ./project --json
reifu lessons extract ./project --dry-run --kind code --limit 10
reifu lessons extract ./project --kind spec --agent codex --no-commit
```

`show` は知見の有無・項目数・バイト数・本文と、`.reifu/runs/`（コード）・`.reifu/features/`（仕様・設計）の履歴件数を表示します。

`extract` は既定で両種別（`--kind all`）の最新 20 件ずつを対象にします。`--kind code` / `spec` で対象を絞り、`--limit` で種別ごとの件数を 1〜100 に指定できます。`--agent` でプロジェクト既定のエージェントを上書きでき、`--timeout` は 1 回の呼び出しに適用されます（既定は `workflow.step_timeout` または 30 分、`0` で無制限）。`--dry-run` は対象件数と実行計画を表示します。どちらのサブコマンドでも `--json` でレポートを取得できます。

抽出は既定でクリーンな Git ワークツリーを要求し、更新があれば機密スキャンを通過したあとに自動コミットします。手動で差分を確認してコミットするには `--no-commit` を使います。`--allow-dirty` は作業中の変更がある場合にも実行を許可し、自動コミット時は既存の変更もコミット対象に含まれます。

### 設定を変更して全エージェントへ反映する
`.reifu.jsonc` を編集してから `reifu sync` を実行します。

```sh
reifu sync --dry-run   # 事前確認
reifu sync             # 反映
```

### エージェント側で追加された許可ルールを逆取り込みする（`--import`）
作業中に Claude Code 等で「常に許可」を押して `.claude/settings.json` が外部変更された場合、通常の `reifu sync` は上書きを防ぐため終了コード `2` で停止します。

```sh
reifu status                 # DRIFTED を確認
reifu sync --import --dry-run
reifu sync --import          # .reifu.jsonc のコメントを保持したまま追記し他エージェントへ展開
```

**危険コマンドガード**: `*`、シェル起動系（`sh` / `bash` / `pwsh` / `cmd` 等）、`sudo` / `env` ラッパー、`rm -rf *`、`git push *`、`git reset --hard*`、`curl *` / `wget *`、および `deny_commands` と矛盾するパターンは `--import` 時に自動拒否されます（終了コード `2`）。

### `git clone` 後のリンク修復・ベースライン作成・フェーズ完了状態
CORE.md 構成（`links.targets: []`）では入口のファイルはそれぞれ独立したファイルなので、`git clone` してもそのまま使えます。`reifu link` が扱うのはスキルのリンク（`.agents/skills/` → `.claude/skills/`）だけです。古い構成（`links.targets: ["CLAUDE.md", "GEMINI.md"]`）では、Git はハードリンクを保持しないため、`git clone` した直後は `CLAUDE.md` / `GEMINI.md` が独立コピーになります。また `.reifu.state.json` およびランの実行記録（`.reifu.run.json`・`.reifu/runs/`）は `.gitignore` 対象のため未存在です。

```sh
reifu link --check     # リンク切れを検知（Exit 3。CORE.md 構成ではスキルのリンクだけ）
reifu link --force     # スキルのリンクと、古い構成では AGENTS.md へのリンクを再構築
reifu sync             # .reifu.state.json の初回ベースラインを作成
reifu status --quiet   # 異常なし（Exit 0）を確認
reifu phase list       # 台帳から引き継がれた完了状態を確認
```

フェーズの完了状態は Git に含まれる台帳 `prompts/phases/completed.json` に記録されているため、`git clone` し直してランの記録が空になっても完了済みフェーズはそのまま維持されます。`reifu status --json` の `runner.pending_phases` や既定の `reifu run` は未完了フェーズだけを対象にし、完了済みのフェーズは新しいランの記録から除外します。

### Git ワークツリーを作成・管理する

bare 構成では、親ディレクトリに `.bare/`、そこを指す `.git` ファイル、既存の `main/` ワークツリーを置く。親または `main/` から実行できる。

```shell
reifu worktree add topic -b feat/topic --from main
reifu worktree list
reifu worktree open topic --dry-run
reifu worktree open topic
reifu worktree sync-root --dry-run
reifu worktree sync-root
reifu worktree remove topic --delete-branch
```

作成先は bare 構成なら親直下の `topic/`、通常構成ならリポジトリの隣の `<repo>-topic/`。`--path` で変更できる。`open` と `remove` はディレクトリ名、ブランチ名、パスで対象を指定できる。削除は対象のワークツリー外から行う。`--delete-branch` はマージ済みブランチも削除し、`--force` を併用すると未マージのブランチや変更を含むワークツリーも削除できる。

`sync-root` は bare 構成の親に各エージェントの短い入口ファイル、検証フックを省いた権限設定、スキルリンクを展開する。あわせて未存在時のみ `STATUS.md`（ワークツリー稼働状況・最大 80 行以内）・`HANDOFF.md`（セッション・エージェント間引き継ぎ）・`INDEX.md`（知見インデックス）・`knowledge/` ディレクトリを非破壊で生成し、入口ファイルに開始時の `STATUS.md` 先読み、区切りごとの更新、および完了時の後処理ルール（`knowledge/` 抽出・`INDEX.md` 更新・`STATUS.md` 完了更新）を記載する。`reifu new` / `init` が生成する `CORE.md` にも同じ運用ルールが含まれるため、各ワークツリー内からエージェントを起動した場合にも適用される。bare 構成の親に `STATUS.md` がある場合、`add` と `remove` はテーブル行の追加・再アクティブ化・完了更新も自動同期する（80 行超過時は標準エラーに警告）。親から実行すると `main` または `master` のワークツリーの設定を優先し、ワークツリー内から実行するとそのワークツリーの設定を使う。

元ワークツリーの `.reifu.jsonc` で作成時の処理を設定する。

```jsonc
{
  "worktree": {
    "copy_files": [".env", ".env.local"],
    "trust": false,
    "post_create": ["pwsh", "-File", "./scripts/worktree-setup.ps1"],
    "open_command": ["zed", "-n"],
    "protected_branches": ["main", "develop"]
  }
}
```

コピー元は bare 構成の親、元ワークツリーの順に探す。コピー先に同名ファイルがある場合やコピー元が見つからない場合はスキップする。新ワークツリーに `.reifu.jsonc` があればリンクを構築して設定を同期し、`.reifu.state.json` を作る。`--trust` または `worktree.trust: true` で利用者設定に新しいパスの信頼を登録し、`--no-trust` で省略できる。

`post_create` は新ワークツリーをカレントディレクトリとして、配列の先頭を実行ファイル、残りを引数として実行する。`--no-hook` で省略できる。フックが失敗すると、コマンドはエラーを返し、作成済みワークツリーが残る。

| 環境変数 | 値 |
| :---- | :---- |
| `REIFU_WORKTREE_PATH` | 新ワークツリーの絶対パス |
| `REIFU_WORKTREE_NAME` | `add` に渡した名前 |
| `REIFU_WORKTREE_BRANCH` | チェックアウトしたブランチ |
| `REIFU_WORKTREE_SOURCE` | 元ワークツリーの絶対パス。元がなければ空 |
| `REIFU_WORKTREE_BARE_ROOT` | bare 構成の親の絶対パス。通常構成では空 |

`open` と `add --open` では `--editor`、環境変数 `REIFU_EDITOR`（例 `code -n`）、`worktree.open_command` の順でエディタを選ぶ。ワークツリーの絶対パスが末尾に 1 引数として渡る。`--json` の結果は標準出力に、フックの出力や警告は標準エラーに出る。`add`、`remove`、`open`、`sync-root` は `--dry-run` で事前確認できる。

### ハードリンク構成の既存プロジェクトを CORE.md 構成へ移す

`AGENTS.md` を `CLAUDE.md` / `GEMINI.md` へハードリンクする古い構成（`links.targets: ["CLAUDE.md", "GEMINI.md"]`、`CORE.md` なし）のプロジェクトは、そのまま `reifu sync`・`reifu link`・`reifu status`・`reifu preset apply`・`reifu subagent init`・`reifu run` で動き続けます。reifu は既存の `.reifu.jsonc` もファイルも書き換えません。エージェントごとに違う指示を書きたいときは、次の手順で手動で移します（`AGENTS.md` に書き足した内容の振り分けは機械では決められないため、自動移行のコマンドはありません）。

1. `AGENTS.md` の中身を `CORE.md` に移し、エージェント固有の記述（フックでの自動検証など）を各入口のファイルへ移します。
2. `CLAUDE.md`・`GEMINI.md`（ハードリンク）を消し、入口のファイルとして書き直します（`reifu new` で作った別のプロジェクトの雛形を参考にしてください）。`AGENTS.md` を Codex CLI 用の入口のファイルに書き直します。
3. 必要なら `docs/agents/agy.md`（Antigravity だけへの指示）を作ります。
4. `.reifu.jsonc` を次のようにして `reifu sync` を実行します。

   ```jsonc
   "agents": { "targets": ["claude", "codex", "gemini"], "gemini_context_file": "GEMINI.md" },
   "links": { "mode": "auto", "targets": [] }
   ```

5. `reifu link --check` で確かめます（CORE.md 構成ではスキルのリンクだけを確かめます）。

`links.targets` に `CORE.md` は書けません（`reifu link`・`init`・`preset apply`・`subagent init` が拒否します）。

---

### Skills を 4 エージェントで共有する

1. `.agents/skills/<name>/SKILL.md` を正本として作成します。補助スクリプトや参照資料も同じスキルディレクトリに置けます。
2. Antigravity、Codex CLI、Gemini CLI は `.agents/skills/` から読み込みます。Claude Code 向けには `reifu sync` または `reifu link` で `.claude/skills/<name>` へのリンクを作成します。初回導入時の `reifu init` も、既存の正本があればリンクを作成します。
3. `reifu sync --dry-run` で変更をプレビューし、`reifu status` または `reifu link --check` で反映を確認します。`.claude/` がまだない場合は `reifu sync --create` または `reifu link` を使います。
4. `git clone` 後、`reifu link --check` で共有スキルが独立コピーになっている場合は、宛先に保存すべきローカル編集がないことを確認してから `reifu link --force` で再構築します。

`.reifu.jsonc` で正本と宛先を指定できます。省略時は以下の設定が既定値で、`.claude/skills` は `agents.targets` に `claude` が含まれる場合に選ばれます。`enabled: false` または `targets: []` で同期を無効化できます。

```jsonc
"skills": {
  "enabled": true,
  "source": ".agents/skills",
  "targets": [".claude/skills"]
}
```

Claude Code 専用スキルは、共有スキルとは別の名前で `.claude/skills/<name>/SKILL.md` に手動配置できます。正本にも管理履歴にもないディレクトリはそのまま利用できます。正本から削除したスキルの管理済みリンクは同期時に削除されます。リンクを独立ディレクトリに置き換えていた場合は警告が出るので、内容を確認してから `--force` で削除してください。同じ名前で共有スキルを新規登録するときも、宛先の置き換えには `--force` が必要です。

### エージェントのネットワーク設定

内蔵プリセットで作成したプロジェクトでは、Codex の `workspace-write` でネットワークを既定で許可します。既存プロジェクトで依存のダウンロードが止まる場合は `reifu sandbox network on` を実行してください。`off` で制限を戻し、`reifu sandbox network` で現在値を確認できます。変更時は `.reifu.jsonc` のコメントを保持し、通常の `sync` と同じ処理で反映します。ドリフト・衝突で Exit 2 が返った場合は正本の変更が残るため、衝突を解消して `reifu sync` を実行してください。

### Phase 0 のあとでプリセットを切り替える

何を作るかが決まっていないときは、`reifu new <dir> --preset minimal` で作って Phase 0 を始めます。

1. `minimal` の Phase 0 では、エージェントが技術の方針に合う組み込みプリセット（`go-cli`・`rust-cli`・`python-uv`・`ts-web`・`ts-electron`・`kotlin-android`・`go-library`・`go-wails`・`rust-tauri`・`rust-rune`）を勧め、決めた名前を `docs/design/01_project_overview.md` に `<!-- reifu:preset=<name> -->` として記録します。エージェントはプリセットを切り替えません。
2. `reifu status` に「Phase 0 で勧めたプリセット」が出たら、`reifu preset apply <name> --dry-run` で変わるファイルとキーを確認します。
3. `reifu preset apply <name>` で切り替えます。プリセットで決まる設定（`project.preset`、許可コマンド、`hooks`、`workflow`）が新しくなり、`deny_commands` は今の設定と新しいプリセットを合わせたものになります。`deny_paths` と `sandbox` は今の値のまま残ります。許可コマンドは `--strict` 由来や手書きの限定リストでも、切り替え先の値（内蔵プリセットでは `["*"]`）に置き換わります（限定運用を続けるときは下の「Python（`python-uv`）で作る」の復元手順を参照）。`CORE.md` は `## Development commands` の節だけを置き換え（`CORE.md` に節がなく `AGENTS.md` にある古い構成では `AGENTS.md` の節を置き換えて `links.targets` のリンクを張り直し、切り替え先の描画から節を取り出せないときはスキップ）、入口のファイル（`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`）は書き換えず、`.gitignore` には足りない行だけを足します。`prompts/add_feature.md`・`prompts/spec_review.md`・`prompts/README.md` は現行バイナリで切り替え前のプリセットを描いた内容と一致すれば描き直し、直してあれば残して注意を出します。`reifu subagent init` で導入済みの `.agents/agents/neon-specialist.md` と委譲ルールの節（`CORE.md`、ファイルがない古い構成では `AGENTS.md`）は、それぞれが切り替え前のプリセットの描画と一致するときだけ切り替え先のものに描き直し、カスタマイズしてあれば残します。プリセット固有の `docs/agents/<agent>.md`（`ts-electron`・`go-wails`・`rust-tauri`・`rust-rune` の `docs/agents/codex.md`）は、ないときだけ作り、既存のファイルは書き換えません（既存ファイルの古い文の直し方は下の「テストの大きさ」、GUI のプリセットへ切り替えたときの直し方は「ライブラリと GUI のプリセットで作る」を参照）。`prompts/phase0.md`・作成済みの実装フェーズ・`docs/design/04_architecture_rules.md` は更新しません。`CORE.md` のコメントのルール（§5）の追加と `docs/adr/` の作成も行いません。元の `.reifu.jsonc` は `.reifu.jsonc.bak` に保存されます。
4. 変更を確認して、設計と一緒にコミットします。

合うプリセットがない場合は `minimal` のまま進め、必要なら `.reifu.jsonc` の `workflow.verify_steps` を自分で設定してください。

### 既存プロジェクトにコメントのルールと ADR を取り込む

1. プロジェクトの外に未使用のディレクトリ名を選び、`reifu new <作業用ディレクトリ> --preset <name> --no-settings` で同じプリセットの雛形を作ります。
2. 作業用の `CORE.md` から「## 5. コードのコメント」を節ごと、自分の `CORE.md` の `## Development commands` の前（見出しがなければ §4 の後）に写します。`CORE.md` がない場合は、先に「ハードリンク構成の既存プロジェクトを CORE.md 構成へ移す」の手順を行います。作業用の §1 から `docs/adr/` の行と `03_architecture.md` の説明を写し、§3 の「知見の還元」も写します。
3. 作業用の `docs/adr/README.md` を同じ相対パスに写し、見出しを実際のプロジェクト名にします。既に README がある場合は必要な項目だけを統合します。
4. 必要に応じて `docs/design/03_architecture.md` §6 の設計判断を `docs/adr/NNN_*.md` に 1 件ずつ移します。§6 には環境の落とし穴・制約・回避策を残します。
5. 初回設計・機能追加・レビューにも適用する場合は、作業用の `prompts/phase0.md`・`add_feature.md`・`review.md` と比較し、ADR とコメントに関する差分だけを取り込みます。`preset apply` が `add_feature.md` を更新するのは、現行バイナリで切り替え前のプリセットを描いた内容と一致するときだけです。異なる旧版や編集済みの文面は保持され、`reifu feature` はプロジェクト側のプロンプトを優先します。取り込みが済んだら、手順 1 の作業用ディレクトリを片付けます。

`reifu init --force` は利用者が書いた設計書や行動規範を雛形で上書きするため、この移行には使いません。

bare 構成（親ディレクトリに `.bare/` とワークツリーを置く構成）では、次の点が変わります。

* **作業する場所**: `CORE.md`・`docs/`・`prompts/` は各ワークツリーの中にあります。`main/` には直接手を入れず、`reifu worktree add adr-rules -b chore/adr-rules --from main` のように移行用のワークツリーを作り、その中で手順 2〜5 を行います。コミットしたら PR などで `main` に取り込みます。
* **作業用ディレクトリの場所**: 手順 1 の作業用ディレクトリは、bare 構成の親ディレクトリの外に作ります（親の直下に作るとワークツリーと並んで紛らわしくなります）。
* **ほかのワークツリー**: 作業中のほかのワークツリーには、`main` を取り込むまで §5 も `docs/adr/` も入りません。それぞれで `main` をマージするかリベースします。親の入口のファイル（`CLAUDE.md` など）はワークツリーの `CORE.md` を読ませるだけなので、この移行のために `reifu worktree sync-root` をやり直す必要はありません。

### Python（`python-uv`）で作る

`reifu new <dir> --preset python-uv`（既存のフォルダーは `reifu init --preset python-uv`）で、uv・ruff・pytest を使う Python のプロジェクトを作ります。汎用のツールから機械学習・音声処理まで、同じ構成で使えます。

**既定値と準備**

* 内蔵プリセットの既定値は `allow_commands: ["*"]`、`sandbox.network_access: true`（初回の依存取得のため）、`workflow.step_timeout: "30m"`、`hooks.verify_command: "reifu hook verify"` です。ゲート（`gate_steps`・`gate_test_sizes`）は空です。
* uv 0.8.0 以降を使います。始める前に `uv --version` で確認します。
* `new` / `init` の `--strict` は、プリセットの `strict_allow_commands`（`uv init --package --no-workspace --author-from none .`、`uv add --project . --no-sync *` / `uv remove --project . --no-sync *`、`uv lock --project .*`、`reifu-verify` グループでの `ruff` / `pytest` / `python` の隔離実行、`reifu hook verify` など）を `allow_commands` に展開します。`pip`・`uv pip` は入りません。この一覧はシェルの許可パターンで、pytest のマーカーや uv の依存構成を強制するものではありません。
* 隔離実行（`uv run --isolated`）は毎回 uv のキャッシュに環境を作ります。既定のキャッシュに書けないセッション（Windows の Codex サンドボックスなど）では、事前準備の前に `UV_CACHE_DIR` を書き込めるパス（例 `プロジェクトルート/.reifu/uv-cache` の絶対パス）に設定し、事前準備とエージェント・フックの実行に同じ値を引き継ぎます。reifu はこの変数を設定しません。
* 既存の設定や利用者の変更で Codex のネットワークを無効にしているときは、ネットワークを使える環境で同じ隔離コマンド（下の Test など）を一度動かしてキャッシュを準備するか、`reifu sandbox network on` で取得を許可します。

**Phase 1 の初期セットアップ（エージェントが行う）**

Phase 0 は初期化を行わず、次の作業を Phase 1 の同じ作業単位として計画に転記します。`pyproject.toml` ができた時点で `workflow.require_files` によるフックのスキップが解除されます。

1. 対象と祖先の `pyproject.toml` の `[tool.uv.workspace]`・`members`・`exclude` を確認します。対象が共有ワークスペースのルートまたはメンバーなら止め、独立した配置にしてから進めます。
2. `pyproject.toml` がなければ `uv init --package --no-workspace --author-from none .` で初期化します。既存の `pyproject.toml` があれば再初期化せず、不足分だけを追記します（パッケージ化の有無・起動入口・`[tool.uv].default-groups`・既存グループの用途は維持します）。
3. `uv add --project . --no-sync --group reifu-verify ruff pytest` で軽量フック用の `reifu-verify` グループにツールを登録します（すでにあれば再追加しません）。軽いテスト固有の依存もこのグループに入れます。依存の削除は `uv remove --project . --no-sync` です。
4. 実モデル・GPU などの手動テスト専用の依存は `[project.optional-dependencies].slow`（`slow` extra）に置き、通常依存と `reifu-verify` グループの推移依存には入れません。通常の起動にも重い依存が要る構成では、検証対象の分離や `workflow.verify_steps`・`workflow.test_sizes` の調整を先に行います。
5. 新規パッケージには `src/<package>/__main__.py` を足し、pytest に `"slow: 実モデル・GPU・ネットワーク・長時間のテスト"` マーカーを登録し、`tests/test_architecture.py`（依存方向テスト）を作ります。
6. `uv lock --project .` でロックを作ります。ロックや依存定義を変えたら、フックの前にロックを更新します（フックは `--locked` なので、ロックがない・古いときは Exit 2 で止まり、ロックを書き換えません。古いロックの判定では extra を含めて再解決やメタデータ取得が起こり得ます）。
7. 新規パッケージは `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python -m <package>`、既存プロジェクトは既存の起動コマンドで正常終了を確認し、`reifu hook verify` を通します。ルートの `main.py` で起動する非パッケージ型は、同じ uv 引数に続けて `python main.py` を実行できます。

`uv` のコマンドには `--project .` を付けて対象をカレントのプロジェクトに固定します（継承した `UV_PROJECT` より優先されます）。`.venv/` はコミットせず、`uv.lock` と使う `.python-version` はコミットします。

**フックの検証と重いテスト**

* フックは `workflow.verify_steps` の 2 つ（`ruff format --check .`・`ruff check .`）に続けて、`workflow.test_sizes` のコマンド（既定の `small` は `pytest -m "not slow"`、`large` は `--extra slow pytest`）を `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify` 経由でシェルを通さずに回します。同期するのはプロジェクト本体・通常依存・`reifu-verify` グループとその推移依存だけで、`UV_PROJECT_ENVIRONMENT` の共有環境は同期しません。プロジェクトのビルドバックエンドと、軽量環境で同期する依存のビルド依存にも、モデル取得や GPU 初期化のような重い処理を含めないでください。
* 空でない `UV_NO_SYNC` を引き継いでいると、`--locked` の手順は uv を起動する前に Exit 2 で止まります。変数を外してから実行します。
* 実モデルのダウンロード・GPU・外部ネットワーク・数秒を超える処理を使うテストには `@pytest.mark.slow` を付けます（テストの大きさの Large にあたります）。重いテストは利用者が `reifu hook verify --size large`、または Slow test のコマンド `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify --extra slow pytest -m slow` で回します（`slow` extra がなければ `workflow.test_sizes.large` や Slow test のコマンドから `--extra slow` を省きます）。
* **収集時の規約**: `-m "not slow"` で軽量実行しても、pytest は先にテストモジュールと `conftest.py` を読み込んで収集し、そのあとで選別します。重い import・モデル読み込み・GPU 初期化・通信や待機は、`slow` のテスト本体か、そのテストだけが明示的に使う fixture の本体まで遅らせます。モジュール直下・`conftest.py` のトップレベル・収集フック・共通の `autouse` fixture には置きません。
* 依存方向テストは `docs/design/04_architecture_rules.md` §5「D. Python」に従い、`slow` を付けず、検査対象が 0 件なら失敗させます。

**`minimal` などから切り替える**

1. 関連するエージェントのセッション（`reifu run` を含む）を先に終了します。
2. `reifu preset apply python-uv --dry-run` で更新されるキーとファイルを確認し、限定運用している `allow_commands` を控えます。
3. `reifu preset apply python-uv`（または `--json`）で切り替えます。reifu は正本に新しい値を書いてから同期します。`allow_commands` は `["*"]` に置き換わり、`deny_paths` と `sandbox`（`network_access` を含む）は今の値のまま残ります。
4. 限定運用を続けるときは、必要な Python のコマンド（上の `--strict` の一覧が参考になります）を含む限定リストを `.reifu.jsonc` の `allow_commands` に戻します。元の設定は `.reifu.jsonc.bak` で確認できます。
5. ドリフト・衝突で Exit 2（`--json` では `"synced": false`）になったときも、正本はすでに切り替わっています。正本の内容を確認し、生成ファイルのドリフト・衝突を解消してから `reifu sync` を実行します。
6. `reifu sync` が成功し、生成設定（`.claude/settings.json`・`.codex/` など）に許可コマンドが反映されたことを確認してから、セッションを再開します。
7. 切り替えでは `prompts/phase0.md`・作成済みの実装フェーズ・`docs/design/04_architecture_rules.md` は更新されません。`CORE.md`（古い構成では `AGENTS.md`）の更新された Development commands の「Phase 1 の初期セットアップ」を、作成済みの Phase 1 のタスクに転記してから実行します。節が見つからなければ、この HOWTO の上の手順を使います。04 に「D. Python」の節がなければ、Development commands の依存方向テストの最小要件か、[仕様 034](docs/specs/034_python_uv_preset.md) §3.4 を参照します。

**機密ファイルの保護の範囲**

`python-uv` の既定の `deny_paths` は `.env`・`.env.*`・`credentials.json`・`token.json` です。保護は、既存の権限変換が扱うエージェントのファイルツールでの誤操作への防御で、全エージェント・全アクセス経路を遮断するものではありません（仕様 034 §3.9、ADR-028）。

* **Claude Code**: 新規作成時は `reifu sync` が `.claude/settings.json` の `Read` と `Edit` に、4 種の名前それぞれの `/名前` と `/**/名前` の拒否を入れます。先頭の `/` は、プロジェクト設定では主作業ディレクトリ、`--settings` で渡したファイルではそのファイルの親が基準です。通常はプロジェクトルートで起動します。サブディレクトリで起動するときは、生成設定のコピーをプロジェクトルート直下に置き、`claude --settings <コピーの絶対パス> --add-dir <ルートの絶対パス>` で渡します。サブディレクトリから設定を明示せずに起動した場合、ルート全体への適用は保証されません。対象は組み込みの `Read`・`Edit`・`Write` のファイル I/O で、シェルや Python のサブプロセスを経由した読み書きには効きません。
* **Antigravity**: 内蔵の `agy` セッションでは、リテラルの `.env`・`credentials.json`・`token.json` が一時セッション設定の `read_file(<path>)`（と同じパスの `write_file`）の拒否に変換されます。`*`・`?` を含むパターンは変換されないので、`.env.*` や任意の階層の同名ファイルは対象外です。カスタムの agy 起動定義・シェル経由のアクセスも対象外です。
* **Gemini CLI・Codex**: `deny_paths` は変換されず、効きません。
* **`.gitignore`**: `credentials.json`・`token.json` などを足しますが、効果は未追跡のファイルの誤追加の防止だけです。追跡済みのファイルには効きません。
* **機密スキャン**: スキャナーは `credentials.json`・`token.json` をファイル名だけでは拒否しません。また `pyproject.toml` がない間は、フックはスキャンの前に Exit 0 で戻ります。
* **既存プロジェクト**: `preset apply` は `deny_paths` を保持します。Claude Code の拒否を使うときは、上の 4 種の名前のルート直下（`/名前`）とネスト用（`/**/名前`）のパターン、Antigravity 用のリテラルを既存の `deny_paths` に追記して `reifu sync` を実行します。次の内蔵 agy セッションから新しい正本が使われます。

### ライブラリと GUI のプリセットで作る

Go のライブラリは `go-library`、デスクトップアプリは `go-wails`（Wails v3）・`rust-tauri`（Tauri 2）・`rust-rune`（Rune）で作ります（仕様 051・ADR-036）。reifu はアプリの雛形のコードを生成せず、ツールチェーンや CLI も入れません。詳しい手順は、生成された `.reifu.jsonc` の `workflow.setup_note` と `CORE.md` の「〜の決まり」にあります。

**GUI の 3 つに共通の始め方**

1. `reifu new <dir> --preset <name>` でプロジェクトを作ります。
2. プロジェクトの外の空の一時ディレクトリで、各ツールの雛形を作ります。`reifu new` の直後のルートは空でないので、ルートでは直接作りません。
3. 雛形の中身（隠しファイルを含み、`.git/` は除く）をプロジェクトのルートへ移します。`README.md`・`.gitignore` などルートに既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足します（`.reifu/` などの行を失わないため）。
4. 下のプリセットごとの直しをして、Setup を動かします。

`workflow.require_files` のファイルがルートから見て揃うまで、`reifu hook verify` は検証を飛ばします。

| プリセット | `require_files` | クローンやワークツリーの直後に動かす Setup |
| :---- | :---- | :---- |
| `go-library` | `go.mod` | `go mod download` |
| `go-wails` | `go.mod`・`frontend/package.json` | `go mod download` と `npm --prefix frontend install` |
| `rust-tauri` | `Cargo.toml`・`src-tauri/Cargo.toml`・`package.json` | `npm install` |
| `rust-rune` | `Cargo.toml` | `cargo fetch` |

`node_modules` は自動では入りません。`go-wails` と `rust-tauri` で Setup を忘れると、検証の最初のステップ（フロントエンドのビルド）が失敗します。

**フロントエンドを先にビルドする理由**

`go-wails` と `rust-tauri` の検証とゲートは、最初にフロントエンドをビルドします。`go-wails` の `main.go` は `frontend/dist` を埋め込み、`rust-tauri` は `frontendDist`（`dist`）がないと設定やビルドの種類によってコンパイルに失敗します。どちらも Git に入らないので、クローンの直後でも通るよう、Go / Rust のコンパイルより先に作ります。検証を通さずに `go vet` や `cargo clippy` を直接使うときも、先に 1 回ビルドしてください。

**`go-library`**

* `go mod init <公開する module path>` で始めます。公開パッケージはルート（必要なら用途別のサブパッケージ）、実装の詳細は `internal/` に置きます。
* 3 層と `features/` は求めません。ほかのプリセットから `preset apply` で切り替えても、`docs/design/03_architecture.md`・`docs/design/04_architecture_rules.md`・`prompts/phase0.md` は描き直されず、3 層を求める文が残ります。切り替えで入る `CORE.md` の「Go ライブラリの決まり」の読み替えが、それらの記述より優先します。

**`go-wails`**

1. `wails3 doctor` で OS ごとの前提を確かめます。Linux / WSL2 では GTK / WebKitGTK の開発用パッケージがないと、GUI を起動しない `go vet` もコンパイルで失敗します。
2. プロジェクトの外の空の一時ディレクトリで雛形を作り、できた `<name>/` の中身をルートへ移します。

   ```sh
   wails3 init -n <name> -t <TypeScript の雛形> -mod <module path>
   ```

   `-n` は必須で、その名前のサブディレクトリに作られます。`-mod` を省くと module path が `changeme` になり、バインディングの import のパスにも入ります。TypeScript の雛形は `vanilla`・`react`・`svelte`・`vue` です（`-js` が付くものは JavaScript）。`vanilla-ts` のような無い名前を渡すと、Git の URL とみなされて `invalid remote git URL` で失敗します。
3. `frontend/package.json` を `"private": true` にし、`build`・`typecheck`（`tsc --noEmit`。vue は `vue-tsc --noEmit`、svelte は `svelte-check`）・`test`（Vitest なら `vitest run`）を定義します。雛形に `typecheck` と `test` はありません。`vitest run` は 0 件だと失敗するので、テストを 1 件置きます。vanilla の雛形は `typescript` を 5 系に上げます。
4. `go.mod` に `ignore ./frontend/node_modules` を足します。整形は `go fmt ./...` を使います（`gofmt -w .` は `node_modules` の中の Go のファイルまで書き換えます）。
5. Setup の 2 つを動かした直後に、バインディングを 1 回作って `frontend/bindings` をコミットします。雛形には入っておらず、ないとフロントエンドのビルドが失敗します。Go のサービスを変えるたびに、同じコマンドで作り直します。

   ```sh
   wails3 task common:generate:bindings
   ```

   引数なしの `wails3 generate bindings` は、JavaScript を出して既存の `.ts` を消すので使いません。

**`rust-tauri`**

* 始める前に [Tauri 公式の前提条件](https://v2.tauri.app/start/prerequisites/)を OS ごとに満たします。Linux / WSL2 では WebKitGTK などの開発用パッケージがないと、GUI を起動しない `cargo clippy` もコンパイルで失敗します。
* Tauri 2 の雛形（Vite + TypeScript）をルートへ移したら、ルートに Cargo workspace の `Cargo.toml` を置き、`src-tauri/` をそのメンバーにします。`package.json` は `"private": true` にして、`dev`・`build`（フロントエンドだけ。`tauri build` は含めない）・`typecheck`・`test`（テストを 1 件置く）・`tauri` を定義します。`tauri.conf.json` の値は `setup_note` にあります。
* `npm run test:medium` と `npm run test:large` は、未定義なら `reifu hook verify` が飛ばします。
* **`preset apply` で切り替えたとき**: `deny_paths` は今の値のまま残るので、署名鍵の拒否は入りません。`.reifu.jsonc` の `permissions.deny_paths` に次を手で足し、`reifu sync` を動かします（`.gitignore` の行は自動で足されます）。

  ```jsonc
  "*.key", "**/*.key", "*.pfx", "**/*.pfx", "*.p12", "**/*.p12"
  ```

  この拒否はファイルツールの誤操作への防御で、シェルからの読み取りは防げません。署名鍵はリポジトリの外に置いてください。

**`rust-rune`**

* crates.io の `rune` は別物（組み込みスクリプト言語）です。`cargo add rune` は使いません。
* Rune はプレリリースでタグがないので、Git の rev を調べて 40 桁の SHA で固定します。関連クレートも同じ URL・同じ rev に揃えます。

  ```sh
  git ls-remote https://github.com/anomalyco/rune refs/heads/dev
  ```

  ```toml
  rune = { git = "https://github.com/anomalyco/rune", rev = "<40 桁の SHA>" }
  ```

* `rust-toolchain.toml` は、固定した rev のリポジトリのものに合わせます。`rune new` の雛形には入っていないので、自分で置きます。API が変わりうるので、その rev の README と `examples/hello` を正とします。Windows は MSVC ツールチェーンを使います。
* CLI は任意です。入れるなら `cargo install --git https://github.com/anomalyco/rune --rev <rev> rune-cli` を使い、プロジェクトの外で `rune new <name>` を動かして雛形をルートへ移します。雛形は整形されていないことがあるので、移したら `cargo fmt --all` を 1 回かけます（かけないと最初の `reifu hook verify` が整形の検査で失敗します）。使わないなら `cargo init` で始めます。検証とゲートは cargo だけで通ります。
* 画面は `cargo run -- --snap target/snap.png --scene <name>` で PNG と要素ツリーに出して確かめます。

**既に Codex の上書きがあるプロジェクトを GUI の 3 つに切り替えたとき**

`preset apply` は、`agents.overrides.codex` が既にあるとプリセットの上書きを足さず、既存の `docs/agents/codex.md` も書き換えません。たとえば `ts-electron` から `go-wails` に切り替えると、Electron 用の拒否と指示が残り、`wails3 dev` などの拒否は入りません。次の手順で直します。

1. `.reifu.jsonc` の `agents.overrides.codex` を、切り替え先の値に直します。前のプリセットの値は消し、自分で足した値は残します。

   `go-wails`:

   ```jsonc
   "codex": {
     "permissions": {
       "add_deny_commands": ["wails3 dev*", "wails3 task dev*", "wails3 task run*", "wails3 task windows:run*", "wails3 task darwin:run*", "wails3 task linux:run*", "go run*"],
       "remove_allow_commands": ["wails3 dev -config ./build/config.yml"]
     }
   }
   ```

   `rust-tauri`:

   ```jsonc
   "codex": {
     "permissions": {
       "add_deny_commands": ["npm run tauri dev*", "npm run tauri -- dev*", "npx tauri dev*", "cargo tauri dev*", "cargo run*"],
       "remove_allow_commands": ["npm run tauri dev"]
     }
   }
   ```

   `rust-rune`:

   ```jsonc
   "codex": {
     "permissions": {
       "add_deny_commands": ["rune dev*"]
     }
   }
   ```

2. プロジェクトの外に `reifu new <作業用ディレクトリ> --preset <name> --no-settings` で雛形を作り、その `docs/agents/codex.md` で自分のものを差し替えます。自分で足した文は残します。済んだら作業用ディレクトリを片付けます。
3. `reifu sync` を動かします。

**実機での確認（リリース前に人が行う）**

実際のツールチェーンとネットワークが要るため、reifu の自動テストには入っていません。使い捨ての場所で `reifu new <dir> --preset <name>` を実行し、`git init` のあと、プリセットごとに次を確かめます。依存のダウンロードと初回のコンパイルは先に済ませておきます。

1. `go-library`: `go mod init example.com/lib` を動かし、関数 1 つと `Example` テストを書きます。`reifu hook verify` が通ることを確かめます。
2. `go-wails`: 上の手順 1〜5 を `-mod example.com/app` で行い、コミットします。`frontend/dist` を消してから `reifu hook verify --force` が通ることを確かめます。続けて `wails3 build` を動かし、`git status` で `frontend/bindings` に差分が出ないことを見ます。
3. `rust-tauri`: 雛形をルートへ移して上の構成に直し、`npm install` を動かします。`dist` を消してから `reifu hook verify --force` が通ることを確かめます。
4. `rust-rune`: `dev` の SHA を調べて固定し、`rune new` の雛形をルートへ移します。`rune` を PATH から外した状態で `reifu hook verify` が通ることと、`--snap` のコマンドで PNG ができることを確かめます。

`--force` を付けるのは、検証の指紋が Git の無視するファイルを見ないためです。付けないと、一度通ったあとに `dist` を消しても `skipped` で成功になります。

### エージェントごとに命令と制限を足す

共通の決まりは `CORE.md` と `.reifu.jsonc` に書きます。エージェントの違い（サンドボックスの有無など）に合わせたいときは、そのエージェントだけへの追加を足します。

* **入口のファイル**: `CLAUDE.md`（Claude Code）・`AGENTS.md`（Codex CLI）・`GEMINI.md`（Gemini CLI）は、`CORE.md` を読ませたうえでそのエージェントだけへの指示を書くファイルです。対話で起動したときも読まれます。`reifu new` / `reifu init` が作り、そのあとは reifu は書き換えません。
* **検証の指示**: 入口のファイルと `docs/agents/agy.md` には、`.reifu.jsonc` の `hooks.verify_command` の検証コマンドがフックで自動で走るか、自分で回すかが書かれています。`hooks.verify_command` を変えたり空にしたり、`reifu sync` でフックを足したりしたときは、入口のファイルの検証の指示も自分で直してください（reifu は入口のファイルを書き換えません）。
* **追加の命令**: `docs/agents/<agent>.md`（`claude`・`codex`・`gemini`・`agy`）に書いて `reifu sync` を実行します。`reifu new` / `reifu init` は `docs/agents/agy.md`（`CORE.md` を自分で読む・`AGENTS.md`/`GEMINI.md` の扱い・自分で検証する）を作ります。
  * Claude Code: `.claude/rules/reifu-agent.md` に書き出されます（`claude -p` でも読まれます）。
  * Antigravity: `.agents/rules/reifu-agent.md` に `trigger: always_on` 付きで書き出されます。
  * Codex・Gemini CLI: `reifu run` がプロンプトの最後に足します（Codex のプロジェクト設定は信頼が要り、Gemini CLI にはプロジェクトのルールの置き場がないため）。対話で起動したときには読まれません。
  * 書き出したファイルは直接直さず、`docs/agents/` を直してください。直接直すと `reifu status` にドリフトとして出て、`reifu sync` は `--force` まで止まります。`reifu init` は既存の `docs/agents/` を上書きしません。
* **サブエージェントの委譲ルール**: `reifu subagent init` は `.agents/agents/neon-specialist.md` を置き、委譲ルール（`## サブエージェント自動委譲ルール（Orchestrator 運用）`）を `CORE.md` に追記します。`CORE.md` のない古い構成では `AGENTS.md` に追記して `links.targets` のリンクを張り直します。
* **追加の制限**: `.reifu.jsonc` の `agents.overrides.<agent>` に書きます。

```jsonc
"agents": {
  "targets": ["claude", "codex", "gemini"],
  "overrides": {
    "codex": {
      "permissions": {
        "add_deny_commands": ["npm run dev", "npm run test:e2e", "npm run package"],
        "remove_allow_commands": ["npm run dev", "npm run package"]
      },
      "sandbox": { "network_access": true }
    }
  }
}
```

使えるキーは `permissions.add_allow_commands`・`add_deny_commands`・`remove_allow_commands`・`add_deny_paths` と `sandbox.mode`・`sandbox.network_access` だけです（知らないキーは設定エラー）。共通の `deny_commands`・`deny_paths` は外せません。`reifu sandbox network` は共通の値だけを変え、上書きのあるエージェントについては注意を出します。

`ts-electron` で作ると、Codex には Electron を起動しない指示（`docs/agents/codex.md`）と、`npm run dev`・`npm start`・`npm run test:e2e`・`npm run package` を止める上書きが入ります。Codex の Windows サンドボックスの中では Electron の `sandbox: true` が起動できないためです。Claude Code など、サンドボックスのないエージェントは今までどおり起動して確かめられます。

`go-wails`・`rust-tauri`・`rust-rune` にも、Codex だけに GUI を起動しない指示と上書きが入ります。止めるのは `wails3 dev`・`wails3 task run`・`go run` など（`go-wails`）、`npm run tauri dev`・`cargo run` など（`rust-tauri`）、`rune dev`（`rust-rune`。`cargo run` は `--snap` に使うので rules では止めず、引数なしで起動しないよう指示します）です。Codex のサンドボックスでこれらの GUI が動くかは未確認なので、起動を伴う確認は手動確認に回します。

`ts-electron` のコマンドは、開発者モードの `npm run dev`、配るときと同じ読み込み方で起動する `npm start`（`npm run build` のあと `electron .`）、インストーラーを作る `npm run package`（electron-builder の NSIS で `release/` に `<productName> Setup <version>.exe`）です。Phase 1 でエージェントがこの形で `package.json` を作ります。アイコンは `build/icon.png`（256×256 以上の正方形の PNG）で、exe・インストーラー・開発中のウィンドウに使われます（ないときは Electron の既定のアイコン）。shikiban からも差し替えられます。

### エージェントの利用の上限

組み込みのエージェントが利用の上限で止まると、reifu はログのメッセージから復帰する時刻を読み、`%LOCALAPPDATA%\reifu\agent-limits.json`（macOS・Linux はユーザーのキャッシュのフォルダーの `reifu/`）に残します。上限はアカウントのものなので、全プロジェクトで共通です。

* `reifu limits` で上限中のエージェントと復帰する時刻を確認できます（`reifu status` にも出ます）。
* 上限中のエージェントでは `reifu run` が始まりません。別のエージェントを選ぶか、復帰を待ってください。復帰の時刻を過ぎると自動で使えるようになり、そのエージェントの手順が成功すると記録が消えます。
* 課金して上限をリセットしたとき・復帰する時刻を読み違えたときは、`reifu limits clear <agent>` ですぐに使えるようにします。
* 読めるのは Codex の `try again at 11:30 PM`、Claude Code の `resets 4:50am (Asia/Tokyo)`、Antigravity の `Resets in 2h1m10s` の形です。日付の付いた形（週の上限など）は「復帰する時刻は不明」になり、`reifu limits clear` するまで残ります。

### レビューの判定で止める

reifu はレビュー担当に、返答の最後の行へ `REIFU_REVIEW: pass` か `REIFU_REVIEW: fail` を書かせます。

* `pass` のときだけ、そのフェーズを完了にしてレビューの変更をコミットし、次のフェーズへ進みます。
* `fail` のときや判定行がないときは、既定では担当エージェントへ差し戻し、修正と再レビューを行います。上限（既定 3 回、`--review-retries 0..9` または `runner.review_retries` で指定）に達すると、コミットせずに止まります（`review_failed`）。`--fix` または `runner.review_fix: true` の場合はレビュー担当が直接修正し、不合格ならその場で停止します。理由は `reifu logs` のレビューレポートと、ランのエラーに出ます。直してから `reifu run --resume --allow-dirty` で、レビューからやり直します（判定を飛ばしてコミットすることはありません）。
* 実装担当が「最後まで実装できなかった」として `REIFU_IMPLEMENT: incomplete` を書いたときも、実装のコミットの前で止まります（`implement_incomplete`）。
* `runner.agents` で差し替えたコマンドでも、レビューには判定の行が要ります。

### コミットの前に reifu が検査する（ゲート）

Codex のサンドボックスの中では動かない検査（Electron の E2E など）は、`.reifu.jsonc` の `workflow.gate_steps` またはテストの大きさごとの `workflow.gate_test_sizes` に書くと、`reifu run` が実装・レビューのあと、コミットの前にサンドボックスの外で動かします（`gate_steps` のあとに、そのフェーズの大きさに対応する `gate_test_sizes` のコマンドを回します）。`ts-electron` では `workflow.gate_test_sizes.medium` に `[["npm", "run", "test:e2e"]]` が入り（`gate_steps` は空）、`medium` 以上のフェーズと最後のフェーズだけで回ります（`small` のフェーズでは回りません）。

* 失敗したら、プロジェクトの `docs/prompts/stage1_local.md`〜`stage3_pivot.md`（未存在時は内蔵テンプレートへフォールバック）へタスク仕様・変更ファイル一覧・過去の失敗履歴・ゲート出力を展開して、そのステップの担当にもう一度直させます。既定で 9 回（`CORE.md`（古い構成では `AGENTS.md`）の段階的エスカレーション修復と同じ 3 段階 × 最大 3 回）まで直させ、`workflow.gate_retries`（0〜9）で変えられます。エージェントが最終行に `FAIL_REASON:` を出力したか同一エラーが続いた場合は失敗履歴を引き継いで即座に次 Level へ昇格し、Level 3 で `FAIL_REASON:` が出た場合は早期打ち切りします。1 コマンドの制限時間は `workflow.gate_timeout`（既定 15 分。`rust-tauri`・`rust-rune` のプリセットは 30 分）です。
* 直しきれなければ、そのフェーズは `gate_failed` で止まり、変更はコミットせずに残ります。直してから `reifu run --resume` で、ゲートからやり直せます。
* ゲートはサンドボックスの外で動くので、エージェントが書き換えたゲートは動かしません。`workflow.gate_steps` と `workflow.gate_test_sizes` はどちらも承認の対象です。`reifu gate` で中身と承認の状態を確かめ、`reifu gate approve` で承認します。プリセットで入ったゲートは最初から承認済みです。承認は `%LOCALAPPDATA%\reifu\gate-approvals.json`（macOS・Linux はユーザーのキャッシュのフォルダーの `reifu/`）に残ります。
* `reifu run --dry-run` と `reifu status` にもゲート（`gate_steps` と `gate_test_sizes`）が出ます。
* `workflow.verify_steps` と `workflow.test_sizes` はエージェントへの指示で、reifu は検査しません。`verify_steps` か `test_sizes` があって、`gate_steps` と `gate_test_sizes` がどちらも空のときは、`reifu run` の始まりに警告が出ます。検証をコミットの条件にしたいときは、同じコマンドを `gate_steps` または `gate_test_sizes` にも書いて承認してください。なお、`gate_steps` に `reifu hook verify` を書いた場合、その中の `verify_steps` と `test_sizes` は承認なしにサンドボックスの外で動きます（承認は `gate_steps` のコマンド文字列だけを対象とするため。ADR-017・ADR-035）。

エージェントの 1 回の呼び出し（実装・レビュー・ゲートの直し）の制限時間は `workflow.step_timeout` です。プリセットの既定は minimal・go-cli・go-library・rust-cli・python-uv が 30 分、ts-web が 45 分、ts-electron・kotlin-android・go-wails・rust-tauri・rust-rune が 60 分です。時間切れで止まったフェーズは `timeout` として記録されるので、`reifu run --resume --timeout 90m` のように時間を延ばして続けます。Phase 0・機能追加のプロンプトは、この時間に収まる大きさにフェーズを分けるよう指示します。

### Codex でプロジェクトを信頼する

組み込みの Codex は、`reifu run` から正本のネットワークと承認の設定を受け取ります。プロジェクトが未信頼の場合は `.codex/` の設定と `deny_commands` から生成した rules が効かないため、ランの冒頭に注意が出ます。信頼状態は `reifu status` で確認できます。

プロジェクトの内容を確認してから、次の手順で登録します。

1. `reifu codex trust [dir] --dry-run` で書き込み先と追加内容を確認します。設定先は `$CODEX_HOME/config.toml`、`CODEX_HOME` を指定していなければ `~/.codex/config.toml` です。
2. `reifu codex trust [dir]` で登録します。既存ファイルは `config.toml.reifu-backup` に保存されます。
3. 明示的に `untrusted` に設定されている場合は、利用者自身で Codex の設定を確認してください。信頼済みならコマンドは書き込まずに終了します。

### Codex の sandbox で言語のキャッシュを使う

Codex の sandbox は、既定ではワークスペースの外に書けません。Go のビルドキャッシュ（`%LocalAppData%\go-build` など）に書けないと、Codex の中の `go vet`・`go test` が `Access is denied` で失敗し、Codex は自分の作業を実行して確かめられません。`.reifu.jsonc` の `workflow.cache_dirs` に書いたキャッシュに限り、reifu は組み込みの Codex にそこへの書き込みを許します（仕様 042・ADR-034）。

```jsonc
"workflow": {
  "cache_dirs": ["GOCACHE", "GOMODCACHE", "GOTMPDIR"]
}
```

* **名前を選ぶだけ**: 書けるのは reifu の固定の表にある名前だけです（今は `GOCACHE`・`GOMODCACHE`・`GOTMPDIR`。場所は `go env <名前>` で調べます）。任意のコマンドは書けません。調べるコマンドは reifu が sandbox の外で動かし、`workspace-write` の Codex は `.reifu.jsonc` を書き換えられるので、任意のコマンドを書けると承認のない sandbox の出口になるためです。表にない名前・重複は検証のエラー、文字列でない要素（オブジェクトなど）は設定の読み込みのエラーで止まります。
* **プリセット**: go-cli・go-library・go-wails の既定に上の 3 つが入っています。既存の go-cli のプロジェクトでは `reifu preset apply go-cli` で入れるか、手で `cache_dirs` を足してコミットします。ほかの言語（Rust の `CARGO_HOME`、npm・pip・uv のキャッシュなど）は表にまだありません。実機で確かめてから別の仕様で足します。
* **調べ方**: 組み込みの `codex` を使う実行（`run`・`feature`・`spec review`・`lessons extract`。dry-run を除く）の開始時に 1 回だけ、`go` を PATH から探し（PATH の相対の項目・プロジェクトルートの中の `go` は使いません）、`GOTOOLCHAIN=local` を足してホームを作業ディレクトリに動かします。`--resume` では再開した実行の開始時に調べ直します。
* **役割ごとの引数**:
  * 実装担当（`-s workspace-write`）: `-c sandbox_workspace_write.writable_roots=["<dir>",...]`。この引数は、利用者の `~/.codex/config.toml` の `writable_roots` をランの中では置き換えます（ランの中だけ、そこに書いたほかの場所には書けなくなります）。
  * 読み取り専用の担当（フェーズのレビュー・最終レビュー・`sandbox.mode=read-only`）: **Windows でだけ** `-s read-only` を `-c sandbox_mode="read-only"` に置き換え、`-c default_permissions="reifu_read_only"` と `-c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","<dir>"="write",...}` を足します。書けるのはキャッシュと一時ディレクトリ（`:tmpdir`。`go test` の作業ディレクトリと `t.TempDir()` のため）だけで、ワークスペース・ホームは読み取り専用のまま、ネットワークも使えないままです。
  * ほかの OS（macOS・Linux・WSL2）の読み取り専用の担当は、権限プロファイルの効き方を確かめていないので `-s read-only` のままです。その Codex を起動する実行で 1 回だけ `warning: codex read-only sandbox does not use cache dirs on this OS (unverified): <names>` が出て、`run` のレビュー担当のプロンプトに下の注意が入ります。
  * `danger-full-access`・カスタムの Codex（`runner.agents.codex`）・Claude・Gemini・agy には何も足しません。dry-run の計画と `reifu status` も今の引数のままです。
* **使えない場所**: ホームの全体とその祖先、機密の場所（Codex のホーム（`CODEX_HOME` または `~/.codex`）・`~/.claude`・`~/.gemini`・`~/.ssh`・`~/.config`・利用者の設定のディレクトリ（Windows は `%AppData%`）・macOS のログイン項目（`~/Library/LaunchAgents`）・Windows の PowerShell のプロファイル（`~\Documents\PowerShell`・`~\Documents\WindowsPowerShell`）・PATH の絶対パスの各項目（reifu が次のランで sandbox の外から `go` などを探すため））と重なる場所、ボリュームのルート、プロジェクトに重なる場所、ないディレクトリ、今の利用者が書けないディレクトリは使いません。その名前は `warning: codex sandbox cannot use cache <name>: <理由>` を出して飛ばし、ランは続けます（警告にパスは出ません）。
  * OneDrive などでドキュメントの場所を移していると、移した先の PowerShell のプロファイルは拒めません。キャッシュ（`go env GOCACHE` などの場所）をドキュメントの下に置かないでください。
  * reifu を管理者（昇格した PowerShell）や root で動かすと、「今の利用者が書けるか」の確認がシステムのディレクトリにも通ってしまい効きません。reifu は管理者・root で動かさないでください。
* **キャッシュのディレクトリがまだないとき**: 新しい端末や依存のないプロジェクトでは、`warning: codex sandbox cannot use cache GOMODCACHE: directory does not exist` が出ます（reifu はディレクトリを作りません）。sandbox の外で一度 `go mod download` を実行するか、`go env GOMODCACHE` の場所にディレクトリを作ると消えます。
* **レビュー担当への注意**: 使えないキャッシュ（Windows 以外の読み取り専用の担当では書けるキャッシュも含む）があり、`run` のレビュー担当が組み込みの `codex` なら、フェーズのレビューと最終レビューのプロンプトの末尾に「reifu からの注意（Codex の sandbox）」の節が入り、実行できなかった確認を「未確認」として、コマンドと理由を書くよう伝えます。生成するレビューのプロンプト（`prompts/review.md`）にも同じ決まりがあります（既存のプロジェクトは `preset apply` まで変わりません）。
* **共有されるキャッシュを汚す危険**: `GOCACHE`（コンパイル済みの出力・テストの結果。Go は中身を確かめずに使います）と `GOMODCACHE`（展開済みのモジュールとツールチェーン）は、ほかのプロジェクト、sandbox の外の gate や `reifu hook verify`、利用者のビルドも使います。sandbox の中のエージェントがここに書けるので、悪意のある項目を置かれると sandbox の外のビルドやテストが汚れるおそれがあります。疑わしいランのあとは、gate を動かす前に `go clean -cache`（次のビルドは時間がかかります）・`go mod verify`・`go clean -modcache`（ツールチェーンも消えます）で確かめ、戻してください。
* **`preset apply` で一覧が消えたとき**: `preset apply` は `workflow` を丸ごと置き換えるので、この 3 つ（go-cli・go-library・go-wails）以外のプリセットで手で足した `cache_dirs` は消えます（警告は出ず、Codex の中の `go vet` が再び失敗します）。切り替える前に `reifu preset apply <name> --dry-run` で確かめ、適用したら `cache_dirs` を足し直してコミットします（`reifu run --dry-run` が名前を検証します）。ランの途中なら、足し直してから `--resume` します。
* **Codex が起動しなくなったら**: 権限プロファイルを知らない古い Codex などで起動しなくなったとき、または読み取り専用の担当がワークスペースに書いたと疑われるときは、`workflow.cache_dirs` を消すと今の引数（`-s read-only` を含む）に戻ります。
* **ACL が残る**: Windows の elevated sandbox は、渡したディレクトリに `CodexSandboxUsers` などの変更の ACL を足し、終わっても残します（ワークスペースと `%TEMP%` と同じ、Codex 自身の仕組みです）。reifu は消しません。渡さずに動かした sandbox からは、残った ACL だけでは書けません。

### エージェントでプロジェクトを信頼する

Codex 以外のエージェントも、信頼していないフォルダーではプロジェクトの設定の一部を読みません。

| エージェント | 信頼していないと | 記録の場所 |
|---|---|---|
| Claude Code | `.claude/settings.json` の `permissions.allow` を無視する（deny は守る）。許したコマンドも承認待ちになる | `~/.claude.json` の `projects`（`CLAUDE_CONFIG_DIR` があればその中） |
| Gemini CLI | `security.folderTrust.enabled` が有効なときだけ、`.gemini/settings.json` を読まない | `~/.gemini/trustedFolders.json` |
| Antigravity | 初めて開いたフォルダーで信頼するかを聞く | `~/.gemini/antigravity-cli/settings.json` の `trustedWorkspaces` |

`reifu status` と、ランの冒頭の注意で確かめられます。プロジェクトの内容を確認してから登録します。

1. `reifu trust [dir] --dry-run` で、エージェントごとの書き込み先と追加内容を確認します。対象は `agents.targets` のエージェントと、Antigravity を入れていれば Antigravity です。`--agent claude,gemini` のように絞れます。
2. `reifu trust [dir]` で登録します。既存ファイルは `<file>.reifu-backup` に保存され、ほかのキーと並びはそのまま残ります。
3. Claude Code が動いている間は `~/.claude.json` を書き換えることがあります。書いた信頼が消えたときは、Claude Code を閉じてからやり直してください。
4. Gemini CLI の `DO_NOT_TRUST` と Codex の `untrusted` は書き換えません（そのエージェントだけ失敗し、ほかは登録します）。

## 3. クロスプラットフォーム検証フック（`reifu hook verify`）

`go-cli` / `ts-web` / `ts-electron` / `rust-cli` / `python-uv` / `kotlin-android` / `go-library` / `go-wails` / `rust-tauri` / `rust-rune` プリセットでは、Claude Code の `Stop` フックおよび Gemini CLI の `AfterAgent` フックに `"reifu hook verify"` が設定されます。

* `.reifu.jsonc` の `workflow.verify_steps`（コマンド＋引数配列）と、続けて `workflow.test_sizes` から選んだ大きさのコマンドをシェル非経由で直接実行するため、Windows（PowerShell / cmd / Git Bash）・WSL2・macOS・Linux すべてで同一動作します（先頭要素に `./gradlew` のようなプロジェクトルート相対ラッパーを含む場合はルート境界を検証したうえで解決し、Windows で拡張子省略時は同一ルート内の `.bat` / `.cmd` / `.exe` を検証付きで補完して起動します）。
* すべてのコマンド出力を `stderr` へ流し、`stdout` を汚染しません。
* 以下のいずれかに該当する場合は Exit `0` で自動スキップします：
  * 標準入力 JSON に `"stop_hook_active": true` が含まれる（無限ループ防止）
  * プロジェクト直下に `BLOCKED_REPORT.md` が存在する
  * `workflow.require_files`（例: `go.mod` / `package.json` / `pyproject.toml`）がまだ存在しない
  * Node 系コマンドで `package.json` の `scripts` に該当スクリプトが未定義（または `npm init` のダミー）。`npm --prefix frontend run …` の形（`go-wails`）は対象外で、未定義なら失敗します
* 検証に失敗した場合のみ Exit `2` でエージェントへ差し戻します。
* Windows で `go test ./...` が始まるまでに何分もかかるときは、`workflow.test_sizes`（または `verify_steps`）の `go test` に `-count=1` を付けてください。テストが一時ディレクトリなどを毎回作り直すと、Go のテスト結果キャッシュは必ず外れるのに、前回のテストが触れたファイルをすべて確かめ直す判定は毎回走ります。Windows ではこの判定が特に遅くなります。`-count=1` はキャッシュを使わず、この判定を飛ばします。reifu 自身もこの設定にしています。

#### テストの大きさ

テストを触れるもので **Small**（1 プロセスの中でメモリか一時ディレクトリだけを使う）・**Medium**（ローカルの別プロセス・Git・ローカルサーバーやエミュレータを使う）・**Large**（実際の外部ツール・ネットワーク・実際のエージェント・実機・費用のかかるサービスを使う）に分け、フェーズごとに回す範囲を変えられます（仕様 043・ADR-035）。

```jsonc
"workflow": {
  "verify_steps": [
    ["gofmt", "-s", "-w", "."],
    ["go", "vet", "./..."]
  ],
  "test_sizes": {
    "small":  [["go", "test", "-short", "./..."]],
    "medium": [["go", "test", "./..."]],
    "large":  [["go", "test", "-tags", "large", "./..."]]
  },
  "gate_test_sizes": {
    "medium": [["npm", "run", "test:e2e"]]
  }
}
```

* **累積のコマンド**: キーは `small`・`medium`・`large`、値はコマンドの配列（`[][]string`）です。各大きさのコマンドは「その大きさ以下のテストを全部回す」ものとして書きます（reifu は選んだ 1 つの大きさのコマンドだけを回し、小さい大きさのコマンドを重ねて回しません）。`test_sizes` を書くときは `small` が必須です（`gate_test_sizes` には `small` を求めません）。
* **`verify_steps` からテストを外す**: `test_sizes` を書くときは、`verify_steps` からテストのコマンドを外してください。`reifu hook verify` は `verify_steps` のあとに `test_sizes` のコマンドを回すため、残すとテストが二重に回ります（reifu はこの重なりを検出しません）。
* **解決の規則とコマンドライン**: `reifu hook verify [--force] [--size <small|medium|large|full>] [dir]` は、`--size` → 環境変数 `REIFU_TEST_SIZE` → `full` の順で求める大きさを決め、その大きさ以下で設定にある最も大きいコマンドを回します（`full` は `medium` として扱い、`large` には上がりません。`test_sizes` が空なら大きさを無視します）。
  * `REIFU_TEST_SIZE` が未設定または空（`REIFU_TEST_SIZE=`）なら警告なしで `full`、空でない不正な値（`large` を含む）は標準エラーへ警告を出して `full` に倒れます。
  * **Large は自動で回さない**: reifu は `large` を自動で回しません。`test_sizes.large` は人が `reifu hook verify --size large` を明示したときだけ回ります（`large` が未設定なら Exit 1）。
  * 解決した大きさが `full` の解決結果と違うとき（`small` のフェーズなど）だけ、標準エラーに `reifu hook verify: test size small (run with --size full for the full tests)` を 1 行出します（標準出力は空のまま）。
* **最後のフェーズで全体を回す**: `reifu run` はフェーズファイルの `* **テスト**:`（または `* **Tests**:`）に従い、フェーズの手順のエージェントとゲートへ `REIFU_TEST_SIZE` を渡します。選んだフェーズの最後の 1 つで、フェーズファイルの並びにその後ろの未完了フェーズがないときは、宣言によらず `full`（全体。`large` は含まない）を回します（書き方は「[6. フェーズの自動実行・台帳管理・ログ閲覧](#6-フェーズの自動実行台帳管理ログ閲覧reifu-run--reifu-phase--reifu-logs)」を参照）。
* **プリセットの変化と注意点**:
  * `minimal` を除く内蔵プリセット（`go-cli`・`rust-cli`・`ts-web`・`ts-electron`・`python-uv`・`kotlin-android`・`go-library`・`go-wails`・`rust-tauri`・`rust-rune`）は、テストのコマンドを `verify_steps` ではなく `test_sizes` に持ちます（`preset apply` で既存プロジェクトにも反映されます）。
  * `ts-electron` の E2E（`npm run test:e2e`）は `gate_steps` から `gate_test_sizes.medium` に移り、`gate_steps` は空になりました。`small` のフェーズでは回らず、`medium` 以上のフェーズと最後のフェーズだけで回ります。
  * `rust-cli` の既定（`cargo test -- --skip medium_`）は結合テストのビルドを省けないため、ビルドの重い結合テストを分けたい場合は Cargo の feature（例: `#![cfg(feature = "medium")]`）の後ろに置き、`test_sizes.medium` を `cargo test --features medium` に変えてください。
  * `python-uv` の `test_sizes.large` に含まれる `--extra slow` は、`slow` extra が未定義のプロジェクトでは uv がエラーにします。使わない場合は `--extra slow` を省いてください。
* **`preset apply` で書き換わらない `docs/agents/<agent>.md` の古い文の直し方**:
  * プリセット固有の `docs/agents/<agent>.md`（`ts-electron` の `docs/agents/codex.md` など）は、`reifu preset apply` が「ないときだけ」作るため、既存のファイルは書き換わりません。既存の `ts-electron` プロジェクトでは、`docs/agents/codex.md` の「`npm run test:e2e` は…`workflow.gate_steps`」という文が古いまま残ります。
  * 直し方: 該当の行を手で `workflow.gate_test_sizes` の `medium`（`medium` 以上のフェーズと最後のフェーズで回り、`small` のフェーズでは回らない）に書き換えるか、手で足した内容がなければファイルを消してから `reifu preset apply ts-electron` を回し直して作り直してください。そのあと `reifu sync` でエージェント設定へ書き出します。
  * `subagent init` 済みの `.agents/agents/neon-specialist.md` と生成時のままの `prompts/README.md` は `preset apply` が描き直します。手で編集した `prompts/README.md` は書き換わらないため、同様に手で直してください。
* **保護と限界**:
  * `gate_test_sizes` は承認の対象ですが、`test_sizes` は `verify_steps` と同じく自己検査の指示であり、承認は求めません。`.reifu.jsonc` の組み込み保護パス、`reifu sync` の「検証フックを当てる」警告（`.reifu.state.json` の `applied_test_sizes` で変化を検知し、詳細に `; tests: small=..., medium=..., large=...` を表示）、レビューの観点で弱められにくくしています。
  * **既存の限界**: `gate_steps` に `reifu hook verify` を書いた場合、その中の `verify_steps` と `test_sizes` は承認なしにサンドボックスの外で動きます（承認は `gate_steps` の文字列だけを対象とするため。ADR-017・ADR-035）。
  * **自己検査と遅延の限界**: エージェントは環境変数 `REIFU_TEST_SIZE` を変えて自分の `hook verify` を小さくでき、`test_sizes` も書き換えられます（コミット前の強制はゲートと機密スキャンが受け持ちます）。全体の検証は最後のフェーズまで遅れるため、前のフェーズで壊れた Medium のテストを最後のフェーズの担当が直すことになります。また、`reifu run --phase <name>` で 1 つずつ回すと、後ろに未完了のフェーズがある間は全体を回しません。

#### 変更がなければ前回の合格を使う

* 検証に合格すると、作業ツリーの状態の指紋（HEAD・`git status`・インデックスと作業ツリーの差分・未追跡ファイルの中身・`.reifu.jsonc`・reifu の版と実行ファイル・機密チェックの利用者情報・解決したテストの大きさから作る SHA-256）を `.reifu/verify-state.json` に保存します。保存するのは指紋だけで、ファイルの中身やパスは残しません。`small` で合格して保存したあと、同じ状態で `full` の検証を求められた場合は飛ばさずに検証します（形式が更新されるため、旧版で保存した指紋があるときの 1 回目も必ず検証し直します）。
* 次に呼ばれたとき指紋が同じなら、機密チェックと `verify_steps`（および `test_sizes`）を走らせず、`stderr` に次の 1 行を出して Exit `0` で終わります（`stdout` は空のままです）。

  ```text
  reifu hook verify: skipped (no changes since the last passing verification; use --force to verify anyway)
  ```

* 検証するときは、先に保存した指紋を消します。失敗したとき、または検証ステップが作業ツリーを書き換えたとき（`gofmt -s -w .` が整形したなど）は保存せず、次の呼び出しでもう一度検証します。
* `reifu hook verify --force [dir]`、または空でない環境変数 `REIFU_VERIFY_FORCE` で、変更がなくても必ず検証します（合格すれば保存します）。
* `reifu run` のゲート（`workflow.gate_steps`・`workflow.gate_test_sizes`）から起動するコマンドには `REIFU_VERIFY_FORCE=1` と `REIFU_TEST_SIZE` が渡るため、ゲートに書いた `reifu hook verify` はそのフェーズの大きさで必ず検証します。エージェントのフックでは飛ばせます。
* 次の変化は検出しません。確かめ直したいときは `--force` を使ってください。
  * Git が無視するファイル（`node_modules/` などの依存のキャッシュ・ビルド成果物・`.env`）
  * 作業ツリーの外（Go・Node などのツールチェーン、依存のキャッシュ、OS の設定）
  * 環境変数（`UV_NO_SYNC` など）
* Git 管理でないプロジェクト、Git の最上位でないプロジェクト（モノレポのサブディレクトリ）、サブモジュールのあるリポジトリ、未追跡ファイルが合計 64 MiB を超えるときは、指紋を取らずに毎回検証します。
* この省略は応答ごとの自己検査を速くするためのもので、コミットの前の強制ではありません（コミットの前の検査はゲートと `reifu run` の機密チェックが受け持ちます）。

---

### コミット・push 前に秘密情報と個人情報を確認する

- `reifu scan` で作業ツリーを検査します。`reifu hook verify` は `verify_steps` の前に同じ検査を行い、伏せた検出結果を stderr に表示します。エラーで終了コード `2` を返します。前回の合格から変更がなければ、検査を走らせず前回の合格を使います（確かめ直すときは `reifu hook verify --force`）。
- `reifu scan --unpushed` で、上流から `HEAD` までのコミットを検査します。上流がなければ `origin/HEAD`、次に `main` を使います。任意の範囲は `reifu scan --range main..HEAD` で指定できます。後続コミットで消した値も、追加したコミットに表示されます。作者・コミッターのメールアドレスに警告が出たら、GitHub の noreply アドレスを利用できます。
- `reifu run` が検査で止まったら、ログまたは stderr で検出結果を確認し、作業ツリーを修正して `reifu run --resume --allow-dirty` で再開します。`--no-commit` のランはこの検査を省略します。
- 誤検出を許可する場合はランの外で `.reifu.jsonc` の `scan.allow` にルールと値またはパスを設定し、その変更を先にコミットします。`private-key` と `home-path` では値が必須です。行内の `reifu:allow-secret` は、その行の警告を抑制します。

## 4. カスタムプリセットの追加（C++ / Python 等）

Go コードの変更や再ビルドなしで、JSONC ファイルを 1 個置くだけで新しい言語・構成のプリセットを増やせます。

### 手順
1. ユーザー設定ディレクトリへ既存プリセットを書き出して場所を確認します：
   ```sh
   reifu preset export go-cli
   ```
   出力されたパス（Windows: `%APPDATA%\reifu\presets\`、macOS: `~/Library/Application Support/reifu/presets/`、Linux: `~/.config/reifu/presets/`）に `<name>.jsonc` を配置すると、`reifu preset list` に自動で現れます。

2. 例：`cpp-cmake.jsonc` を作成する場合：
   ```jsonc
   {
     "version": 1,
     "project": { "name": "", "preset": "cpp-cmake" },
     "agents": { "targets": ["claude", "codex", "gemini"], "create_missing": false, "gemini_context_file": "GEMINI.md" },
     "links": { "mode": "auto", "targets": [] },
     "permissions": {
       "allow_commands": ["*"],
       "strict_allow_commands": ["cmake *", "ctest *"],
       "deny_commands": [
         "git push *",
         "git push*",
         "git reset --hard*",
         "git clean*",
         "git checkout -- *",
         "git branch -D*",
         "rm -rf *",
         "Remove-Item*-Recurse*",
         "rd /s*",
         "rmdir /s*",
         "del /s*"
       ],
       "deny_paths": [".env", ".env.*", "**/.env", "**/.env.*"]
     },
     "sandbox": { "mode": "workspace-write", "approval_policy": "never", "network_access": true },
     "hooks": { "verify_command": "reifu hook verify" },
     "workflow": {
       "stack": "C++ (CMake)",
       "linter": "clang-format / clang-tidy",
       "setup_note": "Step 1 または Phase 1 で `CMakeLists.txt` を作成します。",
       "require_files": ["CMakeLists.txt"],
       "commands": [
         { "step": "Configure", "run": "cmake -B build" },
         { "step": "Build",     "run": "cmake --build build" },
         { "step": "Test",      "run": "ctest --test-dir build --output-on-failure" }
       ],
       "verify_steps": [
         ["cmake", "--build", "build"],
         ["ctest", "--test-dir", "build", "--output-on-failure"]
       ],
       "gitignore": ["build/"]
     }
   }
   ```

3. そのまま利用します：
   ```sh
   reifu preset list
   reifu new my-cpp-app --preset cpp-cmake
   ```

---

### Windows Sandbox で成果物を隔離検証する

Windows Sandbox を利用すると、ビルドしたバイナリやアプリをホスト環境から隔離された一時 VM 上で検証できます。リポジトリには個人環境の絶対パスをハードコードせず、起動スクリプトが実行時にパスを解決して一時 `.wsb` ファイルを生成し、終了後に削除します。

**前提条件**
* Windows 11 Pro / Enterprise 以上
* BIOS / UEFI および Windows でハードウェア仮想化が有効
* Windows Sandbox 機能が有効（未有効の場合は管理者 PowerShell で以下を実行して再起動）

```powershell
Enable-WindowsOptionalFeature -FeatureName "Containers-DisposableClientVM" -All -Online
```

**セキュリティ既定値**
* `<Networking>Disable</Networking>`（`-EnableNetwork` 指定時のみ `Enable`）
* `<ClipboardRedirection>Disable</ClipboardRedirection>` / `<AudioInput>Disable</AudioInput>` / `<VideoInput>Disable</VideoInput>` / `<PrinterRedirection>Disable</PrinterRedirection>`
* `<ProtectedClient>Enable</ProtectedClient>` / `<VGpu>Enable</VGpu>` / `<MemoryInMB>4096</MemoryInMB>`
* 成果物ディレクトリのみ `<ReadOnly>true</ReadOnly>` でマウント（プロジェクトルート全体はマウントしない）

**reifu 本体の検証**

```powershell
pwsh ./scripts/sandbox/launch.ps1 -Build                    # dist/reifu.exe をビルドして起動
pwsh ./scripts/sandbox/launch.ps1 -ArtifactDir dist         # ビルド済みディレクトリを指定して起動
pwsh ./scripts/sandbox/launch.ps1 -Build -EnableNetwork     # ネットワークを有効化して起動
pwsh ./scripts/sandbox/launch.ps1 -MemoryInMB 8192 -DryRun  # メモリ指定・生成 XML の確認のみ
pwsh ./scripts/sandbox/launch.ps1 -OutputPath .\tmp.wsb     # 生成した .wsb を指定パスへ保存
```

**生成プロジェクトでの利用**

以下の 6 プリセットでは、`reifu new` / `reifu init`（および `minimal` 等からの `reifu preset apply`）で `scripts/sandbox/sandbox.wsb.tmpl` と `scripts/sandbox/launch.ps1` が生成されます。`-ArtifactDir` を省略すると、プリセット別の既定候補ディレクトリを順に探して最初に見つかったディレクトリをマウントします。

| プリセット | 既定の成果物ディレクトリ候補 |
| :--- | :--- |
| `ts-electron` | `release` → `dist` |
| `go-wails` | `bin` |
| `rust-tauri` | `target\release\bundle` → `target\release` |
| `rust-rune` | `target\release` |
| `go-cli` | `dist` → `bin` |
| `rust-cli` | `target\release` |

```powershell
pwsh ./scripts/sandbox/launch.ps1
pwsh ./scripts/sandbox/launch.ps1 -ArtifactDir custom\out -EnableNetwork
pwsh ./scripts/sandbox/launch.ps1 -DryRun
```

ホストに `WindowsSandbox.exe` が見つからない場合、スクリプトはエラー終了せず有効化コマンドを案内して正常終了します。

---

## reifu 本体の更新

1. `reifu version --check` で GitHub の最新正式版を確認します。
2. GitHub Releases の配布物から導入した場合は `reifu update --dry-run` で現在のパス・版と対象の配布物を確認します。
3. 実行中のランがすべて終わってから `reifu update` を実行します。reifu は配布物を `checksums.txt` の SHA-256 と照合し、交換後の版を確認します。版が違う場合や確認できない場合は元の実行ファイルに戻します。

winget や Homebrew で入れた場合は、そのパッケージマネージャーで更新します。`go install` で入れた場合は `go install github.com/withnic/reifu/cmd/reifu@latest` を使います。内蔵プリセットの `deny_commands` は `reifu update*` を拒否します。既存プロジェクトでも同じ制限を使うには、正本に追記して `reifu sync` を実行してください。

`run`、`status`、`sync`、`new`、`init` の対話実行では、最大 24 時間に 1 回、自動で版を確認して新しい版があれば stderr に通知します。JSON・NDJSON・quiet 出力、フック、CI、比較不能な版、stderr が端末でない場合には確認しません。`REIFU_NO_UPDATE_CHECK=1` でも自動確認を止められます。

## 5. OS 別セキュリティガードと終了コード

### 自動適用される保護
* **OS 別システムパス・設定ファイル保護 `deny`（Claude Code コンパイル時自動付与、Claude Code 仕様上 `Edit` ルールが `Edit`/`Write` 双方をカバー）**:
  * エージェント共有設定：`.claude/settings.json`, `.codex/config.toml`, `.gemini/settings.json`（Edit 拒否、Read は許可）
  * エージェント個人ローカル設定：`.claude/settings.local.json`, `.gemini/settings.local.json`（Read / Edit 拒否、`.gitignore` にも自動登録）
  * 認証ディレクトリ共通：`~/.ssh/**`, `~/.aws/**`, `~/.gnupg/**`（Read / Edit 拒否）
  * Windows：`C:/Windows/**`, `C:/Program Files/**`, `C:/Program Files (x86)/**`（Edit 拒否）
  * macOS：`/System/**`, `/Library/**`, `/etc/**`（Edit 拒否）
  * Linux / WSL2：`/etc/**`, `/usr/**`, `/bin/**`, `/sbin/**`（WSL2 は `/mnt/c/Windows/**`, `/mnt/c/Program Files/**` も追加）
* **OS 別サンドボックス**:
  * Codex CLI：全 OS で `sandbox_mode` + `approval_policy` + `[sandbox_workspace_write].network_access` を出力
  * Claude Code：macOS / Linux / WSL2 で `sandbox.enabled: true` を自動有効化（`danger-full-access` 除く）
  * Gemini CLI：`.reifu.jsonc` で `"sandbox": { "gemini_sandbox": true }` を明示した非 Windows 環境でのみ `tools.sandbox: true` を出力
* **パス境界検証**: パストラバーサル（`..`・絶対パス）およびプロジェクト外を指すシンボリックリンク追従を全ファイル操作で遮断します。

### 終了コード

| コード | 意味 |
| :---- | :---- |
| `0` | 正常終了 |
| `1` | 引数エラー、構文・バリデーション違反、I/O エラー、ホームディレクトリ保護 |
| `2` | 機密チェックのエラー（`scan --strict` は警告も対象）、設定ドリフト／衝突検知、`--import` 危険コマンド拒否、`status --quiet` 異常、`hook verify` 失敗、`run` の安全停止（異常終了・タイムアウト・中断・`BLOCKED_REPORT.md`） |
| `3` | `link --check` によるリンク整合性エラー |

---

## 6. フェーズの自動実行・台帳管理・ログ閲覧（`reifu run` / `reifu phase` / `reifu logs`）

| コマンド | 用途 |
| --- | --- |
| `reifu run [dir]` | フェーズの実装・レビューとローカルコミット |
| `reifu ps [dir]` | 実行中の `reifu` プロセス一覧（ディレクトリ・経過時間・進捗・オプション・状態）を表示（`--watch` / `--interval` / `--json` 対応） |
| `reifu cancel [id\|pid\|dir]` | 実行中の `reifu` プロセスを別端末から協調キャンセル（`--all` / `--wait` / `--force` 対応） |
| `reifu phase list / mark / unmark` | フェーズ完了状態の確認と台帳 `prompts/phases/completed.json` の手動更新 |
| `reifu logs [dir]` | 実行進捗、ログ、レビューレポートの閲覧 |

### 実行中のプロセス一覧とキャンセル（`reifu ps` / `reifu cancel`）

`reifu run` / `reifu feature` / `reifu spec review` / `reifu lessons extract` の実行中は、別端末から現在動いているプロジェクトディレクトリと経過時間を確認し、安全にキャンセルできます。

```sh
reifu ps                                 # 全ディレクトリの実行中プロセス一覧（--json 対応）
reifu ps ./my-app                        # 指定ディレクトリのプロセスだけ表示
reifu ps --watch                         # 既定の 2 秒ごとに一覧を継続表示（Ctrl+C で監視のみ終了）
reifu ps ./my-app --watch --interval 5s  # 指定ディレクトリを 5 秒ごとに継続表示
reifu cancel                             # カレントディレクトリで実行中のプロセスをキャンセル
reifu cancel a1b2c3d4                    # ID（前方一致可）・PID・ディレクトリパスで指定してキャンセル
reifu cancel --all --wait                # すべての実行中プロセスをキャンセルし、終了まで待機
reifu cancel a1b2c3d4 --force            # 応答しない場合にプロセスツリーを強制終了
```

`reifu ps --watch` は端末では同じ画面を更新し、画面制御に対応しない端末やパイプ・リダイレクト先には各回の一覧を空行で区切って追記します。`Ctrl+C` で監視のみを終了コード `0` で終了し、監視対象のプロセスにはキャンセルを送りません（`--watch` と `--json` は併用できません）。

通常キャンセルはキャッシュ配下のキャンセル要求マーカー経由で実行中プロセスへ通知されるため、Windows を含む全 OS で `Ctrl+C` と同様に子プロセス（エージェント）の停止・チェックポイント保存・ロック解放が行われます。

プロジェクトルートの `prompts/phases/` に `01_foundation.md` のような実装プロンプトを置き、指示を `prompts/review.md` に用意します。自動実行では原則 reifu がコミットするため、フェーズプロンプトにコミット指示を書かないでください。エージェント自身がコミットした場合も、ステップ開始時のコミットを基準に差分と SHA を記録します。

実装・レビュー担当は `claude`、`codex`、`gemini`、`agy`（別名 `antigravity`）から指定できます。起動する CLI を事前にインストールしてください。**1 種類のエージェントだけでも利用できます**（`--reviewer` を省略すると `--agent` と同じエージェントが毎回新規セッションでレビューを実行します。レビュー自体を省く場合は `--no-review` を付けます）。

```sh
reifu run --agent claude                        # 1 ツールのみ（同一ツールの別セッションでレビュー）
reifu run --agent codex --reviewer claude --dry-run
reifu run --agent codex --reviewer claude       # 異種ツールでのクロスレビュー
reifu run --agent agy --reviewer gemini
```

#### 出力モードと詳細ログの確認

`reifu run` / `reifu run --resume` は、端末・パイプのどちらでも既定で最終結果に絞って出力します。実行中の実装・レビュー・修正・ゲートの子プロセス出力、起動コマンド、進捗・待機表示、終了フックの出力は親へ転送せず、ログファイルに保存します。

| 呼び出し | 標準出力 | 標準エラー |
| --- | --- | --- |
| `reifu run`、`reifu run --resume` | 終了時にラン ID、結果、保存先を簡潔に表示（停止時は該当フェーズ・ステップと詳細の参照先も表示） | 対処が必要な警告と短いエラー理由（子の応答やレビュー本文は転載しない） |
| `reifu run --json` | 最終結果 JSON を 1 件（失敗理由に子プロセス出力が含まれる場合は表示用コピーで短い理由に置換。ディスク上の `run.json` には詳細を保持） | 通常実行と同じ |
| `reifu run --verbose` | 通常実行と同じ最終結果 | 従来の逐次進捗・子プロセス出力・起動コマンド・詳細エラー（`--verbose --json` も可） |
| `reifu run --stream-json` | ログイベントと終端イベントを含む NDJSON（`--verbose`・`--json` とは併用不可） | 既存の診断 |

停止後に詳しい原因を調べるときは、出力に表示された保存先、または `reifu logs --run <run-id> --phase <name>`（実装・ゲート出力）や `reifu logs --run <run-id> --phase <name> --review`（レビュー本文）を開きます。終了フックの出力はラン保存先の `on_finish.log` に残ります。`--dry-run` の計画表示は従来どおりです。

フェーズファイルの最初の節より前に `* **レビュー**: full`、`light`、`none` を指定できます。省略時は通常のレビューです。`light` は差分の要点と完了条件を確認し、差し戻しを最大 1 回にします。`none` はそのフェーズのレビューを省略します。値の後ろに `（固定）`・`(固定)`・`(locked)` を付けると固定になり（例: `* **レビュー**: full（固定）`）、実装担当はそのモードを下げられません。`--no-review` でなければ、実装担当は実装の報告に `REIFU_REVIEW_MODE: full`・`light`・`none` の行を書いてモードの見直しを求められます（reifu は実装担当自身の返答だけを読みます）。上げる要求はいつでも採り（`prompts/review.md` がなければ `full` の要求は `light` に留めます）、下げる要求は設計時から 1 段階だけ、固定でなく、`base_commit` から作業ツリーまでの差分の追加＋削除が `workflow.review_downgrade_max_lines`（既定 `200`、`0`〜`100000`）以下で、バイナリの変更がなく、保護パス（組み込みの `.reifu.jsonc`・`prompts/review.md`・`prompts/phases/**` と `workflow.review_protected_paths` のパターン。`/**` で終わるパターンは配下すべて）に触れないときだけ採ります。`--no-commit` のランでは差分を測れないため下げられません。判断はラン記録の `review_mode_decision` と標準エラーの 1 行（例: `review mode 47_xxx: light -> none`）に残り、`--resume` ではその判断を使います。`--final-review` を付けると、全フェーズ完了後にラン開始時から終了時までのコミットをまとめてレビューし、レポートを `final_review.md` に保存します。

同じく最初の節（`## ` 見出し）より前に `* **テスト**: small`、`medium`、`full`（または `* **Tests**:`）を指定できます。省略時は `full` です。`large` やそのほかの値はランの開始前に Exit `1` になります（`large` は手動確認に回し、reifu では自動で回しません）。選んだフェーズの最後の 1 つについて、フェーズファイルの並び（辞書順）でその後ろに未完了のフェーズが 1 つもなければ、宣言にかかわらず `full`（全体。`large` は含まない）で回します。宣言はランの開始時に 1 回だけ読んでラン記録（`test_size`・`test_size_final`）に保存し、`--resume` では保存した値を使います（実装担当からの見直しはありません）。ラン中はフェーズの手順のエージェントとゲートへ環境変数 `REIFU_TEST_SIZE` を渡し（最終レビュー・`reifu feature`・`reifu spec review`・`reifu lessons extract` などフェーズ外の起動からは継承した値を除きます）、有効な大きさが `full` でなく `workflow.test_sizes` か `workflow.gate_test_sizes` が設定されていればプロンプトに大きさの節を足します。`reifu run --dry-run` でもフェーズごとの大きさ（最後のフェーズは `full (last phase)`）と `gate_test_sizes` のコマンドを確認できます。なお、全体の検証は最後のフェーズまで遅れるため、`--phase` で 1 つずつ回すと後ろに未完了のフェーズがある間は全体を回しません。

フェーズ失敗時に記録した作業ツリーの状態と一致すれば、`reifu run --resume` で未コミットの変更も引き継ぎます。失敗後にファイルを編集した場合や状態を記録できなかった場合は、差分を確認してから `--allow-dirty` を指定します。

担当を固定する場合は、既存の `.reifu.jsonc` のトップレベルに次の `runner` を追加します。CLI の担当指定で上書きできます。任意の `agents` は起動コマンドと引数の配列（シェル非経由で直接実行）で、`--verbose` 実行時には実行前にコマンドが標準エラーに表示されます。信頼できるプロジェクトの設定とプロンプトで実行してください。

```jsonc
"runner": {
  "agent": "codex",
  "reviewer": "claude",
  "notify": "end",
  "agents": {
    "claude": ["claude", "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits", "--model", "sonnet"],
    "agy": ["agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"]
  }
}
```

* `runner.agents` で差し替えたコマンドは、書いた引数のまま動きます。Claude に編集させるには `--permission-mode acceptEdits` を、途中の様子と拒否を reifu に読ませるには `--output-format stream-json --verbose` を入れてください。

#### ランで使うツールと MCP を選ぶ

組み込みの Claude では、実装・修正・設計・知見抽出には `runner.tools.claude.implement`、レビュー（最終レビューや `--fix` を含む）には `runner.tools.claude.review` を使います。どちらも既定は Bash・Read・Glob・Grep・Skill・ToolSearch・TaskStop・Edit・Write・NotebookEdit・WebSearch です。片方だけ変えるには、たとえば次のように `.reifu.jsonc` の `runner` に `tools` を追加します。配列にはその役割で使わせたい名前をすべて書きます。

```jsonc
"tools": {
  "claude": { "review": ["Bash", "Read", "Glob", "Grep", "Skill"] }
}
```

読み取り専用では編集系、ネットワーク無効では WebSearch・WebFetch が除かれます。残った一覧は `--tools` で渡し、`--allowedTools` でも承認します。Bash・Read・Edit・Write・NotebookEdit は従来どおりコマンドやパスの範囲内で承認します。Agent を足すとサブエージェントの起動、Monitor を足すと監視の開始も確認なしで許可されるため、その役割に必要な場合だけ追加してください。

Codex は `runner.tools.codex_disable` に並べた機能のうち、インストール済みの版にあるものを止めます。空配列ならどの機能も止めません。agy・Gemini とカスタムの起動引数にはこの一覧は適用されません。上の設定例のように `runner.agents.claude` を指定している場合、Claude に `runner.tools` を適用するには、その起動コマンドの指定を外してください。

組み込みの Claude は既定でプロジェクトとホームの MCP を読みません。組み込みの Codex は `codex mcp list --json` で見つけた有効なサーバーを個別に止めます。調査に失敗すると警告を出し、MCP の無効化引数を省いてランを続けるため、登録済みのサーバーが動くことがあります。名前が `[A-Za-z0-9_-]+` に合わないサーバーも警告の対象となり、そのサーバーは止まりません。プロジェクトのサーバーだけを使うには `runner.tools.project_mcp` を `true` にします。Claude は通常ファイルの `.mcp.json` を明示して読み、そのコマンドが Claude Code のプロジェクト MCP 承認を経ず、Bash の許可範囲外で起動します。中身を信頼できる場合だけ有効にしてください。Codex はプロジェクトの `.codex/config.toml` にある `[mcp_servers.<name>]` を残し、プロジェクトの信頼設定に従います。`runner.tools.global_mcp: true` を選ぶと `project_mcp` は無視され、ホームのサーバーを含む通常の読み方に戻ります。Claude のプロジェクト MCP も通常の承認に従います。

拒否された項目は `reifu logs` と `summary.md` で確認できます。

* シェルコマンドなら必要なパターンを `permissions.allow_commands` に足し、Claude では `reifu sync` してから `reifu run --resume` します。
* 組み込み起動の Claude なら、使わせたいツールをその役割の一覧に足します。カスタム起動なら `runner.agents.claude` の起動引数を確認してください。範囲つきのツールは一覧に足しても範囲外の操作は許可されません。agy にはツール一覧の設定はありません。
* MCP サーバーの起動と、そのツールの承認は別です。reifu は `mcp__...` を承認せず、`runner.tools` にも書けません。使わせるツールは Claude Code の設定（`.claude/settings.json` の `permissions.allow` など）で承認してください。

Claude・agy の確認待ちによる拒否は、そのフェーズの承認済みゲートが空でなく、実装・修正が `complete`、または `--fix` のレビューが `pass` を報告したときだけ、警告してゲートへ進みます。agy は `SUCCESS` が必要です。明示的な deny ルールによる拒否は履歴に記録します。

#### エージェント別の既定コマンドとプロンプト引き渡し（`stdin` / `{prompt}`）

| エージェント | 既定の起動引数 | プロンプト渡し方 |
| --- | --- | --- |
| `claude` | `claude -p --output-format stream-json --verbose [--permission-mode acceptEdits] --tools <列挙> [--strict-mcp-config] [--mcp-config .mcp.json] --allowedTools <承認する列挙> Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**) [Bash(...) ...]`（`acceptEdits` は書き込み可能なときだけ） | `stdin` |
| `codex` | `codex exec -s <sandbox.mode> -c sandbox_workspace_write.network_access=<true/false> -c approval_policy="<sandbox.approval_policy>" [--disable <feature>]... [-c mcp_servers.<name>.enabled=false]... [<キャッシュの引数>] -`（dry-run では調査せず、追加引数を省く。キャッシュの引数は「[Codex の sandbox で言語のキャッシュを使う](#codex-の-sandbox-で言語のキャッシュを使う)」を参照） | `stdin` |
| `gemini` | `["gemini", "-p", ""]` | `stdin` |
| `agy`（`antigravity`） | `["agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"]` | 引数（`{prompt}` 展開、`stdin` なし） |

* **引数へのプロンプト差し込み（`{prompt}`）**: `runner.agents` の 2 番目以降の要素（`argv[1:]`）に `{prompt}` を含めると、プロンプト本文（UTF-8 / LF）を引数として直接渡し、`stdin` は閉じます（`argv[0]` には指定不可）。コマンドライン長が 24,000 UTF-16 コード単位を超える長文プロンプトは、Windows の 32,767 文字上限などを回避するため自動的に `.reifu/runs/<run-id>/<phase>_<step>_prompt.md` へ書き出し、そのファイルを読んで従う短い指示を引数に渡します。
* **`agy`（Antigravity CLI）のヘッドレス権限と失敗検知**: `agy` はプロジェクト内の `.gemini/settings.json` を読まず永続設定はグローバル `~/.gemini/antigravity-cli/settings.json` のみのため、内蔵 `agy` の実行時に `.reifu.jsonc` の `permissions`（`allow_commands` / `deny_commands` / リテラル `deny_paths`）を `.reifu/runs/<run-id>/agy-settings.json` へ変換し、`--settings` で当該セッションにのみ適用します。グローバル設定は一切変更せず、`--dangerously-skip-permissions` も既定では付与しません（`runner.agents.agy` でカスタム定義した場合は指定引数をそのまま使います）。また `--output-format stream-json` の結果を解析し、終了コードが `0` でも `status != "SUCCESS"`・空レスポンス・上のゲート条件を満たさない確認待ちの拒否のいずれかならステップを `failed` で安全停止します（実装ログやレビューレポートには生の JSON ではなく人間が読める要約と応答本文を記録します）。
* **コマンド履歴の確認と許可追加の手順**: `agy` が実行または拒否されたコマンドはフェーズごとに `.reifu/runs/<run-id>/<phase>_commands.json` に記録され、許可不足による拒否コマンドは `reifu logs`・`reifu logs --json`・`summary.md` および停止時のエラーに表示されます。`reifu` は許可を自動追加しないため、停止時は次の手順で再開してください。
  1. `reifu logs`（または `.reifu/runs/<run-id>/<phase>_commands.json`）で拒否されたコマンドを確認する。
  2. 許可してよいコマンドのパターンだけを `.reifu.jsonc` の `permissions.allow_commands` に手動で追記する（必要なら `reifu sync` で他エージェント設定にも反映）。
  3. `reifu run --resume`（未コミット変更がある場合は確認のうえ `--allow-dirty` を併用）で失敗したステップから再開する。

`--phase 01_foundation` で 1 件、`--from 01_foundation` でそのフェーズ以降を選べます。実装・レビュー各ステップの制限時間は `.reifu.jsonc` の `workflow.step_timeout`（なければ 30 分）で、`--timeout` で上書きできます。`--timeout 0` で無制限になります。`--no-review` でレビューを、`--no-commit` で自動コミットを省略できます。

`reifu run --notify`（`--notify=end`）はランの完了・停止時に通知します。`reifu run --notify=phase` は途中のフェーズ完了時にも通知します。最終フェーズの完了はランの終了通知に含まれます。`--notify=off` で無効化できます。CLI で指定しなければ、再開時は保存値、新規ランまたは保存値のない再開では `.reifu.jsonc` の `runner.notify` を使います。未設定時や `--dry-run`、環境変数 `CI` または `REIFU_NO_NOTIFY` が非空の場合は通知しません。

#### 終了コマンド

`--on-finish <command>` または起動時の環境変数 `REIFU_ON_FINISH` で、ラン終了時に実行するコマンドを指定できます。CLI の指定が優先され、`--on-finish=""` で無効化できます。`--resume` でもその起動時の指定を使います。`--dry-run` は指定を検査します。スペースとタブで引数を分け、空白を含む引数は二重引用符で囲みます。引数内の二重引用符は `\"` で書きます。変数・ワイルドカード・パイプなどのシェル展開は行いません。実行ファイルの相対パスは起動ディレクトリから解決し、コマンドはプロジェクトルートで実行します。

状態を保存し、`--stream-json` の終端イベントまたは `--json` の結果を書いたあとで 1 回起動します。コマンドは標準入力から `run_finished` JSON を受け取ります。既定（通常実行・`--json`）ではコマンドの出力を親へ転送せずラン保存先の `on_finish.log` に記録し、`--verbose` または `--stream-json` では標準エラーにも表示します。待機上限は 60 秒で、失敗時は警告が出ます。reifu はランの終了コードを返します。[JSON と環境変数の詳細](docs/specs/008_run_on_finish.md#33-渡すもの)

**PowerShell で Windows にトースト通知を出す**

次をプロジェクトルートの `notify.ps1` として保存します。

```powershell
$run = [Console]::In.ReadToEnd() | ConvertFrom-Json
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime] | Out-Null
[Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType=WindowsRuntime] | Out-Null
$template = [Windows.UI.Notifications.ToastTemplateType]::ToastText02
$xml = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent($template)
$text = $xml.GetElementsByTagName('text')
$text.Item(0).InnerText = 'reifu run'
$text.Item(1).InnerText = "$($run.status) ($($run.completed)/$($run.total))"
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('Microsoft.Windows.PowerShell').Show($toast)
```

```powershell
reifu run --on-finish 'powershell -NoProfile -File ./notify.ps1'
```

**Slack の Incoming Webhook に投稿する**

次をプロジェクトルートの `slack-notify.ps1` として保存します。Webhook URL は起動環境の `SLACK_WEBHOOK_URL` に設定し、スクリプトやリポジトリには入れないでください。

```powershell
$ErrorActionPreference = 'Stop'
$run = [Console]::In.ReadToEnd() | ConvertFrom-Json
if (!$env:SLACK_WEBHOOK_URL) { throw 'SLACK_WEBHOOK_URL is required' }
$body = @{ text = "reifu: $($run.status) ($($run.completed)/$($run.total))" } | ConvertTo-Json -Compress
Invoke-RestMethod -Method Post -Uri $env:SLACK_WEBHOOK_URL -ContentType 'application/json' -Body $body | Out-Null
```

```powershell
reifu run --on-finish 'powershell -NoProfile -File ./slack-notify.ps1'
```

#### 停止と再開

異常終了、タイムアウト、Ctrl+C、`BLOCKED_REPORT.md` 検出時は実行を停止します。出力に示された保存先や `reifu logs --run <run-id> --phase <name>`（レビューは `--review` を追加）で原因を確認し、停止原因を解消して `reifu run --resume` で中断したステップから続けます。`BLOCKED_REPORT.md` がある場合は内容を確認し、解消後に取り除きます。再開時は保存済みのレビュー・コミット設定が使われます。

機能追加で `prompts/phases/` にフェーズを足したら、`reifu run` で新しいランを開始します（既定で完了済みフェーズをスキップします）。完了済みかどうかの判定は、Git 管理されるフェーズ完了台帳 `prompts/phases/completed.json`（時刻 `at`）と、`.reifu.run.json`・`.reifu/runs/<run_id>/run.json` の全ラン履歴（同一 `run_id` はチェックポイント優先・`started_at` の新しい順、同値は `run_id` 降順で各フェーズを含む最も新しいラン）のうち**新しい方**で行います（同時刻は台帳優先、大文字小文字非区別）。

* ランの記録には実行対象の未完了フェーズだけが入ります。開始・終端イベント、`run --json`、`logs`、`status --json` の `latest_run`、`--on-finish` の件数も、そのランの記録に基づきます。対象がゼロなら空の完了済みランを保存し、終了コード `0` で終了します。
* `reifu run` でフェーズが完了すると、`prompts/phases/completed.json` に `completed`（`source: "run"`, `run_id` 付き）を自動書き込みし、そのフェーズの最後のコミット（レビュー修正コミット、`--no-review` 時は実装コミット）に含めます（レビューでの修正がなくても台帳更新によりそのコミットが作られます）。`--no-commit` では書くだけでコミットせず、`--dry-run` では書きません。
* 台帳ファイルがまだないプロジェクトで初めて書くとき（`run` のフェーズ完了または `phase mark` / `unmark`）は、先にラン履歴から完了済みフェーズを `source: "history"` として取り込み、同じコミットに含めます。
* 読めない・壊れた `run.json` は stderr に 1 行ずつ警告を出して飛ばし（初回保存前の未作成ファイルは警告なし）、台帳も読めるラン記録もない場合は全フェーズを実行します。破損した台帳は `run`・`phase` で上書き防止のため終了コード `1` になります（`status` は台帳を飛ばしてラン履歴のみで判定します）。
* 完了済みフェーズの本文編集を反映して再実行するには `--force` を付けます（1 件だけやり直すなら `--phase <name> --force`。やり直したランが失敗すると、新しいランの方が新しいため未完了に戻ります）。`--phase` または `--from` は既定では指定範囲内の未完了フェーズだけが対象になり、`--force` を付けると指定範囲内の完了済みフェーズも再実行します。`--force` と `--resume` の併用はできません。

#### 以前のラン記録を手動で直す

以前の `--skip-completed` で書き写されたフェーズは、ラン記録内のログパスが別のランのディレクトリ `.reifu/runs/<run_id>/` を指していることで見分けられます（台帳だけで完了扱いになって書き写されたフェーズは、`status: "completed"` でログのパスとコミットがすべて空です）。既存の記録は自動修正されません。修正する場合は、そのランの `run.json` と、同じランを指す場合は `.reifu.run.json` の `phases` から書き写された項目を削除します。台帳の該当項目の `run_id` と `at` を実際に実装したランの `run_id` と `started_at`（UTC の秒精度）に書き換え、台帳をコミットします。

#### フェーズ完了台帳の手動操作（`reifu phase`）

ランナー導入前に実装したフェーズや手動で実装したフェーズを完了扱いにしたい場合、あるいは操作を間違えてやり直したい場合は `reifu phase` を使います。

```sh
reifu phase list                                   # 各フェーズの完了状態・決め手・実装とレビューのコミットを表示
reifu phase list --json                            # JSON 出力（台帳のみに残る孤立名は orphans に出力）
reifu phase mark 01_foundation 02_core             # 手動で完了にして prompts/phases/completed.json のみをコミット
reifu phase mark 01_foundation --dry-run           # 書き込む内容の事前確認
reifu phase mark 01_foundation --no-commit         # 台帳を書くだけでコミットしない
reifu phase unmark 02_core                         # 間違えて mark したフェーズを未完了（pending）に戻す
```

* **コミットの表示** — 完了と判定され、そのフェーズを含む最新ランでも完了している場合に、実装・レビューのコミットを表示します。コミットがない欄は表では `-` になり、`--json` では項目が省略されます。
* **間違えて mark したときの直し方**: `reifu phase unmark <name>` を実行します。台帳に `status: "pending"`・`source: "manual"`・現在時刻が記録されるため、過去のランで完了していたフェーズであっても未完了に戻ります（その後の `reifu run` や `status --json` の `pending_phases` に再び現れます）。
* **他ファイルに影響しない単独コミット**: `mark` / `unmark` は `git commit -- prompts/phases/completed.json` で台帳ファイルだけを対象にコミットするため、作業ツリーに他のステージ済み・未ステージ変更があってもそのまま残ります（コミットメッセージは `chore(phase): mark completed <name>...` / `chore(phase): mark pending <name>...`）。Git リポジトリ外では書くだけにし、標準エラーに未コミットの旨を表示します。台帳で既に同じ `status` のフェーズは `unchanged` になり、変更が 0 件ならコミットしません。
* **ラン実行中の排他**: `reifu run` の実行中（`.reifu/run.lock` 取得中）は `mark` / `unmark` が終了コード `1` で拒否されます。`reifu phase list` は実行中でも利用できます。
* **`git clone` し直したときの動き**: クローン直後は `.reifu.run.json` と `.reifu/runs/` が存在しませんが、Git に含まれる `prompts/phases/completed.json` から完了済みフェーズが判定されます。`reifu phase list` では決め手が `ledger` となり、`reifu run` は未完了のフェーズだけを実行します。

自動コミットを行う場合は、既定で未コミット変更のある Git 作業ツリーを拒否します。変更をコミットまたは退避するか、差分を確認して取り込む場合は `--allow-dirty`（再開時は `--resume --allow-dirty`）を指定します。両コマンドはホームディレクトリ直下を拒否します。ラン状態とログは `.reifu.run.json` と `.reifu/runs/` に保管され、reifu の自動コミット対象から除外されます（完了台帳 `prompts/phases/completed.json` は自動コミット対象に含まれます）。

```sh
reifu logs                            # 最新ランの進捗とコミット
reifu logs --list                     # 過去ラン一覧
reifu logs --review                   # 最新ランの全レビューレポート
reifu logs --run RUN_ID --review      # 指定ランのレビュー履歴
reifu logs --phase 01_foundation      # 指定フェーズの実装ログ
reifu logs -f                         # 実装ログを追従。Ctrl+C で終了
```

`reifu logs` は読み取り専用です。`--json` で状態や履歴一覧を取得できます。追従中はテキストが逐次出力されるため、`-f` と `--json` は併用できません。`--json` は常にラン全体の状態を出力するため、`--phase` / `--review` とも併用できません。`-f` が追従するのは実装ログで、レビュー内容はレビュー完了後に `--review` で確認します。

---

## 7. コンパニオンから CLI を呼び出す

更新ボタンには `version --check --json` の `current`、`latest`、`update_available`、`url`、`comparable` を使用します。利用者が選んだら `update --json` を呼び、`from`、`to`、`updated`、`path` を読みます。両コマンドとも Exit 0 で JSON、Exit 1 で stderr の診断を返します。shikiban はラン中に `update` を呼ばず、reifu プロセスが終了してから更新を許可します。[コンパニオン API の詳細](docs/design/02_data_modeling.md#コンパニオン-api-のレスポンス)

ネットワークスイッチには `status --json` の `sandbox.mode` と `sandbox.network_access` を使います。変更は `reifu sandbox network on <dir> --json`（無効化は `off`）で行い、`network_access`、`changed`、`synced` と終了コードを読み取ります。`run_started` と dry-run の `run_plan` の `network_access` はラン開始時の値です。

Codex の信頼状態には `status --json` の `codex.trust` とランイベントの `codex_trust` を使います。利用者が登録を選んだら `reifu codex trust <dir> --json` を呼び、終了コードと `trust`、`changed`、`config_path`、任意の `backup_path` を読みます。dry-run は追加箇所の内容を `addition` に返します。

ほかのエージェントの信頼には `status --json` の `trust`（`{"claude":"trusted","gemini":"not_required",…}`）と、`run_started`・`run_plan` の `trust` を使います。値は `trusted`・`untrusted`・`unknown`・`not_required`。登録は `reifu trust <dir> --json`（`--agent` で絞れる）で、`agents` の各要素の `agent`・`trust`・`changed`・`config_path`・任意の `backup_path`・`error` を読みます。どれかが失敗すると Exit 1 で、ほかのエージェントの結果も返します。

1. `reifu preset list --json` でプリセットを選ぶ。`reifu new <dir> --dry-run --json` または `reifu init <dir> --dry-run --json` で予定を表示し、適用時に `--dry-run` を外す。
2. `reifu status <dir> --json` で設定とランナーの状態を読む。`reifu sync <dir> --dry-run --json` は変更予定と警告を返し、`reifu sync <dir> --json` で適用する。
3. `reifu link <dir> --check --json` は Exit 3 でも結果を取得できる。CORE.md 構成（`links.targets: []`）では `links` は空で、`skills` だけを見る。リンクを作成・修復するには `reifu link <dir> --json` を使う。
4. `reifu run <dir> --agent codex --reviewer claude --stream-json --cancel-on-stdin-eof` を stdin パイプ付きで起動する。イベントは stdout から 1 行ずつ JSON として読み、stderr も並行して読む。中断するには親側の stdin 書き込みパイプを閉じ、終端イベントと終了コードを受け取る。`--dry-run --stream-json` では `run_plan` が 1 行返る。
5. 機能追加でフェーズを足した後は、`status --json` の `runner.pending_phases` を見る。Git 管理の台帳 `prompts/phases/completed.json`（時刻 `at`）と、`.reifu.run.json`・`.reifu/runs/<run_id>/run.json` の全ラン履歴（同一 `run_id` はチェックポイント優先、`started_at` 降順・同値は `run_id` 降順で各フェーズを含む最も新しいラン）のうち新しい方で判定し（同時刻は台帳優先）、未完了の名前が昇順で並ぶ。読めない・壊れた `run.json` や破損した台帳は警告を出さずに飛ばし、全完了なら `[]`、台帳も読めるラン記録もなければ `runner.phases` と同じになる。残りを実行するには手順 4 のコマンドをそのまま実行する（既定で完了済みをスキップする。完了済みも再実行するときは `--force` を付ける）。開始・終端イベントの `state.phases`、フェーズイベントの `phase_index` / `phase_total`、終了フックの件数はそのランの実行対象だけを数える。プロジェクト全体の完了状態、決め手（`ledger` / `run` / `none`）、コミット（`implement_commit` / `review_commit`）、`orphans` の一覧には `reifu phase list <dir> --json`、手動での完了・未完了切替には `reifu phase mark / unmark <name>... --dir <dir> --json` を使う。

機能追加は `reifu feature --dir ./my-app --agent codex --stream-json --file requirements.md` で開始します。stdout の各行を JSON イベントとして読み、stderr の診断も並行して読みます。`feature_waiting_input`（Exit 0）を受け取ったら `questions` と `message` を表示し、回答後に次のプロセスを起動します。

```sh
reifu feature --dir ./my-app --stream-json --resume --reply "既定は 24 時間です"
reifu feature --dir ./my-app --stream-json --resume --reply-file answers.md
```

特定のセッションを再開するには `--session` にイベントの `session_id` を渡します。終了イベントは `feature_plan`（dry-run）、`feature_waiting_input`、`feature_completed`、`feature_failed` です。`--json` では計画または最終セッション状態を 1 個の JSON で受け取れます。非対話でキャンセルも扱う場合は、要件を引数か `--file` で渡し、`--cancel-on-stdin-eof` を付けて stdin の書き込み側を必要な間だけ開いておきます。

ランの最終結果だけ必要なら `run --json`、保存済みのサマリ一覧には `logs --list --json` を使う。

---

## 8. 将来拡張 ToDo

- `reifu preset import <file>`: 他者が作成・共有したプリセット JSONC を安全検証してユーザー設定ディレクトリへ取り込む機能
