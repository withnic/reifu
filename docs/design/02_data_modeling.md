# **02\_data\_modeling — 霊符（reifu）**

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
    // "go-cli" | "ts-web" | "ts-electron" | "rust-cli" | "kotlin-android" | "minimal" | カスタムプリセット名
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
    // "never" | "on-request" | "untrusted"（省略時は "never"。danger-full-access との併用不可）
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

言語のキャッシュの名前の一覧（内蔵プリセットでは go-cli だけが持つ。省略・空なら何もしない）。名前ごとの場所を調べるコマンドは reifu のコードの固定の表（`internal/model/cache_dirs.go`。本仕様では `GOCACHE`・`GOMODCACHE`・`GOTMPDIR` → `go env <名前>`、環境に `GOTOOLCHAIN=local`）に持ち、設定では名前を選ぶだけにする（コマンドは reifu が sandbox の外で起動し、`workspace-write` のエージェントは `.reifu.jsonc` を書き換えられるので、任意のコマンドを書けると承認のない sandbox の出口になるため。ADR-017・ADR-034）。`preset apply` は `workflow` ごと置き換えるので、プリセットの切り替えで一覧も切り替わる（手で足した一覧は消える。戻し方は仕様 042 §2.6）。組み込みの `codex` を使う実行（dry-run を除く）の開始時に、仕様 041 の Codex の調査と同じ時に 1 回だけ、各名前のコマンドをシェル非経由・ホームを作業ディレクトリ・`agentEnvironment` に表の環境変数を足した環境・空の標準入力・10 秒の打ち切り・標準出力 64 KiB までで起動し、最初の行をパスとする（空なら飛ばす）。実行ファイルが PATH の相対の項目（`exec.ErrDot`）やプロジェクトルートの中で見つかったら起動しない。パスは `fsx.ValidateExternalWritableDir` で、存在するディレクトリ・リンクを解決した絶対パス・ボリュームのルートでない・ホームと同じでなくホームを含まない・機密の場所（`sysenv.AgentSensitiveDirs` が `[]sysenv.SensitiveDir{Path, Label}` で返す: Codex のホーム（`CODEX_HOME` または `~/.codex`）・`~/.claude`・`~/.gemini`・`~/.ssh`・`~/.config`・`os.UserConfigDir()`・macOS の `~/Library/LaunchAgents`・Windows の `~/Documents/PowerShell`・`~/Documents/WindowsPowerShell`・PATH の絶対パスの各項目。重なったときの理由は `overlaps a sensitive directory (<Label>)`）と同じ・祖先・中のどれでも重ならない・プロジェクトルートと重ならない・今の利用者が sandbox の外ですでに書ける（`os.CreateTemp` で一時ファイルを作ってすぐ消す。Windows の elevated sandbox は渡したディレクトリに ACL を残すので、利用者自身が持たない権限を与えないため）、を確かめる（Windows・macOS は大文字小文字を区別せずに比べる）。失敗した名前は使わず `warning: codex sandbox cannot use cache <name>: <理由>` を出す（パスは出さない。ランは止めない）。使えるパスは §4.4 の Codex の引数にだけ使い、`reifu sync` の書き出し・ラン記録・ログには入れない。読み取り専用の担当への権限プロファイルは Windows でだけ当て（OS の判定は `internal/sysenv`）、ほかの OS では `-s read-only` のままにして、読み取り専用の Codex を実際に起動するときにその実行で 1 回だけ `warning: codex read-only sandbox does not use cache dirs on this OS (unverified): <names>` を出し、書けるキャッシュも読み取り専用の担当にとっては使えないものとして扱う。使えない名前（「指定なし」の空の出力を除く）があり、`run` のレビュー担当が組み込みの `codex` なら、フェーズのレビューと最終レビューのプロンプトの末尾に「reifu からの注意（Codex の sandbox）」の節（実行できなかった確認は未確認として、コマンドと理由を書く）を足す。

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
   * **危険構成ガード**: `sandbox.mode == "danger-full-access"` かつ `sandbox.approval_policy == "never"` の同時指定は、完全無確認・無サンドボックス暴走を防ぐためバリデーションエラーとする。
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

# **3\. `.reifu.state.json`（状態スナップショット）スキーマ**

ドリフト検知（外部変更の検出）、3-way diff マージ（前回追加分の安全な削除・更新）、および逆取り込み（`--import`）のために保持する内部状態ファイル。

```json
{
  "version": 1,
  "last_synced_at": "2026-11-26T14:00:00Z",
  "master_sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
  "managed_commands": [
    "go build *",
    "go test *",
    "go vet *",
    "gofmt *"
  ],
  "targets": {
    "claude": {
      "path": ".claude/settings.json",
      "exists": true,
      "file_sha256": "8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
      "applied_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ],
      "applied_deny_commands": [],
      "applied_deny_paths": [
        ".env",
        ".env.*"
      ],
      "applied_verify_command": "gofmt -s -w . && go vet ./... 1>&2 && go test ./... 1>&2 || exit 2",
      "observed_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ]
    },
    "codex": {
      "path": ".codex/config.toml",
      "exists": true,
      "file_sha256": "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
      "applied_allow_commands": [],
      "applied_deny_commands": [],
      "applied_deny_paths": [],
      "applied_verify_command": ""
    },
    "gemini": {
      "path": ".gemini/settings.json",
      "exists": true,
      "file_sha256": "4b227777d4dd1fc61c6f884f48641d02b4d121d3fd328cb08b5531fcacdabf8a",
      "applied_allow_commands": [
        "go build *",
        "go test *",
        "go vet *",
        "gofmt *"
      ],
      "applied_deny_commands": [],
      "applied_deny_paths": [],
      "applied_verify_command": "gofmt -s -w . && go vet ./... 1>&2 && go test ./... 1>&2 || exit 2"
    }
  }
}
```

# **4\. 各エージェント形式へのコンパイル・マージ仕様**

## **4.1 Claude Code（`.claude/settings.json`）への変換と非破壊マージ**

* **許可コマンド変換ルール**: `permissions.allow_commands` の各要素 `<cmd>` を `"Bash(<cmd>)"` に変換し、`permissions.allow` 配列へ 3-way diff マージする（重複排除）。
* **拒否コマンド変換ルール**: `permissions.deny_commands` の各要素 `<cmd>` を `"Bash(<cmd>)"` に変換し、`permissions.deny` 配列へ 3-way diff マージする。
* **パス拒否変換ルール**: `permissions.deny_paths` の各要素 `<p>` を `"Read(<p>)"`、`"Edit(<p>)"` の 2 エントリに変換し、`permissions.deny` 配列へ 3-way diff マージする（Claude Code では `Edit(...)` が `Edit` / `Write` 等のファイル変更系ツール全般をカバーし、`Write(<path>)` ルールはマッチしないため出力しない。また既存の `permissions.deny` にパス付き `Write(<path>)` が含まれている場合は、`Edit(<path>)` へ自動正規化し、同一の `Edit(<path>)` が既にあれば重複排除する）。
* **フック変換ルール（`hooks.Stop`）**:
  * OS 別解決済み `verify_command`（`--no-hooks` 指定時は空扱い）を以下の構造で設定する:
    ```json
    {
      "hooks": [
        {
          "type": "command",
          "command": "<resolved_verify_command>"
        }
      ]
    }
    ```
  * 既存の `hooks.Stop` 配列に `state.applied_verify_command` と一致するコマンドを持つ霊符管理エントリが存在する場合:
    * 新 `verify_command` が空でない場合はそのコマンドをインプレース更新する。
    * 新 `verify_command` が空の場合はその霊符管理エントリのみ削除する（ユーザー手動追加フックは保持する）。
  * 既存の霊符管理エントリが存在せず、新 `verify_command` が空でない場合は `hooks.Stop` の先頭に追加する。
* **非破壊 3-way diff マージ**: 既存の `.claude/settings.json` を `map[string]any` として読み込み、霊符管理外キーはすべて保持する。`permissions.allow` / `permissions.deny` からは、前回の `state.applied_allow_commands` / `applied_deny_commands` / `applied_deny_paths` に含まれていたが今回の `.reifu.jsonc` から削除されたルールのみをピンポイントで除去する。

## **4.2 Gemini CLI（`.gemini/settings.json`）への変換と非破壊マージ**

※ Antigravity CLI（`agy`）は `.gemini/settings.json` を読み込まないため、`reifu run` 実行時に `.reifu.jsonc` の `permissions` をセッション限定設定（`--settings`）として適用する（4.4 節参照）。

* **コンテキストバインド**: `context.fileName` に `agents.gemini_context_file`（省略時は `"AGENTS.md"`）を設定する。CORE.md 構成では `"GEMINI.md"`（`reifu new` / `reifu init` が書く。プリセットで空なら補う）。省略時の既定は古い構成の互換のために `"AGENTS.md"` のまま変えない。
* **コマンド変換ルール**:
  * `permissions.allow_commands` の各要素 `<cmd>` を `"run_shell_command(<cmd>)"` に変換し、`tools.allowed` 配列へ 3-way diff マージする。
  * `permissions.deny_commands` の各要素 `<cmd>` を `"run_shell_command(<cmd>)"` に変換し、`tools.exclude` 配列へ 3-way diff マージする。
* **`deny_paths` / `sandbox` の扱い**: MVP では Gemini CLI の `settings.json` へ `deny_paths` および `sandbox` は変換しない（既存のユーザー定義キーを破壊せず保持する）。
* **フック変換ルール（`hooks.AfterAgent`）**:
  * Claude Code の `hooks.Stop` と同一の構造・同一の `state.applied_verify_command` ベース非破壊更新／削除ルールで `hooks.AfterAgent` に反映する。

## **4.3 Codex CLI（`.codex/config.toml`）への変換とコメント保持マージ**

* **スカラー設定マッピング**:
  * `approval_policy = "<sandbox.approval_policy>"`（デフォルト `"never"`）
  * `sandbox_mode = "<sandbox.mode>"`
  * `[sandbox_workspace_write]` セクション配下に `network_access = <sandbox.network_access>`（`true` または `false`）
* **TOML パーサー/ライター仕様（ゼロ依存・インジェクション耐性）**:
  * 既存の `.codex/config.toml` を行単位で解析し、管理対象キー（ルート直下の `approval_policy`, `sandbox_mode`、および `[sandbox_workspace_write]` 配下の `network_access`）のみ値を置換・追記し、既存のコメントや他セクション（`[mcp_servers.*]` 等）は完全に保持する。
  * 書き出す値は 2.4 の列挙値バリデーションを通過した値のみを許可し、文字列は必ず二重引用符でクオートして TOML セクション／キー注入を防ぐ。
* **Execpolicy 禁止コマンドルール（`.codex/rules/reifu.rules`）**:
  * `permissions.deny_commands` が非空の場合、Codex CLI が自動読み込みする `.codex/rules/reifu.rules` に `prefix_rule(pattern = [...], decision = "forbidden", justification = "Blocked by reifu deny_commands")` をコンパイル出力する（`deny_commands` が空になった場合は `reifu.rules` を安全削除し、ユーザー独自の `.codex/rules/*.rules` は保持する）。
  * Windows の大文字小文字非区別コマンド（`Remove-Item` / `rd` / `rmdir` / `del` / `erase`）は選択肢リスト（例: `[["rd", "RD"], ["/s", "/S"]]`）へ展開し、`git branch -D` 等は大文字小文字を維持する。
  * `.reifu.state.json` の `targets.codex` に `rules_path` / `rules_file_sha256` を記録し、外部変更をドリフト検知する。

## **4.4 `reifu run` エージェント起動定義・`{prompt}` 引数展開・`agy` セッション設定（`--settings`）**

### 既定エージェントコマンド一覧

| エージェント名 | 既定 `argv` | プロンプト引き渡し | 備考 |
| :---- | :---- | :---- | :---- |
| `claude` | `claude -p --output-format stream-json --verbose [--permission-mode acceptEdits] --tools <列挙> [--strict-mcp-config] [--mcp-config .mcp.json] --allowedTools <承認する列挙> Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**) [Bash(...) ...]`（`acceptEdits` は書き込み可能なときだけ） | `stdin` | `.claude/settings.json` を参照。`stream-json` の文・ツールの結果・`permission_denied`・`result` を読み、確認が要った拒否は下記のゲート条件で扱う（deny のルールに当たったもの（`has been denied`）は記録だけ）。差し替えたコマンドでも `--output-format stream-json` があれば読む |
| `codex` | `codex exec -s <sandbox.mode> -c sandbox_workspace_write.network_access=<true/false> -c approval_policy="<sandbox.approval_policy>" [--disable <feature>]... [-c mcp_servers.<name>.enabled=false]... [<キャッシュの引数>] -`（dry-run では調査せず、追加引数を省く） | `stdin` | 値は `.reifu.jsonc` の `sandbox` から取得。カスタム定義は指定引数をそのまま使用。キャッシュの引数（仕様 042。`workflow.cache_dirs` で使えるパスがあるときだけ）: `-s workspace-write` なら `-c sandbox_workspace_write.writable_roots=["<dir>",...]`。`-s read-only`（読み取り専用のレビュー・最終レビュー・`sandbox.mode=read-only`）なら、Windows でだけ `-s read-only` を `-c sandbox_mode="read-only"` に置き換え、`-c default_permissions="reifu_read_only"` と `-c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","<dir>"="write",...}` を足す（`-s` は権限プロファイルより優先されるため外す。ほかの OS では確かめていないので足さない）。`danger-full-access` では足さない。パスは TOML の基本文字列（`\`・`"` をエスケープ） |
| `gemini` | `["gemini", "-p", ""]` | `stdin` | `.gemini/settings.json` を参照 |
| `agy`（別名: `antigravity`） | `["agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"]` | 引数（`{prompt}` 展開、`stdin` なし） | `.reifu.jsonc` の `permissions` が非空の場合、ラン開始時に `--settings .reifu/runs/<run-id>/agy-settings.json` を自動付与。`stream-json` のツール呼び出しと `result` を解析し、失敗判定とコマンド履歴記録を行う |

Claude・agy の確認待ちによる権限エラーだけなら、そのフェーズの承認済みのゲート（`workflow.gate_steps` と、そのフェーズの大きさに対応する `workflow.gate_test_sizes`）が空でなく、実装・修正が `REIFU_IMPLEMENT: complete` または `--fix` のレビューが `REIFU_REVIEW: pass` を報告した場合に警告してゲートへ進む。ゲートが空、未完了、判定行なしの場合は失敗する。agy の `status != "SUCCESS"` は拒否に優先して失敗する。spec review で決まった読み取りコマンドを代行する救済は Claude だけに適用する。

拒否の案内は、コマンド（Claude の `Bash`・agy のシェルのコマンド）には `permissions.allow_commands` を、ツールには `allow_commands` を案内しない。Claude のツールは、内蔵の起動では `runner.tools.claude.implement`（レビューのステップでは `review`）に足す案内、`runner.agents.claude` のカスタム定義で起動したときは `runner.tools` ではなく指定した起動引数と Claude Code の権限設定を確認する案内にする。範囲つきのツール（`Read`・`Edit`・`Write`・`NotebookEdit`）の拒否は範囲の外の操作なので一覧への追加を案内せず、MCP のツール（`mcp__`）は Claude Code の設定での承認を案内する。agy のツールには案内を付けない。

### `{prompt}` プレースホルダと長文プロンプト退避

* `argv[1:]` のいずれかの要素に `{prompt}` が含まれる場合、UTF-8 BOM を除去し改行を LF へ正規化したプロンプト本文をシェル非経由（`exec.CommandContext`）で該当要素へ展開し、`cmd.Stdin` には渡さない（`nil`）。
* Windows 互換エスケープ後のコマンドライン長が **24,000 UTF-16 コード単位**を超える場合、本文を `.reifu/runs/<run-id>/<phase>_<step>_prompt.md` へ UTF-8 / LF でアトミック書き出しし、`Read the full instructions from <path> and follow them completely.` を `{prompt}` へ展開する。退避後なお 32,767 UTF-16 コード単位を超える場合はエラー終了する。

### Antigravity CLI（`agy`）用セッション設定コンパイル（`internal/compiler.CompileAgySettings`）

`reifu run` で内蔵 `agy`（`IsCustom == false`）を使用する場合、`.reifu.jsonc` の `permissions` から `.reifu/runs/<run-id>/agy-settings.json` を生成して `--settings` へ渡す（`allow`・`deny` がともに空なら省略）。グローバル設定（`~/.gemini/antigravity-cli/settings.json`）は一切変更しない。

* **`permissions.allow_commands` → `permissions.allow`** / **`permissions.deny_commands` → `permissions.deny`**:
  * `*` 単独 → `"command(*)"`
  * ワイルドカード（`*` / `?`）なし（例: `go version`）→ `"command(<cmd>)"`。`deny_commands` に限っては Windows の完全一致仕様でサブコマンド／引数付き実行がすり抜けないよう `"command(regex:<quoted> .*)"` も併記する。
  * 末尾 `" *"`（例: `go test *`、`git push *`、`rm -rf *`）→ `"command(<prefix>)"`（プレフィックスにワイルドカードがある場合は `regex:` 形式）と `"command(regex:<glob→regex>)"` の両方を出力し、POSIX 語プレフィックス一致と Windows 行全体 `regex:` 一致の双方で動作させる。
  * その他の `*` / `?` を含むパターン（例: `git reset --hard*`、`reifu status*`）→ `"command(regex:<glob→regex>)"`（`regexp.QuoteMeta` 後に `\*` → `.*`、`\?` → `.`）。
* **`permissions.deny_paths` → `permissions.deny`**:
  * `agy` の `read_file(<path>)` はパスプレフィックス一致（かつ `read_file` 拒否が `write_file` 拒否を暗黙に含む）であるため、`*` / `?` を含まないリテラルパス（例: `.env`）を正規化して `"read_file(<path>)"` として出力する（glob パターンはスキップ）。
* 優先順位は `agy` のパーミッションエンジンに従い **`Deny > Ask > Allow`** が保証される。

### フェーズ別コマンド履歴（`.reifu/runs/<run-id>/<phase>_commands.json`）スキーマ

Claude（`stream-json`）と agy（`stream-json` または `json`）の実行時に取得できたコマンド実行・拒否履歴をフェーズ単位で UTF-8 / LF の JSON として保存する。`PhaseRunRecord`（`.reifu.run.json` / `run.json`）には任意フィールド `commands_log`（相対パス）と `denied_commands`（ヘッドレス自動拒否されたコマンドまたはツール名の配列）を記録する。`--resume` で同一ステップを再実行した場合は当該ステップのエントリを最新結果で置き換える。

```json
{
  "version": 1,
  "phase": "01_setup",
  "commands": [
    {
      "step": "implement",
      "agent": "agy",
      "tool": "run_command",
      "command": "go test ./...",
      "status": "allowed"
    },
    {
      "step": "implement",
      "agent": "agy",
      "tool": "run_command",
      "command": "cargo test --all",
      "status": "denied",
      "denied_by": "headless_auto_deny",
      "error": "permission check failed for unsandboxed \"cargo test --all\": user denied permission to run command:"
    }
  ]
}
```

| フィールド | 型 | 説明 |
| :---- | :---- | :---- |
| `version` | int | 固定値 `1` |
| `phase` | string | 対象フェーズ名（拡張子なし） |
| `commands[].step` | string | `"implement"` または `"review"` |
| `commands[].agent` | string | エージェント名（例: `"agy"`） |
| `commands[].tool` | string | ツール名（例: `"run_command"`, `"Bash"`） |
| `commands[].command` | string (任意) | 実行しようとしたコマンド文字列（取得できた場合） |
| `commands[].status` | string | `"allowed"` / `"denied"` / `"error"` |
| `commands[].denied_by` | string (任意) | `"headless_auto_deny"`（許可不足による自動拒否）または `"deny_rule"`（`deny_commands` 等の明示拒否ルール一致） |
| `commands[].error` | string (任意) | 拒否・エラー時の先頭行メッセージ |
| `commands[].is_custom` | bool (任意) | Claude を `runner.agents.claude` のカスタム定義で起動したとき `true`。拒否されたツールの案内（`runner.tools.claude.*` か起動引数の確認か）の選択に使い、`reifu logs` で過去の拒否を表示するときも同じ案内にする |

`reifu logs` と `summary.md` の拒否一覧は、`denied_commands` が空でないフェーズだけ詳細ログを読む（`denied_commands` は詳細ログから作るため、空なら表示するものがない）。拒否があるフェーズで詳細ログの参照先が欠落・破損・読み取り失敗、または拒否項目が詳細ログにない場合は診断してエラーにする。参照がなくファイルもない旧履歴だけ `denied_commands` のラベルで表示する。

### フェーズ完了台帳（`prompts/phases/completed.json`）スキーマ

`prompts/phases/completed.json` は完了したフェーズを Git リポジトリに保存するための軽量台帳である。ランの実行ログ（`.reifu.run.json`・`.reifu/runs/`）は Git 管理外のため、`git clone` 後や別 PC で開いた環境でも完了済みフェーズを判定できるようにする。フェーズ探索は `prompts/phases/*.md` のみを対象とするため、本ファイルはフェーズとしては扱われない。

* **フォーマット**: UTF-8（BOM なし）・LF・2 スペースインデント・末尾改行。`phases` のキーはフェーズ名（拡張子なし）の昇順で書き出す。コミット SHA やログパスは含めない。

```json
{
  "version": 1,
  "phases": {
    "01_runner_core": {
      "status": "completed",
      "at": "2026-11-29T10:00:00Z",
      "source": "manual"
    },
    "09_completed_phases_from_history": {
      "status": "completed",
      "at": "2026-11-28T19:12:00Z",
      "source": "run",
      "run_id": "20261128T184927Z-b0d10cdc2607e79a"
    }
  }
}
```

| フィールド | 型 | 説明 |
| :---- | :---- | :---- |
| `version` | int | 固定値 `1` |
| `phases.<name>.status` | string | `"completed"` または `"pending"`（`unmark` で未完了に戻した状態） |
| `phases.<name>.at` | string | 書いた時刻（UTC・RFC 3339・秒精度） |
| `phases.<name>.source` | string | `"run"`（ラン完了時）/ `"manual"`（`reifu phase mark`・`unmark`）/ `"history"`（初回作成時のラン履歴取り込み） |
| `phases.<name>.run_id` | string (任意) | `source` が `"run"` または `"history"` のときに記録する有効な `run_id`。`"manual"` では省略（指定不可） |

* **読み込み時の検証**: `version != 1`、不正 JSON、`phases` がオブジェクトでない、`status` / `at` / `source` / `run_id` が不正、不正なフェーズ名、または大文字小文字を区別しない名前の重複がある場合は破損とみなす。`reifu status` は破損した台帳をスキップしてラン履歴のみで判定し、`reifu run` と `reifu phase` は破損状態のまま上書きしないよう終了コード `1` でエラー終了する。
* **初回作成時の履歴取り込み**: 台帳ファイルが未存在の状態で初めて書き込むとき（`reifu run` のフェーズ完了または `reifu phase mark` / `unmark`）は、まずラン履歴（`.reifu.run.json` と `.reifu/runs/<run_id>/run.json`）から完了済みフェーズを `status: "completed"`・`source: "history"`・`at: <そのランの started_at>`・`run_id` 付きで取り込み、今回の変更と同じコミットに含める。
* **ラン時の自動更新**: フェーズ完了時に `status: "completed"`・`source: "run"`・`run_id` をアトミック書き込みし、そのフェーズの最後のコミット（レビュー修正コミット、`--no-review` 時は実装コミット）に含める（`prompts/phases/completed.json` は `runtimePaths` に含めない）。`--no-commit` では書き込みのみ、`--dry-run` では書かない。`--skip-completed` で除外したフェーズや `--resume` で既に完了しているフェーズは書き直さない。

# **5\. 状態遷移とドリフト検知・逆取り込み（`--import`）アルゴリズム**

## **5.1 初期状態（`.reifu.state.json` 未存在時 / `git clone` 直後）の扱い**

* `.reifu.state.json` は `.gitignore` 対象のため、`git clone` 直後は未存在となる。
* `.reifu.state.json` が未存在の場合:
  * `reifu status`（通常実行）は `STATE_MISSING` と再同期推奨の案内を表示し、終了コード `0` を返す。
  * `reifu status --quiet` は未同期状態として終了コード `2` を返す。
* `reifu sync` 実行時に `.reifu.state.json` が未存在の場合、`.reifu.jsonc` の内容を基準として各ターゲット設定へ非破壊マージ（初回ベースライン同期）を実行し、最新の SHA-256 ハッシュと適用済みルールを記録した `.reifu.state.json` を新規生成する。
* **フック適用警告（セキュリティ対策）**: 初回ベースライン同期時、または前回 `state` と比較して `verify_command`・`verify_steps`・`test_sizes` が新規設定・変更される同期時には、設定されるフックコマンド文字列（`reifu hook verify` のときはステップと `test_sizes` の詳細）を警告する。通常は `stderr`、`--json` 時は `warnings` に出力する。`--no-hooks` 指定時はフックの反映を抑止する。

## **5.2 状態判定マトリクス（ファイル単位）**

`reifu sync` および `reifu status` は各ターゲットファイルについて以下の 4 状態（および未存在スキップ時は `SKIPPED`、state 未存在時は `STATE_MISSING`）を判定する。

| 状態コード | 条件 | `reifu sync`（デフォルト）の挙動 | `reifu sync --import` の挙動 |
| :---- | :---- | :---- | :---- |
| `IN_SYNC` | `current_file_sha256 == state.file_sha256` かつ `current_master_sha256 == state.master_sha256` | 何もしない（スキップ） | 何もしない（スキップ） |
| `MASTER_UPDATED` | `current_file_sha256 == state.file_sha256` かつ `current_master_sha256 != state.master_sha256` | マスターの変更をターゲットへコンパイル反映 | マスターの変更をターゲットへ反映 |
| `DRIFTED` | `current_file_sha256 != state.file_sha256` かつ `current_master_sha256 == state.master_sha256` | **エラー終了（Exit Code 2）**。外部変更がある旨と `--import` / `--force` の案内を出力 | ターゲットの `permissions.allow`（Claude）または `tools.allowed`（Gemini）から新規追加コマンドを抽出し、安全検証後に `.reifu.jsonc` の `allow_commands` へ逆追記した上で全ターゲットへ再同期 |
| `CONFLICT` | `current_file_sha256 != state.file_sha256` かつ `current_master_sha256 != state.master_sha256` | **エラー終了（Exit Code 2）**。双方変更競合を警告 | 全ドリフト対象から新規追加コマンドを収集・重複排除して `.reifu.jsonc` へマージ後、マスターを正として全ターゲットへ再同期（`deny_commands` との衝突や危険コマンド検出時は取り込み拒否・警告出力し Exit Code `2`） |

* **外部削除コマンドの扱い**: `--import` は外部追加されたコマンドの逆取り込みのみを行う。コマンドを削除したい場合は正本である `.reifu.jsonc` を直接編集して `reifu sync` する。

## **5.3 逆取り込み（`--import`）のパース規則・安全ガード・コメント保持編集**

* **抽出ルール**:
  * Claude Code の `.claude/settings.json` 内の `permissions.allow` から `"Bash(<pattern>)"` 形式の文字列を抽出し、`<pattern>` を取り出す。
  * Gemini CLI の `.gemini/settings.json` 内の `tools.allowed` から `"run_shell_command(<pattern>)"` 形式の文字列を抽出し、`<pattern>` を取り出す。
  * 複数ターゲットから抽出された `<pattern>` は順序を保って重複排除し、`.reifu.jsonc` の `permissions.allow_commands` に未登録のもののみ候補とする。
* **危険コマンド・矛盾ガード（セキュリティ要件）**:
  * 候補 `<pattern>` が `.reifu.jsonc` の `permissions.deny_commands` と一致する場合、または以下に該当する過度に広範・危険なパターンの場合は、`--force` が明示されない限り自動取り込みを拒否し `stderr` に警告を出力する（終了コード `2`）:
    * ワイルドカード単独（`*`）または空文字
    * 任意シェル起動（`sh *`, `bash *`, `zsh *`, `pwsh *`, `powershell *`, `cmd *` および引数なし一致）
    * 高リスク操作（`rm -rf *`, `git push *`, `git reset --hard*`, `curl *`, `wget *`）
    * 改行・制御文字を含むパターン
* **コメント保持テキスト挿入仕様（`internal/jsonc` が提供）**:
  * 構造体全体を再シリアライズしてコメントを消失させるのではなく、字句解析により `"allow_commands"` 配列の閉じ括弧 `]` の直前位置を特定してテキスト挿入し、既存の `//` および `/* */` コメントを完全に保持する。
  * 挿入する文字列は必ず `json.Marshal(cmd)` でエスケープする。
  * 以下のコーナーケースを正しく処理すること:
    1. **空配列 `[]`**: 先頭カンマを付けずに挿入する。
    2. **末尾トレイリングカンマあり**: 二重カンマ（`,,`）にしない。
    3. **末尾要素の同一行に `//` コメントあり**: コメントの後ろではなく末尾要素の直後にカンマを置くか、構文破壊しない位置へ挿入する。
    4. **1行配列 `["a", "b"]` と複数行配列の両対応**: 既存インデントに合わせて挿入する。
  * 挿入後のテキストは書き込み前に `jsonc.Unmarshal` で構文自己検証し、万一検証に失敗した場合は書き込まずエラーを返す。`"allow_commands"` キー自体が存在しない場合のみフォールバックとして整形 JSON 再出力を行う。

# **6\. CLI サブコマンド・フラグ・JSON 出力仕様**

## **6.1 サブコマンド別フラグ一覧**

| サブコマンド | フラグ | 概要 |
| :---- | :---- | :---- |
| `reifu new <dir>` | `--name <str>` / `--preset <name>` / `--spec <file>` / `--strict` / `--no-docs` / `--no-settings` / `--no-hooks` / `--link-mode <mode>` / `--agents <csv>` / `--dry-run` | 新規ディレクトリ `<dir>`（必須・既存時はエラー）を作成して雛形生成・リンク作成・初期コンパイル・state 保存。既定は `allow_commands: ["*"]`＋強化 `deny_commands`、`--strict` 指定時はプリセットの `strict_allow_commands` を使用。`--spec` 指定時は既存仕様書を `docs/specs/000_source_spec.md` へ取り込み `prompts/phase0.md` を仕様書ベースモードで生成。 |
| `reifu init [dir]` | `--name <str>` / `--preset <name>` / `--spec <file>` / `--strict` / `--no-docs` / `--no-settings` / `--no-hooks` / `--link-mode <mode>` / `--agents <csv>` / `--force` / `--dry-run` | 既存ディレクトリへの雛形生成・リンク作成・初期コンパイル・state 保存。`--strict` 指定時はプリセットの `strict_allow_commands` を使用。`--agents` 指定時は `.reifu.jsonc` の `agents.targets` にも指定値のみ設定する。ホームディレクトリ直下は無条件拒否。 |
| `reifu link [dir]` | `--mode <mode>` / `--check` / `--force` | スキルのリンクと `links.targets`（古い構成の `AGENTS.md` からのリンク）の検証（`--check` 不一致時は Exit `3`）および再構築。CORE.md 構成（`links.targets: []`）ではスキルのリンクだけを扱う。 |
| `reifu sandbox network [on\|off] [dir]` | `--json` | 正本のネットワーク設定を照会・変更する。変更時はコメントと他のキーを保持し、アトミック書き込み後に通常の同期を行う。 |
| `reifu gate [approve] [dir]` | `--json` | ゲート（`workflow.gate_steps`・`workflow.gate_test_sizes`）と承認の状態を出す。`approve` で今の設定を承認する（仕様 017・043）。 |
| `reifu codex trust [dir]` | `--json`, `--dry-run` | 利用者の Codex 設定に信頼を登録する。既存設定はバックアップし、明示的な `untrusted` は保持する。 |
| `reifu trust [dir]` | `--agent`, `--json`, `--dry-run` | Claude Code・Codex・Gemini CLI・Antigravity の利用者設定に信頼を登録する（仕様 018）。既存設定はバックアップし、明示的な拒否は保持する。 |
| `reifu sync [dir]` | `--import` / `--force` / `--create` / `--no-hooks` / `--dry-run` | `.reifu.jsonc` から各エージェント設定への非破壊同期・逆取り込み。 |
| `reifu status [dir]` | `--quiet` / `--json` | 環境判定・リンク状態・設定同期状態の診断出力。`--json` 時は `stdout` に単一 JSON のみ出力。 |
| `reifu preset list` | （なし） | 内蔵およびユーザー設定ディレクトリ（`os.UserConfigDir()/reifu/presets/`）のプリセット一覧を表示（オーバーライド元も明示）。 |
| `reifu preset export <name>` | `--out <dir>` / `--force` | 指定プリセット `<name>` を出力先ディレクトリ（省略時は `os.UserConfigDir()/reifu/presets/`）へ `<name>.jsonc` として書き出す。既存ファイルがある場合は `--force` なしならエラー。 |
| `reifu preset apply <name> [dir]` | `--dry-run`, `--json` | プリセットで決まる設定（`project.preset`・`allow_commands`・`strict_allow_commands`・`hooks`・`workflow`）を新しいプリセットにし、`deny_commands` を合わせる（既存項目は残しつつ不足分を追加）。`deny_paths`・`sandbox`・ほかのキーは残す。元の設定を `.reifu.jsonc.bak` に保存し、`CORE.md` の Development commands の節（`CORE.md` に節がなく `AGENTS.md` にあれば `AGENTS.md`。そのときだけリンクも張り直す。新しい節は新プリセットで描いた `CORE.md` から取り出し、取り出せなければ書き換えない）・`.gitignore`・生成時のままの `prompts/add_feature.md`・`prompts/spec_review.md`・`prompts/README.md`（および `subagent init` 済みの `.agents/agents/neon-specialist.md` と、前のプリセットの描画と同じままの委譲ルール。委譲ルールは `CORE.md`、なければ `AGENTS.md` のものを描き直す）とプリセット固有の `docs/agents/<agent>.md`（ないときだけ。共通の `docs/agents/agy.md` は作らない）を更新して sync する。入口のファイルは書き換えない。 |
| `reifu subagent init [dir]` | `--model <name>` / `--effort <low\|medium\|high>` / `--force` / `--dry-run` / `--json` | オプトインで Antigravity 用サブエージェント `.agents/agents/neon-specialist.md`（既定 `model: pro`・`effort: medium`、プリセット別言語出し分け）を配置し、`CORE.md`（ないときは `AGENTS.md`。そのときだけハードリンク・コピーも同期）へ委譲ルールを追記。 |
| `reifu scan [dir]` | `--range <rev>..<rev>` または `--unpushed` / `--strict` / `--json` | 作業ツリーまたはコミットごとの追加行と追加ファイル名を検査し、伏せた値を返す。 |
| `reifu hook verify [dir]` | `--force` / `--size <small\|medium\|large\|full>` | `.reifu.jsonc` の `workflow.verify_steps` と、続けて `workflow.test_sizes` から解決した大きさのコマンド（`--size` → `REIFU_TEST_SIZE` → `full` の順で決める。`test_sizes` が空なら大きさを無視。`--size large` で `large` がなければ Exit `1`。ただし設定の読み込みエラーがあれば解決せず読み込みエラーを優先。空の `REIFU_TEST_SIZE` は警告なしで `full`。仕様 043）をシェル非経由で順次実行するクロスプラットフォーム検証フック。`stop_hook_active: true`、`BLOCKED_REPORT.md` 存在、`workflow.require_files` 未存在時は機密スキャンと検証ステップの前に Exit `0`。続いて作業ツリーの指紋（HEAD・`git status`・インデックスと作業ツリーの差分・未追跡ファイル・`.reifu.jsonc`・reifu の版と実行ファイル・機密スキャンの利用者情報・解決したテストの大きさの SHA-256。`model.RuntimePaths` と Git が無視するファイルは除く）を計算し、前回の合格時に `.reifu/verify-state.json` へ保存した指紋と同じなら、`stderr` に `reifu hook verify: skipped ...` の 1 行を出して機密スキャンと検証ステップを走らせずに Exit `0`。`--force` または空でない `REIFU_VERIFY_FORCE`（`reifu run` のゲートが必ず渡す）は比べずに検証する。検証するときは先に保存した指紋を消し、合格して検証の前後で指紋が同じときだけ保存する。Git 管理でない・プロジェクトルートが Git の最上位でない（機密スキャンの範囲と揃えるため）・Git の失敗・サブモジュール・未追跡ファイルの読み込み上限（64 MiB）超過では毎回検証する。`.reifu/verify-state.json` の読み込み・保存・消去はパスの途中のリンクを辿らない（仕様 038）。Git 作業ツリーではステップの前に機密チェックを行う。未定義 npm スクリプトは該当ステップをスキップする。`python-uv` の `uv run --locked` ステップでは空でない `UV_NO_SYNC` が継承されていると起動前に診断（値は非表示）を `stderr` へ出して Exit `2` で終了する。先頭要素に `/`・`\`・`:` を含むステップは `fsx.ValidateWithinRoot` でルート境界を検証して `root` 基準で解決し、Windows で拡張子なしのときは同一ルート内の `.bat` / `.cmd` / `.exe` を検証付きで解決して `sysenv.PrepareCommand` 経由で実行する。ステップの起動失敗または非ゼロ終了時は `stderr` へ診断を出して Exit `2` で終了し、後続ステップは実行しない。`stdout` は空に保つ。 |
| `reifu feature [request...]` | `--dir <dir>` / `--file <path>` / `--agent <agent>` / `--reviewer <agent>` / `--no-review` / `--fix` / `--review-retries <N>` / `--no-commit` / `--allow-dirty` / `--resume` / `--session <id>` / `--reply <text>` / `--reply-file <path>` / `--single-turn` / `--timeout <dur>` / `--notify[=mode]` / `--dry-run` / `--json` / `--stream-json` / `--cancel-on-stdin-eof` | 機能追加の対話 Q&A → 仕様書（`docs/specs/`）・設計書更新・フェーズ計画（`prompts/phases/`）生成 → 設計レビュー（既定は読み取り専用＆差し戻しリトライ、`--fix` で直接修正）→ 機密スキャン → 自動コミット。セッションを `.reifu/features/` に保存し、CLI 対話とコンパニオンの 1 ターン往復（`waiting_input` → `--resume --reply`）に両対応（仕様 028）。`--cancel-on-stdin-eof` は、対話モードや要件を `stdin` から読む実行とは併用できない（Exit 1）。 |
| `reifu spec review [dir]` | `--agent <agent>` / `--reviewer <agent>` / `--phase <name>` / `--spec <path>` / `--fix` / `--review-retries <N>` / `--no-commit` / `--allow-dirty` / `--timeout <dur>` / `--notify[=mode]` / `--dry-run` / `--json` / `--stream-json` / `--cancel-on-stdin-eof` | 未完了フェーズ（`pending`）とフェーズ本文から参照される `docs/specs/*.md`・`docs/design/*.md` を `prompts/spec_review.md` で単独レビュー（既定は読み取り専用＆差し戻しリトライ、`--fix` で直接修正）。修正差分がある場合のみ機密スキャン後に自動コミットし、履歴を `.reifu/spec-reviews/<review-id>/` へ保存（仕様 030）。 |
| `reifu run [dir]` | `--agent <agent>`（エイリアス `--implementer`） / `--reviewer <agent>` / `--fix` / `--review-retries <N>` / `--phase <name>` / `--from <name>` / `--force` / `--no-review` / `--no-commit` / `--allow-dirty` / `--resume` / `--timeout <dur>` / `--notify[=mode]` / `--dry-run` / `--json` / `--stream-json` | `prompts/phases/*.md` を辞書順に「実装 → コミット → `prompts/review.md` レビュー（既定は指摘のみ＆差し戻しリトライ、`--fix` で直接修正）→ コミット」で自動実行。既定で完了済みフェーズをスキップし、再実行する場合は `--force` を付ける。`claude` / `codex` / `gemini` / `agy`（`antigravity`）対応。進捗を `.reifu.run.json`、ログ・レビュー結果を `.reifu/runs/<run-id>/` へ保存。`--notify` で完了／停止時の通知音・OS 通知に対応。 |
| `reifu logs [dir]` | `--list` / `--run <id>` / `--phase <name>` / `--review` / `-f` (`--follow`) / `--json` | `reifu run` の実行進捗サマリー・実装ログ・レビューレポートを安全に読み取り専用で閲覧（`-f` は都度クローズ方式でロック競合ゼロ）。 |
| `reifu lessons [show\|extract] [dir]` | `show`: `--json`<br>`extract`: `--kind <all\|code\|spec>` / `--agent <agent>` / `--limit <N>` / `--no-commit` / `--allow-dirty` / `--dry-run` / `--timeout <dur>` / `--json` | `docs/lessons/code_review.md`・`docs/lessons/spec_review.md` の状態と履歴件数を表示。`extract` で `.reifu/runs/`・`.reifu/features/` の過去レビューから再発防止知見を抽出・整理し、機密スキャン後に自動コミット（仕様 029）。 |
| `reifu phase list [dir]` | `--json` | 現在のフェーズごとに台帳とラン履歴から完了／未完了と決め手（`ledger` / `run` / `none`）と実装・レビューのコミットを表示。台帳のみに残る項目は `orphans` として出力。 |
| `reifu phase mark <name>...` | `--dir <dir>` / `--no-commit` / `--dry-run` / `--json` | 指定フェーズを `prompts/phases/completed.json` に `completed`（`source: "manual"`）で記録し、既定では台帳ファイルのみを固定メッセージ `chore(phase): mark completed <name>[, ...]` でコミット。 |
| `reifu phase unmark <name>...` | `--dir <dir>` / `--no-commit` / `--dry-run` / `--json` | 指定フェーズを `prompts/phases/completed.json` に `pending`（`source: "manual"`）で記録し、既定では台帳ファイルのみを固定メッセージ `chore(phase): mark pending <name>[, ...]` でコミット。 |
| `reifu worktree <add\|list\|remove\|open\|sync-root>` | `add`: `-b <branch>`（`--branch`）/ `--from <ref>` / `--path <dir>` / `--trust` / `--no-trust` / `--no-hook` / `--open` / `--editor <cmd>` / `--dry-run` / `--json`<br>`list`: `--json`<br>`remove`: `--force` / `--delete-branch` / `--dry-run` / `--json`<br>`open`: `--editor <cmd>` / `--dry-run` / `--json`<br>`sync-root`: `--dry-run` / `--json` | `add` は bare 構成・通常構成に対応し、コピーと新ワークツリーのリンク構築・設定同期を行う。信頼登録とフックの実行は設定とフラグに従い、`--open` でエディタを起動する。`sync-root` は bare ルート直下に入口ファイル・権限設定・スキルリンクを展開する（仕様 033）。 |
| `reifu version --check` | `--json` | GitHub Releases の最新正式版と現在の版を比較する。 |
| `reifu update` | `--dry-run` / `--json` | 最新版の配布物を SHA-256 で照合し、実行ファイルを交換して起動確認する。 |

## **6.2 `reifu status --json` 出力スキーマ**

```json
{
  "root": "/abs/path/to/project",
  "env": "windows",
  "sandbox": {"mode": "workspace-write", "network_access": true},
  "state_missing": false,
  "has_issues": false,
  "links": [
    {
      "target": "CLAUDE.md",
      "status": "OK",
      "mode": "hard"
    }
  ],
  "skills": [
    {
      "target": ".claude/skills/my-skill",
      "status": "OK",
      "mode": "junction"
    }
  ],
  "targets": {
    "claude": {
      "path": ".claude/settings.json",
      "status": "IN_SYNC"
    },
    "codex": {
      "path": ".codex/config.toml",
      "status": "IN_SYNC"
    },
    "gemini": {
      "path": ".gemini/settings.json",
      "status": "SKIPPED"
    }
  },
  "runner": {
    "blocked": false,
    "git_repo": true,
    "git_dirty": false,
    "phases": ["01_foundation", "02_feature"],
    "pending_phases": ["02_feature"],
    "agents": [
      {"name": "agy", "available": false, "is_custom": false},
      {"name": "claude", "available": false, "is_custom": false},
      {"name": "codex", "available": false, "is_custom": false},
      {"name": "gemini", "available": false, "is_custom": false}
    ],
    "latest_run": {
      "run_id": "20261129T000000Z-0123456789abcdef",
      "started_at": "2026-11-29T00:00:00Z",
      "updated_at": "2026-11-29T00:01:00Z",
      "status": "completed",
      "completed": 1,
      "total": 1
    }
  }
}
```

# **7\. エラーコードと終了ステータス仕様**

| 終了コード | エラー種別 | 発生条件とメッセージ方針 |
| :---- | :---- | :---- |
| `0` | 正常終了 | すべての処理が正常完了（`status --quiet` でドリフト・未同期・リンク切れなしの場合も `0`） |
| `1` | 一般エラー / バリデーション失敗 | 引数不正、`.reifu.jsonc` 構文エラー、バリデーション違反（パストラバーサル・危険構成等）、I/O権限エラー、対象ディレクトリ不存在、版の確認失敗または更新失敗 |
| `2` | 設定ドリフト / 衝突 / 危険取り込み検知 | `sync` 時に外部変更（`DRIFTED` / `CONFLICT`）や `--import` 時の危険コマンド・矛盾を検知、または `status --quiet` で `STATE_MISSING` / ドリフト / リンク切れを検知、`hook verify` 失敗、`scan` のエラー（`--strict` では警告も対象）、`run` の安全停止（エージェント異常終了・タイムアウト・Ctrl+C 中断・`BLOCKED_REPORT.md` 検出） |
| `3` | リンク整合性エラー | `link --check` 時に `links.targets`（古い構成の `CLAUDE.md` / `GEMINI.md`）が `AGENTS.md` と異なる inode / 実体になっている場合、またはスキルのリンクが切れている場合 |

## コンパニオン API のレスポンス

[`codex trust`](../specs/013_codex_trust.md) の `--json` は、既存ファイルに登録した場合に `{"trust":"trusted","changed":true,"config_path":"…","backup_path":"…"}` を返す。設定を新規作成した場合は `backup_path` を省略する。信頼済みでは `trust: "trusted"`、`changed: false` で Exit 0。登録予定の dry-run は `trust: "unknown"`、`changed: false` と `addition` を返し、Exit 0。明示的な拒否は `trust: "untrusted"`、`changed: false` と stderr の診断を返し、Exit 1。設定の解決・読み書きの失敗も Exit 1 で、設定先を解決できた場合は結果の JSON と stderr の診断を返す。

[`trust`](../specs/018_agent_trust.md) の `--json` は `{"agents":[{"agent":"claude","trust":"trusted","changed":true,"config_path":"…","backup_path":"…"}, …]}` を返す。対象は `--agent` か、`agents.targets` と（`~/.gemini/antigravity-cli/` があれば）`agy`。`trust` は `trusted`・`untrusted`・`unknown`・`not_required`（Gemini CLI の `folderTrust` が無効）。dry-run は `addition` を返して何も書かない。明示的な拒否・読み書きの失敗はそのエージェントに `error` を入れ、ほかを続けて Exit 1。`status --json` の `trust` と `run_started`・`run_plan` の `trust` も同じ値で、ランのものは担当の組み込みのエージェントだけ。

[`preset apply`](../specs/014_preset_after_phase0.md) の `--json` は `{"preset":"ts-electron","previous":"minimal","changed":true,"files":[…],"skipped":[…],"synced":true,"backup_path":".reifu.jsonc.bak"}` を返す（`files` は名前順）。同じプリセットでは `changed: false` で何も書かずに Exit 0。知らないプリセット・読めない設定・検査に通らない設定は何も書かずに Exit 1。書き換えのあとの sync が止まった場合は、書き換えたファイルを残して `synced: false` と sync と同じ終了コードを返す。`--dry-run` は `changed: true`、`synced: false` と、変わるキーの `keys` を返し、何も書かない。

`preset apply` は `deny_paths` と `sandbox` を保持する。許可リストは切り替え先の既定値を使う。内蔵の `python-uv` に切り替えると、既存の限定された `allow_commands` も `["*"]` に置き換わる。限定運用を続ける場合は、適用後に正本の許可リストを設定して同期する（仕様 034 §3.7）。`new` / `init` で `--strict` を指定したときのように、strict の一覧を `allow_commands` に展開する処理は行わない。`subagent init` 済みの定義・委譲節はそれぞれが切り替え前の描画と一致する場合に更新する。`prompts/phase0.md`、作成済みの実装フェーズ、利用者の設計書は更新対象外とする。`CORE.md` の更新は Development commands と前述の未編集の委譲節に限る。仕様 036 のコメントのルール §5 は既存の内容を保ち、欠けていても追加せず、`docs/adr/README.md` も作らない（既存プロジェクトへの取り込みは手動。仕様 036 §2.6）。`new` / `init` のセットアップ JSON では、ADR README を書くときだけ `files` にその相対パスを含める。dry-run も同じ書き込み予定を返す。設定・状態のスキーマは従来どおり。

`agents.overrides.<agent>`（`claude`・`codex`・`gemini`・`agy`）は、そのエージェントに渡す前に共通の設定へ当てる上書き。`permissions.add_allow_commands`・`add_deny_commands`・`remove_allow_commands`（`allow_commands` と `strict_allow_commands` から消す）・`add_deny_paths` と、`sandbox.mode`・`sandbox.network_access` だけを受け付け、知らないキーは設定エラー。共通の deny は消せない。上書きを当てた値で `danger-full-access` と `approval_policy: never` の組み合わせも検査する。

`docs/agents/<agent>.md` は UTF-8・64 KiB まで。`reifu sync` が Claude Code には `.claude/rules/reifu-agent.md`（`agents.targets` にあるときだけ）、Antigravity には `.agents/rules/reifu-agent.md`（先頭に `trigger: always_on` の front matter）として書き出し、書いた中身の SHA-256 を `.reifu.state.json` の `managed_instructions` に残す。書き出したファイルが記録と違う、または reifu が書いていないファイルがあるときは `DRIFTED` で、`sync` は `--force` まで Exit 2。ソースを消すと、reifu が書いたファイルだけを消す。Codex・Gemini CLI は `reifu run` がプロンプトの最後に `## <agent> だけへの追加の指示（docs/agents/<agent>.md）` として足す（組み込みのエージェントだけ）。

`status --json` は、上書きのあるエージェントの `targets.<agent>` に `"overrides": true`、`instructions` に書き出したファイルの `{agent, source, path, status}`、`agent_instructions` に `{"codex":"docs/agents/codex.md"}` のようなソースの一覧を出す。`sync --json` も `instructions` を出す。

利用の上限（仕様 016）: 組み込みのエージェントの手順が失敗したら、その試行の出力の最後の 64 KiB から上限のメッセージを探す。見つけたら、`run.json` のフェーズと `phase_failed` イベントに `failure_kind: "usage_limit"`・`limit_agent`・`limit_until`（RFC 3339。読めなければ省く）・`limit_message`（500 文字まで）を入れ、`summary.md` の Status を `failed (usage limit until <時刻>)` にする。フェーズの状態・終了コード・再開の手順は普通の失敗と同じ。利用者ごとの記録は `os.UserCacheDir()/reifu/agent-limits.json`（`{"version":1,"agents":{"<agent>":{"detected_at","until","message","project","run_id"}}}`）で、`until` を過ぎた・そのエージェントの手順が成功した・`reifu limits clear <agent>` のときに消える。`status --json` の `agent_limits` は上限中のエージェントだけを出し、`has_issues` には入れない。上限中の実装担当・レビュー担当では `reifu run` が Exit 1 で始まらず、`--stream-json` の `run_failed` に `failure_kind`・`limit_agent`・`limit_until` が入る。`reifu limits clear <agent> --json` は `{"agent":"codex","cleared":true}`。

レビューの判定と差し戻し・実装の報告（仕様 022・028）: reifu はレビューの指示の後ろに判定の書き方を、実装の指示の後ろに報告の書き方を足す。レビュー担当の出力のうち `REIFU_REVIEW:` で始まる最後の行（前後の空白・大文字小文字・`>`・`*`・`` ` ``・`_`・`-` を無視）の値が `pass` なら合格、`fail`・ほかの値・行がないときは不合格とする。既定（`--fix` なし・`runner.review_fix: false`）ではレビュー担当を読み取り専用方針で起動して指摘のみを返し、不合格時は担当エージェント（`--agent`）へ差し戻して修正→ゲート→再レビューを最大 `review_retries` 回（既定 `3`、`0..9`）繰り返す（`review_attempts` を記録）。`--fix` 指定時（または `runner.review_fix: true`）はレビュー担当が直接修正し、不合格時に差し戻さず即停止する。最終的に不合格ならフェーズの記録と `phase_failed` に `review_verdict`（`fail` / `none`）・`failure_kind: "review_failed"`・`error`（判定の前の 3 行まで・300 文字まで）を入れ、レビューのレポートの最後に `## Verdict` を書く。レビューのコミットと台帳の記録はせず、変更は作業ツリーに残し、`resume_step` は `review` のまま（Exit 2）。実装担当の出力に `REIFU_IMPLEMENT: incomplete` の行があれば、実装のコミットの前で `failure_kind: "implement_incomplete"` にする（再開は実装から）。

フェーズのレビューモード（仕様 037）: フェーズファイルの最初の `## ` 見出しより前の `* **レビュー**:` または `* **Review**:` の行で `full`・`light`・`none` を指定し、値の後ろに `（固定）`・`(固定)`・`(locked)` を付けると固定になる（ほかの値・後ろの文字は Exit 1）。新しいランの開始時に読み、`PhaseRunRecord` の `review_mode`（行なしは空＝`full`）と `review_mode_locked`（固定のときだけ `true`）に保存し、再開では読み直さない。`light` は `prompts/review.md` を使わない短い指示で差し戻し最大 1 回、`none` はレビューを省いて台帳を実装のコミットに入れる。`--no-review` でなければ、`implement` の手順のエージェント自身の返答（標準エラーにエコーされたプロンプトを除く）の最後の `REIFU_REVIEW_MODE:` 行を、ゲートとコミット前スキャンのあと・実装のコミットの前に 1 回だけ判断する。上げるのは自由（ただし `prompts/review.md` がなければ `full` の要求は `light` に留める）、下げるのは設計時から 1 段階だけで、固定・2 段階以上・事実を取れない（Git 管理でない・Git の失敗・`--no-commit` のラン）・保護パス（組み込みの `.reifu.jsonc`・`prompts/review.md`・`prompts/phases/**` と `workflow.review_protected_paths`）に触れる・バイナリの変更がある・`base_commit` から作業ツリーまでの追加＋削除の行数（`git --no-replace-objects diff --numstat --no-textconv --no-ext-diff` と未追跡ファイル。上限を超えた時点で数えるのをやめる）が `workflow.review_downgrade_max_lines`（既定 200）を超える、のいずれかなら設計時のモードのまま。要求があれば `review_mode` を採用したモードで上書きし、`review_mode_decision`（`design`・`requested`・`adopted`・`reason`・`rejected_by`（`invalid_value` / `review_prompt_missing` / `locked` / `too_many_steps` / `facts_unavailable` / `protected_path` / `binary_change` / `diff_too_large`）・`diff_lines`）に保存して標準エラーに 1 行出す。再開では記録を使う。`--no-review` でなければ、`implement` から始まる未判断の `none` のフェーズがあるランでもレビュー担当の実行ファイルを開始前に確かめる。`prompts/review.md` の存在は、未完了の `full`（または空）のフェーズがあるか `--final-review` のときだけ確かめる（`light` は読まないため、`review_prompt_missing` で `light` に留めたフェーズはそのまま再開できる）。2 つの設定キーはエージェントの設定に書き出さない。

`agent` 統一と `reifu feature` の JSON / NDJSON（仕様 028）: `RunState`・`RunPlan`・`PhaseRunRecord` の JSON 出力は `implementer` / `implement_agent` を `agent` へ置き換える（旧チェックポイント読み込み時のみ旧キーをフォールバック受理）。`RunState` / `RunPlan` には `review_fix`・`review_retries` を含め、`PhaseRunRecord` には `review_attempts` を含める。`reifu feature` のセッション状態（`FeatureSession`）は `.reifu/features/latest.json` と `.reifu/features/<session-id>/session.json` に保存し、`status` は `planning` / `waiting_input` / `reviewing` / `committing` / `completed` / `failed` / `blocked` をとる。`reifu feature --json` は `FeaturePlan`（dry-run）または `FeatureSession` を単一 JSON で返し、`--stream-json` は `feature_plan` / `feature_started` / `step_started` / `log` / `heartbeat` / `step_completed` / `secret_scan_failed` / `commit` / `feature_waiting_input` / `feature_completed` / `feature_failed` を NDJSON で出力する。非対話モードでの `waiting_input` 到達時は質問一覧（`pending_questions` / `pending_message`）を返して Exit 0 で終了し、次回 `reifu feature --resume [--session <id>] --reply <text>`（または `--reply-file`）で再開する。質問・判定・差し戻しの指摘は、ログの全文ではなくエージェント自身の返答から読む（`claude`・`agy` は読み取った本文、ほかは標準出力。質問は最後の返答を優先する）。`heartbeat` と `step_completed` の `elapsed_ms` はステップの経過時間、ほかのイベントは `reifu feature` を始めてからの経過時間。ランナーが終端を出す前にエラーになった場合は CLI が `feature_failed` を補う。

レビュー知見ファイルと `reifu lessons`（仕様 029）: `docs/lessons/code_review.md` と `docs/lessons/spec_review.md`（UTF-8・LF・各 64 KiB まで・Git 管理対象）が存在すれば、`reifu run` は実装担当・レビューワー双方へ `code_review.md` を、`reifu feature` は設計担当・レビューワー双方へ `spec_review.md` を自動注入する。差し戻し修正（`review_fix`）および `--fix` 時には、再発防止の一般的ルールのみ 1〜2 行で重複なく追記・統合する指示を付与する。`reifu lessons [show] --json` は `{"root","code":{"path","exists","items","bytes","history_reports","content"},"spec":{...}}` を返し、`reifu lessons extract --json` は `{"root","kind","agent","dry_run","code_reports","spec_reports","updated_files","commit","warnings"}` を返す。知見ファイルの読み込みエラーは、`run` / `feature` のステップの途中でも Exit 1 とする（ほかの途中のエラーは Exit 2 の安全停止のまま）。`extract` は、エージェントの異常終了・制限時間・実行中に当たった利用上限・中断、`BLOCKED_REPORT.md`、知見ファイル以外の変更、コミット前スキャンのエラーを Exit 2 とし、コミットしない。起動前の利用上限による拒否は Exit 1 とする。`.reifu/features/` に退避した `*_prompt.md` はレビュー履歴に含めない。

ゲートとステップの制限時間（仕様 017・043）: `workflow.gate_steps`（`verify_steps` と同じ形。既定は空）・`workflow.gate_test_sizes`（テストの大きさごとのコマンド配列。既定は空）・`gate_retries`（0〜9、既定 9）・`gate_timeout`（1s〜2h、既定 15m）・`step_timeout`（1m〜24h）。ゲートは実装・レビューのあと、コミットの前（`implement_commit`・`review_commit` の手順の先頭）に reifu がサンドボックスの外で動かし、失敗したらそのステップの担当（指摘のみのレビューのあとを除く。下記）に、フェーズのプロンプトと失敗の出力（最後の 16 KiB）・回数・段階（3 回ごとに Level 1〜3）を渡して直させる。出力はフェーズの `implement.log` に足し、イベントは `implement_gate`・`review_gate`（`gate_command`・`attempt`）と、直す呼び出しの `implement_gate_fix`・`review_gate_fix`。フェーズの記録に `gate_attempts` を足し、直しきれなければ `failure_kind: "gate_failed"`・`gate_command` で失敗にする（Exit 2・同じ手順から再開）。指摘のみのレビュー（仕様 028）では、差し戻し修正のゲート（`review_fix_gate`・`review_fix_gate_fix`）は担当エージェントが直す。合格のあとの `review_gate` は検査だけで直させず、失敗したら `gate_failed` で止める（合格した内容をコミットするため）。差し戻し修正がなく、レビューの開始時から変更がなければ `review_gate` を省く。`review_commit` から再開したときも同じ条件で検査する。承認は `os.UserCacheDir()/reifu/gate-approvals.json`（`{"version":1,"projects":{"<正規化したルート>":{"gate_steps","gate_test_sizes","gate_retries","gate_timeout","approved_at","project"}}}`。`gate_test_sizes` は空なら省き、`ReifuConfig.Gate()` は空のマップを nil に揃え、`Gate.Equal` は nil と空のマップを同じとみなすので、キーのない古い項目は大きさのない（または `{}` の）ゲートと等しい）に残し、ゲートが空でなく承認と違えば `reifu run` は Exit 1 で始まらず `failure_kind: "gate_unapproved"`。`reifu gate --json` と `status --json` の `gate` は `{"gate":{...},"approved":{...},"approved_at":"...","is_approved":true}` で、承認されていないゲートは `has_issues` に入れる。`step_timeout` は `--timeout` を付けなかったときの制限時間で、どちらもなければ 30 分。時間切れのフェーズと `phase_failed`・`run_failed` に `failure_kind: "timeout"`・`timeout`（例 `"30m0s"`）を入れる。`run_plan`・`run_started` に `step_timeout`（無制限なら省く）と `gate`（空なら省く）を入れる。`verify_steps` か `test_sizes` があって `gate_steps` と `gate_test_sizes` がどちらも空なら、ラン（`--dry-run` も）の始まりに標準エラーと `run_started` の `warning` で知らせる（仕様 024。ランは止めない）。

`status --json` の `recommended_preset` は、`docs/design/01_project_overview.md` の最初の `<!-- reifu:preset=<name> -->`（`<name>` は英小文字・数字・`-`）の値。記録がない・名前が不正なときは省略する。今のプリセットは `.reifu.jsonc` の `project.preset` で判断する。

`status --json` の `codex` は、正本の `agents.targets` に Codex が含まれる場合だけ出力する。`{"trust":"trusted"}` の値は `trusted`、`untrusted`、`unknown` のいずれか。

操作系コマンドの `--json` は単一 JSON 値を返す。以下の必須配列は項目がなければ `[]` になる。リンク項目は既存の `LinkReport`（`target`, `status`, 任意の `mode`）、設定対象は既存の `TargetReport`（`path`, `status`）を使う。

| 型 | JSON フィールド |
| --- | --- |
| プリセット一覧 | `name` と `source` を持つオブジェクトの配列 |
| `SyncReport` | `root`, `dry_run`, `state_missing`, `changed_paths`（パス配列）, `warnings`（文字列配列）, `targets`（エージェント名から設定状態へのマップ）, `skills`（同期計画時のリンク状態） |
| `LinkCommandReport` | `root`, `mode`, `check`, `has_issues`, `links`, `skills`。検査結果に問題があれば JSON 出力後に Exit 3 |
| `SetupReport` | `command`（`new` / `init`）, `root`, `preset`, `dry_run`, `files`（雛形ファイルのパス配列）, `links`, `changed_paths`（設定・状態・スキルの同期対象パス配列）, `warnings`。dry-run の `links` は予定の宛先と現在の状態を示す |
| `RunnerStatus` | `blocked`, `git_repo`, `git_dirty`, `phases`（拡張子なしの昇順の名前配列）, `pending_phases`（現在の未完了フェーズの昇順の名前配列）, `agents`（名前昇順の `AgentStatus` 配列）, `latest_run`（取得できた場合の `RunSummary`） |
| `AgentStatus` | `name`, `available`, `is_custom`, `executable`（検出した場合の絶対パス） |
| `RunSummary` | `run_id`, `started_at`, `updated_at`, `status`, `completed`, `total` |
| `PhaseListReport` | `root`, `phases`（昇順の `PhaseListEntry` 必須配列）, `orphans`（台帳にあるが対応する `.md` がない名前の昇順必須配列）。`PhaseListEntry` は `name`, `status`（`completed` / `pending`）, `decided_by`（`ledger` / `run` / `none`）, `at`（任意）, `run_id`（任意） |
| `PhaseMarkReport` | `root`, `changed`（更新されたフェーズ名の昇順必須配列）, `unchanged`（台帳と現在の判定が既に同じ `status` だった名前の昇順必須配列。新しいランで台帳と逆の状態に上書きされている場合は時刻を更新して `changed` にする）, `commit`（作成した短い SHA または空文字）, `dry_run` |

[`sandbox network`](../specs/011_network_default.md) の `--json` は `{"network_access":true,"changed":true,"synced":true}` を返す。照会と変更不要時は `changed` と `synced` がともに `false` で Exit 0。正本の読み取り・検証エラーは Exit 1 で stdout は空。書き込み後に同期がドリフト・衝突で止まった場合は正本の変更を保持し、`changed: true` と `synced: false` を返す。終了コード（ドリフト・衝突は Exit 2）と stderr は通常の同期と同じ。キーを足すときは、直前のメンバーの字下げ（なければ閉じ括弧の字下げ＋1 段）と、その行の改行（LF / CRLF）に合わせる。照会は読み取りだけなのでホームディレクトリでも行えるが、変更はほかの書き込み系コマンドと同じくホームディレクトリ直下を拒否する。

`version --check --json` は `{"current":"0.8.0","latest":"0.8.1","update_available":true,"url":"https://github.com/withnic/reifu/releases/tag/v0.8.1","comparable":true}` を返す。版文字列は先頭の `v` を除く。比較不能なら `comparable: false`、`update_available: false`。有効な Release を取得できれば Exit 0、取得や応答の検証に失敗すると Exit 1 で stdout は空。

`update --json` は `{"from":"0.8.0","to":"0.8.1","updated":true,"path":"/opt/reifu/reifu"}` を返す。パスはリンク解決後の実行ファイルを指す。更新不要・比較不能・プレビューは `updated: false` で Exit 0。更新候補があるプレビューに限り `asset` に配布物の名前が入る。更新失敗時は Exit 1 で stdout は空。shikiban はすべてのランが終了するまで `update` を呼ばない。reifu は更新時にプロジェクトのラン状態を検査しない。

`status --json` には正本が存在する場合に `"sandbox": {"mode":"workspace-write","network_access":true}` が含まれる。`network_access` の省略時は `false`。正本が存在しない場合は `sandbox` を省略する。

`status --json` は既存のレポートに `runner` を追加する。`runner.pending_phases` は必須配列で、現在の `runner.phases` のうち完了済みでない名前を昇順で返す。完了済み判定は Git 管理の台帳 `prompts/phases/completed.json` と全ラン履歴（`.reifu.run.json` および `.reifu/runs/<run_id>/run.json`、同一 `run_id` はチェックポイント優先、`started_at` 降順・同値は `run_id` 降順）を組み合わせて行う。各フェーズ（大文字小文字非区別）について、台帳の項目（時刻 `at`）と、そのフェーズを含む最も新しいラン（時刻 `started_at`）のうち新しい方で判定し、同値なら台帳を優先する（片方のみならそちら、どちらもなければ未完了）。台帳が勝てば `status == "completed"`、ランが勝てばそのランでの `status == "completed"` で完了済みとする。読めない・壊れた `run.json` や初回保存前の未作成ファイルは警告を出さずに飛ばし、破損した台帳は `status` では飛ばしてラン履歴のみで判定する。台帳も読めるラン記録もなければ `runner.phases` と同じになる。`runner.latest_run` は最新のランの要約（取得できなければ省略）。ランナーの状態は `has_issues` と `status --quiet` の終了判定から独立している。設定ファイルが未作成のディレクトリでも `status --json` は `runner` と `state_missing: true` を返す。

`reifu run` は既定で、台帳と履歴から未完了と判定したフェーズだけを、フェーズ順に新しいランに記録・実行する。`--phase` または `--from` と併用した場合は、指定範囲に絞ってから判定する。完了済みフェーズを再実行する場合は `--force` を付ける（`--resume` との併用は Exit 1 になる）。読めない・壊れた `run.json` は stderr に 1 行ずつ警告を出して飛ばし（初回保存前の未作成ファイルは警告なし）、台帳も読めるラン記録もなければ指定範囲の全フェーズを対象とする。破損した台帳は Exit 1 でエラー終了する。実行対象がなければ「実行するフェーズがない」と報告し、`phases: []` の完了済みランを保存して Exit 0 を返す。`--dry-run` は対象フェーズだけを計画に含め、保存を行わない。

`reifu phase list` でプロジェクト全体の状況を確認できる。完了と判定され、かつそのフェーズを含む最も新しいランでも `completed` の場合は、判定の決め手にかかわらずそのランのコミットを表示する。表では `RUN ID` の後ろに `IMPLEMENT COMMIT` と `REVIEW COMMIT` が続き、値がなければ `-` を表示する。`--json` は `implement_commit` と `review_commit` を返し、空の値は省略する。

`reifu scan --unpushed --json` は、検出で Exit 2 になる場合も単一オブジェクトを返す。

```json
{
  "target": "unpushed",
  "range": "origin/main..HEAD",
  "commits": 4,
  "findings": [
    {"rule":"home-path","severity":"error","path":"docs/x.md","line":12,"commit":"b1108f0","masked":"C:\\Users\\<ユーザー名>"}
  ],
  "errors": 1,
  "warnings": 0
}
```

`target` は `worktree` / `unpushed` / `range`。作業ツリーでは `range` と各検出の `commit` を省略し、`commits` は `0`。`findings` は空でも `[]`。`line` は追加行のみ、`path` はファイルに対応する検出のみ。範囲の `commit` は短縮 SHA。Exit 0 は検出なしまたは警告のみ、Exit 2 はエラーあり（`--strict` では警告ありも対象）、Exit 1 は Git や範囲の解決などの失敗で、診断は stderr に出る。

## 終了コマンドの標準入力と環境変数

`run --on-finish` / `REIFU_ON_FINISH` の指定は起動時に解決する。ランの状態には保存せず、再開時もその起動時の指定を使う。

標準入力は UTF-8 / LF の単一 JSON オブジェクトで、書き込み後に閉じる。`schema_version: 1`、`event: "run_finished"`、`run_id`、`root`（絶対パス）、`status`（`completed` / `failed` / `blocked`）、`exit_code`（reifu の終了コード）、`started_at`、`finished_at`（UTC RFC3339Nano）、`completed`、`total`、`phases` を含む。失敗時は終端イベントと同じ `error` を含む。中止とタイムアウトは `failed`。件数と `phases` はそのランの記録にあるフェーズが対象。各フェーズは `name` と `status`、値がある場合は `implement_commit` と `review_commit` を含む。ログ・レビュー・プロンプトの本文やログ・レビューのパスは含めない。

コマンドは起動環境を受け継ぎ、`REIFU_RUN_ID`、`REIFU_ROOT`、`REIFU_RUN_STATUS`、`REIFU_EXIT_CODE`、`REIFU_COMPLETED`、`REIFU_TOTAL` を同じ値で受け取る。エージェントの起動環境からは `REIFU_ON_FINISH` を除く。

`go-cli`、`rust-cli`、`ts-web`、`ts-electron`、`python-uv`、`kotlin-android` で `sandbox.network_access` が `false` の場合、`run` は依存ダウンロードに関する注意を stderr に出して続行する。注意は dry-run でも表示する。

## `RunEvent` の NDJSON スキーマ

`run --stream-json` は各行を UTF-8 / LF の JSON オブジェクトとして出力する。常に `schema_version: 1`、`type`、`timestamp`（UTC RFC3339Nano）、`elapsed_ms` を含む。`elapsed_ms` が意味を持つのは `heartbeat`、`step_completed`、`phase_completed`、`phase_failed` で、他のイベントでは `0` になる。以下の追加フィールドは空なら省略する。

| `type` | 主な追加フィールド |
| --- | --- |
| `run_plan` | `plan`, `network_access`（真偽値）, `codex_trust`（Codex を使う場合） |
| `run_started` | `run_id`, `state`, `network_access`（真偽値）, `codex_trust`（Codex を使う場合） |
| `phase_started` | `phase`, `phase_index`（1 始まり）, `phase_total`, `step` |
| `step_started` | フェーズ識別情報, `step`, `agent`, `path`, `warning`（カスタムエージェント） |
| `log` | フェーズ識別情報, `step`, `agent`, `text` |
| `heartbeat` | フェーズ識別情報, `step`, `agent` |
| `commit` | フェーズ識別情報, `step`, `commit` |
| `step_completed` | フェーズ識別情報, `step`, `agent`, `commit`, `path` |
| `phase_completed` | フェーズ識別情報, `status: "completed"` |
| `secret_scan_failed` | フェーズ識別情報、`step`（`implement_commit` / `review_commit`）、`errors`、`warnings`、`rule_counts`（ルール ID → 件数）。検出値・ファイル名は含まない。続く `phase_failed` は `status: "failed"`。 |
| `phase_failed` | フェーズ識別情報, `status: "failed" \| "blocked"`, `error`, `denied_commands`（許可不足で拒否されたコマンドまたはツールがある場合） |
| `run_completed` | `run_id`, `status: "completed"`, `state` |
| `run_failed` | `run_id`, `status: "failed" \| "blocked"`, `error`, `denied_commands`（許可不足で拒否されたコマンドまたはツールがある場合）, `state` |

Codex を使う dry-run は `run_started` に続けて終端の `run_plan` を返す。`codex_trust` は `trusted`、`untrusted`、`unknown` のいずれかで、`run --dry-run --json` の計画にも含まれる。

`run_started` と終端イベントの `state.phases`、フェーズイベントの `phase_index` / `phase_total`、`run --json` とラン終了時の表、`logs` の一覧とラン別の表、`status --json` の `runner.latest_run` は、いずれもそのランの記録にあるフェーズを対象とする。

ランごとの終端イベントは `run_plan`、`run_completed`、`run_failed` のうち 1 行。ランナーが終端を送る前にエラー終了した場合は、CLI が `run_failed` を補う。フォールバックの `status` は `BLOCKED_REPORT.md` による Exit 2 で `blocked`、それ以外で `failed` になる。`--resume` で `implement_commit` / `review_commit` から再開したステップでは `commit` / `step_completed` が出て、`step_started` は省略される。キャンセルとタイムアウトはどちらも `failed` になり、`error` の `context canceled` / `context deadline exceeded` で区別できる。
