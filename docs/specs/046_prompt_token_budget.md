# 046: プロンプトのトークン肥大化を防ぐ仕組み（`featureInventory` 制限・`lessons` 推奨上限警告・仕様索引）

## 1. 背景・目的

継続的な機能追加により、`docs/specs/`（45 件超）・`prompts/phases/`（62 件超）・`docs/lessons/` が単調に肥大化し、`reifu feature` / `reifu run` / `reifu spec review` の毎ターンで入力トークンが膨らみ続ける構造になっていた。

本仕様では、ドキュメント整理（`CORE.md` スリム化・`02_data_modeling.md` 分割・オンデマンド参照化）に続き、ランナー側のプロンプト生成と運用ルールに肥大化を抑えるガードを組み込む。

### In-Scope
* `featureInventory` の列挙を直近 10 件＋省略件数に制限する（次の連番は従来どおり全件から算出）
* `docs/lessons/` の推奨上限（`RecommendedLessonsBytes = 8 KiB`）を定め、`lessonQuality` 指示への反映と、超過時の診断警告（1 実行につき最大 1 回）を追加する（ハード上限 `MaxLessonsBytes = 64 KiB` は後方互換のため維持）
* `docs/specs/README.md` に全仕様書の 1 行索引を整備し、オンデマンド参照の入口とする

### Out-of-Scope
* `MaxLessonsBytes`（64 KiB）の引き下げによる既存プロジェクトのエラー化（互換性維持のため警告に留める）
* `.reifu.jsonc` の新しい設定キーの追加（定数でシンプルに保つ）
* プロンプト本文の英語化

## 2. 詳細仕様

### 2.1 `featureInventory` の直近件数制限（`internal/runner/feature_prompt.go`）
* 定数 `maxFeatureInventoryItems = 10`。
* 対象ディレクトリ（`docs/specs`・`prompts/phases`）の通常 `.md` ファイルを辞書順で走査し、最大連番 `maxNumber` は**全件**から算出する。
* ファイル数が `maxFeatureInventoryItems` 以下のときは従来どおり全件を列挙する。
* ファイル数が `maxFeatureInventoryItems` を超えるときは、末尾 `maxFeatureInventoryItems` 件（最新の連番群）だけを列挙し、直前に以下の 1 行を出力する：
  * `（ほか <N> 件は省略。必要ならこのディレクトリか README.md を確認）`
* 末尾の `次の連番: <番号>` は全件の最大連番 + 1 を維持する。

### 2.2 `docs/lessons/` の推奨上限と肥大化警告（`internal/runner/lessons.go` 他）
* 定数 `RecommendedLessonsBytes = 8 << 10`（8 KiB）。ハード上限 `MaxLessonsBytes = 64 << 10` は維持する。
* `lessonQuality` の保存指示に「8 KiB（目安）以内に収め、超える場合は特定機能固有のメモを設計書・テストへ委ねて整理し、ハード上限 64 KiB 以下で保存する」旨を明記する（既存の品質・禁止事項の文言は維持）。
* 警告出力の条件と文言：
  * `len(raw) > RecommendedLessonsBytes` のとき、診断出力（`Diagnostics`）へ以下の 1 行を出す（実行は止めない）：
    `warning: <rel> is <bytes> bytes (recommended <= 8192 bytes); consolidate or prune old entries to reduce prompt tokens`
  * `reifu run`・`reifu feature`・`reifu spec review` では `execution` ごとに最大 1 回だけ警告する（複数フェーズ・複数ターンで重複出力しない）。
  * `reifu lessons extract` では抽出後に読み込んだ知見ファイルが `RecommendedLessonsBytes` を超えていれば警告し、レポートの `Warnings` にも含める。
  * `len(raw) <= RecommendedLessonsBytes` またはファイル未存在時は一切出力しない。

### 2.3 `docs/specs/README.md` の索引整備
* reifu 自身の `docs/specs/README.md` に `001`〜`046` の仕様書一覧（ファイル名と 1 行概要）を置く。

## 3. 受け入れ基準

- [x] `featureInventory` が 10 件以下では全件、11 件以上では直近 10 件＋省略行を出力し、`次の連番` は全件の最大値 + 1 になる（T1）
- [x] `lessonQuality` が 8 KiB 目安と整理方針を含み、既存の品質要件を保持する（T2）
- [x] `docs/lessons/*.md` が 8 KiB 超のとき、`run` / `feature` / `spec review` は 1 実行につき 1 回だけ警告を出し、8 KiB 以下では出さない（T2, T3）
- [x] `lessons extract` の抽出結果が 8 KiB 超のとき、警告と `report.Warnings` に反映され、実行自体は成功する（T4）
- [x] `docs/specs/README.md` に全仕様書の索引がある

## 4. テスト設計

| ID | 対象 | 置き場所 | テスト名 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `featureInventory` の境界（0 件・10 件・15 件・変則連番の最大値） | `internal/runner/feature_test.go` | `TestFeatureInventoryBounds` | Small |
| T2 | `withLessons` の 8 KiB 境界（ちょうど 8 KiB は無警告、8 KiB+1 は 1 回だけ警告）と `lessonQuality` の文言 | `internal/runner/lessons_test.go` | `TestLessonsSizeWarning` | Small |
| T3 | `reifu run` で 8 KiB 超の `code_review.md` が複数フェーズでも 1 回だけ警告され、通常完了する | `internal/runner/lessons_test.go` | `TestRunWarnsOnceForLargeLessons` | Medium |
| T4 | `lessons extract` で抽出後ファイルが 8 KiB 超のとき警告が出て `Warnings` に入り成功する | `internal/runner/lessons_test.go` | `TestExtractLessonsWarnsWhenLarge` | Medium |

* **ケース**: 正常系（10 件以下・8 KiB 以下）、境界値（ちょうど 10 件 / 11 件、ちょうど 8192 B / 8193 B）、重複抑制（2 回以上 `withLessons` を呼んでも 1 回のみ）。
* **差し替えるもの**: 外部プロセスを使う T3・T4 は既存の偽エージェントヘルパー（`TestHelperLessonsAgent` / `fixture`）と `t.TempDir()` を使用し、実時間を待たない。T1・T2 は 1 プロセス内の一時ディレクトリのみ（Small）。
* **手動確認**: なし（すべて自動テストで検証可能）。
