# 047: テスト並列化ガイドとプリセット既定ゲート（リンター）の追加

## 1. 背景・目的

1. **テスト並列化の指針不足**: テンプレートの `CORE.md`（および reifu 自身の `CORE.md`）には Small / Medium / Large 分割や実時間待機禁止は記載されていたが、テストを独立に保って並列実行する指針（Go の `t.Parallel()` を含む）がなく、テスト数が増えるにつれて CI やローカル検証が直列実行で遅くなりやすかった。
2. **既定ゲートが空のプリセット**: これまで `ts-electron`（`gate_test_sizes.medium` のみ）以外の言語プリセットはゲートが空であり、`reifu run` 開始時に毎回 `workflow.gate_steps が空です` の警告が出て、エージェントがリンターを飛ばしてもコミットまで進んでしまう状態だった。

本仕様では、テスト並列化の簡潔な指針をテンプレートおよび reifu 自身へ追加し、各言語プリセットの `workflow.gate_steps` に非破壊なリンターコマンドを初期値として設定する。また、Windows で `kotlin-android` の `./gradlew` ゲートが動作するよう、ゲート実行側でも `hook verify` と同じローカルコマンド解決（`.bat` / `.cmd` / `.exe`）を行う。

### In-Scope
* テンプレート `CORE.md.tmpl`（全プリセット共通＋`go-cli` 向け `t.Parallel()`）と reifu 自身の `CORE.md` にテスト並列化ガイドを追加
* 言語プリセット 6 種（`go-cli`・`rust-cli`・`ts-web`・`ts-electron`・`python-uv`・`kotlin-android`）の `workflow.gate_steps` に非破壊リンターを既定設定（`minimal` は空のまま、`ts-electron` の `gate_test_sizes.medium` は維持）
* `internal/runner/gate.go` のコマンド実行で、プロジェクト内の相対パスコマンド（`./gradlew` 等）のパス境界検証および Windows での `.bat` / `.cmd` / `.exe` 解決と `sysenv.PrepareCommand` 経由の安全な起動に対応
* `docs/specs/README.md` の索引更新

### Out-of-Scope
* `reifu preset apply` への `--force` 追加（既存の未編集ファイル上書き・手動編集保護の仕様を維持）
* reifu 自身の `.reifu.jsonc` への `gate_steps` 追加（既存ワークツリーへの承認要求を避けるため対象外）
* `gofmt -s -w .` のようなファイル書き換えコマンドを `gate_steps` に入れること（ゲートは非破壊チェックのみ）

## 2. 詳細仕様

### 2.1 テスト並列化ガイド
* `internal/template/embedded/common/CORE.md.tmpl`:
  * 「## 4. テストの回し方」に全言語共通の 1 項目を追加する（一時ディレクトリ・動的ポートで隔離し、共有グローバル状態・固定パス・カレントディレクトリや環境変数書き換えを避けて並列実行可能に保つ）。
  * `go-cli` の「テストの大きさ」節に 1 項目を追加する（共有状態 `t.Setenv`・`os.Chdir`・パッケージ変数を書き換えない独立テスト・サブテストには `t.Parallel()` を付ける）。
* reifu 自身の `CORE.md` §5 にも同趣旨の Go 向け 1 項目を追加する。

### 2.2 各言語プリセットの既定 `workflow.gate_steps`

| プリセット | 既定 `workflow.gate_steps` | 備考 |
| --- | --- | --- |
| `go-cli` | `[["go", "vet", "./..."]]` | `gofmt -s -w .` は書き換えを伴うため `verify_steps` のみ |
| `rust-cli` | `[["cargo", "fmt", "--check"], ["cargo", "clippy", "--all-targets"]]` | `verify_steps` と同じ非破壊チェック |
| `ts-web` | `[["npm", "run", "lint"]]` | `verify_steps` と同じ |
| `ts-electron` | `[["npm", "run", "lint"], ["npm", "run", "typecheck"]]` | 既存の `gate_test_sizes.medium: [["npm", "run", "test:e2e"]]` を維持 |
| `python-uv` | `[["uv", "run", ..., "ruff", "format", "--check", "."], ["uv", "run", ..., "ruff", "check", "."]]` | `verify_steps` と同じ非破壊チェック |
| `kotlin-android` | `[["./gradlew", "lintDebug"]]` | `verify_steps` と同じ |
| `minimal` | なし（空） | 言語未確定のため |

`reifu new`・`reifu init`・`reifu preset apply` は既存仕様どおりプリセット由来のゲートを自動承認するため、初期状態のまま追加操作なしで `reifu run` を開始できる。

### 2.3 ゲート実行側のローカルコマンド解決（`internal/runner/gate.go`）
* `resolveGateCommand(root, raw, goos)` を追加する：
  * パス区切り（`/`・`\`・`:`）を含まない素のコマンド名（`go`・`npm` 等）や絶対パスはそのまま返す。
  * 相対パス（`./gradlew`・`scripts/lint` 等）は `fsx.ValidateWithinRoot(root, raw)` でプロジェクト外への脱出を拒否した上で `root` 基準に解決する。
  * `goos == "windows"` かつ拡張子がない場合は `.bat`・`.cmd`・`.exe` の通常ファイルを順に探して解決する。
* 相対パスから解決したコマンドは `sysenv.PrepareCommand` 経由で起動し、Windows の `.bat` / `.cmd` ラッパー（`gradlew.bat` 等）でもシェルメタ文字を検証した上で安全に実行できるようにする。

## 3. 受け入れ基準

- [x] `CORE.md.tmpl` の全プリセットにテスト独立・並列化の指針が入り、`go-cli` には `t.Parallel()` の指針が入る（T1）
- [x] reifu 自身の `CORE.md` に `t.Parallel()` の指針が入る
- [x] 言語プリセット 6 種の `workflow.gate_steps` が §2.2 のとおり設定され、`minimal` は空、`ts-electron` の `gate_test_sizes.medium` が維持される（T2）
- [x] `reifu new` / `reifu preset apply` 経由で各プリセットの既定 `gate_steps` が反映・自動承認される（T3）
- [x] `resolveGateCommand` がプロジェクト外パスを拒否し、Windows で拡張子なしの `./gradlew` を `gradlew.bat` へ解決でき、実際にゲート実行が通る（T4）

## 4. テスト設計

| ID | 対象 | 置き場所 | テスト名 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `CORE.md.tmpl` の全プリセット共通・`go-cli` 向け並列化ガイド出力 | `internal/template/engine_test.go` | `TestPresetParallelTestGuidance` | Small |
| T2 | 全プリセットの `gate_steps` / `gate_test_sizes` と `phase0.md` / `add_feature.md` のゲート記載 | `internal/template/engine_test.go` | `TestBuiltInPresets`, `TestPythonUVPreset`, `TestPresetTestSizes` | Small |
| T3 | `reifu new`・`reifu gate`・`reifu preset apply` での既定 `gate_steps` 承認と切替 | `cmd/reifu/gate_test.go`, `cmd/reifu/preset_apply_test.go` | `TestGateCLI`, `TestGateCLIPresetsWithoutGate`, `TestPresetApplyTestSizes` | Medium |
| T4 | `resolveGateCommand` の境界検証・Windows `.bat` 解決と `runGate` の相対パスコマンド実行 | `internal/runner/gate_test.go` | `TestResolveGateCommand`, `TestRunGateResolvesLocalCommand` | Small / Medium |

* **差し替えるもの**: T4 の `TestResolveGateCommand` は `goos` 引数で OS 差を差し替える（Small）。`TestRunGateResolvesLocalCommand` は一時ディレクトリ内のスクリプト（Windows は `.bat`、Unix は実行可能スクリプト）を使う（Medium、`skipMedium` 付き）。実時間は待たない。
* **手動確認**: なし（すべて自動テストで検証可能）。
