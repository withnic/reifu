# 029_review_lessons — レビュー知見の蓄積・自動注入と `reifu lessons`

## 1. 背景・目的

`reifu run` や `reifu feature` のレビュー結果は `.reifu/runs/<run-id>/<phase>_review.md` および `.reifu/features/<session-id>/review_*.md` に保存されるが、`.reifu/` は Git 管理外のローカルログであり、次のフェーズや次の機能追加には自動では活かされない。また、過去のランで既に溜まっているコードレビュー履歴から再発防止の学びを振り返る手段もない。

本仕様では、コードレビューと仕様・設計レビューそれぞれの学びを Git 管理下の専用ファイル（`docs/lessons/code_review.md`・`docs/lessons/spec_review.md`）へ蓄積し、以下の 3 つを実現する。

1. **自動注入**: `reifu run` では実装担当・レビューワーの双方へ `docs/lessons/code_review.md` を、`reifu feature` では設計担当・レビューワーの双方へ `docs/lessons/spec_review.md` を自動でプロンプトに添付し、同じ指摘の再発を防ぐ。
2. **差し戻し時の自動蓄積**: レビューで差し戻し修正（`review_fix`）または `--fix` による修正が発生した際、今後も再発しうる一般的なルールだけを 1〜2 行で簡潔に該当ファイルへ追記・統合させる。
3. **過去履歴からの抽出コマンド（`reifu lessons`）**: 既に `.reifu/runs/` や `.reifu/features/` に溜まっているレビューレポートをまとめて振り返り、重複を除いた再発防止チェックリストを `docs/lessons/*.md` へ整理・追記できるようにする。

---

## 2. スコープ

### In-Scope

* 知見ファイル（Git 管理対象・任意作成）:
  * `docs/lessons/code_review.md`（コード実装・コードレビュー用）
  * `docs/lessons/spec_review.md`（仕様書・設計書・フェーズ計画レビュー用）
* `reifu run` / `reifu feature` のプロンプトへの自動注入（担当エージェント・レビューワー双方）
* `reifu run` / `reifu feature` の差し戻し修正（`review_fix`）および `--fix` 時における自動追記指示
* 新コマンド `reifu lessons`（`show` またはサブコマンド省略で現状一覧、`extract` で過去レビュー履歴からの抽出・整理・機密スキャン・自動コミット）
* `README.md`・`HOWTO.md`・`prompts/README.md`・`docs/design/01〜03` の更新

### Out-of-Scope

* プロジェクト横断のグローバル知見ストア（`~/.reifu/` 等への保存は行わずプロジェクトローカル完結とする）
* `reifu new` / `reifu init` での空の `docs/lessons/*.md` の事前生成（最初の自動追記または `reifu lessons extract`、あるいは手動作成時に初めて生成する）
* レビュー履歴以外のソース（Git コミットログ全体や外部 Issue トラッカー等）からの自動抽出

---

## 3. 詳細仕様

### 3.1 知見ファイルの配置・形式・読み込み規則

* **配置パス**:
  * コードレビュー用: `docs/lessons/code_review.md`
  * 仕様・設計レビュー用: `docs/lessons/spec_review.md`
* **位置づけ**: 利用者およびプロジェクトの文書として Git 管理対象とする（`model.RuntimePaths` に含めず、`reifu init --force` や `reifu sync` でも上書きしない）。
* **形式と制約**:
  * UTF-8（BOM なし）・LF 改行・Markdown 形式。
  * 読み込みサイズ上限: **64 KiB**（`docs/agents/<agent>.md` と同一上限）。上限超過、非通常ファイル（シンボリックリンク・ディレクトリ等）、不正な UTF-8、NUL バイトを含む場合はエラー（Exit 1）とする。
  * ファイルが存在しない、または空白のみの場合は「知見なし」としてエラーにせずスキップする。
  * パス検証は必ず `fsx.ValidateWithinRoot` と `fsx.OpenRegular` 経由で行う。
* **記述構造と抽出品質基準（再現性の担保）**:
  * 単なる指摘メモの羅列にならないよう、カテゴリ見出し（例: `## ドメイン・仕様`、`## セキュリティ・境界`、`## 互換性・出力契約`、`## 環境・OS・並行性`、`## テスト・検証`、該当があるもののみ）の下に、**「対象・条件 → 守るルール（理由）」** の形式で 1 項目 1〜2 行にまとめる。
  * **採択するもの（再現性のある知見）**: このプロジェクト固有のドメインルール・不変条件、仕様の落とし穴、互換性・出力契約、セキュリティ境界、OS/環境差異、アーキテクチャ規約など、将来の別フェーズ・別機能でも繰り返し当てはまる具体的なルール。
  * **除外するもの（ノイズ）**: 今回限りの個別バグや特定行のタイポ、どのプロジェクトでも自明な一般論・精神論（例: 「エラー処理をしっかり書く」「テストを網羅する」）、`AGENTS.md` 等の基本規約の単純な言い換え、秘密情報・個人情報。
  * 既存項目と重複・類似する場合は追記せず統合し、現行の設計と矛盾して陳腐化した項目は整理・削除する。一般化できる再現性のある学びがなければ無理に追記せず無変更とする。

### 3.2 `reifu run` / `reifu feature` への自動注入

* **`reifu run`**:
  * `docs/lessons/code_review.md` が存在して中身があるとき、各ステップの実行前に読み込み、**実装担当（`implement` / `review_fix` / `*_gate_fix`）** と **レビューワー（`review`）** のプロンプト末尾（制御マーカー指示の前、または `docs/agents/<agent>.md` の前）へ以下の見出しで自動添付する：
    * `## 過去のコードレビューからの学び（docs/lessons/code_review.md）`
  * 組み込みエージェント・カスタムエージェントの双方に添付する（プロジェクトの設計指針として全エージェントへ共有する）。
* **`reifu feature`**:
  * `docs/lessons/spec_review.md` が存在して中身があるとき、設計ターン（`plan`）・設計レビュー（`review`）・差し戻し修正（`review_fix`）のプロンプトへ以下の見出しで自動添付する：
    * `## 過去の仕様・設計レビューからの学び（docs/lessons/spec_review.md）`
* ラン・セッション途中で知見ファイルが追記された場合は、次フェーズ／次ターンで最新の内容を再読み込みして反映する。

### 3.3 差し戻し修正（`review_fix`）および `--fix` 時の自動蓄積

* **`reifu run`**:
  * 差し戻し修正プロンプト（`review_fix`）および `--fix` 指定時のレビュープロンプトへ、§3.1 の抽出品質基準に沿った以下の指示を付与する：
    * 今回のレビュー指摘のうち、このプロジェクトのドメイン・仕様・互換性・セキュリティ・OS/環境差異など**今後のフェーズでも再現性のある具体的なルール**だけを抽出し、`docs/lessons/code_review.md`（未存在なら新規作成）へカテゴリ別に「対象・条件 → 守るルール（理由）」の 1〜2 行で追記すること。
    * 個別バグ・タイポ・自明な一般論・秘密情報は書かないこと。既存項目と重複・類似する場合は統合し、再現性のある学びがなければファイルを変更しないこと。
* **`reifu feature`**:
  * 差し戻し修正プロンプト（`review_fix`）および `--fix` 指定時の設計レビュープロンプトへ、同様に仕様・設計・フェーズ分割における再現性のあるドメイン／仕様ルールだけを `docs/lessons/spec_review.md` へ追記・統合する指示を付与する。
* 追記された内容は、そのまま通常の修正コミット（`reifu run` の `fix(review): ...`、`reifu feature` の `docs(feature): ...`）に含まれ、コミット前機密スキャン（`scan`）の対象となる。

### 3.4 新コマンド `reifu lessons`

#### サブコマンド構文

```text
reifu lessons [show] [dir] [--json]
reifu lessons extract [dir] [options]
```

#### `reifu lessons [show] [dir]`（既定・読み取り専用）

* エージェントを起動せず、`docs/lessons/code_review.md` と `docs/lessons/spec_review.md` の存在・項目数（箇条書き行 `- ` / `* ` の件数）・バイト数・本文、および `.reifu/runs/` のコードレビュー履歴件数・`.reifu/features/` の仕様レビュー履歴件数を表示する。
* ロックを取得せず高速に動作する。
* `--json` 出力（`LessonsReport`）:

```json
{
  "root": "/abs/path/to/project",
  "code": {
    "path": "docs/lessons/code_review.md",
    "exists": true,
    "items": 5,
    "bytes": 640,
    "history_reports": 13,
    "content": "..."
  },
  "spec": {
    "path": "docs/lessons/spec_review.md",
    "exists": false,
    "items": 0,
    "bytes": 0,
    "history_reports": 0
  }
}
```

#### `reifu lessons extract [dir]`（過去レビュー履歴からの抽出・整理）

| フラグ | 説明 |
| :--- | :--- |
| `--kind <all\|code\|spec>` | 抽出対象種別（既定 `all`: 履歴が存在する種別のみ実行） |
| `--agent <name>` | 抽出・整理を行うエージェント（既定: `runner.agent` / `runner.implementer`） |
| `--limit <N>` | 種別ごとに参照する最新レビュー履歴の最大件数（既定 `20`、範囲 `1..100`） |
| `--no-commit` | 更新後の自動 Git コミットを省略する |
| `--allow-dirty` | 未コミット変更がある作業ツリーでの実行を許可する |
| `--dry-run` | 対象レビュー履歴と実行計画のみ表示し、エージェント起動・書き込みを行わない |
| `--timeout <dur>` | エージェント呼び出し 1 回あたりの制限時間（既定: `workflow.step_timeout` または `30m`、`0` で無制限） |
| `--json` | 計画または実行結果を単一 JSON で `stdout` 出力 |

#### `extract` の実行フロー

1. **前提チェック**:
   * ホームディレクトリ直下拒否、`--kind`（`all` / `code` / `spec`）および `--limit`（`1..100`）検証。
   * `.reifu/run.lock` を取得（`--dry-run` 除く）。
   * `BLOCKED_REPORT.md` 確認、利用上限チェック、プロジェクト信頼チェック（警告）、Git リポジトリ＆ワークツリールート・dirty チェック（`--allow-dirty` で許可、`--no-commit` 時は Git 必須としない）。
2. **レビュー履歴の収集**:
   * `code`: `.reifu/runs/<run-id>/*_review.md` を新しいラン順（`run_id` 降順、同一ラン内はファイル名昇順）で走査し、最大 `--limit` 件を安全読み取り（`fsx.ValidateWithinRoot` + `fsx.OpenRegular`）。
   * `spec`: `.reifu/features/<session-id>/review_*.md` を新しいセッション順（`session_id` 降順、同一セッション内はファイル名昇順）で走査し、最大 `--limit` 件を安全読み取り。長いプロンプトの退避ファイル（`*_prompt.md`）は除く。
   * 対象レビュー履歴が 0 件の場合: エージェントを起動せず「抽出対象のレビュー履歴がありません」と出力して **Exit 0** で終了する。
   * プロンプト膨張防止のため、各レビューファイルは最大 **8 KiB**（末尾優先・UTF-8 境界切り詰め）、種別ごとの履歴合計は最大 **128 KiB** に収める。
3. **エージェントによる抽出・整理**:
   * 種別ごと（`code` / `spec`）に、対象レビュー履歴＋既存の `docs/lessons/<kind>_review.md`（存在する場合）をプロンプトへ渡し、§3.1 の抽出品質基準に沿って以下を指示する：
     * レビュー指摘のうち、このプロジェクト固有のドメインルール・不変条件・仕様の落とし穴・互換性・セキュリティ境界・OS/環境差異など**今後も再現性のある具体的なルールだけ**を抽出し、`docs/lessons/<kind>_review.md` へカテゴリ別の「対象・条件 → 守るルール（理由）」（1 項目 1〜2 行）として整理・更新すること。
     * 既存の項目と重複・類似するものは統合し、現行設計に照らして陳腐化した項目は削除すること。今回限りの個別バグ・ファイル固有のタイポ・自明な一般論（精神論）・秘密情報や個人パスは一切書かないこと。
     * 対象ファイル（`docs/lessons/<kind>_review.md`）以外のファイルは編集しないこと。
     * 完了後に最後の行へ `REIFU_LESSONS: done`（追記・更新すべき再現性のある学びがなく無変更のときは `REIFU_LESSONS: unchanged`）と書くこと。
   * `agy` / `claude` の stream-json 解析、ステップタイムアウト、利用上限検知/クリア、シグナルによるプロセスツリー終了（`KillTreeOnCancel`）を既存ランナーと共通適用する。
   * エージェント終了後、対象の `docs/lessons/<kind>_review.md` のサイズ上限（64 KiB）と UTF-8 を検証する。
4. **機密スキャン＆自動コミット**:
   * `!noCommit` かつ知見ファイルに変更がある場合、開始時になかった変更が更新した知見ファイル以外にあれば、コミットせず Exit 2 で停止する（`--allow-dirty` では、開始時と Git の状態が同じパスは対象外）。
   * そのうえで `scan.ScanWorktree` を実行する（`error` 検出時はコミットせず Exit 2 で停止）。
   * 問題なければ `CommitAll` でコミットする（メッセージ: `docs(lessons): update review lessons`）。
5. **`--json` 出力（`LessonsExtractReport`）**:
   * `root`, `kind`, `agent`, `dry_run`, `code_reports`（対象件数）, `spec_reports`（対象件数）, `updated_files`（必須配列 `[]string`）, `commit`（短縮 SHA、任意）, `warnings`（任意）。

### 3.5 セキュリティ制約

* すべてのファイル読み書き（`docs/lessons/*.md`・`.reifu/runs/`・`.reifu/features/`）は `fsx.ValidateWithinRoot` と `fsx.OpenRegular` / `fsx.WriteFileAtomic` 経由で行い、シンボリックリンク追従・パストラバーサルを拒否する。
* `docs/lessons/*.md` の読み込み上限を 64 KiB とし、不正 UTF-8・NUL バイトを拒否する。
* レビュー履歴の読み込みは 1 ファイル最大 8 KiB・種別合計最大 128 KiB に制限し、プロンプトインジェクションに備えてデータブロックとして明示分離する。
* `reifu lessons extract` のプロンプトで「対象知見ファイル以外は編集しない」「秘密情報・個人パスを書かない」ことを明示し、コミット前に `scan.ScanWorktree` で秘密情報・個人情報の混入を検査する。
* ホームディレクトリ直下での実行は無条件で拒否する。

---

## 4. 受け入れ基準

### 4.1 自動注入・自動蓄積・抽出コア（Phase 34）

- [x] `docs/lessons/code_review.md` が存在するとき、`reifu run` の実装担当・レビューワー双方のプロンプトへ自動注入される（未存在・空ファイル時はスキップ）
- [x] `docs/lessons/spec_review.md` が存在するとき、`reifu feature` の設計担当・レビューワー双方のプロンプトへ自動注入される（未存在・空ファイル時はスキップ）
- [x] `docs/lessons/*.md` が 64 KiB 超過・シンボリックリンク・NUL バイト・不正 UTF-8 の場合は安全にエラー（Exit 1）になる
- [x] `reifu run` / `reifu feature` の差し戻し修正（`review_fix`）および `--fix` 時のプロンプトに、再発防止ルールのみ簡潔に追記・統合する指示が含まれる
- [x] `internal/runner` の履歴収集が `.reifu/runs/*/*_review.md` と `.reifu/features/*/review_*.md` を新しい順・`--limit`・サイズ上限付きで安全に収集できる
- [x] `ExtractLessons` がフェイクエージェントで過去レビューから `docs/lessons/code_review.md` / `spec_review.md` を生成・更新し、機密スキャン後に自動コミットできる（履歴 0 件時はエージェント未起動で Exit 0、スキャンエラー時はコミットせず Exit 2）
- [x] すべての自動テストが実時間待機なしで高速に完了する

### 4.2 `reifu lessons` CLI・ドキュメント・E2E（Phase 35）

- [x] `reifu lessons`（および `reifu lessons show`）が知見ファイルの状態・項目数とレビュー履歴件数を表示し、`--json` で仕様どおりの単一 JSON を返す
- [x] `reifu lessons extract` が `--kind`・`--agent`・`--limit`・`--no-commit`・`--allow-dirty`・`--dry-run`・`--timeout`・`--json` の全オプションを正しく処理する
- [x] `--kind` / `--limit` の不正値、ホームディレクトリ直下、dirty 作業ツリー拒否、`BLOCKED_REPORT.md` 存在拒否、利用上限拒否がテストで検証されている
- [x] `README.md`・`HOWTO.md`・`prompts/README.md`・`docs/design/01〜03` が `reifu lessons` と `docs/lessons/*.md` の仕組みを矛盾なく説明している
