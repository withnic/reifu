# 034_kotlin_android_preset — `reifu new` 等に Android プリセット（`kotlin-android`）を追加する

## 1. 背景・目的

現在の `reifu` の内蔵プリセットは `minimal`・`go-cli`・`ts-web`・`ts-electron`・`rust-cli` の 5 種であり、Android アプリ開発プロジェクトを `reifu new` / `reifu init` で立ち上げるための標準プリセットが存在しない。

本仕様では Kotlin + Jetpack Compose + Gradle（Kotlin DSL / Gradle Wrapper）を標準とした内蔵プリセット **`kotlin-android`** を追加し、Android 開発の設計規約・機密保護（`local.properties`・署名鍵・Firebase 設定）・検証コマンド（単体テスト・Android Lint）をプリセットとして提供する。あわせて、`reifu hook verify` が `workflow.verify_steps` 内のプロジェクトルート相対ラッパー（`./gradlew`）を Windows（`gradlew.bat`）と Unix（`./gradlew`）の双方で安全に解決・実行できるようにする。

## 2. スコープ

### In-Scope

* 内蔵プリセット `internal/template/embedded/presets/kotlin-android.jsonc` の追加（`reifu new`・`init`・`preset list`・`preset export`・`preset apply` で利用可能）
* `reifu hook verify`（`internal/app/hook_cmd.go`）でのプロジェクトルート相対ラッパー解決（`./gradlew` のルート境界検証、Windows での `.bat` / `.cmd` / `.exe` 解決、および `sysenv.PrepareCommand` 経由の安全な実行）
* `reifu run`（`internal/app/run_cmd.go`）で `sandbox.network_access: false` のときに依存ダウンロードの注意を出す対象へ `kotlin-android` を追加
* `reifu preset apply`（`internal/app/preset_apply.go`）で `permissions.deny_paths` を既存項目を保持しつつ不足分を追加マージする対応を追加（`minimal` からの切り替え時に Android 固有の機密保護ルールが落ちないようにするため）
* 埋め込みテンプレートの `kotlin-android` 対応（`phase0.md.tmpl`、`03_architecture.md.tmpl`、`04_architecture_rules.md.tmpl` の `D. Kotlin（Android）`、`neon-specialist.md.tmpl`、`subagent_rules.md.tmpl`）
* `README.md`・`HOWTO.md`・`docs/design/01_project_overview.md` 〜 `03_architecture.md` の更新

### Out-of-Scope

* エミュレータ／実機前提の Instrumented Test（`connectedDebugAndroidTest`）や `workflow.gate_steps` の設定
* Flutter / React Native / Java 専用テンプレートの追加
* リリース署名の自動生成・自動設定（`keystore.properties`・`.jks` 作成等）
* 既存プロジェクトの `.reifu.jsonc` の自動書き換え

## 3. 詳細仕様

### 3.1 プリセット定義（`internal/template/embedded/presets/kotlin-android.jsonc`）

`version: 1` スキーマのまま、以下の内容で内蔵プリセットを定義する。

* **基本設定**:
  * `project.preset`: `"kotlin-android"`
  * `agents`: `targets: ["claude", "codex", "gemini"]`、`create_missing: false`、`gemini_context_file: "GEMINI.md"`
  * `links`: `mode: "auto"`、`targets: []`（CORE.md 構成）
  * `sandbox`: `mode: "workspace-write"`、`approval_policy: "never"`、`network_access: true`
  * `hooks`: `verify_command: "reifu hook verify"`
* **`permissions`**:
  * `allow_commands`: `["*"]`
  * `strict_allow_commands`（`--strict` 指定時のみ展開）:
    * `"./gradlew *"`
    * `"gradlew.bat *"`
    * `".\\gradlew.bat *"`
    * `"reifu version"`
    * `"reifu status*"`
    * `"reifu link --check"`
    * `"reifu hook verify"`
  * `deny_commands`: 他の内蔵プリセット（`rust-cli.jsonc` 等）と同一の標準拒否リスト（`reifu codex trust*`、`reifu trust*`、`reifu limits clear*`、`reifu gate approve*`、`reifu preset apply*`、`reifu update*`、`git push *`、`git push*`、`git reset --hard*`、`git clean*`、`git checkout -- *`、`git branch -D*`、`rm -rf *`、`Remove-Item*-Recurse*`、`rd /s*`、`rmdir /s*`、`del /s*`）
  * `deny_paths`: 既存の `.env` 系 4 パターンに加え、Android 固有のローカル・機密設定ファイルを追加する（`agy` の `read_file` ルールがリテラルパスのみ対象とするため、代表的なリテラルパスとグロブの両方を含める）:
    * `".env"`, `".env.*"`, `"**/.env"`, `"**/.env.*"`
    * `"local.properties"`, `"**/local.properties"`
    * `"keystore.properties"`, `"**/keystore.properties"`
    * `"*.jks"`, `"**/*.jks"`
    * `"*.keystore"`, `"**/*.keystore"`
    * `"google-services.json"`, `"app/google-services.json"`, `"**/google-services.json"`
* **`workflow`**:
  * `step_timeout`: `"60m"`（Gradle 初回依存解決・Android ビルド負荷を考慮）
  * `gate_steps`: 設定しない（空）
  * `stack`: `"Kotlin / Android (Jetpack Compose / Gradle Kotlin DSL)"`
  * `linter`: `"Android Lint (./gradlew lintDebug) / ktlint（任意）"`
  * `setup_note`: Phase 1 で Gradle Kotlin DSL（`settings.gradle.kts`・`build.gradle.kts`・`app/build.gradle.kts`・Gradle Wrapper `gradlew` / `gradlew.bat`）と Kotlin + Jetpack Compose の最小アプリ骨格を作成すること。署名設定や `local.properties` / `keystore.properties` / `*.jks` / `google-services.json` はコミットしないこと。単体テスト（`testDebugUnitTest`）はエミュレータ不要の JVM テストとして構成すること。Windows 環境で手動実行する場合は `./gradlew` の代わりに `.\gradlew.bat` を使用すること（`reifu hook verify` は `./gradlew` を自動解決する）。
  * `require_files`: `["settings.gradle.kts", "gradlew"]`（Phase 1 完了前は `reifu hook verify` をスキップする）
  * `commands`（`CORE.md` の `## Development commands` へ展開）:
    * `Setup`: `./gradlew dependencies`
    * `Run`: `./gradlew installDebug`
    * `Lint`: `./gradlew lintDebug`
    * `Test`: `./gradlew testDebugUnitTest`
    * `Build`: `./gradlew assembleDebug`
  * `verify_steps`:
    * `["./gradlew", "testDebugUnitTest"]`
    * `["./gradlew", "lintDebug"]`
  * `gitignore`:
    * `local.properties`
    * `keystore.properties`
    * `*.jks`
    * `*.keystore`
    * `google-services.json`
    * `.gradle/`
    * `build/`
    * `app/build/`
    * `*/build/`
    * `.idea/`
    * `*.iml`
    * `captures/`
    * `.cxx/`
    * `*.apk`
    * `*.aab`

### 3.2 `reifu hook verify` のクロスプラットフォーム相対ラッパー解決（`internal/app/hook_cmd.go`）

`workflow.verify_steps` の各ステップ `step` について、先頭要素 `step[0]` を以下の規則で解決して起動する。

1. **コマンド名のみのステップ**（`/`・`\`・`:` を含まない場合、例: `go` / `npm` / `cargo`）:
   * 従来どおり `exec.Command(step[0], step[1:]...)` で起動する（既存の挙動を変更しない）。
2. **プロジェクトルート相対のコマンド**（`/`・`\`・`:` のいずれかを含む場合、例: `./gradlew`、Windows のドライブ相対パス `C:gradlew` を含む）:
   * テスト時に OS を差し替えられるよう、`goos` を引数に取るヘルパー関数として実装する（本番呼び出しは `runtime.GOOS`）。
   * まず `fsx.ValidateWithinRoot(root, step[0])` を実行し、プロジェクトルート外への脱出（`..`・絶対パス・ドライブ指定 `:`・ルート外を指すシンボリックリンク）を拒否する。
   * `\` を `/` へ正規化したうえで `filepath.FromSlash` で `root` と結合し、対象ファイルの絶対パス `resolved` を構築する。
   * `goos == "windows"` かつ `resolved` に拡張子がない場合、同じプロジェクトルート内で以下の順に候補を探す:
     1. `<step[0]>.bat`
     2. `<step[0]>.cmd`
     3. `<step[0]>.exe`
     各候補 `candidateRel` について、**先に** `fsx.ValidateWithinRoot(root, candidateRel)` を実行する。境界違反（ルート外を指すシンボリックリンク等）が検出された場合は次の候補へフォールバックせず即座にエラー（終了コード `1`、fail-closed）で終了する。検証を通過した候補のみ `os.Stat` で既存かつ通常ファイルかを確認し、最初に条件を満たした候補の絶対パスを採用する（いずれも存在しない場合は元の `resolved` を使う）。
   * 解決後のパスと `step[1:]` を `sysenv.PrepareCommand(resolved, step[1:])` へ渡して `sysenv.CommandFactory` を取得し、`factory(ctx)` で `*exec.Cmd` を生成する。これにより Windows の `.bat`/`.cmd` は `cmd.exe /d /s /c` 経由かつ危険トークン検証付きで起動され、`reifu hook verify <dir>` を別カレントディレクトリから呼び出しても `root` 基準で安全に実行できる。
   * `cmd.Dir = root`、`cmd.Stdout = c.Stderr`、`cmd.Stderr = c.Stderr` とし、失敗時は従来どおり `model.ExitDrift`（終了コード `2`）を返す。なお、`ValidateWithinRoot` 違反や `PrepareCommand` の安全検証エラーは通常のエラー（終了コード `1`）として返す。

### 3.3 `reifu run` のネットワーク注意・テンプレート・サブエージェント

* **`internal/app/run_cmd.go`**:
  * `sandbox.network_access` が `false` の場合に依存ダウンロード注意を `stderr` へ出力する対象プリセットの `switch` に `"kotlin-android"` を追加する。
* **`internal/app/preset_apply.go`**:
  * `switchPresetConfig` で `permissions.deny_paths` も `deny_commands` と同様に、既存のユーザー定義エントリを残しつつ新プリセットの不足分を重複なしで追加マージする（`minimal` → `kotlin-android` 切替で Android 固有の `deny_paths` を反映しつつ、既存エントリを保持する）。
* **`internal/template/embedded/prompts/phase0.md.tmpl`**:
  * `minimal` 選択時の推奨内蔵プリセット一覧に `* \`kotlin-android\` — Kotlin / Android アプリ（Jetpack Compose / Gradle）` を追加する。
* **`internal/template/embedded/docs/04_architecture_rules.md.tmpl`**:
  * 冒頭の言語一覧（`Go / Rust / TypeScript` → `Go / Rust / TypeScript / Kotlin`）および 1 章の導入・プラットフォーム対応表にモバイル / Android アプリでの 3 層解釈（Presentation: Jetpack Compose Screen / ViewModel、Core: UseCase / ドメインモデル、Infra: Repository / Room / DataStore / API クライアント）を追加し、4 章 1 項の言語例にも Kotlin（Android）を反映する。
  * 3 章に **`### D. Kotlin（Android / Jetpack Compose）`** 節を追加し、`app/src/main/java/<pkg>/` 配下に `ui/`（または `app/`）・`features/<feature_a>/`（`Screen` / `ViewModel` / `UseCase` / `Repository` / `Model`）・`shared/` を配置する標準レイアウトと、Core 層（`UseCase` / `Model`）を Android SDK / Compose に依存させず JVM 単体テスト可能に保つ規約を記述する。
  * 5 章（依存の向きを機械で検査する）にも **`### D. Kotlin（Android）`** 節を追加する。JVM 単体テスト（例: `app/src/test/java/<pkg>/ArchitectureTest.kt`、`./gradlew testDebugUnitTest` で実行）で Core 層の禁止 import（`android.*`・`androidx.compose.*`・`androidx.room.*`・HTTP クライアント等）および Presentation 層からの DB / HTTP 直接 import を検査する方法と、マルチモジュール構成時に Core を純粋な Kotlin/JVM モジュール（`kotlin("jvm")`）へ分けてコンパイル時に遮断する方法を記載する。
* **`internal/template/embedded/docs/03_architecture.md.tmpl`**:
  * `kotlin-android` の場合に「配置は規約の「D. Kotlin（Android）」。」と出力し、`minimal` のフォールバック文言を「規約の A〜D」へ更新する。
* **`internal/template/embedded/common/neon-specialist.md.tmpl` / `subagent_rules.md.tmpl`**:
  * `kotlin-android` の分岐を追加し、共有モジュール / ViewModel・UiState 契約変更、Kotlin Coroutines / Flow の構造化並行性・`StateFlow` 競合・ライフサイクル漏れ、Gradle マルチモジュール / DI 境界の調査・修正指針、および部分テスト例（`./gradlew :app:testDebugUnitTest --tests <TestClass>`）を記述する。

### 3.4 エッジケース・セキュリティ制約

* **既存プリセット・既存プロジェクト互換性**: `minimal`・`go-cli`・`rust-cli`・`ts-web`・`ts-electron` の定義・生成ファイル・テストに影響を与えない。既存プロジェクトの `.reifu.jsonc` は自動更新しない。
* **パス境界とシンボリックリンク**: `verify_steps` の相対パス解決では、`../gradlew`、`/usr/bin/gradlew`、`C:\gradlew.bat`、`C:gradlew`（ドライブ相対パス）、および `./gradlew` や `./gradlew.bat` 等の候補がルート外を指すシンボリックリンクである場合を `fsx.ValidateWithinRoot` で確実に拒否する（`.bat` 候補が境界違反の場合は他候補へフォールバックせず即エラー終了する）。
* **コマンドインジェクション対策**: Windows の `.bat`/`.cmd` 起動は `sysenv.PrepareCommand` の既存検証（`"&|<>()^%!` と制御文字の拒否）を必ず経由する。
* **機密ファイル保護の限界**: `deny_paths` はエージェントのファイルツールに対する補助防御であり、シェル経由の読み取りまでは完全には防げない。署名鍵（`*.jks`・`*.keystore`）や `keystore.properties` は原則ワークスペース外に保管する運用を前提とする。
* **テスト方針**: 自動テストは Gradle・JDK・Android SDK のインストールや実時間待機に依存させない。`hook verify` のテストでは一時ディレクトリに最小の模擬スクリプト／バッチ（または `goos`・コマンド実行境界の差し替え）を用いて検証する。

## 4. 受け入れ基準

* [ ] `reifu preset list` に `kotlin-android`（`builtin`）が含まれ、`reifu new <dir> --preset kotlin-android`、`reifu init --preset kotlin-android`、`reifu preset export kotlin-android`、`reifu preset apply kotlin-android` が成功する
* [ ] `kotlin-android` プリセットの `workflow.step_timeout` が `"60m"`、`gate_steps` が空、`require_files` が `["settings.gradle.kts", "gradlew"]`、`verify_steps` が `["./gradlew", "testDebugUnitTest"]` と `["./gradlew", "lintDebug"]` である
* [ ] `kotlin-android` の `permissions.deny_paths` と `workflow.gitignore` に Android 固有のファイル（`local.properties`・`keystore.properties`・`*.jks`・`*.keystore`・`google-services.json` 等）が含まれ、`--strict` 指定時に `strict_allow_commands` が展開される。また `reifu preset apply kotlin-android` 時に既存のユーザー定義 `deny_paths` を保持しつつ Android 固有の `deny_paths` が追加マージされる
* [ ] `reifu hook verify` がプロジェクトルート相対の `./gradlew` を `fsx.ValidateWithinRoot` 付きで解決し、Windows 判定時は `gradlew.bat` を `sysenv.PrepareCommand` 経由で安全に実行でき、ルート外パス・ドライブ相対パス（`C:gradlew`）・ルート外シムリンク（`.bat` 候補境界違反時はフォールバックせず即拒否）・不正バッチトークンを拒否する（実 Gradle・実時間待機なしでテスト通過）
* [ ] `sandbox.network_access: false` の `kotlin-android` プロジェクトで `reifu run --dry-run` が依存ダウンロードの注意を `stderr` に出力する
* [ ] `phase0.md.tmpl`（`minimal` 時）・`03_architecture.md.tmpl`・`04_architecture_rules.md.tmpl`・`neon-specialist.md.tmpl`・`subagent_rules.md.tmpl` に `kotlin-android` が反映され、他プリセットの生成物に不要なキーワードが漏れない
* [ ] 既存プリセット（`minimal` / `go-cli` / `rust-cli` / `ts-web` / `ts-electron`）のテストがすべて回帰なく通る
* [ ] `README.md`・`HOWTO.md`・`docs/design/01_project_overview.md` 〜 `03_architecture.md` が最新状態と一致している
