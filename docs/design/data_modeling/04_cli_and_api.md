# 02_data_modeling (4/4): CLI サブコマンド・JSON 出力・終了コード・コンパニオン API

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
| `reifu worktree <add\|list\|remove\|open\|sync-root>` | `add`: `-b <branch>`（`--branch`）/ `--from <ref>` / `--path <dir>` / `--trust` / `--no-trust` / `--no-hook` / `--open` / `--editor <cmd>` / `--dry-run` / `--json`<br>`list`: `--json`<br>`remove`: `--force` / `--delete-branch` / `--dry-run` / `--json`<br>`open`: `--editor <cmd>` / `--dry-run` / `--json`<br>`sync-root`: `--dry-run` / `--json` | `add` は bare 構成・通常構成に対応し、コピーと新ワークツリーのリンク構築・設定同期を行う。信頼登録とフックの実行は設定とフラグに従い、`--open` でエディタを起動する。`sync-root` は bare ルート直下に入口ファイル・権限設定・スキルリンクと未存在時の運用ひな形（`STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge/`）を展開し、bare 構成で `STATUS.md` がある場合は `add` / `remove` でテーブル行を自動同期する（仕様 033・050）。 |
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

`agents.overrides.<agent>`（`claude`・`codex`・`gemini`・`agy`）は、そのエージェントに渡す前に共通の設定へ当てる上書き。`permissions.add_allow_commands`・`add_deny_commands`・`remove_allow_commands`（`allow_commands` と `strict_allow_commands` から消す）・`add_deny_paths` と、`sandbox.mode`・`sandbox.network_access` だけを受け付け、知らないキーは設定エラー。共通の deny は消せない。`reifu sync` は、上書き適用後の Codex 設定が `danger-full-access` と `approval_policy: never` の組み合わせなら警告を出して同期を続ける。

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
