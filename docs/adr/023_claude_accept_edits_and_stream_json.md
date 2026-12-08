# ADR-023: Claude は acceptEdits と stream-json で動かし、拒否で止める

Date: 2026-11-30

## Status

Accepted

## Context

`claude -p` だけでは、`.claude/settings.json` の許可が `Bash(*)` だけなので Edit・Write が拒否される。`workspace-write` は「作業ツリーを書いてよい」という意味である。`bypassPermissions` を使うと確認なしで許可リストの外のコマンドまで動くようになり、Bash の範囲は `permissions.allow_commands` で決める、という reifu の前提が崩れる。Codex の `danger-full-access` が外すのはサンドボックスで、許可の確認とは別のもの。`claude -p` は最後の返答しか出さない。

2026-11-30 に Claude Code 2.1.332 で確かめた形: 拒否は `{"type":"system","subtype":"permission_denied","tool_name","tool_use_id","decision_reason_type","message"}` と、最後の `result` の `permission_denials`。deny のルールに当たると `message` が `... has been denied.`、確認が要ったものは `requires approval`・`requested permissions to ...`。Stop フックのあとにもう一度返答すると `result` が複数出る。

## Decision

* `workspace-write` では `--permission-mode acceptEdits` を付ける。`read-only` では付けない（編集は拒否され、ステップが失敗する）。
* `danger-full-access` でも `acceptEdits` にとどめ、`bypassPermissions` は使わない。
* `--output-format stream-json --verbose`（`--verbose` がないと Claude Code が受け付けない）で途中の文とツールの結果をログに出す。`result` が複数出るときは最後のものを使う。
* 拒否の扱いは agy の読み手（`agy_output.go`）にそろえ、確認が要って拒否されたものは失敗にする。deny のルールは意図した禁止なので記録だけにする。

## Consequences

* 確認が要って拒否されたまま続けても、作業が欠けたまま次のステップに進むだけなので、失敗にして止める。
* Bash の範囲は引き続き `permissions.allow_commands` で決まる。
