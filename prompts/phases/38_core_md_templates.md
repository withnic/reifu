# Phase 38: CORE.md 構成のテンプレート・`reifu new` / `reifu init`・`preset apply` / `subagent init`（`docs/specs/032_core_md_layout.md` Part 1/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復・実時間待機テスト禁止）
* `docs/specs/032_core_md_layout.md`（本フェーズ担当: §2.1〜§2.7・§2.9 のテンプレート部分・§2.10、受け入れ基準 §4.1・§4.2）
* `docs/design/03_architecture.md` の ADR-027・ADR-015・ADR-014
* reifu リポジトリ自身の `CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md`・`docs/agents/agy.md`（生成する雛形の手本）
* 既存コード:
  * `internal/template/engine.go`・`internal/template/engine_test.go`
  * `internal/template/embedded/common/AGENTS.md.tmpl`・`embedded/presets/*.jsonc`・`embedded/prompts/*.md.tmpl`・`embedded/docs_prompts/stage*.md`・`embedded/docs/03_architecture.md.tmpl`・`embedded/agents/ts-electron/codex.md.tmpl`
  * `internal/app/init_cmd.go`・`internal/app/link_cmd.go`（`protectedLinkPaths`）
  * `internal/app/preset_apply.go`（`planPresetFiles`・`developmentSection`・委譲ルールの描き直し）
  * `internal/app/subagent_cmd.go`（`subagentRulesSection`・`appendMarkdownSection`）
  * `internal/syncer/instructions.go`・`internal/syncer/sync.go`（`Options`。§2.10 の事前確認の入力を足す）
  * `internal/compiler/claude.go`（`ResolveVerifyCommand`。`Hooks` の判定の根拠）
* 影響するテスト（`reifu new` が作る `AGENTS.md` に Development commands の節や委譲ルールがある前提のもの）:
  * `cmd/reifu/main_test.go`（`reifu new` / `reifu init` / `reifu link` の E2E。`AGENTS.md` の見出し・中身を見る箇所）
  * `cmd/reifu/preset_apply_test.go`（`AGENTS.md` の Development commands の節の書き換え・スキップ）
  * `cmd/reifu/stage_prompts_test.go`（生成した `AGENTS.md` の中身・`subagent init` の委譲ルール）
  * `cmd/reifu/agent_overrides_test.go`（`preset apply` 後の `AGENTS.md` のコマンド）

## 2. 今回の実装タスク

1. **テンプレートの分割（§2.1〜§2.4）**:
   * `common/AGENTS.md.tmpl` の本文を `common/CORE.md.tmpl` に移し、見出しを `# CORE.md — [[ .ProjectName ]]` にする。旧 SSOT の引用ブロックを §2.2 のエージェント共通構成の説明に置き換える。`## Development commands` の節は `CORE.md.tmpl` に置く。
   * `common/CLAUDE.md.tmpl`・`common/GEMINI.md.tmpl`・`common/agy.md.tmpl` を足し、`common/AGENTS.md.tmpl` を Codex 用の入口のファイルに書き換える（§2.1・§2.3・§2.4 の文面。検証コマンドは決め打ちせず `hooks.verify_command` を指す）。
   * `TemplateData` に `Hooks bool`、`RenderOptions` に `NoHooks bool` を足す。`Hooks` の判定（`NoHooks` が偽かつ「`verify_command` が空でない、または `verify_command_windows` と `verify_command_unix` の両方が空でない」）と、入口のファイルの検証の指示の出し分けは §2.3 の表どおり。対象エージェントの判定は `.Config.Agents.Targets` から行う（必要ならテンプレート関数を足す。テンプレートデリミタは `[[ ]]` のまま）。
   * `RenderWithOptions` が 5 つのファイルを返すようにする（`--no-docs` でも返す）。`docs/agents/agy.md` は共通テンプレートから出し、プリセット固有の `agents/<preset>/` と重なったらエラーにする。
2. **プリセット（§2.5）**: 内蔵プリセット 5 つの `links.targets` を `[]` にし、`agents.gemini_context_file: "GEMINI.md"` を足す。`model.DefaultGeminiContextFile` は変えない。
3. **`reifu new` / `reifu init`（§2.3・§2.5・§2.10）**:
   * `agents.gemini_context_file` が空なら `"GEMINI.md"` を入れてから描く。
   * `links.targets` に `CORE.md`・`CLAUDE.md`・`AGENTS.md`・`GEMINI.md` があれば、ファイルを書く前に Exit 1 で止める（メッセージにパスと `links.targets` の対処）。
   * `RenderOptions.NoHooks` に `--no-hooks || --no-settings` を渡す。
   * `protectedLinkPaths` に `CORE.md` を足す。
   * 既存ファイルの扱い（`--force`・`docs/agents/` は上書きしない）は今の仕組みのまま通ることを確かめる。
   * 既存の `.agents/rules/reifu-agent.md`（§2.10）: 事前確認の dry-run 同期に、書き込み後の `docs/agents/agy.md` の中身（既存ならディスク、なければ雛形）を渡す入力を `syncer.Options` に足し、ドリフトなら `--force` なしでファイルを書く前に `initialize .agents/rules/reifu-agent.md: file exists (use --force)` で Exit 1 にする。syncer の判定規則は変えない。
4. **`reifu preset apply`（§2.6）**: テンプレートを分けると `AGENTS.md` に節がなくなり、今のコードは空の節で置き換えて既存の `AGENTS.md` の節を消すので、同じフェーズで直す。
   * `## Development commands` の書き換え先を `CORE.md` → `AGENTS.md` の順に選ぶ。新しい節は書き換え先に関係なく新プリセットで描いた `CORE.md` から取り出す。取り出せないときは書き換えずスキップする。
   * リンクの張り直しは書き換え先が `AGENTS.md` のときだけにする。スキップ時の `skipped` と理由の表示を §2.6 に合わせる。
   * 委譲ルールの描き直し先を §2.7 と同じ選び方（`CORE.md` があれば `CORE.md`、なければ `AGENTS.md`）にする。条件（前の描画と同じときだけ置き換える）は今と同じ。
   * `docs/agents/` の追加から共通の `docs/agents/agy.md` を外す。
5. **`reifu subagent init`（§2.7）**: 委譲ルールの追記先を `CORE.md`（通常ファイルがあれば）→ `AGENTS.md` の順に選ぶ。リンクの張り直しは `AGENTS.md` のときだけ。
6. **生成するプロンプト・文書の参照（§2.9 のテンプレート部分）**: `prompts/phase0.md.tmpl`・`review.md.tmpl` は `CORE.md`、`add_feature.md.tmpl`・`spec_review.md.tmpl` は「`CORE.md`（ない場合は `AGENTS.md`）」、`docs_prompts/stage1〜3*.md` は `CORE.md`（reifu リポジトリの `docs/prompts/` と同じ文面）、`docs/03_architecture.md.tmpl` のディレクトリ構成、`agents/ts-electron/codex.md.tmpl` の文面を直す。

## 3. テスト要件

* `internal/template/engine_test.go`: 既存の `files["AGENTS.md"]` を見ていたアサーションは、中身が移った `files["CORE.md"]` を見るように直す（仕様変更に伴う付け替え。アサーションを緩めたり消したりしない）。§4.1 のテンプレートの項目（5 ファイル・`@CORE.md` の有無・フックの出し分け（OS 別の値が片方だけのときを含む）・`hooks.verify_command` を指す文面・agy.md の 3 項目・プリセットの既定・`agy.md.tmpl` がプリセットにないこと・プロンプトの参照）を足す。
* `cmd/reifu/main_test.go` など: `reifu new` / `reifu init` の E2E で §4.1 の項目（5 ファイルと `.agents/rules/reifu-agent.md`、`CLAUDE.md` がリンクでないこと、`.gemini/settings.json` の `context.fileName`、`--no-hooks`・`--no-settings`（どちらも「自分で回す」指示）・`--dry-run --json`、カスタムプリセットの `gemini_context_file` 補完と `links.targets` のエラー、既存ファイルと `--force`、ハードリンクの `CLAUDE.md` の置き換え、既存の `.agents/rules/reifu-agent.md` の扱い）を確かめる。`# AGENTS.md — <name>` の見出しを見ていた箇所は `CORE.md` の見出しに付け替える。既存のテストでプリセットの `links.targets` が `CLAUDE.md`・`GEMINI.md` である前提のもの（`reifu link` の修復など）は、古い構成を `.reifu.jsonc` で明示して作るように直し、古い構成の挙動の検証は残す。
* `cmd/reifu/preset_apply_test.go`・`stage_prompts_test.go`・`agent_overrides_test.go`: `reifu new` が作った CORE.md 構成を前提にしている箇所は `CORE.md` を見るように付け替える。§4.2 の項目（CORE.md 構成で `CORE.md` の節だけ変わる・`--dry-run --json` の `files`・古い構成（`CORE.md` を消し、`AGENTS.md` に節を持たせ、`links.targets` を明示して作る）で `AGENTS.md` の節が新しい内容になり消えないこととリンク・見出しの選び方とスキップ・`agy.md` を作らない・`ts-electron` の `codex.md`・委譲ルールの描き直し先（CORE.md 構成と古い構成）・`subagent init` の追記先と `--force`）を確かめる。古い構成の挙動を確かめるテストは消さずに残す。
* すべて `t.TempDir()` で完結し、実時間を待たないこと。

## 4. 完了条件

* まず `go test ./internal/template/ ./internal/syncer/ ./internal/app/ ./cmd/reifu/` を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けない。並行処理は変えないので `-race` は不要。同じ全体テストを二重実行しない）。
* `docs/specs/032_core_md_layout.md` の §4.1・§4.2 の完了項目を `- [x]` にする。
* 失敗時は `CORE.md` の 3 段階エスカレーション修復（各段階 3 回、計 9 回まで）で直す。解決しない場合は `BLOCKED_REPORT.md` を作成して終了する。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc`・`CORE.md`・入口のファイルは書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
