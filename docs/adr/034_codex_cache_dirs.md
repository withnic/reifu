# ADR-034: Codex の sandbox に言語のキャッシュへの書き込みを許す

Date: 2026-12-13

## Status

Accepted

## Context

Codex の sandbox はワークスペースの外に書けないため、Go のビルドキャッシュに書けず、実装担当（`workspace-write`）の `go vet` が `Access is denied` で失敗し、レビュー担当（`read-only`）は一時ディレクトリも作れず `go test` を動かせなかった（仕様 042 §1.1）。キャッシュに書けないときの失敗は一定しない（`go test` はキャッシュ済みの結果で通ることがあり、`go vet` は失敗する）。

採らなかった案:

* **設定に任意のコマンドを書かせ、gate と同じく承認の記録を持つ**: 承認の仕組みが増える。名前を選ぶだけで要件を満たせる。
* **すべての OS で読み取り専用の担当を権限プロファイルに置き換える**: 効き方を確かめたのは Windows だけで、確かめていない OS では読み取り専用が崩れるおそれがある。
* **キャッシュを空の一時ディレクトリやワークスペースの中に向ける**: 毎回フルビルドになり、ステップの時間切れになる。
* **レビュー担当を `workspace-write` にする**: レビュー担当がプロジェクトを書き換えられる。
* **`-s read-only` のまま権限プロファイルを足す**: `-s` がプロファイルより優先され、効かない（仕様 042 §1.1）。
* **環境変数とホームからの既定の場所でキャッシュを求める**: `go env -w` の設定を拾えない。
* **`reifu sync` で `.codex/config.toml` に `writable_roots` を書く**: 利用者ごとのホームのパスがリポジトリに入り、機密スキャンに当たり、ほかの利用者の環境とも合わない。

## Decision

* キャッシュは名前の一覧としてプリセットの `workflow.cache_dirs` に持つ（go-cli は `GOCACHE`・`GOMODCACHE`・`GOTMPDIR`）。場所を調べるコマンドは reifu のコードの固定の表（`internal/model/cache_dirs.go`）に置き、設定では名前を選ぶだけにする。`workspace-write` のエージェントは `.reifu.jsonc` を書き換えられ、調べるコマンドは reifu が sandbox の外で動かすので、任意のコマンドを書けると承認のない sandbox の出口になる（ADR-017 が gate に承認を求めるのと同じ理由）。設定の文字列でない要素は読み込みの JSON の型エラーで止め、位置つきの文言のための独自の型は作らない（表の名前の検証と二重になるため）。
* 調べるコマンドは `GOTOOLCHAIN=local` を足し、ホームを作業ディレクトリに起動する（プロジェクトの `go.mod` の `toolchain` の行で、sandbox が書ける `GOMODCACHE` のツールチェーンを sandbox の外で動かさないため）。PATH の相対の項目（`exec.ErrDot`）とプロジェクトルートの中の実行ファイルは使わない。
* 実装担当には `-c sandbox_workspace_write.writable_roots=[...]`、読み取り専用の担当には権限プロファイル（`-s read-only` を `-c sandbox_mode="read-only"` に置き換え、`default_permissions="reifu_read_only"` と `permissions.reifu_read_only.filesystem`）を渡す。`sandbox_mode` を残すのは、プロファイルを解さない Codex でも読み取り専用に倒れるようにするため。読み取り専用の担当に許すのは、キャッシュと `:tmpdir`（`go test` の作業ディレクトリと `t.TempDir()` のため）への書き込みだけで、ワークスペース（`:root`）は読み取りのまま。
* 権限プロファイルは実機で確かめた Windows だけに当てる。最終レビューには前後の `snapshotWorktree` の比較があるが、フェーズのレビューにはワークスペースの変化を見つける処理がなく、確かめていない OS で読み取り専用が崩れても気づけないため。ほかの OS では `-s read-only` のままにし、警告とレビュー担当への「未確認として扱う」注意を出す。
* パスの安全確認は、禁止する場所の一覧（ホームとその祖先・機密の場所・ボリュームのルート・プロジェクトルートに重なる場所）に加え、今の利用者が sandbox の外ですでに書けることを確かめる。Windows の elevated sandbox は渡したディレクトリに ACL を残すので、設定の誤りで返ったシステムやほかの利用者のディレクトリに、利用者自身が持たない権限を与えないため。
* 機密の場所（Codex のホーム・`~/.claude`・`~/.gemini`・`~/.ssh`・利用者の設定のディレクトリ・macOS のログイン項目・Windows の PowerShell のプロファイル・PATH の絶対パスの項目）は、ここに書けると sandbox の設定の書き換え・ログオン時やシェルの起動時の実行・次のランで reifu が探す実行ファイルの差し替えで、sandbox の外でコードが動くので拒む。「PATH を信頼する」のは sandbox が PATH の項目に書けないときだけ成り立つ。一覧は網羅にしない。値を決めるのは利用者自身の Go の設定だけで、エージェントは選べないため。
* キャッシュのパスはランの起動引数にだけ使い、`.codex/config.toml`・ラン記録・ログ・警告には書かない。

## Consequences

Codex が Go のプロジェクトで自分の作業を実行して確かめられる（Windows では読み取り専用のレビュー担当も）。

受け入れたこと:

* `GOCACHE`・`GOMODCACHE` は利用者のほかのプロジェクト、sandbox の外の gate や `reifu hook verify` と共有される。sandbox の中のエージェントがここに書けるので、悪意のある項目でのちのビルドを汚すおそれがある（`GOCACHE` は中身を確かめずに使われ、`GOMODCACHE` は展開済みのモジュールとツールチェーンを持つ）。読み取り専用のレビュー担当にとっては新しい書き込みである。`go vet`・`go test` を確実に動かすために許し、疑わしいランのあとは gate の前に `go clean -cache`・`go mod verify`・`go clean -modcache` で確かめ、戻す（HOWTO）。
* OneDrive などで移したドキュメントの場所は標準ライブラリで求めきれず、移した先の PowerShell のプロファイルは拒めない。キャッシュをドキュメントの下に置かないよう HOWTO に書く。
* 一覧にないホームの中の場所（例: `~/Documents` の下）が設定の誤りで返ると、書き込みを許してしまう。
* reifu を管理者・root で動かすと、今の利用者が書けるかの確認が効かない。
* Windows 以外の読み取り専用の Codex は、今と同じくテストを実行できないことがある（M2 で確かめたら別の仕様で広げる）。
* 利用者の `~/.codex/config.toml` の `writable_roots` は、ランの中では置き換わる。
