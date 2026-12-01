# Phase 33: `reifu feature` CLI・コンパニオン API・ドキュメント・E2E テスト（`docs/specs/028_feature_and_review_loop.md` Part 3/3）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/028_feature_and_review_loop.md`（本フェーズ担当: §3.3 CLI / 入力 / JSON / NDJSON / 終了コード・§3.4 セキュリティ・受け入れ基準 §4.3）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード:
  * Phase 32 で実装済みの `internal/model/feature_state.go`、`internal/runner/feature*.go`
  * `internal/app/app.go`、`internal/app/run_cmd.go`、`internal/app/phase_cmd.go`、`internal/app/init_cmd.go`
  * `README.md`、`HOWTO.md`、`cmd/reifu/` 配下の既存 E2E テスト

## 2. 今回の実装タスク

1. **CLI サブコマンド実装（`internal/app/feature_cmd.go`・`internal/app/app.go`）**:
   * `app.go` のコマンド一覧・ディスパッチ・`help feature` に `feature` を追加する。
   * `feature_cmd.go` で仕様 §3.3 の全フラグを実装する（`--dir`, `--file`, `--agent`, `--reviewer`, `--no-review`, `--fix`, `--review-retries`, `--no-commit`, `--allow-dirty`, `--resume`, `--session`, `--reply`, `--reply-file`, `--single-turn`, `--timeout`, `--notify`, `--dry-run`, `--json`, `--stream-json`, `--cancel-on-stdin-eof`）。
   * 入力読み込み・セキュリティ検証:
     * 位置引数 / `--file` / 対話（TTY） / 標準入力（非 TTY）の優先順と併用エラーを仕様どおり検証する。
     * `--file` / `--reply-file` は通常ファイルのみ受理、サイズ上限 256 KiB、UTF-8 検証、NUL バイト拒否を行う。
     * `--resume` / `--session` と新規要件指定の排他、新規開始と `--reply` / `--reply-file` の排他、`--json` と `--stream-json` の排他、`--cancel-on-stdin-eof` と対話モードの排他を検証する。
     * ホームディレクトリ直下を拒否する。
   * 対話入力ループ（TTY 時）:
     * `waiting_input` で受け取った質問を見やすく `stderr` に表示し、複数行回答（空行 2 回・単独 `.` 行・EOF で確定）を受け取って `runner.RunFeature` の `PromptUser` コールバック経由で次ターンへ渡す。
     * `--json` / `--stream-json` / `--single-turn` 時は `SingleTurn: true` として対話せず `waiting_input`（Exit 0）で終了する。
   * `--json` / `--stream-json` / 通常テキスト出力:
     * `--json`: `FeaturePlan`（dry-run）または `FeatureSession` を `stdout` に単一 JSON 出力（`stdout` に JSON 以外を一切混入させない）。
     * `--stream-json`: `FeatureEvent` を NDJSON で `stdout` に出力。ランナーが終端イベント（`feature_plan` / `feature_waiting_input` / `feature_completed` / `feature_failed`）を出す前に失敗した場合は CLI が `feature_failed` を 1 行補う。
     * 通常テキスト出力: 計画（`--dry-run`）、質問待ちの案内（`reifu feature --resume --reply ...` の再開コマンド例含む）、完了要約（作成された仕様書・フェーズ・コミット SHA）を表示する。
   * シグナル処理（Ctrl+C / SIGTERM）および `--cancel-on-stdin-eof`（非対話モード時）を `run_cmd.go` と同等に実装する。
   * `defer c.updateNotice(*asJSON || *streamJSON)` を対話実行時に接続する。
2. **テンプレート連携・ドキュメント更新**:
   * `internal/app/preset_apply.go` の `presetPrompts` に `"prompts/spec_review.md"` を追加し、`reifu preset apply` で未編集の `prompts/spec_review.md` のみを更新（利用者が観点を追記済みの場合はスキップ）できるようにする（既存 `preset apply` / `new` / `init` テストの期待ファイル一覧も更新）。
   * `internal/template/embedded/prompts/README.md.tmpl` と `prompts/README.md` に `prompts/spec_review.md`（仕様・設計レビュー用）・`prompts/review.md`（コード実装レビュー用）の役割分担と `reifu feature` / `reifu run --agent` / `--fix` の手順を反映する。
   * `README.md` と `HOWTO.md` に `reifu feature` の使い方（テキスト引数・`--file`・対話 Q&A・コンパニオン向け `--stream-json` + `--resume --reply`）、`prompts/spec_review.md` と `prompts/review.md` のカスタマイズ方法、`--agent` / `runner.agent` 統一（`--implementer` エイリアスと JSON の Breaking Change）、レビューの差し戻し既定と `--fix`・`--review-retries` を明記する（例示値に実ユーザー名・個人情報を使わない）。
   * `docs/design/01〜03` に実装との細部のズレがあれば最終調整する。
3. **チェックリスト更新**:
   * `docs/specs/028_feature_and_review_loop.md` の §4.3 の完了項目を `- [x]` にし、§4 全体が埋まっていることを確認する。

### Phase 32 からの引き継ぎ

* `presetPrompts` への `prompts/spec_review.md` の追加と、`preset apply` の更新・スキップのテスト（`cmd/reifu/preset_apply_test.go`）は Phase 32 で済んでいる。
* `FeatureOptions.RequestFile` / `ReplyFile` の相対パスは、`runner` ではプロジェクトのルートから解決する。`--dir` を付けたときもカレントディレクトリから読めるように、CLI で絶対パスにしてから渡す。
* `--fix` と `--review-retries` は、明示されたときだけ `ReviewFixSet` / `ReviewRetriesSet` を立てる（再開時は保存値を使う）。`--timeout` を明示したときは `TimeoutSet` を立てる（`0` は無制限）。
* `PromptUser` は回答を 1 つの文字列で返す。空の回答か `io.EOF` で `waiting_input` のまま終わり、ほかのエラーでは `failed` になる（質問は残り、`--reply` で再開できる）。
* 質問・判定はエージェント自身の返答（標準出力、または `claude`・`agy` の本文）から読む。E2E テストのフェイクエージェントは、`REIFU_FEATURE:` と `REIFU_REVIEW:` の行を標準出力に書く。
* エージェント実行前のエラー（前提チェックなど）では終端イベントが出ないので、CLI が `feature_failed` を補う。

## 3. テスト要件

* `cmd/reifu/feature_test.go`（E2E テスト、`t.TempDir()` 完結）を追加する:
  * 位置引数テキスト・`--file`・パイプ stdin からの実行。
  * `--file` / `--reply-file` の 256 KiB 超過・ディレクトリ指定・NUL バイト・不正 UTF-8 拒否。
  * `--json` / `--stream-json` での 1 ターン往復: `need_input` → Exit 0 & `waiting_input`（`pending_questions` / `feature_waiting_input` イベント確認、`stdout` が純粋 JSON/NDJSON であること）→ `--resume --session <id> --reply`（および `--reply-file`）で再開 → `completed` & 自動コミット確認。
  * 対話モード（`CLI.Stdin` 注入）で質問に対する回答を入力して連続ターンで完了するテスト。
  * `--dry-run`（テキスト・`--json`・`--stream-json`）。
  * `--session` パストラバーサル拒否、ホームディレクトリ拒否、`--json` & `--stream-json` 排他、`--cancel-on-stdin-eof` 動作検証。
  * `reifu new` / `init` で `prompts/spec_review.md` が生成され、`reifu preset apply` では未編集時のみ更新・カスタム観点追記済みならスキップされる検証。
* すべてのテストは実時間待機（長い sleep 等）なしで高速に完了すること。

## 4. 完了条件

* `gofmt -s -w .`、`go vet ./...`、`go test ./...`（`go test -race ./...` も）、`CGO_ENABLED=0 go build ./cmd/reifu` がすべて通ること。
* `reifu hook verify`（または同等の機密チェック含む検証）が通ること。
* 失敗時は `AGENTS.md` の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
