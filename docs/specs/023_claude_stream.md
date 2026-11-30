# 023_claude_stream — Claude に編集を許し、途中の様子と拒否を読む

## 1. 背景・目的

実地テスト（2026-11-30）で次の 2 つが見つかった。

* reifu は Claude を `claude -p` だけで起動し、生成する許可は `Bash(*)` だけなので、`workspace-write` でも Edit・Write が拒否された（`Claude requested permissions to write to <path>, but you haven't granted it yet.`）。
* `claude -p` は最後の返答しか出さないので、途中の様子が見えず、編集の拒否にも気づけない。

## 2. スコープ

### In-Scope
* 組み込みの Claude の起動引数に `--output-format stream-json --verbose` を足し、`sandbox.mode` が `read-only` 以外なら `--permission-mode acceptEdits` を足す
* Claude の stream-json を読み、返答の文・使ったツール・拒否をログに出し、コマンドの記録（`<phase>_commands.json`）に残す
* 拒否されたとき（deny のルールに当たったものを除く）はそのステップを失敗にする
* README・HOWTO・設計書の更新

### Out-of-Scope
* `danger-full-access` で `--permission-mode bypassPermissions` を使うこと（ADR-023 で使わないと決める）
* 利用者が差し替えたコマンド（`runner.agents`）の引数を変えること

## 3. 詳細仕様

### 3.1 起動引数

| `sandbox.mode` | 組み込みの Claude |
| --- | --- |
| `workspace-write`・`danger-full-access` | `claude -p --output-format stream-json --verbose --permission-mode acceptEdits` |
| `read-only` | `claude -p --output-format stream-json --verbose` |

プロンプトは今までどおり標準入力で渡す。

### 3.2 出力の読み方

* `claude` の名前の担当で、引数に `--output-format stream-json` があるとき（差し替えたコマンドも含む）に読む。それ以外は今までどおりそのまま流す。
* 1 行 1 つの JSON を読む。
  * `assistant` の `text` はそのままログに出す。`tool_use` は覚えておき、Bash ならコマンドを取り出す。
  * `user` の `tool_result` で、そのツールの結果を `[tool] Bash: <command> (ok)` / `(error)` としてログに出し、コマンドを記録する。
  * `system` の `permission_denied` は拒否として記録し、`[tool] <tool>: <command or path> (denied: <理由>)` をログに出す。メッセージが `has been denied` の形（deny のルール）なら `deny_rule`、それ以外（確認が要る・安全のための確認）は `headless_auto_deny`。
  * `result` は最後のものを使う（Stop フックのあとにもう一度返答すると複数出る）。`assistant` の文が 1 つも出ていなければ `result` の文を出す。
  * JSON でない行はそのままログに出す。
* 結果の決め方
  * `result` がないときは失敗。
  * `is_error` が真、または `subtype` が `success` でなければ失敗。
  * `headless_auto_deny` の拒否があれば失敗にし、拒否されたツール・コマンドと「`.reifu.jsonc` の `permissions.allow_commands` に足して `reifu run --resume`」をエラーに入れる。`result.permission_denials` にだけあるものも拒否として数える。
  * `deny_rule` の拒否は記録だけして失敗にしない（意図した禁止のため）。

## 4. 受け入れ基準

- [x] `workspace-write` の Claude はファイルを編集できる（`--permission-mode acceptEdits`）。`read-only` では付けない
- [x] Claude の途中の返答とツールの結果がログに出る
- [x] 確認が要って拒否されたツールがあればそのステップが失敗し、拒否の内容がイベントと `summary.md` に出る
- [x] deny のルールに当たった拒否は記録だけで失敗にしない
- [x] README・HOWTO・設計書（ADR-023）に書かれている
