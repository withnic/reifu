# Phase 42: Android プリセット（`kotlin-android`）追加と `hook verify` 相対ラッパー解決（`docs/specs/034_kotlin_android_preset.md`）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/034_kotlin_android_preset.md`（本フェーズ担当: 全体仕様・受け入れ基準 §4）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`
* 既存コード・テンプレート:
  * `internal/template/embedded/presets/rust-cli.jsonc`、`internal/template/embedded/presets/ts-electron.jsonc`
  * `internal/template/engine_test.go`
  * `internal/template/embedded/prompts/phase0.md.tmpl`
  * `internal/template/embedded/docs/03_architecture.md.tmpl`、`internal/template/embedded/docs/04_architecture_rules.md.tmpl`
  * `internal/template/embedded/common/neon-specialist.md.tmpl`、`internal/template/embedded/common/subagent_rules.md.tmpl`
  * `internal/app/hook_cmd.go`、`internal/app/run_cmd.go`、`internal/app/preset_apply.go`
  * `internal/sysenv/command_windows.go`、`internal/sysenv/command_unix.go`
  * `cmd/reifu/sandbox_test.go`、`cmd/reifu/preset_apply_test.go`、`cmd/reifu/main_test.go`

## 2. 今回の実装タスク

1. **内蔵プリセット `internal/template/embedded/presets/kotlin-android.jsonc` の作成**:
   * `docs/specs/034_kotlin_android_preset.md` §3.1 に従い、`version: 1` スキーマで `kotlin-android.jsonc` を作成する。
   * `workflow.step_timeout` は `"60m"`、`gate_steps` は設定せず、`require_files` は `["settings.gradle.kts", "gradlew"]`、`verify_steps` は `[["./gradlew", "testDebugUnitTest"], ["./gradlew", "lintDebug"]]` とする。
   * `permissions.strict_allow_commands`・`deny_commands`・`deny_paths`（Android 固有の `local.properties` / `keystore.properties` / `*.jks` / `*.keystore` / `google-services.json` を含む）・`workflow.gitignore`・`commands`・`setup_note` を仕様どおり定義する。
2. **埋め込みテンプレートの `kotlin-android` 対応**:
   * `internal/template/embedded/prompts/phase0.md.tmpl`: `minimal` 時のプリセット一覧に `kotlin-android` を追加する。
   * `internal/template/embedded/docs/04_architecture_rules.md.tmpl`: 冒頭・1 章の導入の言語一覧（`Go / Rust / TypeScript / Kotlin`）・プラットフォーム対応表（モバイル / Android の 3 層解釈）・4 章 1 項の言語例を更新し、3 章に `D. Kotlin（Android / Jetpack Compose）` 節、5 章（依存の向きを機械で検査する）にも `### D. Kotlin（Android）` 節（`./gradlew testDebugUnitTest` で実行する JVM 単体テストによる禁止 import 検査およびマルチモジュール時の `kotlin("jvm")` 分離）を追加する。
   * `internal/template/embedded/docs/03_architecture.md.tmpl`: `kotlin-android` のとき「配置は規約の「D. Kotlin（Android）」。」を出力し、`minimal` のフォールバックを「規約の A〜D」へ更新する。
   * `internal/template/embedded/common/neon-specialist.md.tmpl` と `subagent_rules.md.tmpl`: `kotlin-android` 向けの委譲ルール・専門観点を追加する（他プリセットへの漏洩がないこと）。
3. **`reifu hook verify` の相対ラッパー解決（`internal/app/hook_cmd.go`）**:
   * `workflow.verify_steps` の `step[0]` に `/`・`\`・`:` のいずれかが含まれる場合はプロジェクトルート相対のコマンド（またはドライブ指定を含むパス）として扱い、`fsx.ValidateWithinRoot(root, step[0])` で境界とシンボリックリンク脱出・ドライブ相対パスを検証したうえで、`\` を `/` へ正規化して `filepath.FromSlash` で `root` 基準の絶対パスへ解決する。
   * `goos` を引数で受け取るヘルパーを設け、`goos == "windows"` かつ拡張子なしのとき同一ルート内の `.bat` / `.cmd` / `.exe` の順に探索する。各候補について**先に** `fsx.ValidateWithinRoot(root, candidateRel)` を実行し、境界違反があればフォールバックせず即エラー（Exit `1`）を返し、検証を通過した候補のみ通常ファイルかを `os.Stat` で確認して採用する。
   * 解決済みパスを `sysenv.PrepareCommand(resolved, step[1:])` へ渡して返された `CommandFactory` を `factory(ctx)` で呼び `*exec.Cmd` を構築し、`cmd.Dir = root`・`cmd.Stdout = c.Stderr`・`cmd.Stderr = c.Stderr` で実行する。`/`・`\`・`:` を含まないコマンドの挙動は変えない。
4. **`reifu run` のネットワーク注意更新（`internal/app/run_cmd.go`）**:
   * `sandbox.network_access` が `false` のときに依存ダウンロード注意を `stderr` へ出すプリセット一覧に `"kotlin-android"` を追加する。
5. **`reifu preset apply` の `deny_paths` 追加マージ（`internal/app/preset_apply.go`）**:
   * `switchPresetConfig` で `permissions.deny_paths` も `deny_commands` と同様に、既存のユーザー定義エントリを保持しつつ新プリセットの不足分を重複なしで追加マージする（`minimal` → `kotlin-android` 切替時に Android 固有の保護ルールを反映するため）。
6. **ドキュメント・チェックリスト更新**:
   * `README.md` と `HOWTO.md` の内蔵プリセット一覧・説明に `kotlin-android` を反映し、`docs/design/01_project_overview.md` 〜 `03_architecture.md` と食い違いがないか確認する。
   * `docs/specs/034_kotlin_android_preset.md` の §4 受け入れ基準チェックリストで完了した項目を `- [x]` にする。

## 3. テスト要件

* **`internal/template/engine_test.go`**:
  * 内蔵プリセット数（`5` → `6`）と一覧・基本検証の対象（`TestPresetsLoadAndRenderBuiltins`・`TestPhase0PresetRecommendationTemplate`・`TestBuiltinPresetsUseCoreLayout`）に `"kotlin-android"` を追加する（`step_timeout` が `"60m"`、`gate_steps` が空、`require_files` が `["settings.gradle.kts", "gradlew"]`、`verify_steps` の内容、Android 固有の `deny_paths` と `gitignore`）。
  * `04_architecture_rules.md` の §3・§5 双方に `D. Kotlin` 節が含まれること、`03_architecture.md` の生成結果に `「D. Kotlin（Android）」` が含まれること、`phase0.md`（`minimal` 時）に `kotlin-android` が含まれること、`RenderSubagent` / `RenderSubagentRules` が `kotlin-android` 用文言を出しつつ他プリセットへ混入しないことを検証する。
* **`internal/app/hook_cmd_test.go`（または既存 `hook` テストファイル）**:
  * 相対パス解決ヘルパーおよび `hookVerify` のテストを追加する：
    * Unix 判定時の `./gradlew` 解決と実行（一時ディレクトリ内の模擬スクリプトを使用）
    * Windows 判定時の `./gradlew` → `gradlew.bat` 解決と実行（別カレントディレクトリからの `reifu hook verify <dir>` 実行を含む）
    * `../gradlew`・絶対パス・ドライブ相対パス（`C:gradlew`）・ルート外を指すシンボリックリンク（`.bat` 解決後が境界違反のときに `.cmd`/`.exe`/元パスへフォールバックせず即 Exit `1` エラーになるケースを含む）・不正バッチ文字（`&` / `|` 等）の拒否
  * 実 Gradle・JDK・Android SDK や実時間待機には一切依存しない。
* **`cmd/reifu/sandbox_test.go` / `cmd/reifu/preset_apply_test.go` / `cmd/reifu/main_test.go`**:
  * `cmd/reifu/sandbox_test.go`: `network_access: false` の注意対象プリセット一覧に `"kotlin-android"` を追加し、`reifu new <dir> --preset kotlin-android`（および `--strict`・`preset export`・`preset apply`）が既存プリセットと同等に動くことを確認する。
  * `cmd/reifu/preset_apply_test.go`: `minimal`（カスタム `deny_paths` あり）→ `reifu preset apply kotlin-android` 時に既存の `deny_paths` を保持しつつ Android 固有の `deny_paths` が追加マージされることを検証する。
  * `cmd/reifu/main_test.go`: `preset list` 一覧検証に `"kotlin-android"` を追加する。

## 4. 完了条件

* まず変更パッケージ（`go test ./internal/template/ ./internal/app/ ./cmd/reifu/`）を通し、仕上げに `gofmt -s -w .`・`go vet ./...`・`reifu hook verify`（または `go test ./...` と `reifu scan`。同じ全体テストを二重実行しない）・`CGO_ENABLED=0 go build ./cmd/reifu` が通ること（`-v` は付けず、並行処理を変更しないため `-race` は不要）。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* 残課題や注意点（あれば）
