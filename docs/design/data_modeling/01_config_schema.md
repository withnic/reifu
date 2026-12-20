# 02_data_modeling (1/4): データモデル全体像・`.reifu.jsonc` スキーマ

# **1\. データモデル全体像**

プロジェクトの設定と実行状態はプロジェクトルート配下のローカルファイルに保存する。版の確認結果は利用者のキャッシュに保存し、配布情報は GitHub Releases から取得する。

* **`.reifu.jsonc`（プロジェクト設定マスター / SSOT）**: 人間とAIが編集可能なコメント付きJSON形式のマスター設定。
* **`.reifu.state.json`（同期状態スナップショット）**: 前回 `init` または `sync` 実行時の各設定ファイルのSHA-256ハッシュと管理対象ルールを記録するロックファイル（`.gitignore` 対象）。
* **エージェント固有設定ファイル群（コンパイル出力先）**:
  * `.claude/settings.json`（JSON形式）
  * `.codex/config.toml`（TOML形式）
  * `.gemini/settings.json`（JSON形式）
* **行動規範ファイル群**:
  * `CORE.md`（全エージェント共通の行動規範の正本）
  * 入口のファイル: `CLAUDE.md`（`@CORE.md` ＋ Claude Code だけへの指示）、`AGENTS.md`（`CORE.md` を読む指示 ＋ Codex CLI だけへの指示）、`GEMINI.md`（`@CORE.md` ＋ Gemini CLI だけへの指示）、`docs/agents/agy.md`（Antigravity だけへの指示。`reifu sync` が `.agents/rules/reifu-agent.md` に書き出す）
  * 古い構成（仕様 032 より前に作ったプロジェクト）: `AGENTS.md`（正本）と、`links.targets` の `CLAUDE.md`、`GEMINI.md`（`AGENTS.md` へのハードリンク／シンボリックリンク／コピー）。reifu は書き換えず、そのまま動かす
* **フェーズ完了台帳（Git 管理対象）**:
  * `prompts/phases/completed.json`（完了・未完了の判定を環境横断で共有する軽量 JSON 台帳）
* **単独の仕様レビュー履歴**:
  * `.reifu/spec-reviews/<review-id>/review.json` に最終結果、`review.md` に各ラウンドの判定とレビュー本文、`fix_01.log` 以降に差し戻し修正のログを保存する。`--dry-run` は計画を返す。JSON と NDJSON の形式は [仕様 030](../specs/030_spec_review.md#34-データ型json--ndjson-出力終了コード) を参照。
* **検証の指紋（Git 管理外）**:
  * `.reifu/verify-state.json`（`{"version":1,"fingerprint":"<SHA-256 の 16 進 64 文字>"}`）。`reifu hook verify` が合格したときの作業ツリーの指紋だけを保存し、ファイルの中身・パス・利用者情報・時刻は残さない。アトミックに書き、壊れていれば読めないものとして検証する。読み込み・保存・消去は `fsx.PathWithoutLinks` でパスの途中のリンクを拒否し、最後の要素が通常のファイルのときだけ読む・消す（`.reifu` がルートの外を指すリンクのとき外のファイルに触れない）。指紋の要素と省略の条件は [仕様 038](../specs/038_verify_skip_unchanged.md#22-指紋の中身)（テストの大きさの要素は [仕様 043](../specs/043_test_sizes.md#25-reifu-hook-verify-の大きさ)）を参照。

`.reifu.state.json` の任意フィールド `managed_skills` は、同期先ディレクトリをキーに管理済みスキル名の配列を保持する。削除済みの正本に対応するリンクのクリーンアップに使用する。検査対象がある場合に限り、`status --json` は `skills` にリンク状態を出力する。親エージェントディレクトリ（例: `.claude/`）がなく `agents.create_missing: false` の宛先は、`sync` がスキップするため `status` でも検査対象外とする（`link --check` は `link` が作成するので検査する）。

`reifu worktree sync-root` は、元ワークツリーの設定から生成した出力の同期状態を bare ルート直下の `.reifu.state.json` に保存する。実行中の排他には同じディレクトリの `.reifu.lock` を使う。

`reifu worktree add` は新ワークツリーの `.reifu.jsonc` を使ってリンクを構築し、そのワークツリーに同期状態を保存する。元ワークツリーの任意設定 `worktree` は `copy_files`（相対パス配列）、`trust`（既定で無効）、`post_create` と `open_command`（コマンド引数配列）を持つ。信頼登録が有効な場合は利用者設定へ書き込み、登録失敗は `--json` の `trust_errors` と標準エラーに記録する。JSON 形式は [仕様 033](../specs/033_worktree.md#38-json-出力スキーマ) を参照。

# **2\. `.reifu.jsonc` スキーマ定義**

## **2.1 ファイルフォーマット仕様**

* 文字コード: UTF-8（BOMなし）、改行コード: LF（`\n`）
* 構文: 標準JSONに加え、行コメント（`// ...`）、ブロックコメント（`/* ... */`）、オブジェクト・配列末尾のトレイリングカンマ（`,`）を許容する JSONC 形式。文字列リテラル（`"..."`）内の `//` や `/*` はコメントとして誤除去しない字句解析ベースのストリッパーで前処理する。

## **2.2 JSONC スキーマ構造例とフィールド定義**

```jsonc
{
  // スキーマバージョン（固定値: 1）
  "version": 1,

  // プロジェクト基本メタデータ
  "project": {
    "name": "my-app",
    // "go-cli" | "ts-web" | "ts-electron" | "rust-cli" | "python-uv" | "kotlin-android" | "go-library" | "go-wails" | "rust-tauri" | "rust-rune" | "minimal" | カスタムプリセット名
    "preset": "go-cli"
  },

  // 同期対象とするエージェント（未指定時は全3種）
  "agents": {
    "targets": ["claude", "codex", "gemini"],
    // true の場合、エージェントディレクトリ（.claude 等）が未存在でも新規作成する
    "create_missing": false,
    // 任意: Gemini CLI が読む指示ファイル（.gemini/settings.json の context.fileName）。
    // 省略時は "AGENTS.md"（古い構成の互換）。reifu new / init は "GEMINI.md" を書く
    "gemini_context_file": "GEMINI.md"
  },

  // AGENTS.md からのリンク（古い構成）とスキルのリンクの方式設定
  "links": {
    // "auto" | "hard" | "symlink" | "copy"（スキルのリンクにも使う）
    "mode": "auto",
    // CORE.md 構成では空。古い構成では ["CLAUDE.md", "GEMINI.md"]
    "targets": []
  },

  // 任意: .agents/skills/ を正本としたマルチエージェント Skills 連携（省略時はデフォルト有効）
  "skills": {
    "enabled": true,
    "source": ".agents/skills",
    "targets": [".claude/skills"]
  },

  // エージェント横断の共通権限ポリシー（各ツール形式へ自動変換される）
  "permissions": {
    // 許可するシェルコマンドプレフィックス（例: "go test *", "go get *", "git status"）
    "allow_commands": [
      "go build *",
      "go test *",
      "go vet *",
      "gofmt *"
    ],
    // プロジェクト固有の拒否コマンド・ファイルパターン（グローバル設定と衝突する広範なdenyは避ける）
    "deny_commands": [],
    "deny_paths": [
      ".env",
      ".env.*"
    ]
  },

  // サンドボックス・ネットワーク方針（Codex CLI に反映）
  "sandbox": {
    // "workspace-write" | "read-only" | "danger-full-access"
    "mode": "workspace-write",
    // "never" | "on-request" | "untrusted"（省略時は "never"）
    "approval_policy": "never",
    // 内蔵プリセットでは true。キーを省略すると false
    "network_access": true
  },

  // 完了検証フック（Claude Code の Stop フック、Gemini CLI の AfterAgent フックに反映）
  "hooks": {
    // 空文字の場合はフックを生成しない。OS別のコマンド上書きも可能
    "verify_command": "gofmt -s -w . && go vet ./... 1>&2 && go test ./... 1>&2 || exit 2",
    "verify_command_windows": "",
    "verify_command_unix": ""
  },

  // 任意: 機密チェックの許可リスト
  "scan": {
    "allow": [{ "rule": "api-key", "path": "testdata/*.txt" }]
  },

  // 任意: `reifu run` / `reifu feature` ランナー設定（省略時はCLIフラグのみで動作）
  "runner": {
    // 主担当エージェント（旧キー "implementer" はエイリアスとして受理。同時指定不可）
    "agent": "codex",
    "reviewer": "claude",
    // 任意: true でレビューワーが直接修正（既定 false＝指摘のみ＆担当エージェントへ差し戻し）
    "review_fix": false,
    // 任意: 差し戻し修正の最大回数（0〜9、既定 3）
    "review_retries": 3,
    // 任意: "off"（既定） | "end" | "phase"
    "notify": "off",
    // 内蔵エージェント（claude / codex / gemini / agy）の起動引数上書きやカスタム定義（シェル非経由）
    "agents": {}
  }
}
```

`runner.notify` は省略、空文字列、`off`、`end`、`phase` を受け付ける。解決順は `--notify`、`--resume` 時の保存値、`runner.notify`、既定の `off`。解決値を `.reifu.run.json` とラン履歴の `run.json` に `notify` として保存する。旧ランの状態にこのキーがなければ設定ファイルへフォールバックする。

任意の `scan.allow` の各項目には `rule` と、`value`（完全一致）または `path`（リポジトリ相対・スラッシュ区切りのグロブ）が必要。両方があれば両方の一致が必要。`private-key` と `home-path` は `value` が必須。対象ルールは [仕様 010](../specs/010_secret_scan.md) を参照。ランとフックは `HEAD` に対する `scan` の変更を `scan-config-changed` として扱う。作業ツリーの検査は `.reifu/runs/` に加え、ランがコミットしないランタイムパス（`model.RuntimePaths`）を `.gitignore` の有無にかかわらず除外する。履歴の検査では `.reifu/runs/` 以外を除外しない。

### 組み込みエージェントの `runner.tools`

各キーは省略でき、省略したキーだけ次の既定値を使う。設定はランの起動引数に反映される。

| キー | 既定値 | 対象と検証 |
| --- | --- | --- |
| `claude.implement` | `Bash, Read, Glob, Grep, Skill, ToolSearch, TaskStop, Edit, Write, NotebookEdit, WebSearch` | run の実装・差し戻し修正、feature の設計・修正、spec review の修正、lessons extract |
| `claude.review` | implement と同じ既定値 | run のレビュー（`--fix` を含む）・最終レビュー、feature・spec review のレビュー |
| `codex_disable` | `computer_use, browser_use, browser_use_external, browser_use_full_cdp_access, in_app_browser, image_generation, apps, plugins, remote_plugin, multi_agent, sleep_tool` | 重複のない `^[a-z][a-z0-9_]*$` の配列。空配列なら機能を止めない |
| `global_mcp`・`project_mcp` | ともに `false` | 真偽値 |

Claude の各一覧は独立した空でない配列で、各要素は `^[A-Z][A-Za-z0-9]*$`、重複不可。検証エラーは該当キーと要素の位置を示す。ツール名・機能名の実在は設定検証の対象外。読み取り専用なら Edit・Write・NotebookEdit、ネットワーク無効なら WebSearch・WebFetch を取り除く。残りが空なら開始前に失敗する。残った順で `--tools` に列挙し、範囲つきの Bash・Read・Edit・Write・NotebookEdit を除いて `--allowedTools` にも足し、承認する。範囲つきの許可はプロジェクトの権限、acceptEdits、固定の Read とレビュー用 Bash のルールに従う。

| global_mcp | project_mcp | Claude | Codex |
| --- | --- | --- | --- |
| false | false | `--strict-mcp-config` のみ | 有効なサーバーをすべて止める |
| false | true | strict に加え、通常ファイルの `.mcp.json` を明示してプロジェクト MCP の承認を経ずに起動 | `.codex/config.toml` の `[mcp_servers.<name>]` にあるものだけ残す |
| true | 任意 | Claude Code 標準の設定と承認に従う | MCP を調査せず、登録済みサーバーを止めない |

MCP ツールは Claude の一覧に指定できず、承認は Claude Code の設定に従う。Codex は実行開始時に一度調べ、実在する機能と有効なサーバーにだけ §4.4 の追加引数を渡す。調査に失敗した部分は警告して省く。MCP の調査失敗時はサーバーを無効化せずにランを続ける。名前が `[A-Za-z0-9_-]+` に合わない場合も警告し、そのサーバーには無効化引数を渡さない。

### Codex の sandbox で書けるキャッシュ `workflow.cache_dirs`（仕様 042）

```jsonc
"workflow": {
  "cache_dirs": ["GOCACHE", "GOMODCACHE", "GOTMPDIR"]
}
```

言語のキャッシュの名前の一覧（内蔵プリセットでは go-cli・go-library・go-wails が持つ。省略・空なら何もしない）。名前ごとの場所を調べるコマンドは reifu のコードの固定の表（`internal/model/cache_dirs.go`。本仕様では `GOCACHE`・`GOMODCACHE`・`GOTMPDIR` → `go env <名前>`、環境に `GOTOOLCHAIN=local`）に持ち、設定では名前を選ぶだけにする（コマンドは reifu が sandbox の外で起動し、`workspace-write` のエージェントは `.reifu.jsonc` を書き換えられるので、任意のコマンドを書けると承認のない sandbox の出口になるため。ADR-017・ADR-034）。`preset apply` は `workflow` ごと置き換えるので、プリセットの切り替えで一覧も切り替わる（手で足した一覧は消える。戻し方は仕様 042 §2.6）。組み込みの `codex` を使う実行（dry-run を除く）の開始時に、仕様 041 の Codex の調査と同じ時に 1 回だけ、各名前のコマンドをシェル非経由・ホームを作業ディレクトリ・`agentEnvironment` に表の環境変数を足した環境・空の標準入力・10 秒の打ち切り・標準出力 64 KiB までで起動し、最初の行をパスとする（空なら飛ばす）。実行ファイルが PATH の相対の項目（`exec.ErrDot`）やプロジェクトルートの中で見つかったら起動しない。パスは `fsx.ValidateExternalWritableDir` で、存在するディレクトリ・リンクを解決した絶対パス・ボリュームのルートでない・ホームと同じでなくホームを含まない・機密の場所（`sysenv.AgentSensitiveDirs` が `[]sysenv.SensitiveDir{Path, Label}` で返す: Codex のホーム（`CODEX_HOME` または `~/.codex`）・`~/.claude`・`~/.gemini`・`~/.ssh`・`~/.config`・`os.UserConfigDir()`・macOS の `~/Library/LaunchAgents`・Windows の `~/Documents/PowerShell`・`~/Documents/WindowsPowerShell`・PATH の絶対パスの各項目。重なったときの理由は `overlaps a sensitive directory (<Label>)`）と同じ・祖先・中のどれでも重ならない・プロジェクトルートと重ならない・今の利用者が sandbox の外ですでに書ける（`os.CreateTemp` で一時ファイルを作ってすぐ消す。Windows の elevated sandbox は渡したディレクトリに ACL を残すので、利用者自身が持たない権限を与えないため）、を確かめる（Windows・macOS は大文字小文字を区別せずに比べる）。失敗した名前は使わず `warning: codex sandbox cannot use cache <name>: <理由>` を出す（パスは出さない。ランは止めない）。使えるパスは §4.4 の Codex の引数にだけ使い、`reifu sync` の書き出し・ラン記録・ログには入れない。読み取り専用の担当への権限プロファイルは Windows でだけ当て（OS の判定は `internal/sysenv`）、ほかの OS では `-s read-only` のままにして、読み取り専用の Codex を実際に起動するときにその実行で 1 回だけ `warning: codex read-only sandbox does not use cache dirs on this OS (unverified): <names>` を出し、書けるキャッシュも読み取り専用の担当にとっては使えないものとして扱う。使えない名前（「指定なし」の空の出力を除く）があり、`run` のレビュー担当が組み込みの `codex` なら、フェーズのレビューと最終レビューのプロンプトの末尾に「reifu からの注意（Codex の sandbox）」の節（実行できなかった確認は未確認として、コマンドと理由を書く）を足す。

### テストの大きさ `workflow.test_sizes`・`workflow.gate_test_sizes`（仕様 043）

```jsonc
"workflow": {
  "verify_steps": [["gofmt", "-s", "-w", "."], ["go", "vet", "./..."]],
  "test_sizes": {
    "small":  [["go", "test", "-short", "./..."]],
    "medium": [["go", "test", "./..."]],
    "large":  [["go", "test", "-tags", "large", "./..."]]
  },
  "gate_test_sizes": { "medium": [["npm", "run", "test:e2e"]] }
}
```

テストを触れるもので分ける: Small は 1 プロセスの中でメモリか一時ディレクトリだけ、Medium はローカルの別プロセス・Git・ローカルのサーバーやエミュレータ、Large は実際の外部ツール・ネットワーク・実際のエージェント・実機。キーは `small`・`medium`・`large`、値はコマンドの配列（`[][]string`）で、各大きさのコマンドは「その大きさ以下を全部回す」累積のものとして書く。`model.ResolveTestSize(sizes, requested)` は、求める大きさ（`full` と空は `medium`。`large` には上がらない）以下で設定にある最も大きいものを選び、なければ空、`large` を明示して `large` がなければエラーを返す。`test_sizes` は `reifu hook verify` が `verify_steps` のあとに回し（`test_sizes` を書くときは `verify_steps` からテストを外す）、空でなければ `small` が必須。`gate_test_sizes` はゲートが `gate_steps` のあとに回し、`model.Gate` の `gate_test_sizes` として承認の対象になる。どちらもエージェントの設定へは書き出さない。`.reifu.state.json` の各ターゲットは `applied_verify_steps` と並べて `applied_test_sizes` を持ち、変わると同期の「検証フックを当てる」警告の詳細に `; tests: small=…, medium=…, large=…`（設定にある大きさを順に）をつなぐ。`applied_test_sizes` は空のマップを nil に揃えて保存・比較し、キーのない古い記録は `test_sizes` が空の設定と等しい。内蔵プリセットの既定値は仕様 043 §2.10（minimal だけ持たない）。

フェーズの大きさは、フェーズファイルの最初の `## ` より前の `* **テスト**:`（または `* **Tests**:`）の行で `small`・`medium`・`full` を宣言する（`large`・ほかの値は Exit 1、行なしは `full`）。新しいランの開始時に `PhaseRunRecord.test_size` に保存し、選んだフェーズの最後の 1 つで、フェーズファイルの並びでその後ろに未完了のフェーズがなければ `test_size_final: true` を保存する。有効な大きさ（`EffectiveTestSize`）は `test_size_final` か `test_size` が空・`full` なら `full`、ほかは宣言の値。実装担当からの見直しはない。ランはフェーズの手順（実装・差し戻し修正・ゲートの直し・レビュー）のエージェントとゲートのコマンドの環境に `REIFU_TEST_SIZE=<有効な大きさ>` を足し、それ以外の起動（最終レビュー・`feature`・`spec review`・`lessons extract`・Codex の調査）では継承した値を除く。`reifu hook verify` は `--size` → `REIFU_TEST_SIZE`（`small`・`medium`・`full` のみ。空の値は設定なしと同じで警告なし、ほかは警告して `full`）→ `full` の順で大きさを決める。`.reifu.jsonc` の読み込みエラーがあるときは大きさを解決せず、読み込みエラーで止まる。

## **2.3 Go データ型定義（`internal/model`）**

```go
package model

type SchemaVersion int

const CurrentSchemaVersion SchemaVersion = 1

type LinkMode string

const (
	LinkModeAuto    LinkMode = "auto"
	LinkModeHard    LinkMode = "hard"
	LinkModeSymlink LinkMode = "symlink"
	LinkModeCopy    LinkMode = "copy"
)

type AgentName string

const (
	AgentClaude AgentName = "claude"
	AgentCodex  AgentName = "codex"
	AgentGemini AgentName = "gemini"
)

type SandboxMode string

const (
	SandboxWorkspaceWrite   SandboxMode = "workspace-write"
	SandboxReadOnly         SandboxMode = "read-only"
	SandboxDangerFullAccess SandboxMode = "danger-full-access"
)

type ApprovalPolicy string

const (
	ApprovalNever     ApprovalPolicy = "never"
	ApprovalOnRequest ApprovalPolicy = "on-request"
	ApprovalUntrusted ApprovalPolicy = "untrusted"
)

type ReifuConfig struct {
    Scan        ScanConfig       `json:"scan,omitempty"`
	Version     SchemaVersion    `json:"version"`
	Project     ProjectMeta      `json:"project"`
	Agents      AgentsConfig     `json:"agents"`
	Links       LinksConfig      `json:"links"`
	Permissions PermissionsModel `json:"permissions"`
	Sandbox     SandboxModel     `json:"sandbox"`
	Hooks       HooksModel       `json:"hooks"`
}
```

## **2.4 バリデーション・セキュリティ検証ルール**

`.reifu.jsonc` の読み込み時および CLI 引数解析時に以下を厳格検証し、違反時は終了コード `1` でエラー終了する。

1. **`version`**: `CurrentSchemaVersion`（`1`）以外はエラー。
2. **`project.preset` / `--preset` / `preset export` 引数**: `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$` に一致しない値（`/`、`\`、`..` を含む値など）はパストラバーサル防止のため拒否する。
3. **`links.targets`**: プロジェクトルート配下の相対パスのみ許可する。空文字、絶対パス、`..` を含むパス、`AGENTS.md` 自身は拒否する。`CORE.md` と reifu の設定ファイルは `link` / `init` / `preset apply` / `subagent init` が予約パスとして拒否する。`reifu new` / `reifu init` は、生成する入口のファイル（`CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`）を含む `links.targets` を、ファイルを書く前にエラーにする（旧内蔵プリセットを書き出したカスタムプリセット向けに、対処を書いたメッセージを出す）。
4. **`agents.targets`**: `claude` / `codex` / `gemini` 以外はエラー。`agents.gemini_context_file` はプロジェクトルート配下の相対パスのみ許可する（絶対パス、`..` を含むパスは拒否）。
5. **`links.mode`**: `auto` / `hard` / `symlink` / `copy` 以外はエラー（空時は `auto`）。
6. **`sandbox.mode` / `sandbox.approval_policy`**:
   * `sandbox.mode` は `workspace-write` / `read-only` / `danger-full-access` 以外はエラー（空時は `workspace-write`）。
   * `sandbox.approval_policy` は `never` / `on-request` / `untrusted` 以外はエラー（空時は `never`）。
   * Codex の実効設定が `danger-full-access` と `never` の組み合わせになる場合、`reifu sync` は Docker 内での Codex の実行を推奨する警告を出して同期を続ける。
7. **インジェクション防止（改行・制御文字禁止）**: `allow_commands`、`deny_commands`、`deny_paths`、`hooks.verify_command*`、`project.name` に改行文字（`\r`, `\n`）や NUL バイト（`\x00`）が含まれる場合はエラーとする。
8. **`runner`**:
   * `runner.agent` / `runner.implementer`（エイリアス） / `runner.reviewer`: 省略または空文字許容。指定時は `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$` に一致すること。`runner.agent` と `runner.implementer` の同時指定はエラー。
   * `runner.review_retries`: 省略時は既定 `3`。指定時は `0` 以上 `9` 以下の整数。
   * `runner.notify`: 省略、空文字、`off`、`end`、`phase` のいずれか。
   * `runner.agents`: キーは上記パターンに一致し、値は空でない `[]string`（`argv[0]` の空白のみ不可）。全要素に制御文字（`\r`, `\n`, `\x00` 等）を含まないこと。また `argv[0]`（実行ファイル名）にプロンプトプレースホルダ `{prompt}` を含めることは禁止し、`argv[1:]` でのみ許容する。
9. **`workflow` のレビューモードの見直し**（仕様 037）:
   * `workflow.review_downgrade_max_lines`: 省略時は既定 `200`。指定時は `0` 以上 `100000` 以下の整数。
   * `workflow.review_protected_paths`: 各要素は空白だけでない・制御文字なし・`\` を含まない・絶対パスでない・`..` の区間を含まない・末尾の `/**` 以外に `**` を含まない・（末尾の `/**` を除いて）`path.Match` の構文が正しいこと。
10. **`workflow.cache_dirs`**（仕様 042）: 各要素は固定の表にある名前（大文字小文字を区別して完全一致。今は `GOCACHE`・`GOMODCACHE`・`GOTMPDIR`）で、重複不可。表にない名前・重複はエラーで、`workflow.cache_dirs[i]` の形で位置を、表にない名前では使える名前も示す。文字列でない要素（オブジェクトなど）は `CacheDirs []string` への読み込み（`jsonc.Unmarshal`）の JSON の型エラーで止まり、`Validate` には届かない（文言は問わない。コマンドは起動されない）。
11. **`workflow.test_sizes`・`workflow.gate_test_sizes`**（仕様 043）: キーは `small`・`medium`・`large` のみ（ほかは `workflow.test_sizes.<key>: unknown test size`）。値は空でない配列で、各コマンドは先頭が空白だけでなく制御文字を含まない（位置は `workflow.test_sizes.<key>[i]`・`[i][j]`）。`test_sizes` が空でなければ `small` が必須（`gate_test_sizes` には求めない）。型の違う値は `jsonc.Unmarshal` の型エラーで止まり、`Validate` には届かない（文言は問わない）。
