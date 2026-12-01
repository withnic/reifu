# 028_feature_and_review_loop — 機能追加コマンド `reifu feature`・`agent`/`reviewer` 統一・レビュー差し戻しループ

## 1. 背景・目的

これまで既存プロジェクトへの機能追加は、人間が `prompts/add_feature.md` を AI エージェントへ手動で貼り付けて対話し、仕様書・設計書・フェーズ計画の作成、レビュー、コミットを個別に行っていた。また、コンパニオン（shikiban）と CLI で機能追加の実行経路が分かれると、レビュー・機密スキャン・コミット・状態管理の保守が二重になる。

本仕様では以下をまとめて整備する。

1. **新コマンド `reifu feature`**: 引数・ファイル・対話（または標準入力）から機能追加の要件を受け取り、設計エージェントとのターン制 Q&A ループ → `docs/specs/NNN_<feature>.md` 作成・`docs/design/` 更新・`prompts/phases/NN_*.md` 作成 → レビューワーによるレビュー → 機密スキャン → 自動コミットまでを単一エンジンで実行する。CLI 対話とコンパニオン向け `--json` / `--stream-json`（`waiting_input` → `--resume --reply`）の両方に対応する。
2. **ロール名称の統一（`implementer` → `agent`）**: `implementer` という名称が分かりにくいため、`reifu run` および `reifu feature` で主担当を `agent`、レビュー担当を `reviewer` に統一する。CLI フラグと `.reifu.jsonc` では互換エイリアス（`--implementer` / `runner.implementer`）を残しつつ、JSON 出力は `agent` へ置き換える（Breaking Change）。
3. **レビュー方式の刷新（差し戻し既定・`--fix` で直接修正）**: `reifu run` と `reifu feature` の双方で、既定のレビューは「読み取り専用で指摘のみを返し、不合格なら担当エージェント（`--agent`）へ差し戻して最大 3 回まで修正・再レビューする」方式へ変更する。`--fix` 指定時のみ、従来どおりレビューワー自身が直接修正する。

---

## 2. スコープ

### In-Scope

* **ロール名称統一**:
  * `.reifu.jsonc`: `runner.agent` を追加し、`runner.implementer` を入力エイリアスとして受理（同時指定はエラー）
  * `reifu run`: `--agent` を追加し、`--implementer` をエイリアスとして受理（同時指定はエラー）
  * JSON 出力（`RunState` / `RunPlan` / `PhaseRunRecord`）の `implementer` / `implement_agent` を `agent` へ置き換え（既存の旧チェックポイント読み込み時のみ後方互換フォールバック）
* **レビュー方式の刷新（`reifu run` / `reifu feature` 共通）**:
  * `--fix` フラグおよび `.reifu.jsonc` の `runner.review_fix`（既定 `false`）
  * `--review-retries <N>` フラグおよび `.reifu.jsonc` の `runner.review_retries`（既定 `3`、範囲 `0..9`）
  * 既定（`!review_fix`）時のレビューワー読み取り専用起動・指摘のみプロンプト・担当エージェントへの差し戻し修正ループ
  * `--fix` 指定時のレビューワー直接修正（差し戻しなし）
* **新コマンド `reifu feature`**:
  * 要件入力: 位置引数テキスト / `--file <path>` / 省略時は対話入力（TTY）または標準入力（非 TTY）
  * 設計エージェントとの構造化 Q&A ループ（`REIFU_FEATURE: need_input` / `REIFU_FEATURE: ready` / `REIFU_FEATURE: incomplete`）
  * セッション永続化（`.reifu/features/`）と `--resume` / `--session <id>` / `--reply` / `--reply-file`
  * CLI 対話モードおよびコンパニオン向け 1 ターン往復モード（`--single-turn` / `--json` / `--stream-json` / `--cancel-on-stdin-eof`）
  * 設計成果物レビュー（`--reviewer` / `--no-review` / `--fix` / `--review-retries`）と、仕様・設計レビュー専用プロンプト **`prompts/spec_review.md`** の分離（`prompts/review.md` はコード実装レビュー専用として維持し、両ファイルそれぞれにプロジェクト固有の観点を追記・カスタマイズできる）
  * `internal/template/embedded/prompts/spec_review.md.tmpl` の追加（`reifu new` / `reifu init` で生成、`reifu preset apply` で未編集時更新）および `reifu` 自身の `prompts/spec_review.md` 配置
  * dirty チェック（`--allow-dirty`）・利用上限チェック・プロジェクト信頼チェック・機密スキャン・自動コミット（`--no-commit`）
* `README.md`・`HOWTO.md`・`docs/design/01〜03` の更新

### Out-of-Scope

* 初回設計（`prompts/phase0.md`）のコマンド化
* `reifu feature` 完了後の `reifu run` 自動起動（フェーズ生成・レビュー・コミット完了で終了する）
* 各エージェント CLI 固有の対話 TUI への TTY パススルー接続
* 既存プロジェクトの `.reifu.jsonc` 自動書き換え

---

## 3. 詳細仕様

### 3.1 `agent` / `reviewer` 名称統一と設定スキーマ

#### `.reifu.jsonc`（`model.RunnerConfig`）

```jsonc
"runner": {
  "agent": "codex",
  "reviewer": "claude",
  "review_fix": false,
  "review_retries": 3,
  "notify": "off",
  "agents": {}
}
```

* `runner.agent`（任意文字列）: 主担当エージェント名（パターン `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`）。
* `runner.implementer`（任意文字列・非推奨エイリアス）: 入力として引き続き受理し、同じ名前パターンで検証する。`runner.agent` と `runner.implementer` の両方が非空の場合は設定バリデーションエラー（Exit 1）とする。
* `runner.EffectiveAgent()` で `agent` または `implementer` を取得する。
* `runner.review_fix`（任意 bool、既定 `false`）: `true` のときレビューワーが直接修正する。
* `runner.review_retries`（任意 `*int`、省略時既定 `3`）: 差し戻し修正の最大回数。`0` 以上 `9` 以下を許容し、範囲外は設定バリデーションエラー（Exit 1）とする。
* `ReifuConfig.MarshalJSON` で `runner` ブロックを省略する判定には、`Agent != "" || Implementer != "" || Reviewer != "" || len(Agents) != 0 || Notify != "" || ReviewFix || ReviewRetries != nil` を使う。

#### CLI フラグ（`reifu run`）

* `--agent <name>`: 実装担当エージェント（省略時は保存値 → `runner.agent` / `runner.implementer`）。
* `--implementer <name>`: `--agent` のエイリアス。`--agent` と `--implementer` を両方明示指定した場合はエラー（Exit 1）。
* `--reviewer <name>`: レビュー担当エージェント（省略時は保存値 → `runner.reviewer` → 解決済み `--agent`）。
* `--fix`: レビューワーが指摘箇所を直接修正する（`--resume` と併用不可）。
* `--review-retries <N>`: 差し戻し修正の最大回数（`0..9`、既定は `runner.review_retries` または `3`）。

#### JSON 出力の置き換えと旧ファイル読み込み互換

* **`RunState`**:
  * `implementer` を `agent`（`json:"agent"`）へ置き換える。
  * `review_fix`（`json:"review_fix,omitempty"`）と `review_retries`（`json:"review_retries,omitempty"`）を追加する。
  * 読み込み時（`UnmarshalJSON`）に限り、`agent` が空で旧キー `implementer` が存在する場合は `Agent` へフォールバック読み込みする（書き出しは `agent` のみ）。
* **`RunPlan`**:
  * `implementer` を `agent`（`json:"agent"`）へ置き換える。
  * `review_fix`（`json:"review_fix,omitempty"`）と `review_retries`（`json:"review_retries,omitempty"`）を追加する。
* **`PhaseRunRecord`**:
  * `implement_agent` を `agent`（`json:"agent,omitempty"`）へ置き換える。読み込み時（`UnmarshalJSON`）のみ旧キー `implement_agent` からのフォールバックを許容する。
  * `review_attempts`（`json:"review_attempts,omitempty"`）を追加する（差し戻し修正を依頼した回数）。
* テキスト出力（`run --dry-run`、レビューレポートのヘッダー等）も `Agent` 表記に統一する。

---

### 3.2 レビュー方式の刷新（`reifu run` / `reifu feature` 共通）

#### レビューモードの解決

* `review_fix`: CLI `--fix`（明示時） → `--resume` 時の保存値 → `runner.review_fix` → `false`。
* `review_retries`: CLI `--review-retries`（明示時） → `--resume` 時の保存値 → `runner.review_retries` → `3`。
  * `--review-retries` が `0..9` の範囲外ならエラー（Exit 1）。
  * `run --resume` と `--fix` の併用は状態不整合防止のためエラー（Exit 1）。

#### 読み取り専用レビューワー起動（`review_fix == false`）

差し戻しモードでは、レビューワーがファイルを直接書き換えないよう組み込みエージェントを以下で起動する（`ResolveReviewer(cfg, name, readOnly)`）。

| エージェント | `readOnly == true`（既定） | `readOnly == false`（`--fix`） |
| :--- | :--- | :--- |
| `claude` | `["claude", "-p", "--output-format", "stream-json", "--verbose"]`（`--permission-mode acceptEdits` を付けない） | 従来どおり（`sandbox.mode != read-only` なら `--permission-mode acceptEdits` あり） |
| `codex` | `codex exec -s read-only -c sandbox_workspace_write.network_access=<...> -c approval_policy=<...> -` | 従来どおり（`sandbox.mode` を使用） |
| `agy` | `["agy", "--output-format", "stream-json", "--print={prompt}"]`（`--mode accept-edits` を付けない） | 従来どおり（`--mode accept-edits` あり） |
| `gemini` | 従来どおり（プロンプト指示で編集禁止を明示） | 従来どおり |
| カスタム定義 | ユーザー指定 `argv` を改変せず、プロンプト指示で編集禁止を明示 | ユーザー指定 `argv` のまま |

#### レビュープロンプトへの追記（既存 `prompts/review.md` は書き換えない）

* **`review_fix == false`（指摘のみ・差し戻しモード）**:
  * プロンプト末尾に「今回は指摘のみモードです。ファイルの作成・編集・削除は一切行わず、確認と具体的な指摘の出力のみを行ってください。修正は担当エージェントが行います。」を付与する。
  * 判定行の指示:
    * 問題がなく完了にしてよいとき: 最後の行に `REIFU_REVIEW: pass`
    * 修正が必要な問題があるとき: 具体的な指摘・該当箇所・修正方針を書いたうえで、最後の行に `REIFU_REVIEW: fail`
* **`review_fix == true`（直接修正モード）**:
  * 従来どおりの `reviewVerdictInstruction`（「指摘をすべて直し、検証が通り、完了にしてよいとき `REIFU_REVIEW: pass`」等）を付与する。

#### `reifu run` での差し戻しリトライループ

1. `reviewStep` でレビューワーを実行し、出力から最後の `REIFU_REVIEW:` 行を読む（`pass` / `fail` / `none`）。
   * 各ラウンドの出力は `<phase>_review.md` に記録する（複数ラウンドある場合はラウンド番号付き見出しで履歴を残し、末尾に最終 `## Verdict` を記す）。
2. **`pass` の場合**:
   * ループを抜け、`reviewCommitStep` へ進む。
   * 差し戻し修正が発生していなければ追加の変更はないため、台帳更新（`recordCompleted`）とコミット（`fix(review): address review for <phase>`）のみ行う（`--no-commit` 時は書き込みのみ）。
   * 差し戻し修正がなくても、レビュー開始時から変更がある場合（停止中の手動修正、編集を引数で止められないレビューワーなど。`review_commit` からの再開も含む）は、コミット前にゲートを検査だけで実行する。失敗したら `gate_failed` で停止する。
   * 差し戻し修正が発生している場合は、ゲート（検査のみ）・機密スキャン・台帳更新・コミット（`fix(review): address review for <phase>`）を行う。
3. **`fail` または `none` の場合**:
   * `review_fix == true` または `attempt >= review_retries` の場合: `ReviewFailedError`（`failure_kind: "review_failed"`）で停止（Exit 2、`resume_step` は `review` のまま）。
   * `review_fix == false` かつ `attempt < review_retries` の場合:
     1. `p.ReviewAttempts++`、状態保存。
     2. 担当エージェント（`agent`）をステップ `review_fix`（`attempt: attempt+1`）として起動する。プロンプトは「フェーズプロンプト ＋ レビュー出力の末尾最大 16 KiB ＋ 差し戻し修正指示（`attempt+1 / review_retries` 回目、テスト改ざん禁止、`REIFU_IMPLEMENT: incomplete` 報告可）」。出力は `p.ImplementLog` に追記する。
     3. `BLOCKED_REPORT.md` または `REIFU_IMPLEMENT: incomplete` が検出された場合は即停止（Exit 2）。
     4. ゲート（`passGate`、担当は `agent`）を通過させてから次のレビューラウンドへ進む（コミットは最終 `pass` 後にまとめる）。次のレビューのプロンプトには、未コミットの修正を含む差分の一覧を入れる。
4. `preflight`: `!NoReview && !ReviewFix && ReviewRetries > 0` で未完了フェーズが `review` ステップから再開する場合も、差し戻しで `agent` を使う可能性があるため `agent` の実行ファイルを事前解決する。
5. `RunEvent`: `step_started` / `step_completed` / `log` / `heartbeat` に `step: "review"` / `step: "review_fix"`、`attempt`（1 始まり）を出力する。

---

### 3.3 新コマンド `reifu feature`

#### コマンド構文とオプション

```text
reifu feature [options] [request...]
```

| フラグ | 説明 |
| :--- | :--- |
| `--dir <dir>` | 対象プロジェクトディレクトリ（省略時はカレントディレクトリ。ホームディレクトリ直下は拒否） |
| `--file <path>` | 要件テキストをファイルから読み込む（位置引数と併用不可） |
| `--agent <name>` | 設計担当エージェント（既定: 再開時は保存値 → `runner.agent` / `runner.implementer`） |
| `--reviewer <name>` | レビュー担当エージェント（既定: 再開時は保存値 → `runner.reviewer` → 解決済み `--agent`） |
| `--no-review` | 設計・仕様・フェーズ計画のレビューを省略する |
| `--fix` | レビューワーが直接修正する（省略時は `runner.review_fix`、既定 `false`） |
| `--review-retries <N>` | レビュー差し戻し上限（`0..9`、省略時は `runner.review_retries`、既定 `3`） |
| `--no-commit` | 完了時の自動 Git コミットを省略する |
| `--allow-dirty` | 未コミット変更がある作業ツリーでの実行を許可する |
| `--resume` | 最新（または `--session` 指定）のセッションを再開する |
| `--session <id>` | 再開対象のセッション ID（単独指定時も再開扱い。`ValidateRunID` 準拠） |
| `--reply <text>` | `waiting_input` セッションへの回答テキスト（再開時のみ有効） |
| `--reply-file <path>` | 回答テキストをファイルから読み込む（`--reply` と併用不可、再開時のみ有効） |
| `--single-turn` | 質問が出たら対話入力を待たず `waiting_input` で終了する（`--json` / `--stream-json` 時は自動有効） |
| `--timeout <dur>` | エージェント 1 ステップの制限時間（既定: `workflow.step_timeout` または `30m`、`0` で無制限） |
| `--notify[=mode]` | 通知モード（`off` / `end` / `phase`、引数なしは `end`） |
| `--dry-run` | 実行計画のみ表示し、エージェント起動・ファイル書き込みを行わない |
| `--json` | 計画または最終セッション状態を単一 JSON で `stdout` 出力（`--stream-json` と排他） |
| `--stream-json` | リアルタイム進捗・ログ・質問・終端状態を NDJSON で `stdout` 出力（`--json` と排他） |
| `--cancel-on-stdin-eof` | 非対話モードで `stdin` が閉じたらキャンセルする（対話モードと併用不可。新規の要件を `stdin` から読む場合も併用不可で、要件は位置引数か `--file` で渡す。違反は Exit 1） |

#### 要件の入力規則（新規開始時）

* 位置引数と `--file` の同時指定はエラー（Exit 1）。
* `--resume` / `--session` 指定時に位置引数や `--file` を渡した場合はエラー（Exit 1）。逆に、新規開始時に `--reply` / `--reply-file` を渡した場合もエラー（Exit 1）。
* 位置引数あり: 引数をスペースで結合した文字列を要件とする（空白のみはエラー）。
* `--file <path>` あり: 指定ファイルを読み込む（後述のセキュリティ検証あり、空白のみはエラー）。
* 位置引数も `--file` もない場合:
  * `--dry-run`: 入力なしでも計画出力を許可する。
  * 非対話モード（`--single-turn` / `--json` / `--stream-json`）または `stdin` が非端末: `stdin` から全文（最大 256 KiB）を読み込む。端末かつ非対話モード、または空の場合はエラー（Exit 1）。
  * 対話モード（`stdin` が端末）: `stderr` に案内を表示して要件の入力を受け付ける（複数行対応：単独の `.` 行または空行 2 回、あるいは EOF で確定）。

#### セッション保存と排他制御（`.reifu/features/`）

* すべてのランタイムファイルは既存の `.reifu/` 配下に保存する（`.gitignore` および `model.RuntimePaths` に含まれるため、Git コミットや作業ツリー機密スキャンを汚染しない）。
  * `.reifu/features/latest.json`: 最新セッションのスナップショット
  * `.reifu/features/<session-id>/session.json`: セッション単位の永続ファイル
  * `.reifu/features/<session-id>/turn_<NN>.log`: 設計エージェント各ターンの出力ログ
  * `.reifu/features/<session-id>/review_<NN>.md`: レビュー各ラウンドのレポート
  * `.reifu/features/<session-id>/agy-settings.json`: `agy` 用セッション設定（必要時）
* 排他ロックは `.reifu/run.lock`（`reifu run` と同一）を使い、実装ランとの同時実行を防止する。
* セッション ID 形式は `run_id` と同一（`YYYYMMDDTHHMMSSZ-<16hex>`）で `model.ValidateRunID` で検証する。

#### 設計エージェントとの Q&A プロトコル

* **ベース指示**: プロジェクトに `prompts/add_feature.md` があればそれを読み込み、未存在なら `reifu` 内蔵の標準機能追加ガイドを用いる。
* **プロンプト構成**:
  1. ベース指示（`prompts/add_feature.md`）
  2. リポジトリの現在状況（`docs/specs/` の既存一覧と次の連番、`prompts/phases/` の既存一覧と次の連番）
  3. ユーザーの初期要件
  4. これまでの Q&A 履歴（ターン順の質問と回答）
  5. **reifu 出力プロトコル指示**:
     * 不明点がありユーザー確認が必要な場合: リポジトリのファイルは一切編集・作成せず、曖昧な点だけを簡潔な箇条書き（`- ` または `1. `）で質問として出力し、最後の行に `REIFU_FEATURE: need_input` と 1 行だけで書く。
     * 情報が揃い、`docs/specs/NNN_<feature>.md` の作成・`docs/design/` の必要箇所更新・`prompts/phases/NN_*.md` の作成を完了した場合: 作成したファイル一覧と要約を書き、最後の行に `REIFU_FEATURE: ready` と 1 行だけで書く。
     * 要件が実行不能または継続不能な場合: 理由を書いたうえで最後の行に `REIFU_FEATURE: incomplete` と書く。
* **マーカー解析（`REIFU_FEATURE:`）**:
  * 既存の `lastMarker` と同じ正規化ルールで最後の `REIFU_FEATURE:` 行を読む。
  * **`need_input`**:
    * マーカー行より前の本文を `pending_message` とし、箇条書き・番号付きリスト行（該当がなければ段落・質問文）を `pending_questions` 配列として抽出する。
    * セッション状態を `waiting_input` で保存し、ターンの記録を残す。
    * **対話モード（`!singleTurn`）**: 質問を表示してユーザーから回答を受け取る（空行 2 回・単独 `.` 行・EOF で確定。回答が空のまま EOF または中断時は `waiting_input` を保持したまま Exit 0 で終了し、後で `--resume` で再開可能）。回答を `turns` に追記して次ターンを実行する（連続質問の上限は 10 ラウンドとし、上限到達時は `waiting_input` のまま終了して案内を出す）。
    * **1 ターン / コンパニオンモード（`singleTurn` / `--json` / `--stream-json`）**: 対話入力を行わず、`waiting_input` 状態（`pending_questions`・`pending_message` を含む）を出力して **Exit 0** で終了する。呼び出し元は次回 `reifu feature --resume [--session <id>] --reply <回答>`（または `--reply-file <path>`）で再開する。
  * **`ready`**:
    * Git リポジトリ上で成果物差分（`docs/specs/` や `prompts/phases/` 等の新規・変更ファイル）を検出する。変更ファイルがゼロの場合は空実行とみなし `failed`（`failure_kind: "feature_empty"`、Exit 2）で停止する。
    * `--no-review` でなければ `reviewing` へ進み、`--no-review` なら `committing` へ進む。
  * **`incomplete` またはマーカーなし**:
    * `failed`（`failure_kind: "feature_incomplete"` / `"feature_failed"`、Exit 2）で停止する（`--resume` で設計ターンから再開可能）。

#### 設計成果物レビュー（`!noReview`）と `prompts/spec_review.md` の分離

* **プロンプトの役割分担**:
  * `prompts/review.md`: コード実装後のレビュー用（`reifu run` が使用）。
  * `prompts/spec_review.md`: 仕様書（`docs/specs/NNN_*.md`）・設計書更新（`docs/design/`）・フェーズ計画（`prompts/phases/`）のレビュー用（`reifu feature` が使用）。
  * 利用者はそれぞれのファイルにプロジェクト固有のチェック観点を自由に追記でき、reifu は実行時にプロジェクト内のファイルをそのまま読み込んでレビューワーへ渡す。
* **テンプレート生成とフォールバック**:
  * `internal/template/embedded/prompts/spec_review.md.tmpl` を追加し、`reifu new` / `reifu init`（`--no-docs` なし）で `prompts/spec_review.md` を自動生成する。`reifu preset apply` では生成時から未編集の場合のみ最新化し、利用者が観点を追記済みの場合は上書きせずスキップする。
  * 既定テンプレートには「要件・Q&A 整合」「既存設計・コードとの整合と互換性」「セキュリティ（権限・入力検証・パス境界・インジェクション・機密保護）」「受け入れ基準の網羅性・実時間待機テスト回避」「フェーズ分割粒度（`workflow.step_timeout` / ゲート所要時間の見込み）」を含める。
  * `reifu feature` 実行時、プロジェクトに `prompts/spec_review.md` が存在すればそれを読み込み、存在しない古いプロジェクト等では内蔵の標準仕様レビュー指示へフォールバックする。
* **レビューワーへ渡す合成プロンプト**:
  * `reifu` が `prompts/spec_review.md`（または内蔵フォールバック）に、初期要件・Q&A 履歴・今回作成/変更されたファイル一覧および差分サマリーを添え、さらに末尾へ `review_fix` に応じた判定・編集可否ルール（§3.2 と同一形式）を足してレビューワーへ渡す。
* `review_fix == false`（既定）:
  * レビューワーは読み取り専用で起動し、`REIFU_REVIEW: pass` / `fail` を返す。
  * `fail` または判定なしなら、レビュー指摘（末尾最大 16 KiB）を設計エージェント（`--agent`）へ差し戻して修正 → 再レビュー（最大 `review_retries` 回、既定 `3`）。
  * 上限超過で `failure_kind: "review_failed"`（Exit 2、`--resume` でレビューから再開可能）。
* `review_fix == true`（`--fix`）:
  * レビューワーを編集可能で起動し、直接修正したうえで `REIFU_REVIEW: pass` を返す（`fail` / 判定なしで即停止、Exit 2）。

#### 機密スキャン・自動コミット・前提チェック

* **開始前チェック**: `reifu run` と同じく、`BLOCKED_REPORT.md` 存在拒否（Exit 2）、利用上限チェック（Exit 1）、プロジェクト信頼チェック（警告＋イベント出力）、Git リポジトリ＆ワークツリールート確認、未コミット変更チェック（`--allow-dirty` で許可）。
* **完了時処理（`committing`）**:
  * `!noCommit` の場合、既存の作業ツリー機密スキャン（`scan.ScanWorktree`）を実行する。`error` 検出時はコミットせず `secret_scan_failed`（Exit 2）で停止する。
  * `CommitAll` でコミットする。コミットメッセージは今回新規追加された仕様書ファイル名から `docs(feature): add <spec-stem>`（特定できない場合は `docs(feature): add feature spec and phases`）とする。
  * `status: "completed"`・`commit`・`spec_files`・`phase_files`・`changed_files` を保存して完了する。

#### JSON / NDJSON（`--json` / `--stream-json`）出力スキーマ

* **`--json`**:
  * `--dry-run`: `FeaturePlan`（`agent`, `reviewer`, `no_review`, `no_commit`, `review_fix`, `review_retries`, `step_timeout`, `codex_trust`, `trust`, `session`）を単一 JSON で出力。
  * 通常実行: 最終の `FeatureSession`（`status` は `waiting_input` / `completed` / `failed` / `blocked`）を単一 JSON で出力。
* **`--stream-json`**（`FeatureEvent`、各行 `schema_version: 1`, `type`, `timestamp`, `session_id`, `elapsed_ms` を含む）:
  * `feature_plan`（dry-run 終端）
  * `feature_started`（`session`, `network_access`, `codex_trust`, `trust`, `step_timeout`）
  * `step_started`（`step`: `"plan"` / `"review"` / `"review_fix"`, `agent`, `attempt`, `path`, `warning`）
  * `log`（`step`, `agent`, `text`）
  * `heartbeat`（`step`, `agent`, `elapsed_ms`）
  * `step_completed`（`step`, `agent`, `attempt`, `path`, `elapsed_ms`）
  * `secret_scan_failed`（`errors`, `warnings`, `rule_counts`。検出値・ファイル名は含めない）
  * `commit`（`commit`）
  * `feature_waiting_input`（終端: `questions`, `message`, `session`）
  * `feature_completed`（終端: `status: "completed"`, `commit`, `session`）
  * `feature_failed`（終端: `status: "failed" | "blocked"`, `error`, `failure_kind`, `denied_commands`, `limit_agent`, `limit_until`, `timeout`, `session`）
* ランナーが終端イベントを送出する前にエラー終了した場合は、CLI が `feature_failed` を 1 行補う（`reifu run --stream-json` と同一保証）。

#### 終了コード

| 終了コード | 条件 |
| :--- | :--- |
| `0` | 完了（`completed`）、回答待ち一時停止（`waiting_input`）、`--dry-run` 正常終了 |
| `1` | 引数・フラグ不正、設定バリデーション違反、入力ファイル不正、ホームディレクトリ拒否、利用上限中、エージェント未検出、Git 前提エラー、セッション破損 |
| `2` | エージェント異常終了、タイムアウト、Ctrl+C / EOF 中断、`BLOCKED_REPORT.md` 検出、空実行・未完了報告、レビュー不合格（上限超過含む）、コミット前機密スキャンエラー |

---

### 3.4 セキュリティ制約

* `--file` および `--reply-file` は通常ファイルのみ受理し（ディレクトリ・デバイス・FIFO 拒否）、サイズ上限 **256 KiB**、有効な UTF-8、NUL バイトなしを検証する。
* `--session <id>` は `model.ValidateRunID` で検証し、パストラバーサルを拒否する。
* `.reifu/features/` 配下のすべての読み書きは `fsx.ValidateWithinRoot` と `fsx.WriteFileAtomic` 経由で行う。
* ユーザー入力（要件・回答）およびエージェント出力をシェルへ渡さず、`exec.CommandContext` の stdin または `{prompt}` 引数（長文時は `.reifu/features/<session-id>/` へ退避）で渡す。
* `reifu feature` のコミット前機密スキャンでは、`secret_scan_failed` イベントおよびログに秘密情報の実値・ファイル名を露出しない。
* ホームディレクトリ直下での実行は無条件で拒否する。

---

## 4. 受け入れ基準

### 4.1 `agent` / `reviewer` 名称統一とレビュー差し戻し（Phase 31）

- [x] `.reifu.jsonc` で `runner.agent` が受理され、`runner.implementer` もエイリアスとして動作する。両方同時指定するとバリデーションエラー（Exit 1）になる
- [x] `.reifu.jsonc` で `runner.review_fix` と `runner.review_retries`（`0..9`、範囲外は Exit 1）が検証・反映される
- [x] `reifu run --agent` が動作し、`--implementer` もエイリアスとして動作する。同時指定はエラー（Exit 1）になる
- [x] `reifu run --json` / `--dry-run --json` / `--stream-json` の出力が `agent` フィールドへ置き換わり、旧 `.reifu.run.json`（`implementer` / `implement_agent`）の読み込みフォールバックも機能する
- [x] `reifu run` で `--fix` なし（既定）のとき、組み込みレビューワー（`claude` / `codex` / `agy`）が読み取り専用引数で起動され、指摘のみプロンプトが渡される
- [x] `reifu run` で `--fix` なし（既定）のとき、レビューが `REIFU_REVIEW: fail` を返すと担当エージェント（`--agent`）へ差し戻して修正→ゲート→再レビューし、上限回数（既定 3 回、`--review-retries` で変更可）以内に `pass` すれば完了・コミットする
- [x] `reifu run` で差し戻し上限を超えても `pass` しない場合、`failure_kind: "review_failed"`・`review_attempts` を記録して Exit 2 で停止し、`--resume` でレビューから再開できる
- [x] `reifu run --fix` 指定時は従来どおりレビューワーが編集可能引数で起動され、直接修正して `pass` で完了、`fail` で差し戻さず即停止する

### 4.2 `reifu feature` コアエンジン（Phase 32）

- [x] `prompts/add_feature.md`（未存在時は内蔵フォールバック）と初期要件・既存 specs/phases 一覧から設計プロンプトを組み立てて設計エージェントを実行できる
- [x] 設計エージェントが `REIFU_FEATURE: need_input` を返したとき、質問リストを抽出して `.reifu/features/` に `waiting_input` セッションをアトミック保存できる
- [x] 保存済み `waiting_input` セッションへ回答を追加して再開すると、過去の Q&A 履歴がプロンプトに含まれて次ターンが実行される
- [x] 設計エージェントが `REIFU_FEATURE: ready` を返し成果物差分があるとき、`prompts/spec_review.md`（未存在時は内蔵フォールバック）を使ってレビュー（既定は読み取り専用＋差し戻し最大 3 回、`--fix` で直接修正、`--no-review` で省略）→ 機密スキャン → 自動コミット（`--no-commit` で省略）まで完走し `completed` になる
- [x] `prompts/spec_review.md` に利用者が追記した独自観点がそのまま設計レビューワーのプロンプトに渡り、`prompts/review.md`（コードレビュー用）とは独立して機能する
- [x] `reifu new` / `reifu init` で `prompts/spec_review.md` が生成され、`reifu preset apply` では未編集時のみ更新される
- [x] `REIFU_FEATURE: ready` でも成果物差分が空の場合は `failed`（Exit 2）で停止する
- [x] 機密スキャンでエラーが出た場合はコミットせず `secret_scan_failed`（Exit 2）で停止し、秘密情報の実値をイベントに出さない
- [x] 利用上限・プロジェクト信頼・`BLOCKED_REPORT.md`・dirty チェック（`--allow-dirty`）・ステップタイムアウト・排他ロック（`.reifu/run.lock`）が `reifu run` と同等に機能する
- [x] すべての自動テストが実時間待機（長い sleep 等）なしで高速に完了する

### 4.3 `reifu feature` CLI・コンパニオン API・ドキュメント（Phase 33）

- [x] `reifu feature` が位置引数テキスト・`--file <path>`・対話入力（TTY）・標準入力（パイプ）のすべてから要件を受け取れる（併用エラー・サイズ上限 256 KiB・非通常ファイル・NUL バイト拒否のテスト含む）
- [x] 対話モードで `need_input` が返ったとき、ターミナル上で回答を入力してそのまま次ターンへ進み完了まで完走できる
- [x] `--json` / `--stream-json` / `--single-turn` で `need_input` が返ったとき、`status: "waiting_input"`（`pending_questions` / `feature_waiting_input` イベント）を返して Exit 0 で終了し、`--resume [--session <id>] --reply`（および `--reply-file`）で回答を渡して再開・完了できる
- [x] `--session` のパストラバーサル拒否、ホームディレクトリ拒否、`--json` と `--stream-json` 排他、`--cancel-on-stdin-eof` の動作が検証されている
- [x] `README.md`・`HOWTO.md`・`docs/design/01〜03` が最新仕様（`reifu feature`・`agent`/`reviewer`・`--fix`・差し戻しリトライ・ADR-025）と矛盾なく更新されている
