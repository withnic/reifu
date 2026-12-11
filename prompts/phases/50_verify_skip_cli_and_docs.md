# Phase 50: `hook verify` の省略 — CLI・ゲート・文書（`docs/specs/038_verify_skip_unchanged.md` §2.1・§2.5〜§2.9）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/038_verify_skip_unchanged.md`（本フェーズ担当: §2.1 実行の流れ、§2.5 消す、§2.6 出力、§2.7 必ず検証する指定とほかの経路、§2.8 互換性・限界、§2.9 のうち `internal/app`・`internal/runner`、§3 テスト設計の T6〜T12・M1・M2、§5 手動確認の手順）
* `docs/design/02_data_modeling.md`（§1 の「検証の指紋」、§6.1 の `reifu hook verify` の行）、`docs/design/03_architecture.md`（§4.6 「ゲートと検証の省略」）
* 対象ファイル: `internal/app/hook_cmd.go`、`internal/app/version_cmd.go`（`CurrentVersionInfo`）、`internal/app/scan_cmd.go`（`scanIdentity`）、`internal/runner/gate.go`（`runGateCommand`）、`internal/verifycache`（Phase 49）
* 既存のテスト: `internal/app/hook_cmd_test.go`、`internal/runner/gate_test.go`（ゲートのテスト。偽のエージェントとゲートのスクリプトの補助関数を使い回す）、`cmd/reifu/main_test.go`・`cmd/reifu/scan_test.go`（`.reifu.jsonc` にコメントを足して再検証するなど、同じリポジトリで `hook verify` を続けて呼ぶ）・`cmd/reifu/python_uv_test.go`（サブテストどうしで状態を引き継いで `hook verify` を続けて呼ぶ）

## 2. 今回の実装タスク

1. **`hook verify` への組み込み**（`internal/app/hook_cmd.go`）: §2.1 の順に、既存の省略（`stop_hook_active`・`BLOCKED_REPORT.md`・`require_files`）のあと、機密スキャンの前で指紋を確かめる。
   * `--force` フラグと、空でない `REIFU_VERIFY_FORCE` は比べずに検証する。
   * 一致したら §2.6 の 1 行を標準エラーに出して Exit 0。標準出力は空。
   * 検証するときは先に `verifycache.Clear`（失敗は警告の 1 行で続ける）。合格して前後の指紋が同じときだけ `verifycache.Save`（失敗は警告の 1 行・Exit 0 のまま）。`.reifu.jsonc` がない・構文エラー・指紋を取れないときは保存しない。
   * `Inputs` の版は `CurrentVersionInfo()` の `version`・`commit`・`dirty`・`go_version`・`os`・`arch`、実行ファイルは `os.Executable()`、利用者情報は `scanIdentity()` から作る。テストで版と実行ファイルを差し替えられるようにする（`CLI` の非公開の項目など）。
   * `hook --help` と `hook` の使い方の行を `reifu hook <verify> [--force] [dir]` にする。
2. **ゲートの環境**（`internal/runner/gate.go`）: `runGateCommand` で `cmd.Dir` を設定したあとに `cmd.Env = append(cmd.Environ(), "REIFU_VERIFY_FORCE=1")` にする（`os.Environ()` から作ると非 Windows で `PWD` が付かなくなるため。`internal/runner/on_finish.go` と同じ書き方）。reifu 自身のプロセスの環境（`os.Setenv`）やエージェントの起動の環境は変えない。ゲートの承認の内容は変えない。
3. **文書**:
   * `HOWTO.md` の「3. クロスプラットフォーム検証フック」: 指紋による省略・skip の行・`--force`／`REIFU_VERIFY_FORCE`・ゲートでは必ず検証すること・`.reifu/verify-state.json`・検出しない変化（Git が無視するファイル・ツールチェーン・環境変数）と `--force` の案内・Git の最上位でないプロジェクト（モノレポのサブディレクトリ）は省略しないことを足す。「コミット・push 前に秘密情報と個人情報を確認する」の `hook verify` の文に、変更がなければ前回の合格を使うことを足す。
   * `README.md` のコマンド表の `reifu hook verify` の行に `--force` と省略を足す。
   * `docs/adr/032_verify_skip_by_fingerprint.md`（`docs/adr/README.md` の書き方に従う）: 指紋で飛ばす判断、ゲートでは `REIFU_VERIFY_FORCE=1` で飛ばさない判断、採らなかった案（ファイルの更新時刻で判断する・保存した状態をコミットの前の強制に使う・`.reifu.jsonc` の一部のキーだけを鍵にする・`hook verify` に `--json` を足す）と理由。
4. **文書の照合（M2）**: 仕様書 §5 の M2 の手順で、`HOWTO.md`・`README.md`・`docs/design/02`・`03`・ADR-032 が仕様書 §2 と一致することを読み比べ、食い違いがあれば文書を直す。そのうえで `docs/specs/038_verify_skip_unchanged.md` §4 の項目のうち満たしたものを `- [x]` にする。M1 は手動確認なので `- [ ]` のまま残し、§5 の手順が今の実装と合っているかだけ確かめる（合わなければ手順を直す）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T6 `TestHookVerifySkipsUnchanged`（`internal/app/hook_cmd_test.go`）: 一時 Git リポジトリで 1 回目は検証して保存、2 回目は飛ばす（ステップのスクリプトが `.reifu/` の下に書く回数で確かめる。skip の行・標準出力が空・Exit 0）。追跡済み・未追跡のファイルを変えると検証する。
* T7 `TestHookVerifyFailureNotSaved`: 失敗で保存しない。保存後の `--force` の失敗で状態が消え、次の通常の呼び出しで検証する。機密スキャンの error でも保存しない。
* T8 `TestHookVerifyRerunsWhenKeyChanges`: `.reifu.jsonc` の変更（`.gitignore` に入れた形でも）・版の差し替え・壊した状態で検証する。
* T9 `TestHookVerifyForce`: `--force`・`REIFU_VERIFY_FORCE=1` で変更なしでも検証し、合格で保存する。`--help` に `--force`。
* T10 `TestHookVerifyNonGitAndSelfModifying`: Git 管理でないと毎回検証し状態ファイルを作らない。ステップが追跡済みファイルを書き換えると保存せず、次の呼び出しで保存する。
* T11 `TestHookVerifyExistingSkipsFirst`: `stop_hook_active`・`BLOCKED_REPORT.md`・`require_files` がないときは指紋を計算せず状態ファイルを作らず、ステップも走らない。`.reifu.jsonc` がないときは保存しない。
* T12 `TestGateSetsVerifyForce`（`internal/runner/gate_test.go`）: ゲートのスクリプトが見る環境に `REIFU_VERIFY_FORCE=1` が入り、reifu のプロセスの環境には入らない。非 Windows ではスクリプトが見る `PWD` がプロジェクトルートになる。
* M1: 自動テストにしない。仕様書 §5 の手順を残す。
* M2: 自動テストにしない。タスク 4 で文書を照合し、完了時の出力に照合した文書と直した箇所を書く。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（ステップ・ゲート・エージェントは一時ディレクトリのスクリプト）。変更したパッケージのテスト（`go test ./internal/app/ ./internal/runner/ ./internal/verifycache/ ./cmd/reifu/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* `hook verify` の既存のテスト（`internal/app/hook_cmd_test.go`・`cmd/reifu/main_test.go`・`cmd/reifu/scan_test.go`・`cmd/reifu/python_uv_test.go` の `hook verify` の確認）の期待値を消したり緩めたりしない。既存のテストが同じディレクトリで `hook verify` を 2 回呼んで 2 回とも検証することを前提にしている場合は、前提を保つために `--force` を足すのではなく、そのテストが確かめたいことに合わせて状態を変えるか、理由をテストのコメントに書いて `--force` を使う。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.1・§2.5〜§2.8 の各項目との対応
* 書いたテストと T 番号の対応
* 仕様書 §4 でチェックした項目と、残した項目（M1）
* 照合した文書と直した箇所（M2）
* 検証コマンドの結果
