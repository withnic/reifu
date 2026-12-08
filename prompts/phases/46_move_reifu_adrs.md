# Phase 46: reifu 自身の ADR を docs/adr/ に移す（`docs/specs/036_comment_rules_and_adr.md` §2.8）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・UTF-8/LF）
* `docs/specs/036_comment_rules_and_adr.md`（本フェーズ担当: §2.3 の ADR の形式・§2.8 の移し替え・受け入れ基準 §3 の reifu 自身の `docs/adr/` に関する 2 項目）
* `docs/design/03_architecture.md`（移す元: `## 4.7 ADR（アーキテクチャ決定記録）` の ADR-001〜013 と、`## コンパニオンとのプロセス連携` の後ろの ADR-014〜030）
* `internal/template/embedded/adr/README.md.tmpl`（Phase 45 で作った ADR の README のテンプレート）

## 2. 今回の実装タスク

1. **`docs/adr/README.md`**: `internal/template/embedded/adr/README.md.tmpl` を `ProjectName` を `reifu` にして描いた内容で作る（`[[ ... ]]` を手で置き換えてよい）。
2. **ADR を 1 件 1 ファイルに移す**（仕様 §2.8）:
   * ADR-001〜019・022〜030 の 28 件を `docs/adr/NNN_<topic>.md` に作る。番号は今のまま。欠番（020・021）は作らない。
   * 各ファイルを `# ADR-NNN: <題名>`・`Date: YYYY-MM-DD`・`## Status`・`## Context`・`## Decision`・`## Consequences` の形に整える。背景 → Context、決定 → Decision、採用理由・結果など → Consequences。判断の中身・理由・数値は変えない。
   * 日付のない ADR-001〜005 は、`git log -S "### ADR-001" --format=%ad --date=short -- docs/design/03_architecture.md` のようにしてその ADR を足したコミットの日付を調べて書く。
   * Status は `Accepted`。本文から後の ADR に置き換えられたと分かるものだけ `Superseded by ADR-NNN`。
3. **`docs/design/03_architecture.md`**: `## 4.7` の見出しの下を「設計判断は `docs/adr/` に 1 件 1 ファイルで残す（書き方は `docs/adr/README.md`）。」の 1 文だけにする。`## コンパニオンとのプロセス連携` の後ろの ADR-014〜030 の節を消す（その節の ADR 以外の本文は残す）。本文中の `ADR-0xx` の参照は変えない。
4. **reifu 自身の `CORE.md`**: §1 の参照ドキュメント一覧の `docs/specs/` の行の前に `` * `docs/adr/`: 設計判断の記録（ADR。書き方・命名・テンプレートは `docs/adr/README.md`） `` を足す。§5（コメントのルール）は足さない。
5. **仕様**: `docs/specs/036_comment_rules_and_adr.md` §3 の reifu 自身の `docs/adr/` に関する 2 項目を `- [x]` にする。

## 3. 確認

* `grep -c "^### ADR-" docs/design/03_architecture.md` が 0、`ls docs/adr/` が README と 28 件の ADR を返す。
* 各 ADR に `## Status`・`## Context`・`## Decision`・`## Consequences` が 1 回ずつある。
* 完了済みのフェーズファイル（`prompts/phases/` の 45 より前）や、ほかの設計書・仕様書・コードの `ADR-0xx` の参照は書き換えない。

## 4. 完了条件

* Go のコードは変えない。仕上げに `reifu hook verify` が通ること（機密スキャンに掛かる値を ADR に書かない）。
* `.reifu.jsonc`・`prompts/phases/completed.json`・`.reifu/` 配下は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 作ったファイルの一覧（ADR の番号とファイル名）
* 日付を `git log` で調べた ADR とその日付
* `Superseded by` にした ADR とその理由（あれば）
* 検証コマンドの結果
