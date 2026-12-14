# Phase 54: Codex の sandbox で言語のキャッシュを使う — 設定・調べる処理・起動引数（`docs/specs/042_codex_cache_dirs.md` §2.1〜§2.3・§2.5）

* **レビュー**: full（固定）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・テスト方針）
* `docs/specs/042_codex_cache_dirs.md`（本フェーズ担当: §2.1 設定、§2.2 キャッシュの場所を調べる、§2.3 Codex の起動引数、§2.5 互換性・セキュリティ、§3 テスト設計の T1〜T5。§1.1 は設計担当が実機で確かめた結果で、引数の形の根拠）
* `docs/specs/041_agent_tool_scope.md` §2.2（Codex を調べる時と回数・入口・dry-run の扱い。本フェーズはこの仕組みに相乗りする）
* `docs/design/02_data_modeling.md`（`workflow.cache_dirs` の節、§2.4 の 10、§4.4 の `codex` の行）・`docs/design/03_architecture.md` §4.2（`fsx.ValidateExternalWritableDir`）
* 対象ファイル: `internal/model/config.go`（`WorkflowModel`・`Validate`）、新しい `internal/model/cache_dirs.go`（固定の表）、`internal/fsx/pathguard.go`（または新しいファイル）、`internal/sysenv`（Windows かの判定の関数と `AgentSensitiveDirs` を足す。大文字小文字を区別しない比べ方の OS の判定もここ。`CODEX_HOME` の求め方は `internal/codextrust/trust.go` の `DefaultStore` と揃える）、`internal/runner/codex_scope.go`（`codexScopeArgs`・`withCodexScope`・`probeCodexScope`）、`internal/runner/final_review.go`（`withCodexScope` の当て直し）、`internal/runner/feature.go`・`spec_review.go`・`lessons_extract.go`（`withCodexScope` の呼び出しが変わる所）
* 既存のテスト: `internal/model/model_test.go`、`internal/fsx/fsx_test.go`、`internal/sysenv/sysenv_test.go`、`internal/runner/codex_scope_test.go`、`internal/runner/runner_test.go`（偽のエージェントのスクリプトの補助関数・`TestRunCodexScopeProbedOnce`・`TestDryRunDoesNotProbeCodex`・`TestCodexScopeAppliedAtEntries`）、`internal/runner/lessons_test.go`（`TestLessonsExtractDryRunDoesNotProbeCodex`）

## 2. 今回の実装タスク

1. **設定と固定の表**（§2.1）: `model.WorkflowModel` に `CacheDirs []string`（`json:"cache_dirs,omitempty"`）を足す。`internal/model/cache_dirs.go` に固定の表（例: `CacheDirProbes map[string]CacheDirProbe`、`CacheDirProbe{Command []string; Env []string}`。`GOCACHE`・`GOMODCACHE`・`GOTMPDIR` → `go env <名前>`、`Env` は `GOTOOLCHAIN=local`）を置く。`ReifuConfig.Validate` に §2.1 の検証（各要素が表の名前と大文字小文字を区別して完全一致、重複不可、表にない名前は使える名前を並べたエラー）を `workflow.cache_dirs[i]` の位置つきで足す。設定で任意のコマンドを書ける形（オブジェクトの要素など）は作らない（sandbox の外で動くコマンドを `.reifu.jsonc` から変えられないようにするため。仕様書 §2.1 の「任意のコマンドにしない理由」）。`CacheDirs` は `[]string` のままにし、独自の `UnmarshalJSON` は作らない（文字列でない要素は `jsonc.Unmarshal` の型エラーで読み込みの段階で止まる。文言は問わない。仕様書 §2.1）。既定値はない。
2. **機密の場所の一覧**（§2.2 の 6）: `sysenv.SensitiveDir{Path, Label string}` と `sysenv.AgentSensitiveDirs(home string, getenv func(string) string) []sysenv.SensitiveDir`（OS の判定とユーザーの設定のディレクトリの求め方はテストで差し替えられる形）を足す。Codex のホーム（`CODEX_HOME` があればその絶対パス、なければ `<home>/.codex`）、`<home>/.claude`・`<home>/.gemini`・`<home>/.ssh`・`<home>/.config`・`os.UserConfigDir()`、macOS のときだけ `<home>/Library/LaunchAgents`、Windows のときだけ `<home>/Documents/PowerShell`・`<home>/Documents/WindowsPowerShell`、`getenv("PATH")` を `filepath.SplitList` で分けた絶対パスの各項目（相対・空の項目は無視）を返す。`Label` はパスを含まない固定の英語（仕様書 §2.2 の 6 の例）。
3. **安全な場所の確認**（§2.2 の 1〜9）: `fsx.ValidateExternalWritableDir(path, root, home string, sensitive []sysenv.SensitiveDir) (string, error)` を足す（機密の場所と重なったときの理由は `overlaps a sensitive directory (<Label>)`）。絶対パス・制御文字なし・存在するディレクトリ（ないときの理由は `directory does not exist`）・`filepath.EvalSymlinks` で解決・ボリュームのルートでない・ホームと同じでなくホームを含まない・機密の場所と重ならない（各項目は存在すれば解決し、なければ `filepath.Clean` した絶対パスで、同じ・祖先・中を比べる）・プロジェクトルートと重ならない（同じ・祖先・中）。Windows と macOS では大文字小文字を区別せずに比べる（OS の判定は `internal/sysenv`）。最後に（1〜8 をすべて通ったときだけ）、今の利用者が書けることを `os.CreateTemp(dir, ".reifu-write-check-*")` で一時ファイルを作り、閉じてすぐ消して確かめる（作れなければ失敗、消せなければ 1 回試したうえで失敗）。解決したパスを返す。ディレクトリは作らない。エラーの文にパスを入れない。
4. **調べる処理**（§2.2）: 仕様 041 の `probeCodexScope` の中で、`workflow.cache_dirs` が空でなければ各名前の表のコマンドを起動する。実行ファイルは `exec.LookPath(command[0])` で探し（テストで差し替えられる関数にする）、`exec.ErrDot` や解決した場所がプロジェクトルートの中なら起動せずに失敗にする。`sysenv.PrepareCommand`、シェル非経由、作業ディレクトリはホーム（`os.UserHomeDir()` を解決したもの。テストで差し替えられるようにする）、環境は `agentEnvironment` に表の `Env` を足したもの（同じ名前は `sysenv.EnvNameEqual` で比べて置き換える）、空の標準入力、名前ごとに 10 秒の打ち切り、標準出力 64 KiB まで。起動はテストで差し替えられる関数にする（`codexProbeRunner` と同じ形でよい）。最初の行を空白を除いて使い、空なら黙って飛ばす。3 の確認（機密の場所は 2 の関数で求める）を通ったパスを、解決したパスが同じものをまとめて設定の順に持つ。失敗（実行ファイルが見つからない・ルートの中・起動エラー・非ゼロ終了・打ち切り・出力の上限超え・安全でない場所）は `warning: codex sandbox cannot use cache <name>: <理由>`（理由は 1 行・200 バイトに切り詰め、パスを含めない。仕様 041 の `truncateReason` を使ってよい）を 1 行出して、その名前を「使えないキャッシュ」として持つ。あわせて、読み取り専用の担当に権限プロファイルを当てるかを、`internal/sysenv` に足す OS の判定（例: `sysenv.IsWindows()`）を差し替えられる変数（例: `codexReadOnlyProfileOS`）を通して 1 回だけ決める。Windows 以外の読み取り専用の警告（`does not use cache dirs on this OS`）は、読み取り専用の Codex を起動する時に出すので Phase 55 で入れる（本フェーズでは調べた時に出さない）。
5. **調べた結果の形**: Codex の調べた結果を、仕様 041 の引数（`--disable`・`-c mcp_servers...`）と、書けるキャッシュのパス、使えないキャッシュの名前、読み取り専用の担当にプロファイルを当てるか（OS の判定の結果）を持つ構造体にする（例: `codexScopeResult{Args, WritableDirs, UnusableCaches, ReadOnlyProfile}`）。実行の状態（`e.codexScope`）もこの形にする。使えないキャッシュの名前と `ReadOnlyProfile` は Phase 55 のレビュー担当への注意と Windows 以外の読み取り専用の警告で使う（本フェーズでは持つだけ）。
6. **起動引数**（§2.3）: `withCodexScope(agent, scope)` を、組み込みの `codex` の `-s` の値で分ける。
   * `workspace-write`: `-` の前（`--disable`・`-c mcp_servers...` の後）に `-c`、`sandbox_workspace_write.writable_roots=["<dir>",...]`。
   * `read-only` で `ReadOnlyProfile=true`（Windows）: `-s read-only` の 2 要素を同じ位置で `-c`、`sandbox_mode="read-only"` に置き換え、`-` の前に `-c`、`default_permissions="reifu_read_only"` と `-c`、`permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","<dir>"="write",...}` を足す。
   * `read-only` で `ReadOnlyProfile=false`（Windows 以外。プロファイルの効き方を確かめていないため）・`danger-full-access`・書けるキャッシュがない: キャッシュの引数を足さない（`-s read-only` も残す）。
   * パスは TOML の基本文字列（`"` で囲み、`\` → `\\`、`"` → `\"`）。カスタムのエージェント・`codex` 以外は変えない。
7. **当てる所**: 仕様 041 で `withCodexScope` を当てているすべての所（`run` の実装担当・レビュー担当、`final_review.go` で作り直す読み取り専用のレビュー担当、`feature`、`spec review`、`lessons extract`）を新しい形に合わせる。最終レビューでは調べ直さない。dry-run では調べず、計画の `agent.argv` は今と同じ（`-s` も残る）。

## 3. このフェーズで書くテスト（仕様書 §3）

* T1 `TestWorkflowCacheDirsValidate`（`internal/model/model_test.go`）: 省略・空は可、表の 3 つの名前は可。表にない名前（`CARGO_HOME`・`gocache`・空文字列）・重複は `Validate` のエラーで位置と使える名前が出る。オブジェクトの要素（`{ "name": ..., "command": [...] }`）・数は `jsonc.Unmarshal` で `ReifuConfig` に読む段階でエラー（文言は比べない）。JSON の読み書きで省略が保たれる。表の各項目が `go env <名前>` と `GOTOOLCHAIN=local` を持つ。
* T2 `TestValidateExternalWritableDir`（`internal/fsx/fsx_test.go`）・`TestAgentSensitiveDirs`（`internal/sysenv/sysenv_test.go`）: 一時ディレクトリをホーム・ルート・機密の場所に見立て、絶対パスでない・ない（理由が `directory does not exist`）・ファイル・ボリュームのルート・ホームと同じ・ホームの祖先・機密の場所と同じ・その中・その祖先・ルートと同じ・ルートの祖先・ルートの中はエラー（エラーの文にパスが出ず、機密の場所では渡した `Label` が出る）。`<tmp>/bin` を PATH の項目にした一覧で `<tmp>`・`<tmp>/bin`・`<tmp>/bin/sub` はエラー、`<tmp>/cache` は可。ホームの中の別のディレクトリは可で解決したパスが返る。ホームや機密の場所を指すリンクはエラー（リンクを作れない環境ではそのケースを飛ばし、理由をコメントに書く）。Windows では大文字小文字だけ違うホームもエラー。可のケースのあとに `.reifu-write-check-*` が残らない。今の利用者が書けないディレクトリはエラー（Unix では `0o555` の一時ディレクトリ、root なら飛ばす。Windows ではディレクトリの読み取り専用の属性が作成を止めず ACL の変更に標準ライブラリの外の手段が要るので飛ばす。どちらも理由をコメントに書く）。`AgentSensitiveDirs` は差し替えた `getenv` で `CODEX_HOME` があればそれを、なければ `<home>/.codex` を返し、`.ssh`・`.claude`・`.gemini`・`.config` とユーザーの設定のディレクトリを含み、macOS の扱いのときだけ `Library/LaunchAgents` を、Windows の扱いのときだけ `Documents/PowerShell`・`Documents/WindowsPowerShell` を含む。差し替えた `getenv("PATH")`（絶対パス 2 つ・相対・空の項目）の絶対パスの項目だけが `PATH entry` で入る。`Label` にパスの区切り文字が入らない（テストのプロセスの環境変数は変えない）。
* T3 `TestCodexCacheDirsProbe`（`internal/runner/codex_scope_test.go`）: 差し替えた起動の関数が受け取る実行ファイル・引数（表どおり）・作業ディレクトリ（ホーム）・環境（`agentEnvironment` に `GOTOOLCHAIN=local`。元の `GOTOOLCHAIN=auto` は置き換わる）。最初の行（`\r\n` の除去）、空の出力は黙って飛ばす、同じディレクトリはまとめる。実行ファイルが見つからない・`exec.ErrDot`・ルートの中（このとき起動の関数は呼ばれない）・起動エラー・非ゼロ終了・`context.DeadlineExceeded`（実時間を待たない）・64 KiB を超える出力・安全でない場所・ないディレクトリ・差し替えた `getenv` の PATH の項目の祖先（理由が `overlaps a sensitive directory (PATH entry)`）では、その名前だけ使わずに警告し、ほかの名前は使う。警告にパスが出ない。`cache_dirs` が空なら起動しない。差し替えた OS の判定が `ReadOnlyProfile` に入り、調べた時には `does not use cache dirs on this OS` の警告が出ない。
* T4 `TestWithCodexScopeCacheDirs`（`internal/runner/codex_scope_test.go`）: §2.3 の役割ごとの引数と並び（`--disable` との組み合わせを含む）、`read-only` は `ReadOnlyProfile=true` で置き換え、対照の `ReadOnlyProfile=false` では引数が今と同じ（`-s read-only` が残り `default_permissions` がない）、`workspace-write` は `ReadOnlyProfile` によらず `writable_roots` が付く、TOML のエスケープ（`\` と `"` を含むパス）、書けるキャッシュがないと引数が今と同じ、カスタム・`codex` 以外は変わらない。
* T5 `TestRunCodexCacheDirsApplied`・`TestDryRunDoesNotProbeCacheDirs`（`internal/runner/runner_test.go`、`lessons extract` は `internal/runner/lessons_test.go`）: 偽の `codex` と、呼ばれた回数を記録して一時ディレクトリのパスを返す偽の `go`（プロジェクトの外の一時ディレクトリに置き、PATH の先頭に足す。返すキャッシュのディレクトリは PATH に足したものとは別の `t.TempDir()` にし、PATH の項目と重ねない）で、OS の判定を Windows の扱いに差し替え、`run` の実装担当に `writable_roots`、レビュー担当（指摘のみ）と最終レビュー（`--fix` のランを含む）に権限プロファイルが渡り、偽の `go` が名前ごとに 1 回だけ呼ばれる。`feature`・`spec review`・`lessons extract` でも当たる（表駆動で 1 本にまとめてよい）。4 つの入口の `--dry-run` では偽の `go` が呼ばれず、計画の `agent.argv` に `writable_roots`・`default_permissions` がなく `-s` が残る。Codex を使わない再開では調べない。

## 4. 完了条件

* 上のテストが通る。テストは実時間を待たない（外部プロセスは偽のスクリプト、打ち切りは差し替えた起動の関数が `context.DeadlineExceeded` を返す形、ホームとルートは一時ディレクトリ）。変更したパッケージのテスト（`go test ./internal/model/ ./internal/fsx/` と `go test -count=1 ./internal/runner/`）を回し、仕上げは `reifu hook verify` に任せる。並行処理は変えないので `-race` は不要。
* ステップの制限時間（未設定で 30 分）に収めるため、T5 は表駆動で 1 本（dry-run 側を含めて 2 本まで）にまとめ、入口ごとの偽のスクリプトの準備は既存の補助関数（`TestRunCodexScopeProbedOnce`・`TestDryRunDoesNotProbeCodex`・`TestCodexScopeAppliedAtEntries`・`TestLessonsExtractDryRunDoesNotProbeCodex` が使うもの）を使う。新しい補助関数を作るのは、既存のものに足りない記録（偽の `go` の呼ばれた回数）を足す所だけにする。
* **制限時間（前提）**: 見込みは 30 分の端にあるため、本フェーズは制限時間を 45 分にして始める（`workflow.step_timeout` を `45m` にするか `reifu run --timeout 45m`。仕様書 §6）。それでも打ち切られたら、フェーズを分け直さずに `--resume` で続きから進める（できているテストを壊さない）。
* 既存のテストの期待値を消したり緩めたりしない。`withCodexScope` の引数の形が変わって直す既存のテスト（`codex_scope_test.go` など）は、何を確かめているかを変えずに呼び方だけを直す。
* どの内蔵プリセットにも `cache_dirs` を足さない（Phase 55 で go-cli に足す）。`cache_dirs` を書かないプロジェクトの Codex の引数は今と同じであること。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更したファイルと、仕様書 §2.1〜§2.3・§2.5 の各項目との対応
* 書いたテストと T 番号の対応
* 検証コマンドの結果
* Phase 55 への引き継ぎ（使えないキャッシュの名前を持つ場所と、レビュー担当のプロンプトに節を足すときに使える関数、実際に出る警告の文言、引数の並びの例）
