# Phase 49: 検証の指紋 — `internal/verifycache`（`docs/specs/038_verify_skip_unchanged.md` §2.2〜§2.5・§2.9）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針・アトミック I/O・環境依存の隔離）
* `docs/specs/038_verify_skip_unchanged.md`（本フェーズ担当: §2.2 指紋の中身、§2.3 未追跡ファイルの読み方と取れないとき、§2.4 保存する状態、§2.5 消す、§2.9 のうち `internal/verifycache`、§3 テスト設計の T1〜T5）
* `docs/design/03_architecture.md`（§2 コンポーネント・§3 ディレクトリ構成の `internal/verifycache`、§4.6 「ゲートと検証の省略」）
* 参考にする既存コード: `internal/runner/git.go`（`sourcePaths()` の除外の pathspec の作り方）、`internal/runner/review_mode.go`（固定引数の Git と上限付きの未追跡ファイルの読み込み）、`internal/scan/git.go`（`scan.Open`・`ErrNotRepository`）、`internal/model/scan.go`（`model.RuntimePaths`）、`internal/fsx`（`ValidateWithinRoot`・`PathWithoutLinks`・`EnsureDirWithinRoot`・`WriteFileAtomic`。`OpenRegular` は `os.Stat` でリンクを辿るので状態ファイルには使わない）、`internal/scan/rules.go`（`scan.Identity`）

## 2. 今回の実装タスク

1. **新しいパッケージ `internal/verifycache`** を作る（`internal/runner` へは依存しない。除外は `model.RuntimePaths` から作る）。
2. **`Fingerprint(ctx, root, in Inputs) (string, error)`**（`fingerprint.go`）: §2.2 の 10 個の要素を、名前・長さ・中身の区切りで SHA-256 に流し込む。Git の出力と未追跡ファイルの中身はメモリに貯めずストリームで流す。
   * `Inputs`: `.reifu.jsonc` のバイト列・版の文字列・実行ファイルのパス・利用者情報の `scan.Identity`（呼び出し側が作る。このパッケージは `os.Executable` や版の情報を直接読まない）。利用者情報は §2.2 の要素 5 の形（`Homes` の要素数と各要素の長さ・中身、続けて `Users` を同じ形。並べ替えない）で流す。
   * 最初に `git rev-parse --show-toplevel` を取り、プロジェクトルートと `os.Stat`＋`os.SameFile` で同じディレクトリでなければ `ErrUnavailable`（§2.2「範囲を機密スキャンと揃える」。文字列では比べない）。
   * Git は `git --no-optional-locks --no-replace-objects -c core.fsmonitor=false <...>` の固定の引数で、環境に `GIT_OPTIONAL_LOCKS=0` を足して起動する。§2.2 の表の引数と、`-- . :!<p> :(exclude,icase)<p>` の除外を使う。最初のコミットの前（HEAD なし）は HEAD を空として扱う。
   * 全体を 10 秒の `context` で打ち切る。Git の起動・上限の時間・未追跡ファイルの読み込みの上限（既定 64 MiB）はテストで差し替えられるようにする（例: `Options`）。
   * §2.3 の「取れない」ときは `ErrUnavailable` を包んだエラーを返す（Git 管理でない・ルートが Git の最上位でない・Git の失敗／打ち切り・`.gitmodules`・未追跡ファイルの読み込みの失敗／親ディレクトリがルートの外／上限超過・実行ファイルを読めない）。
   * 未追跡ファイルは `scan.untracked`（`internal/scan/git.go`）と同じ手順で確かめる: 末尾の `/` を除き、親ディレクトリが `.` でなければ親だけを `fsx.ValidateWithinRoot` で確かめ（最後の要素には使わない。リンク先まで解決して外を指すリンクで失敗するため）、最後の要素は `os.Lstat` で種類を見る。通常のファイルは少しずつ読む、シンボリックリンクはリンク先によらず `os.Readlink` の文字列だけ、それ以外は種類だけ。
3. **`Load`・`Save`・`Clear`**（`store.go`）: §2.4・§2.5。`.reifu/verify-state.json` に `{"version":1,"fingerprint":"..."}` だけを `fsx.WriteFileAtomic` で書く。3 つとも `fsx.PathWithoutLinks(root, ".reifu/verify-state.json")` でパスの途中のリンクを拒否し、最後の要素を `os.Lstat` で確かめる。`Save` は `fsx.EnsureDirWithinRoot(root, ".reifu")` で作ったあともう一度 `PathWithoutLinks` で確かめてから書く。読むときは通常のファイルだけ・4 KiB まで・形式が正しいときだけ一致の候補にし、リンクを拒否したときは「一致しない」。`Clear` はファイルがなくても成功し、通常のファイルのときだけ消す（リンクや途中のリンクではエラーを返し、呼び出し側が警告を出す）。
4. まだ `internal/app` からは呼ばない（組み込みは Phase 50）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T1 `TestFingerprintDetectsChanges`（`internal/verifycache/fingerprint_test.go`）: 一時ディレクトリの Git リポジトリで、同じ状態は同じ指紋、HEAD・ステージ・未ステージ・未追跡の追加／変更／削除・実行ビット（Windows では `t.Skip` してよい）・設定・版・実行ファイル・利用者情報のそれぞれで変わる。HEAD なしでも取れる。
* T2 `TestFingerprintIgnoresRuntimeAndIgnoredFiles`: `model.RuntimePaths` と `.gitignore` に一致するファイルの変化・`.reifu/verify-state.json` の書き込みで変わらない。計算の前後で `.git/index` の中身が変わらない。
* T3 `TestFingerprintIgnoresDiffDrivers`: 出力を空にする textconv・外部 diff を `.gitattributes`・`.git/config` に設定しても変更で指紋が変わる。`git replace` を作っても変わる。`.git/config` に `core.fsmonitor` を設定しても変わる。
* T4 `TestFingerprintUnavailable`: Git 管理でない・ルートが Git の最上位のサブディレクトリ（最上位の兄弟ディレクトリに未追跡ファイルを足す前も後も取れない）・差し替えた Git の失敗と `context.DeadlineExceeded`・`.gitmodules`・未追跡の合計がちょうど上限なら取れて上限＋1 で取れない（上限は小さく差し替え）・未追跡ファイルの親ディレクトリがルートの外を指すリンクなら取れない。対照として、ルートの外を指す未追跡のシンボリックリンクがあっても取れ、リンク先の中身を変えても指紋は変わらず、リンク先の文字列を変えると変わる（作れない環境では `t.Skip`）。
* T5 `TestStoreRoundTripAndCorrupt`（`internal/verifycache/store_test.go`）: 往復・壊れた形式・4 KiB ちょうど／超え・ディレクトリ・シンボリックリンク・`Clear`（状態ファイルがリンクならリンク先を消さない）、`.reifu` がルートの外を指すリンク（Windows はジャンクションでもよい）のとき `Load` は外を読まず・`Clear` は外を消さず・`Save` は外に書かない（作れない環境では `t.Skip`）、保存したファイルに目印の文字列・パス・利用者情報が入らない、一時ファイルが残らない。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（Git の打ち切りは差し替えた偽物で確かめる）。変更したパッケージのテスト（`go test ./internal/verifycache/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は足さないので `-race` は不要。
* Go 標準ライブラリのみ。エラーは `fmt.Errorf("...: %w", err)` で対象のパスが分かるように包む（ただし保存する状態や標準エラーにファイルの中身を出さない）。
* 既存のテストの期待値を消したり緩めたりしない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.2〜§2.5 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
