# Phase 42: `python-uv` プリセットの定義・設計テンプレート・実行の注意（`docs/specs/034_python_uv_preset.md` Part 1/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/034_python_uv_preset.md`（本フェーズ担当は §3.1〜§3.4・§3.5 のうち 03 / 04 / phase0 のテンプレート・§3.6・§3.8 の検証契約、受け入れ基準 §4.1）
* `docs/design/01_project_overview.md` 〜 `03_architecture.md`（ADR-028）
* 既存コード:
  * `internal/template/embedded/presets/rust-cli.jsonc`（形の手本）と `internal/template/embedded/common/CORE.md.tmpl`
  * `internal/template/embedded/docs/03_architecture.md.tmpl`・`04_architecture_rules.md.tmpl`
  * `internal/template/embedded/prompts/phase0.md.tmpl`
  * `internal/app/run_cmd.go`（ネットワークの注意の `switch`）
  * `internal/app/hook_cmd.go`（既存のスキップ・失敗・出力の挙動）
  * テスト `internal/template/engine_test.go`・`internal/compiler/compiler_test.go`・`cmd/reifu/main_test.go`（`TestProjectWorkflow`・`TestHookVerify`）・`cmd/reifu/preset_apply_test.go`・`cmd/reifu/sandbox_test.go`（`TestRunNetworkNotice`）

## 2. 今回の実装タスク

1. **プリセットの追加（`internal/template/embedded/presets/python-uv.jsonc`）**:
   * 仕様 §3.2 のとおりに作る（`rust-cli.jsonc` と同じキーの並び・書き方）。`deny_commands` は `rust-cli.jsonc` と同じ一覧をそのまま使う。
   * `setup_note` に、初期化・`reifu-verify` グループへの軽量依存の追加・ロック作成・マーカー登録・軽量テスト作成・`__main__.py` の起動確認を Phase 1 の一作業単位にまとめて転記する指示を入れる。既存の `pyproject.toml` があれば再初期化せず、独立プロジェクトの初期化には `uv init --package --no-workspace --author-from none .` を使う。strict の一覧にこの初期化コマンドと `uv --version`、仕様 §3.2 で対象を固定した依存の追加・削除とロックのコマンドを入れる。
   * `internal/template/presets.go` は埋め込みのディレクトリから自動で読むので変えない。
   * `CORE.md.tmpl` の `## Development commands` 内に `python-uv` 用の §3.3 のセットアップと検証規約を出す。初期化の前提と `preset apply` 後の手順を含め、Phase 42 の同じ変更で使えるようにする。CLI テストで `minimal` から切り替えた現行 `CORE.md` の節に手順が入ることを確認する。
   * `internal/app/hook_cmd.go` で、仕様 §3.8 の条件に該当する `UV_NO_SYNC` を uv の起動前に拒否する。Exit 2、値を出さない stderr、空の stdout、ステップ未起動を確認する。他プリセットの検証は環境を引き継ぐ。
2. **ネットワークの注意（`internal/app/run_cmd.go`）**: `case "go-cli", "rust-cli", "ts-web", "ts-electron":` に `"python-uv"` を足す。文言は変えない。
3. **設計テンプレート**:
   * `04_architecture_rules.md.tmpl`: 冒頭の言語の列挙に Python、§3 に「### D. Python（CLI / ツール / 機械学習 共通）」（仕様 §3.4 の配置図と Python 固有ルール）、§4 の 1 に Python の定石、§5 に「### D. Python — `tests/test_architecture.py`」を足す。対象ファイルだけを検証する例は仕様 §3.4 に従い、`--project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify` と `-m "not slow"` を指定する。既存の A〜C の節の文言は変えない。
   * `03_architecture.md.tmpl` §2: `rust-cli` の分岐のあとに `[[ else if eq .Preset "python-uv" ]]配置は規約の「D. Python」。` を足し、最後の `else` の「規約の A〜C」を「規約の A〜D」にする（「Phase 0 で決めた言語の節」の語は残す）。
   * `phase0.md.tmpl`: `minimal` のプリセットの勧めの一覧で、`rust-cli` の行のあとに `` * `python-uv` — Python（uv / ruff / pytest）のツール・機械学習 `` を足す。
4. **テストの付け替え**（内蔵プリセットを列挙しているテストに `python-uv` を足す）:
   * `internal/template/engine_test.go`:
     * `TestPresetsLoadAndRenderBuiltins`: 内蔵の数を 6 に、名前の一覧・`timeout` の表（`30m`）・`section` の表（`「D. Python」`）に `python-uv` を足し、`04_architecture_rules.md` の必須の語に `### D. Python` と `tests/test_architecture.py` を足す。他スタックの語の漏れの検査に `case "python-uv":`（`npm init`・`package.json`・`TypeScript`・`go mod`・`go.mod`・`gofmt`・`Cargo.toml`・`cargo `）を足す。
     * `python-uv` だけの検査を足す。`deny_paths`、`verify_steps`、`hooks.verify_command`、`require_files`、`.gitignore` の値は仕様 §3.2・§4.1 と照合する。strict の一覧に初期化・追加・削除・軽量検証のコマンドが入り、`pip`・`uv pip` がないことと、通常描画と `--strict` 相当の描画の `allow_commands` がそれぞれ仕様どおりであることを確認する。Phase 0 の描画に、Phase 1 への転記指示、既存 `pyproject.toml` の分岐、`--no-workspace` が含まれることも確認する。
     * `TestPhase0PresetRecommendationTemplate`: 名前の一覧に `python-uv`、`minimal` だけに出る語に「`python-uv` — Python」を足す。
     * `TestBuiltinPresetsUseCoreLayout`: 名前の一覧に `python-uv` を足す。
   * `cmd/reifu/main_test.go`: `preset list` の一覧の検査に `python-uv` を足す。CLI から `new --preset python-uv --strict` と `init --preset python-uv --strict` を実行し、生成された正本の `allow_commands` が仕様 §3.2 の限定リストに一致することを確かめる。
   * `cmd/reifu/sandbox_test.go`: `TestRunNetworkNotice` の一覧に `python-uv` を足す（注意が出る側）。
   * `cmd/reifu/main_test.go` の CLI テストで一時ディレクトリに `init --preset python-uv` を実行し、同期後の `.claude/settings.json` に仕様 §3.2 の全パターンについて `Read`・`Edit` の両方が出ることを確かめる。内蔵 `agy` の変換では、ルート相対の 3 リテラルが `read_file` の拒否になり、glob が入らないことを既存のコンパイラーテストの形で確認する。
   * `cmd/reifu/main_test.go` に `TestHookVerifyPythonUV` を足す。生成した設定の一時 Git リポジトリに既存スキャナーが検出するダミーを置く。`pyproject.toml` がなければ Exit 0、診断と起動記録は空。追加後は機密スキャンで Exit 2 となり、uv の起動記録は空。リンクを作れる環境では、ルート外を指す `pyproject.toml` も uv の起動前に拒否されることを確かめる。`pyproject.toml` がある場合は、生成した設定のまま成功するケースで、argv 全体、順序と cwd、Exit 0、空の stdout を確認する。続けて、起動不能な `uv` と pytest 役が Exit 5 を返すケースの両方で reifu の Exit 2、stderr の診断、空の stdout を確認する。起動不能ケースでは後続ステップが起動せず、Exit 5 ケースでは二つの ruff に続いて pytest だけが起動することを記録で確認する。後者ではテスト用の後続ステップを末尾に足し、その起動記録がないことも確認する。さらに `UV_NO_SYNC` ガードとして、(a) `python-uv` の `uv run --locked` ステップで空でない `UV_NO_SYNC` の目印値を指定したときに Exit 2 となり、stderr に `UV_NO_SYNC` と解除方法のみが出て設定値が出ず、stdout は空でテスト用実行ファイルが起動しないこと、(b) `python-uv` で `--locked` を含まないカスタムの `uv run` ステップおよび他プリセットでは `UV_NO_SYNC` を指定しても通常どおりステップが起動することを確認する。
   * フックのテストでは、argv と cwd を記録して即時終了するテスト用実行ファイルを一時ディレクトリの `PATH` 先頭に置く。Windows は `uv.exe`、POSIX は実行可能な `uv` を使う。pytest 役に `-m` と空白を含む `not slow` が二つの引数で渡り、子プロセスが stdout に書いた目印が reifu の stderr に届くことも確認する。`uv` の起動失敗は、検証ステップの実行先を存在しないパスに差し替えて再現する。実際の `uv`・外部通信・実時間待機を使わない。
   * `cmd/reifu/preset_apply_test.go` で、`minimal` から `python-uv` への適用で現行 `CORE.md` の `## Development commands` 節が §3.3 のセットアップ手順に更新されることを CLI テストで確認する。
5. **チェックリスト更新**: `docs/specs/034_python_uv_preset.md` §4.1 の完了項目を `- [x]` にする。

## 3. テスト要件

* 上の 4 のとおり。すべて実時間待機なしで数秒以内に終わること。
* テストのアサーションの緩和・削除・スキップはしない（既存のプリセットの検査を弱めない）。

## 4. 完了条件

* 30 分枠の目安は実装 15 分、対象テスト 4 分、仕上げ検証とビルド 5 分、修正と再確認の予備 6 分とする。
* 対象テストは `go test ./internal/template/ ./internal/app/ ./internal/compiler/` と `go test ./cmd/reifu/ -run 'TestRunNetworkNotice|TestProjectWorkflow|TestHookVerifyPythonUV|PresetApply'`。別の CLI テストに追加したケースがあれば対象に含める。
* 対象テストの後に `reifu hook verify` を一度通す。フックを使えない場合は `gofmt -s -w .`、`go vet ./...`、`go test ./...`、`reifu scan` を順に実行する。`-v` と `-race` は付けない。
* ビルドは `CGO_ENABLED=0` で `go build -o <一時ディレクトリ内の出力パス> ./cmd/reifu` を使う。PowerShell では先に `$env:CGO_ENABLED = '0'` を設定し、出力名を `reifu.exe` にする。POSIX シェルでは `CGO_ENABLED=0` をコマンドの前に付ける。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* Phase 43 への引き継ぎ事項（あれば）
