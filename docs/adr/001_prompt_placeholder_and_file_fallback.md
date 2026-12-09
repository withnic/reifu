# ADR-001: 引数プロンプト差し込み（`{prompt}`）と長文プロンプトのファイル退避

Date: 2026-11-28

## Status

Accepted

## Context

Antigravity CLI（`agy` 1.5.18）の `--print` / `-p` / `--prompt` はフラグ値としてプロンプト文字列を受け取り、標準入力（`stdin`）から生 Markdown を読まない（`--input-format stream-json` は独自 NDJSON を要求する）。一方、Windows の `CreateProcessW` にはコマンドライン全体で 32,767 UTF-16 コード単位の上限があり、レビュープロンプト（`prompts/review.md`＋差分サマリー）や長大なフェーズ仕様書は上限に達しうる。Linux でも 1 引数あたり `MAX_ARG_STRLEN`（128 KiB）の制約がある。

上限超過時にエラー停止する案もあったが、規模の大きいフェーズやレビュー差分で自動実行が途中で破綻する。

## Decision

1. `runner.agents` の `argv[1:]` に `{prompt}` を含む場合、シェルを介さず `exec.CommandContext` の引数要素へプロンプト本文（BOM 除去・LF 正規化）を展開し、`cmd.Stdin` は `nil` とする。`argv[0]` への `{prompt}` 配置はバリデーションで拒否する。
2. Windows 互換エスケープ後のコマンドライン長（UTF-16 コード単位、NUL 終端含む）を全 OS 共通で算出し、**24,000 UTF-16 コード単位**を超える場合は本文を `.reifu/runs/<run-id>/<phase>_<step>_prompt.md` へアトミック書き出しした上で、`Read the full instructions from <path> and follow them completely.` という短い指示文を `{prompt}` へ展開する。退避後なお 32,767 単位を超える場合のみ明確なエラーとする。

## Consequences

* 上限超過時にエラー停止する案に比べ、規模の大きいフェーズやレビュー差分でも自動実行が途中で破綻せず完走できる。
* `.reifu/runs/<run-id>/` はプロジェクトワークスペース配下かつ Git コミット対象外であり、`.gitignore` 配下であっても `agy` から追加権限なしで読み取れることを実機で確認済みである。
* 全 OS 共通のしきい値（24,000 UTF-16 単位 ≒ 最大約 72 KiB UTF-8）にすることで、Windows の 32,767 上限と Linux の 128 KiB 引数上限の双方を余裕をもって回避しつつ、CI 上でのテスト挙動を決定的に保てる。
