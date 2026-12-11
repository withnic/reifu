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

* `.reifu.jsonc` の `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`）と、その既定値・検証（§2.0）。
* Claude: `--tools` で使える組み込みのツールを、実装する側とレビューする側で別々に列挙する。既定では `--strict-mcp-config` でグローバルの MCP を止め、プロジェクトの `.mcp.json` だけを読ませる（`global_mcp` で変えられる）。
* Codex: 止める機能のうち、今の Codex にあるものだけを `--disable` で止める。プロジェクトの `.codex/config.toml` で定義していない MCP サーバーを止める。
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
    "global_mcp": false
  }
}
```

* `model.RunnerConfig` に `Tools *RunnerTools`（`json:"tools,omitempty"`）を足す。`RunnerTools` は `Claude *ClaudeTools`（`implement`・`review`）、`CodexDisable`、`GlobalMCP *bool`。どのキーも「書かれていない」と「空」を区別する（ポインタ、または `nil` のスライスと空のスライスを分ける）。
* **既定値**: `runner.tools` がない、またはキーが書かれていないときは、上の値を既定値として使う（`model` の定数。`EffectiveClaudeTools(role)`・`EffectiveCodexDisable()`・`EffectiveGlobalMCP()` のような関数で取り出す）。`claude.implement` と `claude.review` は別々に既定値に戻る（片方だけ書いてよい）。
* **役割の対応**: `ResolveAgent`（`readOnly` なし）で作る Claude は `implement`、`ResolveReviewer` で作る Claude は `review` を使う。レビュー担当が読み取り専用か（`--fix` の有無）は §2.1 の差し引きで扱い、一覧は同じ `review` を使う。
* **検証**（`RunnerConfig.Validate`。`reifu sync`・`reifu run` などの既存の検証の経路で効く）:
  * `claude.implement`・`claude.review`: 書かれているなら空の配列は不可（`--tools ""` はツールがなくなり、エージェントが何もできないため。既定値に戻すにはキーを消す）。各要素は `^[A-Z][A-Za-z0-9]*$`（組み込みのツール名の形。`Bash(git *)` のような権限の書き方は不可。カンマ・空白・制御文字を含めない）。重複は不可。
  * `codex_disable`: 空の配列は可（何も止めない）。各要素は `^[a-z][a-z0-9_]*$`（Codex の機能名の形）。重複は不可。
  * `global_mcp`: 真偽値。
  * エラーは既存の `invalid("runner.tools.claude.review[2]", ...)` の形で、どの要素かが分かるように出す。
* **`global_mcp` が真のとき**: Claude に `--strict-mcp-config` と `--mcp-config` を付けない（今と同じく、グローバルとプロジェクトの MCP を Claude Code の通常の読み方で読む）。Codex の MCP サーバーを止めない（`codex mcp list` も実行しない）。「薄いグローバル・自己完結型ローカル」原則の例外を、プロジェクトが `.reifu.jsonc` で明示的に選ぶ形にする。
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
  [--mcp-config .mcp.json]                 # 新規（global_mcp が偽で、プロジェクトに .mcp.json があるとき）
  --allowedTools Read(~/.cargo/registry/src/**) Read(~/go/pkg/mod/**)   # 今と同じ。最後に置く
```

* **`--allowedTools` を最後に置く**: `ResolveReviewer` は `--allowedTools` の値の続きとして `Bash(git diff)` などを末尾に足す。`--tools` などをその後ろに置くと、足した値が `--tools` の値として読まれるため。
* **`--tools` の値**: 役割に応じた `runner.tools.claude.implement` または `runner.tools.claude.review`（なければ既定値。§2.0）から、次を差し引いた残りをカンマ区切りの 1 つの引数にする。
  * 読み取り専用のとき（`sandbox.mode` が `read-only`、または読み取り専用のレビュー）: 書き込み系の `Edit`・`Write`・`NotebookEdit` を除く。
  * `sandbox.network_access` が偽のとき: ネットワーク系の `WebSearch`・`WebFetch` を除く。
  * 書き込み系・ネットワーク系の名前の集合は reifu の定数（設定にはしない。安全側の差し引きを利用者の一覧で外せないようにするため）。
  * 順序は設定（または既定値）の順のまま（テストと表示を安定させるため）。差し引いた結果が空なら、ランを始めずにエラーにする（例: 読み取り専用のレビューで一覧が `Edit` だけ）。
  * 既定値には `Task`（サブエージェント）・`Monitor`・`Cron*`・`ScheduleWakeup`・`PushNotification`・`RemoteTrigger`・`SendMessage`・`ListAgents`・`EnterWorktree`・`ExitWorktree` などを入れない。利用者が設定で足すことはできる（自己責任。HOWTO に危ないものを書く）。
* **`--mcp-config .mcp.json`**: プロジェクトルートの `.mcp.json` を `os.Lstat` で見て、通常のファイルのときだけ付ける（シンボリックリンク・ディレクトリ・ないときは付けない）。値はルートからの相対パス `.mcp.json`（エージェントの作業ディレクトリはルート）。
* 対象は組み込みの `claude` を使うすべての呼び出し（`run` の実装・レビュー・修正・最終レビュー、`feature`、`spec review`、`lessons extract`）。`resolveAgent` で引数を作るので、呼び出し元は変えない。`resolveAgent` がルートを知らないため、`.mcp.json` の確認に使うルートを渡せるようにする（例: 引数を足す、または `cfg` から得る）。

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
* **MCP**（`runner.tools.global_mcp` が偽のときだけ）: `codex mcp list --json` を実行し、配列の各要素の `name` を得る。プロジェクトの `.codex/config.toml` で定義したサーバーは止めない。それ以外で `enabled` が真のものを `-c mcp_servers.<name>.enabled=false` で止める。
  * プロジェクトで定義したサーバーの判定: `.codex/config.toml`（ルート内の通常のファイル。`fsx` で確かめ、リンクは辿らない）の各行を見て、`[mcp_servers.<name>]` の形の表見出し（前後の空白は無視、`<name>` は `[A-Za-z0-9_-]+`）にある名前の集合とする。引用符付きの名前などそれ以外の形は判定しない（止める側に倒れる。プロジェクトのサーバーを止めても危なくはない）。
  * `name` が `[A-Za-z0-9_-]+` でないサーバーは `-c` に渡さず、警告の 1 行を出す（TOML のキーの解釈を変えさせないため）。
* **調べる時と回数**: 組み込みの `codex` を使う実行（`run`・`feature`・`spec review`・`lessons extract`）の開始時に 1 回だけ調べ、その実行の中では同じ引数を使う。作業ディレクトリはプロジェクトルート。
* **調べるのに失敗したとき**（起動できない・非ゼロ終了・10 秒で打ち切り・出力を読めない）: その部分（機能または MCP）の引数を足さずに続け、標準エラーに `warning: could not inspect codex <features|mcp servers>: <理由>` を 1 行出す。ランは止めない（止めるとエージェントの版の違いで reifu が使えなくなるため）。
* `reifu status` などの、エージェントを起動しない表示では調べない（今と同じ引数を表示する）。
* 外部プロセスはシェルを通さず、固定の引数で起動する。テストでは起動を差し替える（偽のスクリプト）。

### 2.3 agy

変えない（§1.2）。拒否は §2.4 で扱う。

### 2.4 権限エラーの救済と案内

* **救済の条件（今の Claude と同じ。agy に広げる）**: エージェントの権限エラー（Claude: 確認が要って拒否されたツールがある。agy: `denied_actions` または `headless_auto_deny` の拒否がある）のとき、次の両方を満たせば警告の 1 行を出して失敗にせず、承認済みのゲートへ進む。満たさなければ今と同じく失敗にする。
  1. ゲート（`workflow.gate_steps`）が空でない。
  2. 実装・修正のステップで `REIFU_IMPLEMENT: complete` を報告した、または `--fix` のレビューで `REIFU_REVIEW: pass` を報告した。
* 実装は、Claude と agy の権限エラーを同じ型（例: `agentPermissionError`。エージェント名・拒否されたコマンド・拒否されたツールを持つ）で表し、`steps.go` の判定を両方に効かせる。`spec review` の既存の救済（`soleClaudePermissionError`）の対象と動きは変えない。
* **案内を分ける**: 拒否されたものを、コマンド（Claude の `Bash`、agy の `run_command` などシェルのコマンド）とツール（それ以外）に分ける。
  * コマンド: 今と同じく「`permissions.allow_commands` に足して `reifu run --resume`」と案内する。
  * ツール: `allow_commands` を案内しない。「`<tool>` は reifu のランでは使えません。使わせるなら `.reifu.jsonc` の `runner.tools.claude.implement`（レビューのステップでは `runner.tools.claude.review`）に足してください（仕様 041）」と書く（agy では `runner.tools` が効かないため、後半を付けない）。
  * ラン終了時の `Denied commands` の一覧（`runner.go`）も、コマンドとツールで分けて出す。ツールの一覧には `allow_commands` の案内を付けない。
  * イベント（`--stream-json`）とラン記録の `denied_commands` の形は変えない（互換性のため。ツール名も今と同じくそこに入る）。

### 2.5 互換性・セキュリティ

* `.reifu.jsonc` には省略できる `runner.tools` が増えるだけで、既存の設定はそのまま読める（書かなければ既定値）。`.reifu.state.json`・ラン記録の形は変えない。
* Claude で、今まで使えた組み込みのツールのうち列挙しないものは、ランで使えなくなる（意図した変更）。グローバルの MCP も、既定ではランで使えなくなる。プロジェクトで使うなら `.mcp.json`（Claude）・`.codex/config.toml`（Codex）に定義するか、`runner.tools.global_mcp` を真にする。
* Codex の調べた結果（機能名・サーバー名）は引数にだけ使い、ログには止めた名前だけを出す（サーバーのコマンドや環境変数は出さない）。

### 2.6 文書

* `docs/design/02_data_modeling.md`: `.reifu.jsonc` のスキーマの説明に `runner.tools`（`claude.implement`・`claude.review`・`codex_disable`・`global_mcp`、既定値・検証・役割の対応・差し引き）を足す。§4.4 の既定エージェントコマンド一覧: Claude（`--tools`・`--strict-mcp-config`・`--mcp-config`・`--allowedTools` を含む今の引数）と Codex（`--disable`・`-c mcp_servers.<name>.enabled=false`）の行を直す。§2.4 の救済の条件を書く。
* `docs/adr/033_agent_tool_scope.md`: Claude は役割ごとの列挙（許可の一覧）、Codex は調べたうえでの止める一覧、グローバルの MCP は既定で止めてプロジェクトの定義だけを使う（`global_mcp` で明示的に例外にできる）、安全側の差し引きと救済の条件は設定にしない、agy は対象外、救済はゲートを条件にする、の判断と、採らなかった案（`--disallowedTools` で 1 つずつ止める・`-c 'mcp_servers={}'`・`codex exec --ignore-user-config`・Monitor を許可する）と理由。
* `HOWTO.md`: ランのエージェントが使えるツールと MCP、`runner.tools` で一覧を変える方法（足すと危ないツールの例）、プロジェクトで MCP を使う方法、ツールが拒否されたときの案内（拒否されたツールを使わせたいなら `runner.tools.claude.implement` または `review` に足す）、`global_mcp` を真にしたときの影響。
* ADR-033 の判断に、一覧を `.reifu.jsonc` で変えられるようにし、テンプレートには書き出さないことと、その理由を含める。

## 3. テスト設計

| ID | 確かめること | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T0 | `runner.tools` の既定値と検証: ないとき・キーがないときは既定値（`implement` と `review` は別々に既定値に戻る）、`claude.implement`・`claude.review` の空配列・不正な名前・重複はエラー、`codex_disable` の空配列は可・不正な名前と重複はエラー、`global_mcp` の既定は偽、エラーに要素の位置が出る、JSON の読み書きで省略が保たれる | `internal/model/run_state_test.go`（または `config_test.go`） | `TestRunnerToolsDefaultsAndValidate` | 単体（表駆動） |
| T1 | Claude の引数: `--tools` の列挙（既定値・設定した一覧、実装する側は `implement`・レビューする側は `review` を使う、書き込みあり・読み取り専用・ネットワークの有無での差し引き、差し引いて空ならエラー）、`global_mcp` が偽なら `--strict-mcp-config` があり真ならない、`--allowedTools` が最後でレビューの `Bash(...)` がその後に続く、カスタムのエージェントは変わらない | `internal/runner/agents_test.go` | `TestResolveAgentClaudeToolScope` | 単体（表駆動） |
| T2 | `global_mcp` が偽で `.mcp.json` が通常のファイルのときだけ `--mcp-config .mcp.json`（ない・ディレクトリ・シンボリックリンク・`global_mcp` が真では付かない） | `internal/runner/agents_test.go` | `TestClaudeProjectMCPConfig` | 単体（一時ディレクトリ） |
| T3 | Codex の調べた結果から引数を作る: 一覧（既定値・設定した一覧・空の一覧）のうちある機能だけ `--disable`、`removed` も可、ない名前は渡さない、プロジェクトのサーバーは止めない、`enabled` が偽のものは止めない、`global_mcp` が真なら MCP を調べず止めない、不正な名前は渡さず警告、調べるのに失敗したら足さずに警告 | `internal/runner/agents_test.go`（または新しい `codex_scope_test.go`） | `TestCodexScopeArgs` | 単体（出力の文字列を渡す） |
| T4 | 実行の開始時に 1 回だけ調べ、実装とレビューの Codex に同じ引数が渡る | `internal/runner/runner_test.go` | `TestRunCodexScopeProbedOnce` | 結合（偽の `codex` スクリプトが受け取った引数と呼ばれた回数を記録） |
| T5 | agy の権限エラー: ゲートがあり `complete` なら警告してゲートへ進む、ゲートが空なら失敗、`incomplete` なら失敗 | `internal/runner/runner_test.go` | `TestAgyPermissionDenialWithGate` | 結合（偽の agy の `stream-json`） |
| T6 | 案内を分ける: Claude で `Monitor` が拒否されたら `allow_commands` を案内しない、`Bash` のコマンドなら案内する、ラン終了時の一覧がコマンドとツールに分かれる、`denied_commands` の形は今と同じ | `internal/runner/claude_output_test.go`・`runner_test.go` | `TestDenialAdviceSplitsToolsAndCommands` | 単体・結合 |

* **ケース**: 正常系（列挙・止める）、異常系（調べるのに失敗・不正なサーバー名・知らない機能名）、境界（`.mcp.json` がリンク・ディレクトリ、ゲートが空）、セキュリティ回帰（リンクを辿らない、`-c` に不正な名前を渡さない、ログにサーバーの中身を出さない）。
* **差し替えるもの**: 外部プロセス（偽の `claude`・`codex`・`agy` スクリプト、既存の補助関数を使い回す）、Codex を調べる起動（関数を差し替えるか偽のスクリプト）、ファイルシステム（一時ディレクトリ）。調べる処理の 10 秒の打ち切りは、上限を差し替えて確かめる（実時間を待たない）。
* **手動確認（M1）**: 実際の Claude Code・Codex の版で引数が受け付けられ、ツールと MCP が絞られることは、自動テストでは確かめられない（偽のスクリプトを使うため）。§5 の手順で確かめる。

## 4. 受け入れ基準

- [ ] `.reifu.jsonc` の `runner.tools` で Claude のツール（役割ごと）・Codex の止める機能・グローバルの MCP を使うかを変えられ、書かなければ既定値を使い、不正な値は検証で止まる（T0）。
- [ ] Claude の組み込みのツールが、設定（または既定値）から役割（書き込みあり・読み取り専用）とネットワークの設定に応じて差し引いた列挙だけになる（T1）。
- [ ] Claude は既定ではグローバルの MCP を読まず、プロジェクトの `.mcp.json`（通常のファイル）だけを読む。`global_mcp` が真なら今と同じ読み方になる（T1・T2）。
- [ ] 実装する側とレビューする側で、Claude のツールの一覧を別々に設定できる（T0・T1）。
- [ ] レビュー担当の `Bash(...)` の許可が今と同じく効く（T1）。
- [ ] Codex は、止める一覧のうち今の版にある機能だけを止め、知らない機能名で起動しなくなることがない（T3・T4）。
- [ ] Codex は、プロジェクトで定義していない MCP サーバーを止める（T3）。
- [ ] Codex を調べるのに失敗してもランは止まらず、警告が出る（T3）。
- [ ] agy の権限エラーは、ゲートがあって完了を報告したときだけ警告にしてゲートへ進み、それ以外は今と同じく失敗する（T5）。
- [ ] ツールの拒否に `allow_commands` を案内しない。コマンドの拒否には今と同じく案内する（T6）。
- [ ] `docs/design/02`・ADR-033・`HOWTO.md` が本仕様と一致する。
- [ ] 実際の Claude Code と Codex で、引数が受け付けられ、ツールと MCP が絞られることを手動で確かめた（M1）。

## 5. 手動確認の手順

### M1

1. reifu を本ブランチからビルドする。
2. 一時プロジェクト（`go-cli`、Git の最初のコミット済み）で `reifu run --dry-run --agent claude` を実行し、表示された Claude の引数に `--tools`・`--strict-mcp-config` があることを確かめる。
3. 1 フェーズだけのプロンプトで `reifu run --agent claude` を実行し、実装のログの最初の `init`（`claude` の `stream-json`）で、組み込みのツールが列挙どおりで MCP サーバーがないことを確かめる。
4. 同じプロジェクトで `reifu run --agent codex` を実行し、Codex が起動して終わること、止めた機能と MCP サーバーの名前が警告や記録に出ないこと（止めただけで失敗しないこと）を確かめる。
5. 手元の Codex に MCP サーバーがない場合、手順 4 の MCP の部分は「サーバーなし」と記録する（グローバル設定を書き換えて足さない）。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `51_agent_tool_scope.md` | `runner.tools` の設定、Claude の `--tools`・MCP、Codex の機能と MCP を調べて止める | full（固定） | T0〜T4 |
| `52_permission_denials_and_docs.md` | agy への救済の拡大、拒否の案内の分割、`docs/design/02`・ADR-033・`HOWTO.md` | full（固定） | T5・T6・M1（手順を残す） |
