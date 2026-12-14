# Phase 55: Codex の sandbox で言語のキャッシュを使う — プリセット・レビュー担当への注意・文書（`docs/specs/042_codex_cache_dirs.md` §2.4・§2.6・§2.7）

* **レビュー**: light

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/042_codex_cache_dirs.md`（本フェーズ担当: §2.4 キャッシュを使えないときの扱い、§2.6 プリセット、§2.7 既知の制限、§3 テスト設計の T6・T7・文書の照合、§5 手動確認の手順。§2.1〜§2.3 は Phase 54 で実装済み）
* `docs/design/02_data_modeling.md`（`workflow.cache_dirs` の節、§2.4 の 10、§4.4 の `codex` の行）・`docs/design/03_architecture.md` §4.2
* 対象ファイル: `internal/template/embedded/presets/go-cli.jsonc`、`.reifu.jsonc`（本リポジトリ）、`internal/runner/` のレビューのプロンプトを組み立てる所（フェーズのレビュー・差し戻し後の再レビュー・`final_review.go` の最終レビュー。Phase 54 の引き継ぎを参照）、読み取り専用の Codex を起動する所（`run` のフェーズのレビュー・最終レビュー、`feature.go`・`spec_review.go`・`lessons_extract.go`）、`internal/template/embedded/prompts/review.md.tmpl`、`prompts/review.md`、`HOWTO.md`、新しい `docs/adr/034_codex_cache_dirs.md`、`docs/adr/README.md`（一覧があれば）
* 既存のテスト: `internal/runner/runner_test.go`（偽のエージェントのスクリプトの補助関数）、`internal/runner/lessons_test.go`、`internal/template/engine_test.go`（プリセットとレビューのプロンプトのテスト）

## 2. 今回の実装タスク

1. **プリセット**（§2.6）: `go-cli.jsonc` の `workflow` に `"cache_dirs": ["GOCACHE", "GOMODCACHE", "GOTMPDIR"]` を足す。本リポジトリの `.reifu.jsonc` の `workflow` にも同じものを、理由のコメント（仕様 042）つきで足す。ほかのプリセットには足さない。
2. **レビュー担当への注意**（§2.4）: 「レビュー担当にとって使えないキャッシュ」（Phase 54 で持った「使えないキャッシュ」に、`ReadOnlyProfile=false`（Windows 以外）で読み取り専用で起動するレビュー担当なら書けるキャッシュの名前も加えたもの。`--fix` のフェーズのレビューでは加えない。最終レビューは常に読み取り専用）が 1 つ以上あり、`run` のレビュー担当が組み込みの `codex` のとき、フェーズのレビュー（指摘のみ・`--fix`・差し戻し後の再レビュー）と最終レビューのプロンプトの末尾に、仕様書 §2.4 の「reifu からの注意（Codex の sandbox）」の節を足す（`<names>` は名前のカンマ区切り）。「指定なし」だけ・`cache_dirs` が空・レビュー担当が Codex でない・カスタムの Codex・実装担当には足さない。
3. **Windows 以外の読み取り専用の警告**（§2.4）: `ReadOnlyProfile=false` で書けるキャッシュが 1 つ以上あるとき、`-s read-only` の組み込みの `codex` を実際に起動する直前に、その実行（`run` のラン、`feature`・`spec review`・`lessons extract` の 1 回の実行）で最初の 1 回だけ `warning: codex read-only sandbox does not use cache dirs on this OS (unverified): <names>` を出す（名前だけ。出す先は Phase 54 の警告と同じ、`lessons extract --json` では `warnings`）。読み取り専用の Codex を起動しない実行（レビュー担当が Claude、レビューも最終レビューもない、`workspace-write` の実装担当だけ）では出さない。1 回だけにする印は実行の状態に持つ。
4. **生成するレビューのプロンプト**（§2.4）: `review.md.tmpl` の「最終検証」の項と本リポジトリの `prompts/review.md` の同じ項に、「sandbox などで実行できなかった確認は確認済みとせず、未確認として実行できなかったコマンドと理由を書く」を足す。
5. **文書**:
   * `HOWTO.md`: Codex の sandbox でキャッシュに書けるようにする仕組み（`workflow.cache_dirs` は固定の表の名前を選ぶだけで任意のコマンドは書けないことと理由、go-cli の既定、役割ごとに渡す引数、読み取り専用の担当に許す範囲（キャッシュと一時ディレクトリだけ、ワークスペースは読み取り専用のまま）とそれを Windows でだけ当てること（ほかの OS では `-s read-only` のままで警告と未確認の注意が出る）、使えない場所（ホーム全体・その祖先・機密の場所（Codex のホーム・`~/.claude`・`~/.gemini`・`~/.ssh`・`~/.config`・利用者の設定のディレクトリ・macOS のログイン項目・Windows の PowerShell のプロファイル（`~\Documents\PowerShell`・`~\Documents\WindowsPowerShell`。OneDrive などで移したドキュメントの場所は拒めないので、キャッシュをドキュメントの下に置かないこと）・PATH の絶対パスの項目（reifu が次のランで sandbox の外から `go` などを探すため））・ボリュームのルート・プロジェクトに重なる場所・ないディレクトリ・今の利用者が書けないディレクトリ）と警告、キャッシュのディレクトリがまだないとき（`directory does not exist` の警告。sandbox の外で `go mod download` するか `go env GOMODCACHE` の場所を作ると消える。仕様書 §2.7）、reifu を管理者・root で動かすと「今の利用者が書けるか」の確認が効かないので動かさないこと、`-c sandbox_workspace_write.writable_roots` が利用者の `~/.codex/config.toml` の `writable_roots` をランの中では置き換える（ランの中だけ、そこに書いたほかの場所に書けなくなる）こと、共有されるキャッシュを汚す危険（`GOCACHE` のコンパイル済みの出力・テストの結果、`GOMODCACHE` のモジュールとツールチェーン。sandbox の外の gate やほかのプロジェクトも使う）と確かめ方・戻し方（`go clean -cache`・`go mod verify`・`go clean -modcache`。疑わしいランのあとは gate の前に行う。仕様書 §2.5）、既存の go-cli のプロジェクトでは `reifu preset apply go-cli` または手で `cache_dirs` を足すこと、`preset apply` で手で足した `cache_dirs` が消えたときの戻し方（`--dry-run` で確かめる・足し直してコミット・ランの途中なら `--resume`。仕様書 §2.6）、ほかの言語は表にまだないこと（別の仕様で確かめてから足す）、Codex が起動しなくなったら `cache_dirs` を消すと今の引数に戻ること、Windows の elevated sandbox が渡したディレクトリに ACL を残すこと）。§4.4 相当の既定エージェントコマンドの表（`codex` の行）を `docs/design/02` と揃える。
   * `docs/adr/034_codex_cache_dirs.md`: 判断（キャッシュは名前の一覧としてプリセットの `workflow.cache_dirs` に持ち、場所を調べるコマンドは reifu のコードの固定の表（`internal/model/cache_dirs.go`）に置く／実装担当は `writable_roots`、読み取り専用の担当は権限プロファイルで `-s` を `-c sandbox_mode` に置き換える／読み取り専用の担当に `:tmpdir` とキャッシュへの書き込みを許す範囲と理由／権限プロファイルは実機で確かめた Windows だけに当てる（フェーズのレビューにはワークスペースの変化を見つける処理がないため）／パスの安全確認（禁止する場所の一覧に加え、今の利用者がすでに書けること。elevated sandbox が ACL を残すため）／調べるコマンドを固定の表にする（`workspace-write` のエージェントは `.reifu.jsonc` を書き換えられ、任意のコマンドだと承認のない sandbox の出口になる。ADR-017）、`GOTOOLCHAIN=local` とホームでの起動、PATH の相対の項目とプロジェクトルートの中の実行ファイルを使わないこと／機密の場所（Codex のホーム・PowerShell のプロファイル・PATH の項目など、sandbox の外でコードが動く場所）を拒む理由（「PATH を信頼する」は sandbox が PATH の項目に書けないときだけ成り立つ）と、一覧を網羅にしない理由（値を決めるのは利用者の Go の設定だけ）、OneDrive で移したドキュメントの制限／設定の文字列でない要素は読み込みの JSON の型エラーで止め、位置つきの文言のための独自の型は作らない／共有されるキャッシュを汚す危険（`GOCACHE` は中身を確かめずに使われ、`GOMODCACHE` はモジュールとツールチェーンを持ち、sandbox の外の gate やほかのプロジェクトも使う。読み取り専用のレビュー担当にとっても新しい書き込み）と許す理由（`go vet`・`go test` が確実に動くため）、確かめ方・戻し方（`go clean -cache`・`go mod verify`・`go clean -modcache`）／`.codex/config.toml` に書き出さない）と、採らなかった案と理由（設定に任意のコマンドを書かせて gate と同じく承認の記録を持つ：承認の仕組みが増え、名前を選ぶだけで要件を満たせる／すべての OS でプロファイルに置き換える：確かめていない OS で読み取り専用が崩れるおそれ／キャッシュを空の一時ディレクトリやワークスペースの中に向ける：毎回フルビルドで時間切れ／レビュー担当を `workspace-write` にする：プロジェクトを書き換えられる／`-s read-only` のままプロファイルを足す：`-s` が優先されて効かない（§1.1）／環境変数とホームからの既定の場所で求める：`go env -w` の設定を拾えない／`reifu sync` で `.codex/config.toml` に書く：ホームのパスがリポジトリに入る）。`docs/adr/README.md` に一覧があれば足す。
   * **文書の照合**: `docs/design/02`（`workflow.cache_dirs` の節・§2.4 の 10・§4.4）・`docs/design/03` §4.2・ADR-034・`HOWTO.md` を仕様書 §2 と読み比べ、食い違いがあれば仕様書に合わせて直す。実装と食い違うなら、どちらが仕様書どおりかを確かめて直す。
6. **手動確認の手順を残す**: 仕様書 §5 の M1・M2 は人が行う（エージェントは実際の Codex を起動して確かめない）。完了時の出力に、M1・M2 が未実施であることを書く。

## 3. このフェーズで書くテスト（仕様書 §3）

* T6 `TestCodexReviewerCacheNotice`・`TestCodexReadOnlyCacheWarningOnlyWhenLaunched`（`internal/runner/runner_test.go`、`lessons extract` は `internal/runner/lessons_test.go`）: 偽の `codex` が受け取った標準入力を記録し、使えないキャッシュがあるとき、フェーズのレビューと最終レビューのプロンプトに注意の節が入り、警告が出る。OS の判定を Windows 以外の扱いに差し替えると、すべて使えるときでも読み取り専用のフェーズのレビューと最終レビューには書けるキャッシュの名前で節が入り、`--fix` のフェーズのレビューには入らない。同じ扱いで `does not use cache dirs on this OS` の警告が、読み取り専用の Codex を起動するランで 1 回だけ出る（レビューが複数回でも 1 回）。対照: すべて使える（Windows の扱い）・「指定なし」だけ・`cache_dirs` が空・レビュー担当が Claude・カスタムの Codex では節が入らない。レビュー担当が Claude のランと `lessons extract`（`workspace-write` の実装担当だけ）では、Windows 以外の扱いでも `does not use cache dirs on this OS` の警告が出ない。実装担当のプロンプトには入らない。表駆動にまとめ、偽のスクリプトの準備は既存の補助関数を使う。
* T7 `TestPresetCacheDirs`（`internal/template/engine_test.go`）: go-cli のプリセットに `["GOCACHE","GOMODCACHE","GOTMPDIR"]` の `cache_dirs` があり `Validate` を通る、ほかの内蔵プリセットにはない。既存のレビューのプロンプトのテストに、未確認の決まりの文があることの確認を 1 項目足す。
* 文書の照合（上のタスク 5）。
* M1・M2: 手順は仕様書 §5 に残っている。実施は人が行う。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない。変更したパッケージのテスト（`go test ./internal/template/` と `go test -count=1 ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 既存のテストの期待値を消したり緩めたりしない。プリセットの中身を固定で比べている既存のテストがあれば、`cache_dirs` を足した形に期待値を更新する（何を確かめているかは変えない）。
* 文書の照合の結果（読み比べた文書と、直した食い違い）を完了時の出力に書く。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.4・§2.6・§2.7 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* 文書の照合の結果
* 手動確認（M1・M2）が未実施であることと、人が行う手順の場所（仕様書 §5）
