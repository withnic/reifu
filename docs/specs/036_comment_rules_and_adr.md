# 036: 生成する CORE.md にコメントのルールと ADR を足す

## 1. 背景・目的

reifu が生成するプロジェクトのエージェントは、関数の上に長い説明を書いたり、「以前は〜だった」「〜のように書いている」といった変更の経緯や書き方の説明をコメントに残したりしがちである。こうしたコメントはコードと食い違いやすく、読む側のトークンも増やす。一方で、なぜその関数・構成・通常と異なる処理を選んだかという判断は残す場所がなく、コメントか `docs/design/03_architecture.md` の「設計判断・ハマりどころメモ（ADR）」に混ざっている。

本仕様では、`reifu new` / `reifu init` が生成するテンプレートに次を足す。

1. `CORE.md` にコメントのルールの節（§5）を足す。
2. 判断を残す場所として `docs/adr/` と、書き方・命名・テンプレートを説明する `docs/adr/README.md` を生成する。
3. `docs/design/03_architecture.md` の §6 から設計判断を外し、ADR との役割を分ける。

あわせて、reifu 自身の ADR（`docs/design/03_architecture.md` にある ADR-001〜030）も同じ形で `docs/adr/` に 1 件 1 ファイルで移す（§2.8）。生成物と reifu 自身で ADR の置き方をそろえ、設計書を読むたびに過去の判断の経緯まで読まなくて済むようにする。reifu 自身の `CORE.md` の §5（コメントのルール）の追加は対象外とする。

## 2. 詳細仕様

### 2.1 `CORE.md.tmpl` に足す節（§5 コードのコメント）

`internal/template/embedded/common/CORE.md.tmpl` の `## 4. テストの回し方（トークンと時間を節約する）` の節の後、`[[ if .Commands ]]`（`## Development commands`）の前に、次の節を足す。`.Commands` の有無に関係なく常に出力する（`[[ if ]]` の外に置く）。言語に依存する語（言語名・ツール名）は書かない。

```markdown
## 5. コードのコメント

* **書きすぎない**: コメントはコードだけでは分からないことに限る。自明なこと、コードの書き方の説明（「〜のように書いている」）、変更前と変更後の説明（「以前は〜だった」「〜に変更した」）は書かない。変更の経緯はコミットメッセージに書く。
* **関数の上は 2 行まで**: 関数・メソッドの宣言の直前のコメント（ドキュメントコメント・docstring を含む）は 2 行以内にする。3 行以上書かない。
* **補足は直上に 1 行**: 処理の途中にどうしても補足が要るときは、その処理の直上に 1 行だけ書き、コードに寄り添わせる。
* **判断は ADR に残す**: なぜその関数・アーキテクチャ・通常と異なる処理を選んだかは、コメントではなく `docs/adr/` の ADR に書く（書き方は `docs/adr/README.md`）。コードから参照するときは `ADR-001` のように番号だけを書く。
* **古いコメントを残さない**: 変更する箇所に、今のコードと合わないコメントや、なくなった仕様についてのコメントがあれば、同じ変更で直すか消す。
* **マジックナンバーを使わない**: 意味のある数値はコードに直接書かず、名前の付いた定数にする。0・1・-1 のような自明な値と、テストの入力値・期待値は除く。
* **対象外**: ライセンス表記、リンター・コンパイラへの指示（警告の抑制など）、自動生成されたコードのコメントはこの節の対象外とする。
```

* 見出しは `## 5. コードのコメント` とする（`## ` で始まる見出しにする。`preset apply` の `developmentSection` と `subagent init` の `subagentRulesSection` は次の `## ` 見出しまでを節とみなすので、§5 を `## Development commands` の前に置けば両者の取り出し範囲は変わらない）。
* `## Development commands` は従来どおり最後の節のままにする（`reifu subagent init` は委譲ルールを末尾に追記する）。

### 2.2 `CORE.md.tmpl` の既存の記述の更新

| 場所 | 変更 |
| :---- | :---- |
| §1 の `docs/design/03_architecture.md` の説明 | 「…・テスト戦略・設計判断メモ」→「…・テスト戦略・ハマりどころ・環境制約メモ」 |
| §1 の参照ドキュメント一覧 | `docs/specs/` の行の前に `` * `docs/adr/`: 設計判断の記録（ADR。なぜその関数・構成・通常と異なる処理を選んだか。書き方・命名・テンプレートは `docs/adr/README.md`） `` を足す |
| §3 の「知見の還元」 | 「実装・レビュー中に判明したドメイン仕様・環境制約は `docs/design/` へ、設計判断は `docs/adr/` へ簡潔に反映して正本を最新に保つこと。」 |

### 2.3 `docs/adr/README.md` の生成

* 新しいテンプレート `internal/template/embedded/adr/README.md.tmpl` を作り、`RenderWithOptions` の `opts.Docs` のときに `docs/adr/README.md` として描く（`docs/specs/README.md` と同じ扱い。`--no-docs` では作らない）。
* `docs/adr/` にはほかのファイル（`.gitkeep` など）を置かない（README があればディレクトリは Git に残る）。
* 中身（見出し・項目はこのとおり。文の細部は実装で整えてよい）:

````markdown
# ADR（Architecture Decision Records）— [[ .ProjectName ]]

このディレクトリには、設計上の判断を 1 件 1 ファイルで残します。

## 何を書くか

* なぜその関数・アーキテクチャ・ライブラリ・通常と異なる処理を選んだか（コードのコメントには書かず、ここに残す。`CORE.md` §5）
* 検討して採らなかった案と、その理由

次のものはここに書きません。

| 内容 | 書く場所 |
| :---- | :---- |
| 今の構成・依存の向き・ディレクトリ構成（判断の結果） | `docs/design/03_architecture.md` |
| 環境の落とし穴・ツールの制約と回避策 | `docs/design/03_architecture.md` §6 |
| 機能ごとの要件と進み具合 | `docs/specs/` |
| 変更の経緯 | コミットメッセージ |

## 命名

* `NNN_<topic>.md`（3 桁の連番と、英小文字・数字・`_` の題名）。例: `001_use_sqlite.md`
* 番号は使い回さない。本文・設計書・コードからは `ADR-001` のように番号で参照する。

## 運用

* 判断したときに書く（あとに回さない）。
* `Accepted` の ADR の本文は書き換えない（誤字の修正を除く）。判断を変えるときは新しい ADR を作り、古い ADR の Status を `Superseded by ADR-NNN` に、新しい ADR の Status の下に `Supersedes ADR-NNN` を書く。
* 1 件を短く保つ（1 画面に収まる程度）。

## テンプレート

Michael Nygard の形式（Status / Context / Decision / Consequences）に合わせる。

```markdown
# ADR-NNN: <判断の題名>

Date: YYYY-MM-DD

## Status

<!-- Proposed / Accepted / Deprecated / Superseded by ADR-NNN のどれか -->

## Context

<!-- 何に困っていたか・どんな制約があったか。検討して採らなかった案と、その理由もここに書く -->

## Decision

<!-- 何を選んだか（「〜する」と言い切る） -->

## Consequences

<!-- この判断で何が良くなり、何を受け入れたか（悪いことも書く） -->
```
````

* 見出し（`Status`・`Context`・`Decision`・`Consequences`）と Status の値は、一般的な形式とツール（adr-tools など）に合わせて英語のままにする。本文は日本語でよい。
* ファイル名は adr-tools の `NNNN-title.md` ではなく `NNN_<topic>.md` にする（reifu の `docs/specs/`・`prompts/phases/` と同じ付け方にし、既存の `ADR-001` のような 3 桁の参照とそろえる）。

* テンプレートの区切りは `[[ ]]` のまま。README に `[[` を含む文は書かない。

### 2.4 `03_architecture.md.tmpl` との役割分担

`docs/design/03_architecture.md` は「今の構成（判断の結果）」の正本、`docs/adr/` は「なぜそうしたか（判断）」の記録とし、同じことを両方に書かない。

| ファイル | 書くこと |
| :---- | :---- |
| `03_architecture.md` §1〜5 | 今の技術スタック・構成・依存の向き・境界・テスト戦略。理由は書かず、必要なら `ADR-NNN` を参照する |
| `03_architecture.md` §6 | 環境固有の落とし穴・ツールの制約・回避策（判断ではない事実）。日付付き |
| `docs/adr/NNN_*.md` | 判断（選んだもの・理由・却下案・結果）。1 件 1 ファイル |

`internal/template/embedded/docs/03_architecture.md.tmpl` を次のように変える。

* 冒頭の記入ガイド: 「常に最新のシステム構成・依存ルール・セキュリティ境界・ハマりどころを保つ正本。なぜその構成を選んだかという判断は `docs/adr/` に ADR として残し、ここには結果だけを書く。」
* §3 のディレクトリ構成の `docs/` の下に `├── adr/` を足す（`agents/` の後、`design/` の前。行末コメントは「設計判断の記録（ADR）」）。
* §6 の見出しを `## 6. ハマりどころ・環境制約メモ` に変え、説明のコメントを「開発中に見つけた環境固有の落とし穴・ツールの制約・回避策を日付付きで簡潔に記録する。なぜその設計を選んだか（判断）は `docs/adr/` に書き、ここには書かない。」に、例を「（例）`YYYY-MM-DD`: 落とし穴と回避策（関連: ADR-001）」に変える。

### 2.5 プロンプトのテンプレートの更新

| テンプレート | 変更 |
| :---- | :---- |
| `prompts/phase0.md.tmpl` | Step 2 の `03_architecture.md` の説明の「設計判断メモ」を「ハマりどころ・環境制約メモ」に変える。Step 2 の一覧に「`docs/adr/001_*.md` 〜: 初回の技術選定（言語・主要ライブラリ・データストアなど）のうち理由を残すべき判断（書き方は `docs/adr/README.md`）」を足す。Step 3 の 3（完了境界）のファイル一覧に `docs/adr/` を足す。 |
| `prompts/add_feature.md.tmpl` | Step 2 に 3 項目目「判断（なぜその関数・構成・通常と異なる処理を選んだか）があれば、`docs/adr/` に次の連番で ADR を足す（`docs/adr/` がない古いプロジェクトでは `docs/design/03_architecture.md` に書く）。」を足す（`prompts/` のない古いプロジェクトでも `reifu feature` が使うので、ない場合の行き先を書く）。 |
| `prompts/review.md.tmpl` | 5 の 1 項目目を「今回判明したドメインルール・環境制約の `docs/design/` への反映漏れ、設計判断の `docs/adr/` への記録漏れがないか。」に変える。3（実装品質）の末尾に「`CORE.md` §5 のコメントの決まり（関数の上は 2 行まで・自明な説明や書き方・変更前後の説明を書かない・補足は直上に 1 行・古いコメントを残さない・名前のないマジックナンバーを使わない）を破っていないか。」を足す。 |

`prompts/review.md` は `preset apply` の更新対象（`presetPrompts`）ではないので、既存プロジェクトでは変わらない（§2.6）。

### 2.6 既存プロジェクトへの反映

既存のコマンドの挙動は変えず、次のとおりとする。新しいコマンドやオプションは足さない（YAGNI。CORE.md 構成への移行（仕様 032）と同じく手動で移す）。

| 操作 | `CORE.md` §5 | `docs/adr/README.md` | `03_architecture.md` §6 |
| :---- | :---- | :---- | :---- |
| `reifu preset apply <name>` | 足さない。`## Development commands` の節（と前の描画のままの委譲ルール）だけを置き換える。既に §5 があれば、そのまま残る | 作らない | 変えない |
| `reifu preset apply`（同じプリセット） | 何も書かない（`changed: false`） | 作らない | 変えない |
| `reifu sync` | 変えない | 作らない | 変えない |
| `reifu init`（`--force` なし） | 既存の `CORE.md` が新しい描画と違えば `initialize CORE.md: file exists (use --force)` で止まる（今までどおり） | 止まった場合は作らない | 変えない |
| `reifu init --force` | 新しい描画で丸ごと置き換える（利用者が書き足した内容も消える） | 作る（既にあって違えば置き換える） | 雛形で置き換える（書いた設計も消える） |

既存プロジェクトに取り込む手順（`HOWTO.md` に書く）:

1. プロジェクトの外の作業用ディレクトリに、同じプリセットで雛形を作る（例: `reifu new <作業用ディレクトリ> --preset <name> --no-settings`）。
2. 作業用の `CORE.md` の `## 5. コードのコメント` の節を、自分の `CORE.md` の `## Development commands` の前に写す。§1 の参照ドキュメントに `docs/adr/` の行を足し、§3 の「知見の還元」を §2.2 のとおりに直す。
3. 作業用の `docs/adr/README.md` を自分の `docs/adr/README.md` に写す。
4. 必要なら `docs/design/03_architecture.md` §6 にある判断を `docs/adr/NNN_*.md` に移し、§6 には落とし穴・制約だけを残す（任意）。
5. 作業用ディレクトリを消す。

`reifu init --force` は利用者が書いた設計書・行動規範を消すので、取り込みの手段として勧めない。

### 2.7 エッジケース・制約

* **`--no-docs`**: `docs/adr/README.md` は作らないが、`CORE.md` §5 と §1 は `docs/adr/` を指す（`--no-docs` でも `CORE.md` が `docs/design/` を指すのと同じ扱い）。ADR を書くエージェントはディレクトリを作ってよい。
* **カスタムプリセット**: テンプレートは共通（`common/`・`adr/`）なので、カスタムプリセットでも同じく生成する。
* **ランナー**: `reifu spec review` が渡す設計書の一覧（`docs/design/*.md`）に `docs/adr/` は足さない（範囲外）。
* **機密スキャン**: 生成する ADR の README に、ホームのパス・メールアドレスなど機密スキャンに掛かる値を書かない。
* **文字コード**: 生成物は UTF-8（BOM なし）・LF。

### 2.8 reifu 自身の ADR の移し替え

reifu 自身の `docs/design/03_architecture.md` にある ADR を、§2.3 と同じ置き方・形式で `docs/adr/` に移す。

* **移す対象**: `## 4.7 ADR（アーキテクチャ決定記録）` の ADR-001〜013 と、`## コンパニオンとのプロセス連携` の後ろに続いている ADR-014〜030。合わせて 28 件（ADR-020・021 は欠番）。
* **ファイル名**: `docs/adr/NNN_<topic>.md`。番号は今の番号のままにする。欠番は作らず、番号も使い回さない（次の ADR は 031）。題名は ADR の見出しから英小文字・数字・`_` で短く付ける（例: `001_prompt_placeholder_and_file_fallback.md`）。
* **形式**: §2.3 のテンプレート（`# ADR-NNN: <題名>`・`Date:`・`## Status`・`## Context`・`## Decision`・`## Consequences`）に整える。
  * 今の **背景** は Context へ、**決定** は Decision へ、**採用理由**・**結果** などは Consequences へ移す。見出しのない箇条書きは内容に合わせて振り分ける。判断の中身・理由・数値は変えない（言い回しを整えるだけ）。
  * `Date:` は見出しの日付を使う。日付のない ADR（001〜005）は、その ADR を足したコミットの日付を `git log` で調べて書く。
  * Status は `Accepted` にする。本文から後の ADR に置き換えられたと分かるものだけ `Superseded by ADR-NNN` にする。
* **`docs/adr/README.md`**: §2.3 のテンプレートを `ProjectName` を `reifu` にして描いた内容で作る（生成物と同じ文面）。
* **`03_architecture.md`**: `## 4.7` の見出しの下は「設計判断は `docs/adr/` に 1 件 1 ファイルで残す（書き方は `docs/adr/README.md`）」の 1 文だけにし、ADR の本文を消す。`## コンパニオンとのプロセス連携` の後ろの ADR-014〜030 の節も消す。本文中の `ADR-0xx` の参照は番号のままで通じるので書き換えない。
* **reifu 自身の `CORE.md`**: §1 の参照ドキュメント一覧の `docs/specs/` の行の前に `` * `docs/adr/`: 設計判断の記録（ADR。書き方・命名・テンプレートは `docs/adr/README.md`） `` を足す。
* **書き換えないもの**: 完了済みのフェーズファイル（`prompts/phases/20_*.md` など）にある「`03_architecture.md`（ADR-0xx）」という参照は過去の記録なので変えない。ほかの設計書・仕様書・コードの `ADR-0xx` の参照も変えない。

## 3. 受け入れ基準

- [ ] すべての内蔵プリセットで、生成した `CORE.md` に `## 5. コードのコメント` の節があり、§2.1 の各項目（2 行以内・直上に 1 行・変更前と変更後・ADR・古いコメント・マジックナンバー）が含まれ、`## 4. テストの回し方` の後、`## Development commands` の前に 1 回だけ出る
- [ ] `workflow.commands` が空の設定で描いた `CORE.md` にも §5 が出る
- [ ] 生成した `CORE.md` §1 に `docs/adr/` と `docs/adr/README.md` が含まれ、「設計判断メモ」が含まれない。§3 の「知見の還元」が設計判断の行き先として `docs/adr/` を指す
- [ ] `Render(cfg, true)` が `docs/adr/README.md` を描き、命名（`NNN_<topic>.md`）・運用（置き換え）・テンプレート（`Date:`・`## Status`・`## Context`・`## Decision`・`## Consequences`）・03 との役割分担の表を含む。`Render(cfg, false)` は描かない（`--no-docs` の生成ファイル数は変わらない）
- [ ] 生成した `docs/design/03_architecture.md` の §6 の見出しが `## 6. ハマりどころ・環境制約メモ` になり、`docs/adr/` を指し、§3 のディレクトリ構成に `adr/` がある。旧見出し「設計判断・ハマりどころメモ（ADR）」は含まれない
- [ ] 生成した `prompts/phase0.md`・`prompts/add_feature.md`・`prompts/review.md` が §2.5 のとおりに `docs/adr/` とコメントの決まりを指す。`FeatureGuide` で描いた `add_feature` に `docs/adr/` がない場合の行き先がある
- [ ] 内蔵プリセットの生成物に、ほかのスタックの語が入らない（`TestPresetsLoadAndRenderBuiltins` の漏れ検査が通る）
- [ ] `reifu new` で `docs/adr/README.md` が作られ、`reifu new --no-docs` では作られない
- [ ] `reifu preset apply` が §5 のある `CORE.md` の §5 をそのまま残し、`## Development commands` の節だけを置き換える。`docs/adr/README.md` のないプロジェクトに `docs/adr/README.md` を作らない
- [ ] `README.md`・`HOWTO.md`（生成されるファイルの一覧・既存プロジェクトへの取り込み手順）と `docs/design/01〜03` が本仕様と食い違わない
- [ ] reifu 自身の `docs/adr/` に ADR-001〜019・022〜030 の 28 件が `NNN_<topic>.md` で 1 件 1 ファイルにあり、どれも §2.3 の形式（`Date:`・`Status`・`Context`・`Decision`・`Consequences`）で、`docs/adr/README.md` がある
- [ ] reifu 自身の `docs/design/03_architecture.md` に ADR の本文（`### ADR-` の見出し）が残らず、§4.7 が `docs/adr/` を指す。reifu 自身の `CORE.md` §1 に `docs/adr/` がある
- [ ] テストは実時間を待たず、`go test ./...` が通る
