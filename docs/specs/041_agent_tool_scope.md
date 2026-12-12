# 041: ランのエージェントが使えるツールと MCP を reifu が決める

## 1. 背景・目的

`reifu run` のフェーズ 50（2026-12-11）で、Claude Code の実装担当が `Monitor` ツールを使おうとし、ヘッドレス実行のため確認なしで拒否された（`headless_auto_deny`）。実装担当は `REIFU_IMPLEMENT: complete` を報告していたが、reifu はゲートが空だったためフェーズを失敗にした。さらに失敗の案内は「`permissions.allow_commands` に `Monitor` を足す」だったが、`allow_commands` は `Bash(...)` に変換されるだけなので、Monitor ツールは許可されない。

調べて分かったこと（2026-12-11、Claude Code・Codex CLI・Antigravity CLI の手元の版で確認）:

* **Claude Code**: 組み込みのツールは 27 個（`Monitor`・`CronCreate`・`ScheduleWakeup`・`PushNotification`・`RemoteTrigger`・`SendMessage`・`EnterWorktree` など、ヘッドレスのランでは要らないか危ないものを含む）。版が上がるたびに増える。`--tools "Bash,Read,..."` を付けると、組み込みのツールは列挙したものだけになった（ツールの一覧は `stream-json` の `system`/`init` の `tools`）。`--strict-mcp-config` を付けると、グローバルの MCP サーバー（claude.ai のコネクタを含む）がなくなった（`mcp_servers: []`）。
* **Codex CLI**: 使えるツールを列挙するオプションはない。ツールは機能（feature）で、`--disable <name>` で止められる。手元では `computer_use`・`browser_use` などが有効。**`codex features list` にない名前を `--disable` に渡すと `Error: Unknown feature flag` で起動しない**（削除済みの名前はエラーにならない）。MCP は `-c 'mcp_servers={}'` では消えず（設定が足し合わされる）、`-c mcp_servers.<name>.enabled=false` で 1 つずつ止まる。登録済みのサーバーは `codex mcp list --json` で取れる。Codex は `approval_policy=never` で動くため、ツールは拒否されず、そのまま動くかサンドボックスで失敗する。
* **Antigravity CLI（agy）**: 使えるツールを列挙するオプションはない（`agy --help`）。`--settings` で渡せる権限は、reifu が確かめた範囲では `command(...)`・`read_file(...)`・`write_file(...)`。手元の agy には MCP サーバーがない。
* **既存の救済**: Claude の権限エラーは、ゲート（`workflow.gate_steps`）があり、実装担当が `complete`（または `--fix` のレビューが `pass`）を報告したときだけ、警告にしてゲートへ進む（`internal/runner/steps.go`。2026-12-09 のコミット `adf49a4`）。この条件は設計書に書かれていない。agy の権限エラーには同じ救済がない。

「薄いグローバル・自己完結型ローカル」原則（`docs/design/01_project_overview.md` §解決する課題 2）は、プロジェクトの動きをプロジェクトの中のファイルで決め、グローバル設定の影響で見えないところで変わることを避ける。グローバルに登録された MCP サーバーや、エージェントの版で増えるツールがランに混ざるのは、この原則に反する。

本仕様では、組み込みのエージェントを起動するときに、使えるツールと MCP を reifu が決める。ツールの一覧は、設定の正本である `.reifu.jsonc` の `runner.tools` で変えられるようにし、書かなければ reifu の既定値を使う。

### 1.1 In-Scope

* `.reifu.jsonc` の `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`・`project_mcp`）と、その既定値・検証（§2.0）。
* Claude: `--tools` で使える組み込みのツールを、実装する側とレビューする側で別々に列挙し、列挙したツール（範囲つきで許可する `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` を除く）を `--allowedTools` でも承認する。既定では `--strict-mcp-config` だけを付け、グローバルとプロジェクトのどちらの MCP もランで使わない。プロジェクトの `.mcp.json` は `project_mcp` を真にしたときだけ `--mcp-config` で渡す（§2.1・§2.5）。グローバルの MCP は `global_mcp` で今の読み方に戻せる。
* Codex: 止める機能のうち、今の Codex にあるものだけを `--disable` で止める。MCP サーバーは既定ですべて止め、`project_mcp` が真ならプロジェクトの `.codex/config.toml` で定義したものだけを残す。
* `run`・`feature`・`spec review`・`lessons extract` の `--dry-run` での扱い（Codex を調べない。§2.2）。
* 権限エラーの救済（ゲートがあり、完了を報告したとき）を agy にも広げ、設計書に書く。
* 拒否の案内を、コマンドの拒否とツールの拒否で分ける。

### 1.2 Out-of-Scope（変えないこと）

* agy のツール・MCP の制限（資料と実機の確認がないため。手元の agy には MCP サーバーがなく、拒否は §2.4 の救済で扱う）。
* Gemini CLI の起動引数。
* `runner.agents` で差し替えたカスタムのエージェント（指定した引数をそのまま使う。今と同じ）。
* ゲートが空のときの権限エラー（今と同じく失敗。ADR-023 の「作業が欠けたまま次に進ませない」を保つ）。
* グローバル設定（`~/.claude.json`・`~/.codex/config.toml` など）の書き換え。
* 全体のテストをゲートへ移すこと（別の仕様で扱う）。
* 安全側の差し引き（読み取り専用で書き込み系、ネットワークなしで Web 系を除く）・救済の条件・Codex を調べる打ち切り時間・既存の固定の許可（`Read(~/.cargo/...)`・`Read(~/go/pkg/mod/...)`・レビュー担当の `Bash(git diff)` など）の設定化（コードで固定のまま）。
* 生成する `.reifu.jsonc` のテンプレートとプリセットへの `runner.tools` の書き出し（書き出すとプロジェクトごとに一覧が固定され、reifu の既定値の改善が届かなくなるため。書かなければ既定値を使う）。

## 2. 詳細仕様

### 2.0 設定（`.reifu.jsonc` の `runner.tools`）

```jsonc
"runner": {
  "tools": {
    "claude": {
      // 実装する側（run の実装・修正、feature の実装担当、spec review の修正担当、lessons extract）。ランで使ってよいものの上限
      "implement": ["Bash", "Read", "Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "Edit", "Write", "NotebookEdit", "WebSearch"],
      // レビューする側（run のレビュー・最終レビュー、feature と spec review のレビュー担当）。ランで使ってよいものの上限
      "review": ["Bash", "Read", "Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "Edit", "Write", "NotebookEdit", "WebSearch"]
    },
    // Codex で止める機能（今の Codex にあるものだけを渡す。§2.2）
    "codex_disable": ["computer_use", "browser_use", "browser_use_external", "browser_use_full_cdp_access", "in_app_browser", "image_generation", "apps", "plugins", "remote_plugin", "multi_agent", "sleep_tool"],
    // グローバル（ホームの設定）に登録された MCP サーバーをランで使うか。既定は false（止める）
    "global_mcp": false,
    // プロジェクトで定義した MCP サーバー（Claude: .mcp.json、Codex: .codex/config.toml）をランで使うか。既定は false（止める）
    "project_mcp": false
  }
}
```

* `model.RunnerConfig` に `Tools *RunnerTools`（`json:"tools,omitempty"`）を足す。`RunnerTools` は `Claude *ClaudeTools`（`implement`・`review`）、`CodexDisable`、`GlobalMCP *bool`、`ProjectMCP *bool`。どのキーも「書かれていない」と「空」を区別する（ポインタ、または `nil` のスライスと空のスライスを分ける）。
* **既定値**: `runner.tools` がない、またはキーが書かれていないときは、上の値を既定値として使う（`model` の定数。`EffectiveClaudeTools(role)`・`EffectiveCodexDisable()`・`EffectiveGlobalMCP()`・`EffectiveProjectMCP()` のような関数で取り出す）。`claude.implement` と `claude.review` は別々に既定値に戻る（片方だけ書いてよい）。
* **役割の対応**: `ResolveAgent`（`readOnly` なし）で作る Claude は `implement`、`ResolveReviewer` で作る Claude は `review` を使う。レビュー担当が読み取り専用か（`--fix` の有無）は §2.1 の差し引きで扱い、一覧は同じ `review` を使う。
* **検証**（`RunnerConfig.Validate`。`reifu sync`・`reifu run` などの既存の検証の経路で効く）:
  * `claude.implement`・`claude.review`: 書かれているなら空の配列は不可（`--tools ""` はツールがなくなり、エージェントが何もできないため。既定値に戻すにはキーを消す）。各要素は `^[A-Z][A-Za-z0-9]*$`（組み込みのツール名の形。`Bash(git *)` のような権限の書き方は不可。カンマ・空白・制御文字を含めない）。重複は不可。
  * `codex_disable`: 空の配列は可（何も止めない）。各要素は `^[a-z][a-z0-9_]*$`（Codex の機能名の形）。重複は不可。
  * `global_mcp`・`project_mcp`: 真偽値。
  * エラーは既存の `invalid("runner.tools.claude.review[2]", ...)` の形で、どの要素かが分かるように出す。
* **MCP の 3 つの状態**:

  | `global_mcp` | `project_mcp` | Claude | Codex |
  | --- | --- | --- | --- |
  | 偽（既定） | 偽（既定） | `--strict-mcp-config` だけ（MCP なし） | 有効なサーバーをすべて止める |
  | 偽 | 真 | `--strict-mcp-config`、`.mcp.json` が通常のファイルなら `--mcp-config .mcp.json`（Claude Code のプロジェクト MCP の承認を経ずに起動する。§2.5） | `.codex/config.toml` で定義したサーバー以外を止める |
  | 真 | （無視） | どちらも付けない（今と同じく Claude Code の通常の読み方。プロジェクトの `.mcp.json` は Claude Code の承認に従う） | 止めない（`codex mcp list` も実行しない） |

* **`global_mcp` が真のとき**: 「薄いグローバル・自己完結型ローカル」原則の例外を、プロジェクトが `.reifu.jsonc` で明示的に選ぶ形にする。今の reifu と同じ読み方なので、`project_mcp` は使わない（検証では値の型だけを見る）。
* **`project_mcp` を既定で偽にする理由**: `--mcp-config` で渡したサーバーは Claude Code のプロジェクト MCP の承認（`enableAllProjectMcpServers` など）を経ずに起動するとみられ、リポジトリに置かれた `.mcp.json` のコマンドがランで自動的に動く。これは `permissions.allow_commands` による `Bash` の制限の外を通る経路なので、プロジェクトが `.reifu.jsonc` で明示的に選んだときだけにする。Codex も同じ設定で揃える（プロジェクトの `.codex/config.toml` のサーバーは、既定ではランで止める）。
* **一覧に入れる＝ランで使える**: Claude の `--tools` は使えるツールの範囲を絞るだけで、承認は与えない（承認は `--permission-mode acceptEdits` と `--allowedTools` で決まり、`acceptEdits` が自動で通すのは編集系だけ）。そのため reifu は、差し引いたあとの列挙のうち範囲つきで許可するもの（§2.1 の定数）を除いた名前を `--allowedTools` にも足し、`claude.implement`・`claude.review` に入れたツールがヘッドレスのランで確認待ちの拒否（`headless_auto_deny`）にならないようにする（§2.1）。
* **MCP のツールは reifu のランでは承認しない**: `project_mcp`・`global_mcp` を真にするとサーバーは起動するが、reifu は MCP のツール（`mcp__<server>__<tool>`）を `--allowedTools` に足さず、`runner.tools.claude.*` にも書けない（§2.0 の検証の形に合わないため）。承認は Claude Code の設定（利用者が自分で書いた `.claude/settings.json` の `permissions.allow` など。reifu が書き出す許可には入らない）に任せ、承認されていなければヘッドレスのランでは確認待ちで拒否される。MCP のツールをランで使わせる仕組みは本仕様の対象外とし、必要になったら別の仕様で扱う。拒否されたときの案内は §2.4。
* ツール名・機能名が実在するかは検証しない（エージェントの版で変わるため）。Claude に知らないツール名を渡したときの動きは Claude Code に任せる。Codex は §2.2 のとおり、今の版にある名前だけを渡す。
* `agents.overrides`（エージェントごとの設定の上書き）の対象にはしない（`runner` はエージェントごとの上書きの対象外のまま）。
* この設定はランの起動引数にだけ使い、`reifu sync` が書き出すエージェントの設定ファイル（`.claude/settings.json` など）には入れない。ドリフト検知の対象も増えない。

### 2.1 Claude の起動引数

組み込みの `claude` の引数を次の順にする（`internal/runner/agents.go` の `resolveAgent`）。

```text
claude -p --output-format stream-json --verbose
  [--permission-mode acceptEdits]          # 今と同じ（read-only では付けない）
  --tools <列挙>                           # 新規
  [--strict-mcp-config]                    # 新規（global_mcp が偽のとき）
  [--mcp-config .mcp.json]                 # 新規（global_mcp が偽、project_mcp が真で、プロジェクトに .mcp.json があるとき）
  --allowedTools [<承認する列挙>...] Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**)   # 承認する列挙は新規。固定の 2 件は今と同じ。最後に置く
  [Bash(git diff) ...]                     # 今と同じ（ResolveReviewer が --allowedTools の値の続きとして足す）
```

* **`--allowedTools` を最後に置く**: `ResolveReviewer` は `--allowedTools` の値の続きとして `Bash(git diff)` などを末尾に足す。`--tools` などをその後ろに置くと、足した値が `--tools` の値として読まれるため。
* **`--allowedTools` に足す列挙（承認する列挙）**: `--tools` の値（差し引いたあとの列挙）から、範囲つきで許可するツール `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` を除いた残りを、同じ順で 1 つずつ別の引数として、固定の 2 件（`Read(~/.cargo/...)`・`Read(~/go/pkg/mod/...)`）の前に置く。レビュー担当の `Bash(...)` は今と同じく最後に続く。
  * 範囲つきで許可するツールの集合は reifu の定数（設定にはしない）。素の名前で `--allowedTools` に入れると範囲の制限が外れるため除く: `Bash` はすべてのコマンドが通り `permissions.allow_commands`（`.claude/settings.json` の `Bash(...)`）の制限が効かなくなる。`Read`・`Edit`・`Write`・`NotebookEdit` はプロジェクトの外のパスまで通る。これらは今と同じく `acceptEdits`（作業ディレクトリの中の編集）・`.claude/settings.json` の許可・固定の `Read(...)`・レビュー担当の `Bash(...)` で承認する。
  * 例（既定値・書き込みあり・`network_access=true`）: `--tools Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit,WebSearch` と `--allowedTools Glob Grep Skill ToolSearch TaskStop WebSearch Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**)`。`network_access=false` なら `WebSearch` は `--tools` にも `--allowedTools` にも入らない（差し引いたものは承認もしない）。
  * 確認の要らないツール（`Glob`・`Grep` など）を足しても害はない（版によって確認の要否が変わっても、一覧に入れたものは使えるままにするため、要否で分けない）。
  * 利用者が `runner.tools` に足したツール（例: `Monitor`）も、範囲つきの定数に入らない限り同じく承認される（「一覧に足す＝ランで使える」。危ないツールを足すのは自己責任で、HOWTO に書く）。
* **`--tools` の値**: 役割に応じた `runner.tools.claude.implement` または `runner.tools.claude.review`（なければ既定値。§2.0）から、次を差し引いた残りをカンマ区切りの 1 つの引数にする。
  * 読み取り専用のとき（`sandbox.mode` が `read-only`、または読み取り専用のレビュー）: 書き込み系の `Edit`・`Write`・`NotebookEdit` を除く。
  * `sandbox.network_access` が偽のとき: ネットワーク系の `WebSearch`・`WebFetch` を除く。
  * 書き込み系・ネットワーク系の名前の集合は reifu の定数（設定にはしない。安全側の差し引きを利用者の一覧で外せないようにするため）。
  * 順序は設定（または既定値）の順のまま（テストと表示を安定させるため）。差し引いた結果が空なら、ランを始めずにエラーにする（例: 読み取り専用のレビューで一覧が `Edit` だけ）。エラーは `errEmptyToolScope` を包み、役割・設定キー（`runner.tools.claude.implement` など）・差し引いた理由（`sandbox.mode=read-only`・読み取り専用のレビュー・`sandbox.network_access=false`）を書く。
  * **最終レビューの事前解決**: 最終レビュー（`internal/runner/final_review.go`）は、`--fix` のランでも常に読み取り専用でレビュー担当を作り直す（`ResolveReviewer(root, cfg, reviewer, true)`）。そのため `prepare`（`runner.go`）は、`e.run.FinalReview` が真なら、フェーズのレビュー用の解決（`--fix` なら書き込みあり）に加えて、読み取り専用のレビュー担当も解決し、エラー（`errEmptyToolScope` を含む）ならランを始めずに返す（例: `--fix` で `review` が `["Edit"]` だと、フェーズのレビューは通るが最終レビューで空になるため、全フェーズを実装したあとではなく開始前に止める）。
  * **`reifu status` での扱い**: `status` はエージェントを起動しないので、差し引いて空でも「使えない」にしない。`resolveAgent` は空のときも実行ファイル名を含む `AgentCommand` を返したうえで `errEmptyToolScope` を包んだエラーを返し、`status`（`internal/runner/status.go` の `ResolveAgent` の呼び出し）は `errors.Is(err, errEmptyToolScope)` のときは返されたコマンドで実行ファイルを探し、ほかのエージェントと同じく表示する（`model.AgentStatus` の形は変えない。理由はランの開始時のエラーで出る）。
  * 既定値には `Agent`・`Task`（サブエージェント。今の Claude Code では `Agent`、古い版では `Task`）・`Monitor`・`Cron*`・`ScheduleWakeup`・`PushNotification`・`RemoteTrigger`・`SendMessage`・`ListAgents`・`EnterWorktree`・`ExitWorktree` などを入れない。利用者が設定で足すことはできる（自己責任。HOWTO に危ないものを書く）。
* **`--mcp-config .mcp.json`**: `global_mcp` が偽で `project_mcp` が真のときだけ、プロジェクトルートの `.mcp.json` を `os.Lstat` で見て、通常のファイルのときだけ付ける（シンボリックリンク・ディレクトリ・ないときは付けない）。`project_mcp` が偽（既定）なら `.mcp.json` を見ない。値はルートからの相対パス `.mcp.json`（エージェントの作業ディレクトリはルート）。
* 対象は組み込みの `claude` を使うすべての呼び出し（`run` の実装・レビュー・修正・最終レビュー、`feature`、`spec review`、`lessons extract`）。引数は `resolveAgent` で作る。
* **ルートを引数で渡す**: `model.ReifuConfig` はプロジェクトルートを持たないので、`.mcp.json` の確認に使うルートは引数で渡す。シグネチャを `ResolveAgent(root string, cfg model.ReifuConfig, name string)`・`ResolveReviewer(root string, cfg model.ReifuConfig, name string, readOnly bool)`・`resolveAgent(root, cfg, name, readOnly)` に変え、呼び出し元をすべて直す: `runner.go`（`prepare`）・`final_review.go`・`feature.go`・`spec_review.go`・`lessons_extract.go`・`status.go`、および既存のテスト（`internal/runner/runner_test.go`・`instructions_test.go` など）。ルートは各実行が持つプロジェクトルート（`e.Root`・`opts.Root` など。`status` は表示するルート）を渡し、プロセスの作業ディレクトリを基準にしない（`.mcp.json` を見る場所がプロジェクトの外にずれないため）。ルートが空の呼び出しは作らない。
* **`--dry-run`**: Claude の引数は外部プロセスを起動せずに作れるので、dry-run の計画（`RunPlan`・`FeaturePlan` の `agent.argv`、`--json` の出力を含む）にも実際と同じ `--tools`・`--strict-mcp-config`・`--mcp-config`・`--allowedTools`（承認する列挙を含む）が出る。

### 2.2 Codex の起動引数

組み込みの `codex` の引数の、`-` の前に次を足す。

```text
codex exec -s <mode> -c sandbox_workspace_write.network_access=<bool> -c approval_policy="<policy>"
  [--disable <feature>]...                          # 新規
  [-c mcp_servers.<name>.enabled=false]...          # 新規
  -
```

* **止める機能の一覧**: `runner.tools.codex_disable`（なければ既定値。§2.0）。
* **今の Codex にある機能だけを渡す**: `codex features list` を実行し、各行の最初の列（空白で区切った 1 つ目）を機能名の集合とする。上の一覧のうち集合にある名前だけを `--disable` で渡す（段階が `removed` でも集合にあれば渡してよい）。集合にない名前は渡さない（渡すと Codex が起動しないため）。
* **MCP**（`runner.tools.global_mcp` が偽のときだけ。§2.0 の表）: `codex mcp list --json` を実行し、配列の各要素の `name` と `enabled` を得る。`enabled` が真のサーバーを `-c mcp_servers.<name>.enabled=false` で止める。ただし `project_mcp` が真なら、プロジェクトの `.codex/config.toml` で定義したサーバーは止めない（`project_mcp` が偽なら `.codex/config.toml` を読まない）。
  * プロジェクトで定義したサーバーの判定（`project_mcp` が真のときだけ）: `.codex/config.toml` を次の手順で読む。親ディレクトリ（`<root>/.codex`）を `fsx.ValidateWithinRoot` で確かめ、最後の要素を `os.Lstat` で見て通常のファイルのときだけ開く（リンク・ディレクトリ・ないときは「定義なし」として扱い、警告しない）。読み込みは上限（1 MiB）までで、超えたら「読めない」として定義なしで扱い、警告の 1 行を出す。各行を見て、`[mcp_servers.<name>]` の形の表見出し（前後の空白は無視、`<name>` は `[A-Za-z0-9_-]+`）にある名前の集合とする。引用符付きの名前などそれ以外の形は判定しない（止める側に倒れる。プロジェクトのサーバーを止めても危なくはない）。
  * `name` が `[A-Za-z0-9_-]+` でないサーバーは `-c` に渡さず、警告の 1 行を出す（TOML のキーの解釈を変えさせないため）。
* **調べる時と回数**: 組み込みの `codex` を使う実行（`run`・`feature`・`spec review`・`lessons extract`）で、Codex の実行ファイルのパスを解決した直後に 1 回だけ調べ、その実行の中では同じ引数を使う。作業ディレクトリはプロジェクトルート。調べるには解決したパスが要るので、パスを解決する前（`run` の `prepare` など）では調べない。各入口の位置:
  * `run`: `preflight`（`runner.go`）で `lookPath` が `e.implementPath`・`e.reviewPath` を決めた後。調べるのは、その再開の手順で実装担当・レビュー担当が要る（`needsImplementer`・`needsReviewer`。最終レビューが残っているときを含む）と判断され、そのエージェントが組み込みの `codex` のときだけ。実装担当とレビュー担当の両方が Codex なら、先に解決したパスで 1 回だけ調べて両方に当てる。Codex の実行ファイルが見つからないときは今と同じく `preflight` が失敗し、調べない。Codex を使わない再開（コミットの手順からの再開など）では子プロセスを起動しない。dry-run は `preflight` の前に戻るので調べない。
  * `feature`: `DryRun`（または完了済み）で戻る分岐より後、`lookPath` が `f.implementPath`・`f.reviewPath` を決めた後（`feature.go`）。
  * `spec review`: `DryRun` で戻る分岐より後、`lookPath` が `s.implementPath`・`s.reviewPath` を決めた後（`spec_review.go`）。
  * `lessons extract`: `runLessonsJobs`（`lessons_extract.go`）の中で、`lookPath` の後、ジョブを回すループの前。警告は `runLessonsJobs` が `result.Warnings` に集める `Diagnostics` へ出す（`--json` の `warnings` に載る）。`opts.DryRun` で戻る分岐は `runLessonsJobs` より前なので、dry-run では調べない。
  * 調べた引数は実行の状態（例: `run` の `execution` の項目）に持ち、`resolveAgent` が作った組み込みの `codex` の `AgentCommand` に当てる関数（例: `withCodexScope(agent, args)`。カスタムのエージェント・`codex` 以外には何もしない）で、`-` の前に差し込む。agy の `--settings`（`withAgySettings`）と同じ形にする。
  * `run` では、`prepare` で解決した実装担当・レビュー担当に加えて、**最終レビュー**（`internal/runner/final_review.go` の `reviewRun`）で作り直すレビュー担当にも、`withAgySettings` を当て直すのと同じ位置で同じ引数を当てる（最終レビューは `ResolveReviewer` で作り直すため、当て直さないと `--disable`・`-c mcp_servers...` が抜ける）。最終レビューのために調べ直さない。
  * `--resume` でランを再開したときは、再開した実行の開始時に調べ直す（ラン記録に保存しない。Codex の版が変わっていても今の版に合う引数にするため）。
* **`--dry-run` では調べない**: `run`・`feature`・`spec review`・`lessons extract` の `--dry-run` は `codex features list`・`codex mcp list` を実行しない（dry-run は外部のエージェントを起動しない契約のため。上の「調べる時と回数」の位置はどれも dry-run で戻る分岐より後にある）。dry-run の計画（`RunPlan`・`FeaturePlan` の `agent.argv`、`--json` の出力を含む）の Codex の引数は、調べて足す部分（`--disable`・`-c mcp_servers.<name>.enabled=false`）を含まない今と同じ引数のままにする。警告も出さない（`--json` の `stdout` は JSON だけのまま）。
* **子プロセスの起動**: シェルを通さず、固定の引数（`features list`、`mcp list --json`）で起動する。実行ファイルは組み込みの `codex` を起動するときと同じく解決したパスを使う。環境はエージェントと同じ `agentEnvironment` を使う。標準入力は空。打ち切りは 10 秒（`context.WithTimeout`。上限は差し替えられるようにする）。
* **読み込みの上限**: 標準出力は 1 MiB まで読み、超えたら「読めない」として扱う（その部分の引数を足さず警告）。標準エラーは理由の表示に使う分だけ（先頭の短い範囲）を残し、警告には 1 行に切り詰めて出す。
* **調べるのに失敗したとき**（起動できない・非ゼロ終了・10 秒で打ち切り・出力が上限を超える・出力を読めない）: その部分（機能または MCP）の引数を足さずに続け、標準エラーに `warning: could not inspect codex <features|mcp servers>: <理由>` を 1 行出す。ランは止めない（止めるとエージェントの版の違いで reifu が使えなくなるため）。
* `reifu status` などの、エージェントを起動しない表示では調べない（今と同じ引数を表示する）。
* テストでは起動を差し替える（引数を受け取り、標準出力とエラーを返す関数の項目。打ち切りは差し替えた関数が `context.DeadlineExceeded` を返す形で、実時間を待たずに確かめる）。結合テストは偽の `codex` スクリプトを使う。

### 2.3 agy

変えない（§1.2）。拒否は §2.4 で扱う。

### 2.4 権限エラーの救済と案内

* **救済の条件（今の Claude と同じ。agy に広げる）**: エージェントの権限エラー（Claude: 確認が要って拒否されたツールがある。agy: `denied_actions` または `headless_auto_deny` の拒否がある）のとき、次の両方を満たせば警告の 1 行を出して失敗にせず、承認済みのゲートへ進む。満たさなければ今と同じく失敗にする。
  1. ゲート（`workflow.gate_steps`）が空でない。
  2. 実装・修正のステップで `REIFU_IMPLEMENT: complete` を報告した、または `--fix` のレビューで `REIFU_REVIEW: pass` を報告した。
* 実装は、Claude と agy の権限エラーを同じ型（例: `agentPermissionError`。エージェント名・拒否されたコマンド・拒否されたツールを持つ）で表し、`steps.go` の判定を両方に効かせる。
* **救済する agy の状態**: agy の出力の判定は、`status` が `SUCCESS` でないことを拒否より先に見る（`agy_output.go`）。救済するのは、`status` が `SUCCESS` で、パーサーが返したエラーが権限エラーの型だけのとき。`status` が失敗なら、拒否があっても救済しない（今と同じく失敗）。
* **`spec review` の救済は Claude のまま**: `spec review` の既存の救済（`soleClaudePermissionError`。拒否されたのが決まった読み取りのコマンドなら reifu が代わりに確かめる）は、型をまとめたあともエージェント名が `claude` の権限エラーにだけ当てる。agy の権限エラーでは `spec review` は救済しない（今と同じ）。
* **案内を分ける**: 拒否されたものを、コマンド（Claude の `Bash`、agy の `run_command` などシェルのコマンド）とツール（それ以外）に分ける。
  * コマンド: 今と同じく「`permissions.allow_commands` に足して `reifu run --resume`」と案内する。
  * ツール: `allow_commands` を案内しない。「`<tool>` は reifu のランでは使えません。使わせるなら `.reifu.jsonc` の `runner.tools.claude.implement`（レビューのステップでは `runner.tools.claude.review`）に足してください（仕様 041）」と書く（agy では `runner.tools` が効かないため、後半を付けない）。カスタム起動の Claude には一覧が適用されないので、一覧の代わりに `runner.agents.claude` の起動引数の確認を案内する。組み込み起動では §2.1 のとおり一覧に足したツールは `--allowedTools` でも承認されるので、この案内に従えば次のランで使える。
  * Claude で拒否されたのが MCP のツール（名前が `mcp__` で始まる）なら、`runner.tools` も `allow_commands` も案内せず、「MCP のツール `<tool>` は reifu のランでは承認されません。使わせるなら Claude Code の設定（`.claude/settings.json` の `permissions.allow`）で承認してください（仕様 041）」と書く（§2.0。`runner.tools` には書けないため）。
  * ただし Claude で拒否されたツールが範囲つきで許可するもの（§2.1 の定数の `Read`・`Edit`・`Write`・`NotebookEdit`）なら、一覧に足しても範囲の外の操作は承認されないので、`runner.tools` を案内せず「`<tool>` のこの操作（プロジェクトの外や保護されたパスなど）は reifu のランでは許可されません」と書く。
  * ラン終了時の `Denied commands` の一覧（`runner.go`）も、コマンドとツールで分けて出す。ツールの一覧には `allow_commands` の案内を付けない。
  * イベント（`--stream-json`）とラン記録の `denied_commands` の形は変えない（互換性のため。ツール名も今と同じくそこに入る）。

### 2.5 互換性・セキュリティ

* `.reifu.jsonc` には省略できる `runner.tools` が増えるだけで、既存の設定はそのまま読める（書かなければ既定値）。`.reifu.state.json`・ラン記録の形は変えない。
* Claude で、今まで使えた組み込みのツールのうち列挙しないものは、ランで使えなくなる（意図した変更）。MCP は、既定ではグローバルのものもプロジェクトのもの（Claude の `.mcp.json`・Codex の `.codex/config.toml`）もランで使えなくなる（意図した変更）。プロジェクトで定義したサーバーを使うなら `runner.tools.project_mcp` を真にし、グローバルのものも使うなら `runner.tools.global_mcp` を真にする。
* **`project_mcp` を真にしたときの承認**: Claude には `--mcp-config .mcp.json` を渡すため、`.mcp.json` のサーバーは Claude Code のプロジェクト MCP の承認を経ずにランで起動する（今の reifu では Claude Code の通常の承認に従う。意図した変更として ADR-033・HOWTO に書く）。`.mcp.json` のコマンドは `permissions.allow_commands` の制限の外で動くので、`project_mcp` は `.mcp.json` の中身を信頼するプロジェクトだけが真にする。Codex の `.codex/config.toml` は今と同じく Codex のプロジェクトの信頼に従う。
* Codex を調べる子プロセスは、エージェントと同じ環境・作業ディレクトリで、固定の引数で起動し、出力と設定ファイルの読み込みに上限を設ける（§2.2）。
* Codex の調べた結果（機能名・サーバー名）は引数にだけ使い、ログには止めた名前だけを出す（サーバーのコマンドや環境変数は出さない）。

### 2.6 文書

* `docs/design/02_data_modeling.md`: `.reifu.jsonc` のスキーマの説明に `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`・`project_mcp`、既定値・検証・役割の対応・差し引き・MCP の 3 つの状態）を足す。§4.4 の既定エージェントコマンド一覧: Claude（`--tools`・`--strict-mcp-config`・`--mcp-config`・`--allowedTools` を含む今の引数）と Codex（`--disable`・`-c mcp_servers.<name>.enabled=false`、dry-run では足さないこと）の行を直す。§2.4 の救済の条件を書く。
* `docs/adr/033_agent_tool_scope.md`: Claude は役割ごとの列挙（許可の一覧。`--tools` で範囲を絞り、範囲つきで許可する `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` を除いた列挙を `--allowedTools` にも足して承認も一覧で決める。`--tools` だけでは承認されず確認の要るツールがヘッドレスで拒否されるため）、Codex は調べたうえでの止める一覧（dry-run では調べない）、MCP は既定でグローバルもプロジェクトも止める（`project_mcp`・`global_mcp` で明示的に例外にできる。`project_mcp` では `.mcp.json` が Claude Code の承認を経ずに起動することを意図した変更として書く）、安全側の差し引きと救済の条件は設定にしない、MCP のツールは承認しない（`project_mcp`・`global_mcp` で起動したサーバーのツールの承認は Claude Code の設定に任せる）、agy は対象外、救済はゲートを条件にする（agy は `status` が `SUCCESS` のときだけ。`spec review` の救済は Claude のまま）、の判断と、採らなかった案（`--disallowedTools` で 1 つずつ止める・`-c 'mcp_servers={}'`・`codex exec --ignore-user-config`・Monitor を許可する・既定で `--mcp-config .mcp.json` を渡す）と理由。
* `HOWTO.md`: ランのエージェントが使えるツールと MCP、`runner.tools` で一覧を変える方法（足すと危ないツールの例。`Agent`・`Monitor` など）、プロジェクトで MCP を使う方法（`project_mcp` を真にする。Claude の `.mcp.json` は承認を経ずに起動するので、中身を信頼できるときだけ）、一覧に入れたツールは承認もされる（`--allowedTools` に足される。`Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` は除き、今と同じ範囲で承認される）こと、ツールが拒否されたときの案内（拒否されたツールを使わせたいなら `runner.tools.claude.implement` または `review` に足す。範囲つきのツールの範囲の外の操作は足しても使えない）、`global_mcp` を真にしたときの影響、MCP のツール（`mcp__...`）は reifu のランでは承認しないこと（`runner.tools` には書けず、使わせるなら Claude Code の設定で承認する）、dry-run の Codex の引数に調べて足す部分が出ないこと。
* ADR-033 の判断に、一覧を `.reifu.jsonc` で変えられるようにし、テンプレートには書き出さないことと、その理由を含める。

## 3. テスト設計

| ID | 確かめること | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T0 | `runner.tools` の既定値と検証: ないとき・キーがないときは既定値（`implement` と `review` は別々に既定値に戻る）、`claude.implement`・`claude.review` の空配列・不正な名前・重複はエラー、`codex_disable` の空配列は可・不正な名前と重複はエラー、`global_mcp`・`project_mcp` の既定は偽、エラーに要素の位置が出る、JSON の読み書きで省略が保たれる | `internal/model/run_state_test.go`（または `config_test.go`） | `TestRunnerToolsDefaultsAndValidate` | 単体（表駆動） |
| T1 | Claude の引数: `--tools` の列挙（既定値・設定した一覧、実装する側は `implement`・レビューする側は `review` を使う、書き込みあり・読み取り専用・ネットワークの有無での差し引き、差し引いて空なら `errEmptyToolScope` を包んだエラーで理由と設定キーが出る）、`global_mcp` が偽なら `--strict-mcp-config` があり真ならない、`--allowedTools` が最後でレビューの `Bash(...)` がその後に続く、`--allowedTools` の承認する列挙（列挙した `WebSearch`・`Skill`・設定で足した `Monitor` は入る、`network_access=false` で差し引いた `WebSearch`・読み取り専用で差し引いた `Edit` は入らない、`Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` は書き込みありでも素の名前では入らない、固定の 2 件の前に列挙の順で並ぶ）、カスタムのエージェントは変わらない。`reifu status` は差し引いて空の設定（`sandbox.mode=read-only` で `implement` が `["Edit"]`）でも claude の実行ファイルがあれば使える扱いにする。`--fix` で最終レビューが有効なランで `review` が `["Edit"]` なら、フェーズを実装する前（`prepare`）に `errEmptyToolScope` で止まり、偽の `claude` が一度も呼ばれない（対照: 最終レビューなしの `--fix` では止まらない） | `internal/runner/agents_test.go`・`internal/runner/runner_test.go`（`TestInspectStatus*` の隣） | `TestResolveAgentClaudeToolScope`・`TestInspectStatusClaudeEmptyToolScope`・`TestRunFixFinalReviewEmptyToolScopeStopsBeforeStart` | 単体（表駆動）・結合（偽の `claude` の呼ばれた回数） |
| T2 | `global_mcp` が偽、`project_mcp` が真で `.mcp.json` が通常のファイルのときだけ `--mcp-config .mcp.json`（`project_mcp` が偽（既定）・ない・ディレクトリ・シンボリックリンク・`global_mcp` が真では付かない。`project_mcp` が偽でも `--strict-mcp-config` は付く） | `internal/runner/agents_test.go` | `TestClaudeProjectMCPConfig` | 単体（一時ディレクトリ） |
| T3 | Codex の調べた結果から引数を作る: 一覧（既定値・設定した一覧・空の一覧）のうちある機能だけ `--disable`、`removed` も可、ない名前は渡さない、`project_mcp` が偽ならプロジェクトのサーバーも止めて `.codex/config.toml` を読まない、真ならプロジェクトのサーバーは止めない、`enabled` が偽のものは止めない、`global_mcp` が真なら MCP を調べず止めない、不正な名前は渡さず警告。境界: 出力が 1 MiB を超える・`.codex/config.toml` が 1 MiB を超える（足さない/定義なし＋警告）、`.codex/config.toml` がリンク・ディレクトリ・`.codex` がルートの外を指すリンク（定義なし。リンクを作れない環境ではそのケースを飛ばす理由をコメントに書く）。失敗: 起動の失敗・非ゼロ終了・打ち切り（差し替えた起動の関数が `context.DeadlineExceeded` を返す）では足さずに警告。起動の関数が受け取る引数が固定で、環境が `agentEnvironment` と同じ | `internal/runner/agents_test.go`（または新しい `codex_scope_test.go`） | `TestCodexScopeArgs`・`TestCodexScopeProbeBounds` | 単体（出力の文字列・差し替えた起動の関数・一時ディレクトリ） |
| T4 | 実行の開始時に 1 回だけ調べ、実装・レビュー・**最終レビュー**の Codex に同じ引数（`--disable`・`-c mcp_servers.<name>.enabled=false`）が渡る（最終レビューのために調べ直さない）。`run --dry-run`・`feature --dry-run`・`spec review --dry-run`・`lessons extract --dry-run` では調べず（偽の `codex` の呼ばれた回数が 0）、計画の `agent.argv` に `--disable`・`-c mcp_servers` が入らない。dry-run でない `feature`・`spec review`・`lessons extract` でも、偽の `codex` が受け取ったエージェントの引数に `--disable` が入り、調べたのが 1 回（表駆動で 1 本にまとめてよい）。`run` で Codex を使わない手順からの再開（コミットの手順など）では調べない。`lessons extract --json` で調べるのに失敗したときの警告が `warnings` に載る | `internal/runner/runner_test.go`（`run`・`feature`・`spec review`）・`internal/runner/lessons_test.go`（`lessons extract`） | `TestRunCodexScopeProbedOnce`・`TestDryRunDoesNotProbeCodex`・`TestLessonsExtractDryRunDoesNotProbeCodex`・`TestCodexScopeAppliedAtEntries` | 結合（偽の `codex` スクリプトが受け取った引数と呼ばれた回数を記録） |
| T5 | agy の権限エラー: ゲートがあり `complete` なら警告してゲートへ進む、ゲートが空なら失敗、`incomplete` なら失敗、`status` が `SUCCESS` でなく拒否もあるなら失敗（救済しない）。対照: `spec review` で agy の権限エラーは救済しない（Claude の決まった読み取りのコマンドの拒否は今と同じく救済する） | `internal/runner/runner_test.go` | `TestAgyPermissionDenialWithGate` | 結合（偽の agy の `stream-json`） |
| T6 | 案内を分ける: Claude で `Monitor` が拒否されたら `allow_commands` を案内せず `runner.tools.claude.implement`（レビューのステップでは `review`）に足す案内を出す、`Read` などの範囲つきのツールが拒否されたら `runner.tools` も案内しない、`mcp__x__y` が拒否されたら `runner.tools` も `allow_commands` も案内せず MCP の専用の文言を出す、`Bash` のコマンドなら `allow_commands` を案内する、ラン終了時の一覧がコマンドとツールに分かれる、`denied_commands` の形は今と同じ | `internal/runner/claude_output_test.go`・`runner_test.go` | `TestDenialAdviceSplitsToolsAndCommands` | 単体・結合 |

* **ケース**: 正常系（列挙・止める）、異常系（調べるのに失敗・不正なサーバー名・知らない機能名）、境界（`.mcp.json` がリンク・ディレクトリ、ゲートが空）、セキュリティ回帰（リンクを辿らない、`-c` に不正な名前を渡さない、ログにサーバーの中身を出さない）。
* **差し替えるもの**: 外部プロセス（偽の `claude`・`codex`・`agy` スクリプト、既存の補助関数を使い回す）、Codex を調べる起動（関数を差し替えるか偽のスクリプト）、ファイルシステム（一時ディレクトリ）。調べる処理の 10 秒の打ち切りは、単体テストでは差し替えた起動の関数が `context.DeadlineExceeded` を返す形で確かめ、実時間を待たない。
* **文書の一致**: 受け入れ基準「`docs/design/02`・ADR-033・`HOWTO.md` が本仕様と一致する」は自動テストにしない。Phase 53 のタスク 4（文書の照合）で、3 つの文書を §2 と読み比べて確かめる。
* **手動確認（M1）**: 実際の Claude Code・Codex の版で引数が受け付けられ、ツールと MCP が絞られること、`.mcp.json` の未承認のサーバーが既定のランで起動しないことは、自動テストでは確かめられない（偽のスクリプトを使うため）。§5 の手順で確かめる。

## 4. 受け入れ基準

- [x] `.reifu.jsonc` の `runner.tools` で Claude のツール（役割ごと）・Codex の止める機能・グローバルとプロジェクトの MCP を使うかを変えられ、書かなければ既定値を使い、不正な値は検証で止まる（T0）。
- [x] Claude の組み込みのツールが、設定（または既定値）から役割（書き込みあり・読み取り専用）とネットワークの設定に応じて差し引いた列挙だけになる。差し引いて空ならランは理由つきで始まる前に止まり（`--fix` のランで最終レビューの読み取り専用のレビュー担当だけが空になる場合を含む）、`reifu status` は使えない扱いにしない（T1）。
- [x] Claude は既定ではグローバルとプロジェクトのどちらの MCP も読まない（`--strict-mcp-config` だけ）。`project_mcp` が真ならプロジェクトの `.mcp.json`（通常のファイル）だけを読み、`global_mcp` が真なら今と同じ読み方になる（T1・T2）。
- [x] 実装する側とレビューする側で、Claude のツールの一覧を別々に設定できる（T0・T1）。
- [x] レビュー担当の `Bash(...)` の許可が今と同じく効く（T1）。
- [x] Claude の一覧に入れたツール（範囲つきの `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` を除く）は `--allowedTools` でも承認され、差し引いたものは承認されない（T1・M1）。
- [x] Codex は、止める一覧のうち今の版にある機能だけを止め、知らない機能名で起動しなくなることがない。実行の開始時に 1 回だけ調べ、実装・レビュー・最終レビューに同じ引数が渡る（T3・T4）。
- [x] Codex は、既定では有効な MCP サーバーをすべて止め、`project_mcp` が真ならプロジェクトで定義していないものだけを止める（T3）。
- [x] Codex を調べるのに失敗しても（打ち切り・出力や設定ファイルが上限を超える場合を含む）ランは止まらず、警告が出る（T3）。
- [x] `run`・`feature`・`spec review`・`lessons extract` の `--dry-run` では Codex を調べず、計画の Codex の引数は調べて足す部分を含まない。dry-run でないときは、どの入口でも実行ファイルのパスを解決した後に 1 回だけ調べて引数が当たり、Codex を使わない再開では調べない（T4）。
- [x] agy の権限エラーは、`status` が `SUCCESS` で、ゲートがあって完了を報告したときだけ警告にしてゲートへ進み、それ以外は今と同じく失敗する。`spec review` の救済は Claude のままで agy には広がらない（T5）。
- [x] ツールの拒否に `allow_commands` を案内せず、`runner.tools` に足す案内（範囲つきのツールと MCP のツールでは出さない。MCP のツールには専用の文言）を出す。コマンドの拒否には今と同じく案内する（T6）。
- [x] `docs/design/02`・ADR-033・`HOWTO.md` が本仕様と一致する（Phase 53 のタスク 4 の文書の照合で確かめる）。
- [x] 実際の Claude Code と Codex で、引数が受け付けられ、ツールと MCP が絞られることを手動で確かめた（M1）。

## 5. 手動確認の手順

### M1

1. reifu を本ブランチからビルドする。以下の各ランでは同じ 1 フェーズを `--phase <フェーズ名> --force --no-review` で指定する。設定・プロンプトの変更は実行前に一時プロジェクトでコミットする。
2. 一時プロジェクト（`go-cli`、Git の最初のコミット済み）で `reifu run --dry-run --json --agent claude` を実行し、表示された Claude の引数に `--tools`・`--strict-mcp-config` があり、`--mcp-config` がないこと、`--allowedTools` に承認する列挙（既定値なら `Glob`・`Grep`・`Skill`・`ToolSearch`・`TaskStop`、`network_access=true` なら `WebSearch` も）が固定の 2 件の前に入り、素の `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` が入らないことを確かめる。続けて `reifu run --dry-run --json --agent codex` を実行し、Codex の引数に `--disable`・`-c mcp_servers` が入らないこと（dry-run では調べない）と、警告が出ないことを確かめる。
3. 一時プロジェクトのルートに、起動すると一時プロジェクトの中に目印のファイル（例: `mcp-started.txt`）を作り、確認用の無害なツールを 1 つ返す MCP サーバーを定義した `.mcp.json` を置き、Claude Code でこのプロジェクトの MCP を承認しないまま、1 フェーズだけのプロンプトで `reifu run --agent claude` を実行する。`.reifu.jsonc` の `sandbox.network_access` は真にしておき、プロンプトでは `WebSearch` で何か 1 件を検索することと、`Skill` を 1 回呼ぶこと（実行できる無害なスキルを一時プロジェクトに用意する）を指示する。reifu の実装ログは整形済みなので、実行前にテスト用の `claude` ラッパーを PATH の先頭に置く。引数・stdin を実際の Claude にそのまま渡し、stdout をランごとにプロジェクト外の一時ファイルにも複写して、元の stdout・終了コードを reifu に返す。`runner.agents` は上書きしない。取得した生の `stream-json` の `system` / `init` で、`tools` が `--tools` の列挙どおり（列挙にない `Monitor`・`Agent` などがない）で `mcp_servers` が空であること、目印のファイルができないこと（未承認の `.mcp.json` のサーバーが既定のランで起動しないこと）を確かめる。さらに、生の `assistant` メッセージの `tool_use` に `WebSearch`・`Skill` の両方があることを確認し、取得した `result` の `permission_denials` に `WebSearch`・`Skill` の拒否がないこと（列挙したツールを実際に呼ばせても承認されること）を確かめる。拒否が出たら、`--allowedTools` に足した名前と拒否された名前を記録する。
4. 手順 3 のプロジェクトで `.reifu.jsonc` の `runner.tools.project_mcp` を真にして `reifu run --dry-run --json --agent claude` を実行し、引数に `--mcp-config .mcp.json` が入ることを確かめる（実際に起動するかは ADR-033 に書いた想定のとおりかを見るため、実行してよい環境でだけ `reifu run` を行い、目印のファイルの有無を記録する。そのときプロンプトで MCP のツールを 1 回呼ばせ、`permission_denials` に `mcp__` の拒否が出るか（§2.0 のとおり承認されないか）と、出たときの案内の文言を記録する）。確認後は `.mcp.json` と目印を取り除き、手順 5 の前に設定を既定に戻して一時プロジェクトでコミットする。
5. 同じプロジェクトで、実際の Codex に引数・stdin・stdout・終了コードを引き継ぐテスト用の `codex` ラッパーを PATH の先頭に置く。実行前に実体のパスを解決しておき、ラッパーは `exec` の引数だけをプロジェクト外に記録する。`reifu run --agent codex` を実行し、Codex が完走して `warning: could not inspect codex` が出ないことを確かめる。実体の `codex features list` にある停止対象に `--disable <機能名>` が、有効な MCP サーバーに `-c mcp_servers.<名前>.enabled=false` が渡ったことを記録する。
6. 手元の Codex に MCP サーバーがない場合、手順 5 の MCP の部分は「サーバーなし」と記録する（グローバル設定を書き換えて足さない）。

### M1 の結果（2026-12-12）

環境: Windows 11、reifu `d19ad9c`（main）、Claude Code 2.1.332、Codex CLI 0.172.0。一時プロジェクトは `go-cli`。ラッパーは Go で書いた `claude.exe`・`codex.exe` を PATH の先頭に置いた。

* **手順 2（dry-run）**: Claude の引数は `--tools Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit,WebSearch`・`--strict-mcp-config` で、`--mcp-config` はなかった。`--allowedTools` は `Glob`・`Grep`・`Skill`・`ToolSearch`・`TaskStop`・`WebSearch` の後に固定の 2 件が続き、素の `Bash`・`Read`・`Edit`・`Write`・`NotebookEdit` はなかった。Codex の引数に `--disable`・`-c mcp_servers` はなく、Codex を調べた警告もなかった。
* **手順 3（Claude の実ラン）**: `system` / `init` の `tools` は `--tools` の 11 件と一致し、余分なツールはなかった。`mcp_servers` は空で、目印のファイルはできなかった。`tool_use` に `ToolSearch`・`Skill`・`WebSearch` があり、`permission_denials` は空だった。一時プロジェクトは未信頼で、Claude Code は `.claude/settings.json` の `permissions.allow` を無視すると表示したため、承認は `--allowedTools` によるものと確かめられた。
* **手順 4**: `project_mcp` を真にした dry-run で、引数に `--mcp-config .mcp.json` が入った。実ランは行っていない。
* **手順 5（Codex の実ラン）**: Codex は引数を受け付けて最後まで返答し、`warning: could not inspect codex` は出なかった。`codex features list` にある停止対象の 11 件（`computer_use`・`browser_use`・`browser_use_external`・`browser_use_full_cdp_access`・`in_app_browser`・`image_generation`・`apps`・`plugins`・`remote_plugin`・`multi_agent`・`sleep_tool`）すべてに `--disable` が渡った。
* **手順 6**: `codex mcp list --json` は `[]` だったため、MCP は「サーバーなし」。
* **M1 の範囲外で見つかったこと**: Codex のフェーズは `REIFU_IMPLEMENT: incomplete` で止まった。原因は二つ。一つは、Codex に `Skill` ツールがないこと（確認用のプロンプトが Claude 向けだったため）。もう一つは、`workspace-write` の sandbox の中で `reifu hook verify` の `go vet` が Go のビルドキャッシュ（`%LOCALAPPDATA%\go-build`）を開けず、Access is denied で失敗したこと。後者は別の課題として扱う。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `51_agent_tool_scope.md` | `runner.tools` の設定（全キーの型・既定値・検証）、`ResolveAgent`・`ResolveReviewer` へのルートの引数の追加と呼び出し元の変更、Claude の `--tools`・`--allowedTools` の承認する列挙・MCP、最終レビューの事前解決、`reifu status` の扱い（Codex の引数は変えない） | full（固定） | T0〜T2 |
| `52_codex_tool_scope.md` | Codex の機能と MCP を調べて止める（`withCodexScope`、`run`・最終レビュー・`feature`・`spec review`・`lessons extract` への組み込み、dry-run では調べない） | full（固定） | T3・T4 |
| `53_permission_denials_and_docs.md` | agy への救済の拡大、拒否の案内の分割（ツールは `runner.tools` に足す案内、範囲つきのツールは案内なし）、`docs/design/02`・ADR-033・`HOWTO.md`、文書の照合（受け入れ基準「文書が本仕様と一致する」の確認） | full（固定） | T5・T6・文書の照合・M1（手順を残す） |

* **分ける理由**: ステップの制限時間（`workflow.step_timeout`。本リポジトリでは未設定で既定の 30 分）に収めるため。Windows では `go test -count=1 ./internal/runner/` だけで数分かかる（仕様 040）。Phase 51 だけで Claude の起動引数の契約（設定・列挙・MCP・最終レビューの事前解決・`status`）が閉じ、Phase 52 は Codex の子プロセスと 4 つの入口への組み込みだけを扱う。
* Phase 51 の時点では、`codex_disable` は検証されるが Codex の引数にはまだ効かない（Phase 52 で効く）。Phase 51 だけを入れた状態でも既存の Codex の引数は変わらず、ランは今と同じく動く。
