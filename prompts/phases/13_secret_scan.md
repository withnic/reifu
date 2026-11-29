# Phase 13: コミットと push の前に、秘密情報と個人情報を探す（`docs/specs/010_secret_scan.md`）

## 1. 参照ドキュメント（実装前に必読）

* `AGENTS.md`（行動規範・ゼロ外部依存・UTF-8/LF・3段階エスカレーション修復ループ）
* `docs/specs/010_secret_scan.md`（本機能の正式仕様書・受け入れ基準チェックリスト。すべて本フェーズの担当）
* `docs/specs/001_phase_runner.md`（ランの安全停止・終了コード）、`004_companion_api.md`（`--json` の形）、`008_run_on_finish.md`
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード: `internal/app/hook_cmd.go`（`hookVerify`）、`internal/runner/steps.go`（`beforeCommit`・`commit`）、`internal/runner/git.go`、`internal/model/`（`.reifu.jsonc` の型・検査・イベント）、`internal/template/embedded/common/AGENTS.md.tmpl`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. 探す処理を新しいパッケージ（例: `internal/scan`）に作る（仕様 §3.1・§3.2）。標準ライブラリだけで書く。ホームのパス・ユーザー名・環境変数は引数で受け取り、テストで差し替えられるようにする。
2. `.reifu.jsonc` に `scan.allow` を足し、検査する（仕様 §3.2）。
3. `reifu scan` コマンドを足す（仕様 §3.3）。`reifu help` に載せる。
4. `reifu hook verify` で探す（仕様 §3.4）。
5. `reifu run` のコミットの直前で探し、error があれば安全停止する（仕様 §3.5）。イベント `secret_scan_failed` を足す。
6. テンプレートの AGENTS.md の「機密保護」に一文を足す（仕様 §3.6）。このリポジトリの `AGENTS.md`（と `reifu link` で同期される `CLAUDE.md`・`GEMINI.md`）にも同じ文を足す。
7. `README.md`・`HOWTO.md`・`docs/design/02`（コマンド・`.reifu.jsonc`・コンパニオン API・イベント・終了コード）・`03` を更新する。`docs/design/03` の ADR に、日付付きで判断を足す（外部のツールを使わない理由、足された行だけを見る理由、許可リストの変更をランで止める理由、値を伏せる理由）。
8. `docs/specs/010_secret_scan.md` の済んだ項目を `- [x]` にする。

## 3. テスト要件

* 仕様 §4 の受け入れ基準にあるテストをすべて足す。
* **このリポジトリ自身も、このフェーズのランと `hook verify` で探される。** テストで使う偽のキー・Webhook の URL・秘密鍵の見出し・ホームのパスは、ソースに丸ごと書かず、実行時に文字列をつないで作る（例: `"gh" + "p_" + strings.Repeat("a", 36)`）。仕様書・README の例も、ルールに当たらない形（`ghp_…`・`C:\Users\me`・`you@example.com`）で書く。`scan.allow` で逃げない。
* ランの結合テストでは、既存のテストと同じ偽のエージェントを使い、本物の AI エージェントを起動しない。
* Git が要るテストは一時ディレクトリで本物の `git` を使い、グローバル設定を変えない（既存のテストと同じ方法）。

## 4. 完了条件

* `AGENTS.md` の検証コマンド（`go vet` / `go test` / リンターなど、`reifu hook verify` の各ステップ）がすべて通ること。
* 失敗時は AGENTS.md の 3 段階エスカレーション修復ループ（各段階 3 回、計 9 回まで）で直す。9 回で解決しなければ `BLOCKED_REPORT.md` に試した内容と根本原因をまとめて終了する。
* 一時ファイル・デバッグ出力を残さない。
* リポジトリの `prompts/phases/completed.json` と `.reifu/` の下を手で書き換えない（ランナーが書く）。
* コミットは実行環境が行うので、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* このリポジトリで `reifu scan --unpushed` を実行した結果
* コンパニオン（shikiban）への引き継ぎ: `reifu scan --unpushed --json` の形と終了コード、ランの `secret_scan_failed` イベント
