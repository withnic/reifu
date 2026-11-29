# Phase 15: 新しい版を知らせ、手で更新できるようにする（`docs/specs/012_update_check.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/012_update_check.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/011_network_default.md`（前のフェーズ。プリセットと `reifu help` の並びを合わせる）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/app/version_cmd.go`・`app.go`（コマンドの登録と help）・`run_cmd.go`・`status_cmd.go`・`sync_cmd.go`・`init_cmd.go`、`internal/fsx`、`internal/template/embedded/presets/*.jsonc`、`.goreleaser.yaml`（配布物の名前）、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. `reifu version --check` を足す（仕様 §3.1）。HTTP の取得は差し替えられるようにする（URL と `http.Client` を引数にする）。
2. `reifu update` を足す（仕様 §3.2）。zip と tar.gz の展開は標準ライブラリで行う。
3. 1 日に 1 回の知らせを足す（仕様 §3.3）。時刻とキャッシュのディレクトリは差し替えられるようにする。
4. すべてのプリセットの `deny_commands` に `reifu update*` を足す（仕様 §3.4）。
5. `reifu help`・`README.md`・`HOWTO.md`・`docs/design/02`（コマンド・コンパニオン API・終了コード）・`03` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（勝手に更新しない理由、署名ではなく `checksums.txt` で照合する理由、知らせを出さない条件）。
6. `docs/specs/012_update_check.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* 本物の GitHub に接続しない（`httptest` のサーバーで Release の JSON・配布物・`checksums.txt` を出す）。
* 置き換えのテストは一時ディレクトリに置いた偽の実行ファイルで行い、テストを動かしている `go test` の実行ファイルや、入っている reifu を置き換えない。
* 知らせのテストは、キャッシュのディレクトリと時刻を差し替える。利用者の本物のキャッシュに書かない。
* プリセットの `deny_commands` を固定で比べている既存のテストは、仕様に合わせて期待を直す。アサーションを消したり緩めたりしない。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。このリポジトリ自身の `.reifu.jsonc` も変えない。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* コンパニオン（shikiban）への引き継ぎ: `version --check --json` と `update --json` の形と終了コード、ラン中に `update` を呼ばないこと
