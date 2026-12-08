# ADR-005: プリセット既定の権限方針（`allow_commands: ["*"]`＋強化 `deny_commands`）と `--strict` 切替

Date: 2026-11-28

## Status

Accepted

## Context

ヘッドレス連続実行（`reifu run`）ではビルド・テスト以外にも `ls` / `mkdir` / `rg` / `git status` 等の補助コマンドが多用されるため、厳格ホワイトリストを既定にすると `agy` や Gemini CLI で頻繁に停止・調整が必要になり実用性を損なう。一方で高リスクな不可逆操作（`git push`・`git reset --hard`・`git clean`・`git checkout --`・`git branch -D`・`rm -rf`・Windows の `Remove-Item -Recurse` / `rd /s` / `rmdir /s` / `del /s`）は全環境で確実に抑止したい。

## Decision

1. 全内蔵プリセットの既定を `"allow_commands": ["*"]`＋クロスプラットフォーム強化 `deny_commands`（Git 破壊系＋Unix `rm -rf`＋Windows 再帰削除系）とする。
2. 各プリセットに従来の個別コマンド許可リストを `permissions.strict_allow_commands` として保持し、`reifu new --strict` / `reifu init --strict` 指定時のみ `allow_commands` へ展開する（生成される `.reifu.jsonc` には `strict_allow_commands` を出力せず `version: 1` スキーマを維持）。
3. `agy` 向け `deny_commands` コンパイル（`internal/compiler/agy.go`）では、Windows の大文字小文字非区別コマンド（`Remove-Item` / `rd` / `rmdir` / `del` / `erase`）にトークン単位の `(?i)` を付与し、`remove-item -recurse` や `RD /S` のような表記揺れも確実に拒否する（`git branch -D` は安全な `-d` と区別するため大文字小文字を維持）。

## Consequences

* **既知の制約**: Windows の `agy` では `echo hi && git push` のように連結されたコマンドが単一行マッチへフォールバックする場合があり、先頭一致の `deny` ルールだけではすり抜けうる。不可逆なリモート反映を防ぐにはリモート未設定・認証分離・`--strict` の併用を推奨する。
