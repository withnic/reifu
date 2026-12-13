# Phase 56: テストの大きさ — 設定・解決の規則・承認・`hook verify`・同期の警告（`docs/specs/043_test_sizes.md` §2.2・§2.5・§2.7）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/043_test_sizes.md`（本フェーズ担当: §2.2 設定と解決の規則、§2.4 の `EffectiveTestSize`、§2.5 `hook verify`、§2.7 承認と保護のうち `model.Gate`・`reifu gate` の表示・`reifu sync` の警告、§3 テスト設計の T1〜T6。§2.3・§2.6 は Phase 57）
* `docs/specs/017_verify_gate.md` §3.4（ゲートの承認）、`docs/specs/038_verify_skip_unchanged.md` §2.1・§2.2（`hook verify` の流れと指紋の要素）
* `docs/design/02_data_modeling.md`（「テストの大きさ」の節、§2.4 の 11、§6.1 の `reifu hook verify`・ゲートの段落）・`docs/design/03_architecture.md` §4.6「テストの大きさ」
* 対象ファイル: 新しい `internal/model/test_sizes.go`、`internal/model/config.go`（`WorkflowModel`・`Validate`）、`internal/model/gate.go`（`Gate`・`Empty`・`Equal`・`ReifuConfig.Gate`）、`internal/model/run_state.go`（`PhaseRunRecord` に `TestSize`・`TestSizeFinal`）、`internal/model/state.go`（`AppliedTestSizes`）、`internal/app/gate_cmd.go`（人向けの出力）、`internal/app/hook_cmd.go`、`internal/verifycache/fingerprint.go`、`internal/syncer/sync.go`（`AppliedVerifySteps` を扱う所）
* 既存のテスト: `internal/model/gate_test.go`・`model_test.go`、`internal/gate/store_test.go`、`cmd/reifu/gate_test.go`、`internal/app/hook_cmd_test.go`、`internal/verifycache/fingerprint_test.go`、`internal/syncer/syncer_test.go`、`cmd/reifu/main_test.go`（「applying verification hook」の警告を確かめる。警告の詳細が変わっても `contains` の部分一致は保たれることを確かめる）

## 2. 今回の実装タスク

1. `internal/model/test_sizes.go`: 大きさの名前の定数（`small`・`medium`・`large`・`full`）、`WorkflowModel` の `TestSizes`（`test_sizes`）・`GateTestSizes`（`gate_test_sizes`）の型（`map[string][][]string`。省略は省略のまま）、検証（§2.2。`test_sizes` だけ `small` 必須）、`ResolveTestSize(sizes, requested) (name string, steps [][]string, err error)`（§2.2 の解決の規則。純粋な関数）、`PhaseRunRecord.EffectiveTestSize()`（§2.4）。`Validate` から検証を呼ぶ。
2. `internal/model/run_state.go`: `PhaseRunRecord` に `TestSize string json:"test_size,omitempty"`・`TestSizeFinal bool json:"test_size_final,omitempty"` を足す（値を入れるのは Phase 57）。
3. `internal/model/gate.go`: `Gate` に `TestSizes`（JSON `gate_test_sizes`、空なら省く）を足し、`ReifuConfig.Gate()` で複製して入れ（空のマップは nil に揃える）、`Empty`・`Equal` に含める（`Equal` は nil と空のマップを同じとみなす。§2.7）。承認の記録（`internal/gate`）はこの型をそのまま保存するので、古い項目との比較が §2.7 のとおりになることをテストで確かめる。`reifu gate` の人向けの出力に大きさごとのコマンドを足す。`internal/runner/gate.go` の `writeGate`（未承認のエラー文）は変えない（`internal/runner` のテストを回す Phase 57 で直す）。`internal/runner` のコードはこのフェーズでは変えない。
4. `internal/app/hook_cmd.go`: `--size`（§2.5 の値・使い方の行 `Usage: reifu hook <verify> [--force] [--size <small|medium|large|full>] [dir]`）、`REIFU_TEST_SIZE` の読み取りと警告（空の値は警告なしで `full`）、`require_files` の確認のあとの解決と `--size large` のエラー（設定の読み込みエラーがあるときは解決せず、読み込みエラーを優先する）、`verify_steps` のあとに解決したコマンドを同じ方法で回すこと（今のステップのループを、コマンドの一覧を受け取る形にまとめてよい）、`UV_NO_SYNC` の確認の対象に解決した大きさのコマンドだけを含めること（回さない大きさのコマンドは見ない）、大きさの行の表示。
5. `internal/verifycache/fingerprint.go`: `Inputs.TestSize` と要素の追加、形式の文字列を `reifu-verify-state/2` にする（§2.5）。`hook_cmd.go` から解決した名前を渡す。
6. `internal/model/state.go`・`internal/syncer/sync.go`: `applied_test_sizes` を `applied_verify_steps` と同じ条件（コマンドが `reifu hook verify` のとき）で保存し、変わったら警告の詳細を `reifu hook verify [a && b]; tests: small=<コマンド>, medium=<コマンド>, large=<コマンド>` にする（設定にある大きさを順に全部。`verify_steps` が空なら括弧なし。§2.7）。`applied_test_sizes` は複製するときに空のマップを nil に揃え、前回の値との比較でも nil と空のマップを同じとみなす（`reflect.DeepEqual` をそのまま使わない。キーのない古い `.reifu.state.json` とも等しい）。
7. エージェントの設定への書き出し（`internal/compiler`）は変えない。

## 3. このフェーズで書くテスト（仕様書 §3）

* T1 `TestTestSizesValidate`（`internal/model/test_sizes_test.go`）
* T2 `TestResolveTestSize`・`TestEffectiveTestSize`（`internal/model/test_sizes_test.go`）
* T3 `TestGateTestSizes`（`internal/model/gate_test.go`）・`TestStoreCheckGateTestSizes`（`internal/gate/store_test.go`）・`reifu gate --json` に `gate_test_sizes` が出ることを既存の `cmd/reifu/gate_test.go` のテストに足す
* T4 `TestHookVerifyTestSizes`（`internal/app/hook_cmd_test.go`）
* T5 `TestFingerprintDetectsChanges` に大きさの行を足す（`internal/verifycache/fingerprint_test.go`）・`TestHookVerifySkipPerTestSize`（`internal/app/hook_cmd_test.go`）
* T6 `TestSyncWarnsOnTestSizesChange`（`internal/syncer/syncer_test.go`。`"test_sizes": {}` で 2 回 sync して警告しない対照と、キーのない古い `.reifu.state.json` との対照を含む）

各テストの中身は仕様書 §3 の表の「対象」のとおり。ステップは既存の `hook_cmd_test.go` と同じく一時ディレクトリのスクリプトで、回った順と見た環境変数を `.reifu/` の下のファイルに書かせる。環境変数は `t.Setenv` で変える。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（スクリプト・一時ディレクトリ・一時 Git リポジトリ）。変更したパッケージのテスト（`go test ./internal/model/ ./internal/gate/ ./internal/verifycache/ ./internal/syncer/ ./internal/app/`）を、環境変数 `REIFU_TEST_SIZE=small` を入れた状態で 1 回回す（受け継いだ値で既定の `full` を前提にしたテストが落ちないことの確認。値のない状態は仕上げの `reifu hook verify` が回すので、同じパッケージのテストを値なしで重ねて回さない）。`cmd/reifu` は T3 を足したテストだけを `go test -count=1 -run 'TestGateCLI' ./cmd/reifu/` で回し、パッケージ全体は仕上げの `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* 大きさの解決・環境に関わるテスト（T4・T5 と、`hook verify` の環境を確かめる既存のテスト）は、先頭で `t.Setenv("REIFU_TEST_SIZE", "")` を呼んで受け継いだ値を消してから、確かめるケースの値を入れる（仕様書 §3 の「差し替えるもの」。`t.Setenv(verifyForceEnv, "")` と同じ形）。空の `REIFU_TEST_SIZE` は警告なしで `full`（仕様書 §2.5）。
* `.reifu.jsonc` の読み込みエラーがあるときは大きさを解決せず、`--size large` でも今までどおり読み込みエラーで止まる（仕様書 §2.5）。`ReifuConfig.Gate()` は空の `gate_test_sizes` を nil に揃え、`Gate.Equal` は nil と空のマップを同じとみなす（仕様書 §2.7）。それぞれ T4・T3 のケースで確かめる。
* `test_sizes` も `gate_test_sizes` もない設定で、`hook verify`・ゲートの承認・同期の挙動が今と同じ（既存のテストがそのまま通る）。既存のテストの期待値を消したり緩めたりしない。期待値だけを直す既存のテストは次のもので、何を確かめているかを変えずに期待値だけを直す: 指紋の形式（`reifu-verify-state/2`）を比べるテスト、今の使い方の行をそのまま含むかを比べる `internal/app/hook_cmd_test.go` のテスト（`hook --help`）（`Usage: reifu hook <verify> [--force] [dir]` を新しい使い方の行に直す）。
* 見積もり: 5 つのパッケージの小さな変更とテストで、パッケージのテストは 2〜3 分、`cmd/reifu` の `-run` は 1 分未満。ほかのパッケージのテストを先に通してから `cmd/reifu` を回す。終わりの全体検証（4〜5 分）を含めて 17〜21 分。
* どの内蔵プリセットにも `test_sizes` を足さない（Phase 58）。reifu 自身の `.reifu.jsonc` も変えない（Phase 59）。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.2・§2.5・§2.7 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 57 への引き継ぎ（`ResolveTestSize`・`EffectiveTestSize` の使い方、`REIFU_TEST_SIZE` の名前の定数の置き場所、`hook verify` が出す大きさの行の文言）
