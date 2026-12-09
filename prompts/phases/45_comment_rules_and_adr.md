# Phase 45: 生成する CORE.md のコメントのルールと ADR（`docs/specs/036_comment_rules_and_adr.md`）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/036_comment_rules_and_adr.md`（本フェーズ担当: 全体仕様・受け入れ基準 §3）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（ADR-030）
* 既存コード・テンプレート:
  * `internal/template/engine.go`、`internal/template/engine_test.go`
  * `internal/template/embedded/common/CORE.md.tmpl`
  * `internal/template/embedded/docs/03_architecture.md.tmpl`
  * `internal/template/embedded/prompts/phase0.md.tmpl`、`add_feature.md.tmpl`、`review.md.tmpl`
  * `internal/template/embedded/specs/README.md.tmpl`（`docs/adr/README.md` の生成の手本）
  * `internal/app/preset_apply.go`（`developmentSection`。挙動は変えない）
  * `cmd/reifu/preset_apply_test.go`、`cmd/reifu/main_test.go`・`core_layout_test.go`、`internal/app/init_cmd.go` の生成対象と事前検査
  * `README.md`、`HOWTO.md`（「パターン A」の生成されるファイルの一覧、「Phase 0 のあとでプリセットを切り替える」）

## 2. 今回の実装タスク

1. **`CORE.md.tmpl`**（仕様 §2.1・§2.2）:
   * §4 の後、`[[ if .Commands ]]` の前（`[[ if ]]` の外）に `## 5. コードのコメント` の節を仕様の文面どおりに足す。言語名・ツール名は書かない。
   * §1 の `03_architecture.md` の説明を「…・ハマりどころ・環境制約メモ」に変え、`docs/specs/` の行の前に `docs/adr/` の行を足す。§3 の「知見の還元」を仕様 §2.2 の文に変える。
2. **`docs/adr/README.md` の生成**（仕様 §2.3）:
   * `internal/template/embedded/adr/README.md.tmpl` を作る（仕様の見出し・表・テンプレートを含める。見出しの `[[ .ProjectName ]]` を一度だけ展開する）。
   * `internal/template/engine.go` の `RenderWithOptions` で、`opts.Docs` のときに `files["docs/adr/README.md"] = "adr/README.md.tmpl"` を足す。
3. **`03_architecture.md.tmpl`**（仕様 §2.4）: 記入ガイド、§3 のディレクトリ構成の `adr/`、§6 の見出し・説明・例を変える。
4. **プロンプトのテンプレート**（仕様 §2.5）: `phase0.md.tmpl`・`add_feature.md.tmpl`・`review.md.tmpl` を仕様の表のとおりに変える。
5. **ドキュメント**:
   * `HOWTO.md`: 「パターン A」の生成されるファイルの一覧の `docs/` に `adr/`（`README.md`。設計判断の記録）を足す。「Phase 0 のあとでプリセットを切り替える」の 3 の更新しないものの列挙に「`CORE.md` のコメントのルール（§5）の追加と `docs/adr/` の作成」を足す。2 章に「既存プロジェクトにコメントのルールと ADR を取り込む」の小節を作り、仕様 §2.6 の手順 1〜5 と、`reifu init --force` を勧めない理由を書く。
   * `README.md`: 特徴（SSOT の行の近く）またはクイックスタートの後に、生成される `CORE.md` にコメントのルールが入り、設計判断は `docs/adr/`（書き方は `docs/adr/README.md`）に残すこと、既存プロジェクトへの取り込みは HOWTO を参照することを 1〜2 文で足す。
   * `docs/design/01〜03` と食い違いがないか確かめる（設計書の更新は済んでいる）。
   * `docs/specs/036_comment_rules_and_adr.md` §3 の完了した項目を `- [x]` にする。

## 3. テスト要件

* **`internal/template/engine_test.go`**:
  * `TestPresetsLoadAndRenderBuiltins` の必須ファイル一覧に `docs/adr/README.md` を足す（`Render(cfg, false)` のファイル数 8 / ts-electron 9 は変えない）。各プリセットで `CORE.md` に `## 5. コードのコメント` が 1 回だけあり、`## 4. テストの回し方` より後・`## Development commands` より前にあること、仕様 §2.1 の対象外・古いコメントの扱いと主な語句（「2 行以内」「直上に 1 行だけ」「変更前と変更後」「`docs/adr/`」「マジックナンバー」）を含むことを確かめる。§1 に `docs/adr/README.md` があり「設計判断メモ」がないことも確かめる。
  * `docs/adr/README.md` が `NNN_<topic>.md`・`Date:`・`## Status`・`## Context`・`## Decision`・`## Consequences`・`Superseded by ADR-NNN`・`docs/design/03_architecture.md` を含むこと。
  * `docs/design/03_architecture.md` が `## 6. ハマりどころ・環境制約メモ` と `docs/adr/` を含み、`設計判断・ハマりどころメモ（ADR）` を含まないこと。
  * `prompts/phase0.md`・`prompts/add_feature.md`・`prompts/review.md` と `FeatureGuide(cfg, false)` の出力が `docs/adr/` を含み、`FeatureGuide` に旧構成と `--no-docs` の行き先が区別して書かれ、`review.md` がコメントの決まり（`CORE.md` §5）を含むこと。
  * `workflow.commands` を空にした設定で描いた `CORE.md` にも §5 があること。
  * 既存の漏れ検査（ほかのスタックの語）がそのまま通ること。
* **`cmd/reifu/`**:
  * `reifu new` で `docs/adr/README.md` ができ、`--no-docs` ではできないこと（既存の `new` のテストに足す）。
  * `cmd/reifu/preset_apply_test.go`: 既存の `CORE.md` の比較（`prefix + Development commands + suffix`）が §5 を含む `CORE.md` で通り、適用後も `## 5. コードのコメント` が 1 回だけ残ること。§5 のない旧構成にも §5 を新設しないこと。`docs/adr/README.md` を消したプロジェクトで `preset apply` しても `docs/adr/README.md` が作られないこと。
* `cmd/reifu/main_test.go` のセットアップテストを使い、仕様 §3 の `init --dry-run --json`、作成・再実行、README 競合時の非破壊停止と `--force` の対照を検証する。`t.TempDir()` 内で外部相当のディレクトリを用意し、`docs/adr` がそこへのリンクなら `--force` でも書けないことを確認する。カスタムプリセットのリンク先が README の生成先と同じときは Docs 有効・`--force` でも書く前に拒否することを検証する。リンクを作れない Windows 環境ではリンクのケースだけを既存テストと同様に扱う。
* 現行バイナリで描いた旧プリセットのプロンプトと異なる旧版 `add_feature.md` は適用時に保持される。手動移行の HOWTO でこの条件とプロンプトの差分取り込みを説明する。
* 実時間を待つテストは書かない。

## 4. 完了条件

* 既定 30 分の最後の数分を検証・修正に確保する。作業中は変更したテストを `-run` で絞り、仕上げは `reifu hook verify` を 1 回通す（機密スキャン・gofmt・vet・全体テスト）。環境変数 `CGO_ENABLED` を `0` に設定して `go build -o <一時出力先> ./cmd/reifu` を確認する。
* `internal/app/preset_apply.go` など既存コマンドの挙動は変えない。
* reifu 自身の `CORE.md`・`.reifu.jsonc`・`prompts/phases/completed.json`・`.reifu/` 配下は書き換えない。reifu 自身の ADR の `docs/adr/` への移し替え（仕様 §2.8）は Phase 46 で行うので、このフェーズでは `docs/design/03_architecture.md` の ADR を動かさない。
* 仕様 §3 の reifu 自身の `docs/adr/` に関する 2 項目は Phase 46 で `- [x]` にするので、このフェーズでは触らない。
* 一時ファイル・デバッグ出力を残さない。コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* 残課題や注意点（あれば）
