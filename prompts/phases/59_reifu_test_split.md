# Phase 59: テストの大きさ — reifu 自身のテストの分割・設定・計測（`docs/specs/043_test_sizes.md` §2.12）

* **レビュー**: light

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/043_test_sizes.md`（本フェーズ担当: §2.12 reifu 自身への適用（探す起点と確かめ方）、§3 テスト設計の T14 のうち設定・M1、§5 の M1 の手順。§2.2〜§2.11 は Phase 56〜58 で実装済み。文書・ADR は Phase 60）
* `docs/specs/040_go_test_count.md`（`-count=1` の理由）
* `docs/design/03_architecture.md`（§4.6「テストの大きさ」・§6 の 4・5）
* 対象ファイル:
  * 本番コードで子プロセスを起動する所（ここから、それを呼ぶテストを辿る。実装の時点で本番コードの `exec.Command`・`exec.CommandContext`・`sysenv.PrepareCommand` を探し直し、増えていれば足す）: `internal/scan/git.go`、`internal/worktree/add.go`・`manage.go`・`repo.go`、`internal/runner/git.go` とエージェント・ゲートの起動、`internal/verifycache/fingerprint.go`、`internal/agenttrust/trust.go`、`internal/app/update_cmd.go`、`internal/app/hook_cmd.go`（検証ステップ）、`internal/runner/on_finish.go`（`runner.on_finish`）、`internal/sysenv`（`command_*.go`・`notify_*.go`、絶対パスで起動する `process_windows.go` の `taskkill` は確かめ方の対象外として記録する）
  * テスト: `internal/runner/*_test.go`（`fixture`・`gitOK`・偽のエージェントの準備などの補助関数）、`cmd/reifu/*_test.go`（Git・ビルド・プロセスを起動する補助関数）、`internal/scan`・`internal/worktree`・`internal/verifycache`・`internal/agenttrust`・`internal/app`・`internal/sysenv`・`internal/fsx` の `_test.go` のうち、上の本番コードを呼ぶものと自分で `exec.Command` を使うもの
  * `.reifu.jsonc`、`CORE.md`（§5）
* 既存のテスト: `internal/runner/feature_test.go`（reifu 自身のファイルを読むテスト）

## 2. 今回の実装タスク

1. reifu 自身のテストの分割（§2.12）: 子プロセスを起動するテストを Medium にし、`testing.Short()` で飛ばす。まず共通の補助関数に入れ、補助関数を使わずに起動するテストだけを個別に直す。テストの期待値・確かめる内容は変えない。
2. 分割の確かめ方（§2.12・§5 の M1 の 1）: `go` の実行ファイルを絶対パスで指定し、環境変数 `PATH` を空の一時ディレクトリだけにして `CGO_ENABLED=0` で `go test -short -count=1 -json ./...` を回し、出力をファイルに書く（`-v` の出力を読まない。失敗した行と `"Action":"skip"` の行だけを抜き出して読む）。失敗したテストと、実行ファイルが見つからないことを理由に飛んだテストを Medium にし、失敗がなくなるまで繰り返す。確かめられなかった起動の種類（Windows の `ComSpec`・絶対パスでの起動など）を記録する。
3. `.reifu.jsonc`（§2.12）: `verify_steps` から `go test` を外し、`test_sizes` を置く（仕様 040 の理由のコメントを移す）。
4. `CORE.md`（reifu 自身）§5 に、テストの大きさ（Medium は `testing.Short()` で飛ばす）と `go test -short ./internal/<pkg>/` を足す。
5. M1 の計測（§5 の M1 の 2〜5）: 通常の `PATH` で `go test -short -count=1 ./...` を 1 回回して時間を記録し、全体の時間は `.reifu.jsonc` を変えたあとの `go run ./cmd/reifu hook verify --force` の 1 回で計る。結果を仕様書 §5 の M1 の下に書く。

## 3. このフェーズで書くテスト（仕様書 §3）

* T14 のうち設定: `TestReifuConfigTestSizes`（`internal/runner/feature_test.go`。reifu 自身の `.reifu.jsonc` の `test_sizes` が §2.12 のとおりで `verify_steps` に `go test` がない）
* M1（計測して記録する）

## 4. 完了条件

* `PATH` を空にした `go test -short -count=1 -json ./...` に失敗がなく、通常の `PATH` の `go test -short -count=1 ./...` が通る。
* 全体の確認は `go run ./cmd/reifu hook verify --force` の 1 回にまとめる（`verify_steps` と `test_sizes` の `medium` ＝ `go test -count=1 ./...` を回す。M1 の全体の時間を兼ねる）。`go test -count=1 ./...` を別に回さない。合格すると指紋が保存されるので、そのあと作業ツリーを変えなければ、終わりの検証フックは同じ全体を重ねて回さずに飛ばす。並行処理は変えないので `-race` は不要。
* テストの削除・アサーションの緩和をしない。Medium にしたことで `-short` で飛ぶテストは、`-short` なしでは今と同じく走る。
* `HOWTO.md`・`README.md`・ADR は変えない（Phase 60）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.12 の各項目との対応
* Medium にした補助関数とテストの一覧（パッケージごとの数）
* M1 の計測結果（パッケージごとの時間・全体の時間・飛んだテストの数・確かめられた範囲と残り）
* Phase 60 への引き継ぎ（`.reifu.jsonc` の `test_sizes` の実際の値、`CORE.md` §5 に足した文）
