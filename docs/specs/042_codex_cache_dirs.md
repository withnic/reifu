# 042: Codex の sandbox の中で、言語のビルドキャッシュを使えるようにする

## 1. 背景・目的

2026-12-12、仕様 041 の手動確認（M1）で、Windows 11 の go-cli の一時プロジェクトに対して `reifu run --agent codex` を実行した。Codex（`workspace-write` の sandbox、Codex CLI 0.172.0、`[windows] sandbox = "elevated"`）の中で `reifu hook verify` を実行すると、`go vet ./...` が `open C:\Users\<user>\AppData\Local\go-build\...: Access is denied.` で失敗し、フェーズは `REIFU_IMPLEMENT: incomplete` で止まった。仕様 041 の Phase 53 のレビュー 1 回目でも、Codex のレビュー担当（`read-only`）が「読み取り専用環境で Go が一時ビルドディレクトリを作成できず」テストを実行しないまま判定した（このフェーズはレビューに 4 回、約 5 時間かかった）。今の Codex は Go のプロジェクトで、実装担当としてもレビュー担当としても、自分の作業を実行して確かめられない。

Go の `GOCACHE`（と `GOMODCACHE`・`GOTMPDIR`）に限らず、ワークスペースの外にキャッシュを置く言語（Rust の `CARGO_HOME`、npm・pip・uv のキャッシュなど）では同じことが起きうる。

### 1.1 設計担当が確かめたこと（2026-12-13、Windows 11、Codex CLI 0.172.0、`[windows] sandbox = "elevated"`）

Codex の `codex sandbox [-c ...] -- <command>`（モデルを呼ばずに、Codex の sandbox の中でコマンドを動かす）と、`codex exec`（固定のコマンドを 1 回実行させる短いプロンプト）で確かめた。一時プロジェクトは `go.mod`・`main.go`・`main_test.go` だけの Go のモジュール。

| 構成 | `GOCACHE` への書き込み | `%TEMP%` への書き込み | ワークスペースへの書き込み | 結果 |
| --- | --- | --- | --- | --- |
| `sandbox_mode="workspace-write"`（今の実装担当） | 拒否 | 可 | 可 | `go vet ./...` が `go-build\...: Access is denied` で失敗（再現） |
| 上に `-c sandbox_workspace_write.writable_roots=['<GOCACHE>']` | 可 | 可 | 可 | `go vet`・`go test` が通る。**`codex exec -s workspace-write` でも `VET_RC=0`** |
| `sandbox_mode="read-only"`（今のレビュー担当） | 拒否 | 拒否 | 拒否 | `go test` が `go: creating work dir: mkdir %TEMP%\go-build...: Access is denied` で失敗 |
| 上に `writable_roots` | 拒否 | 拒否 | 拒否 | 変わらない（`writable_roots` は `workspace-write` だけの設定） |
| 権限プロファイル `-c default_permissions="rv" -c permissions.rv.filesystem={':root'='read',':tmpdir'='write','<GOCACHE>'='write'}` | 可 | 可 | **拒否** | `go test` が通り、ワークスペースとホームには書けない。ネットワークは `read-only` と同じく繋がらない |
| `codex exec -s read-only` に上の権限プロファイル | — | 拒否 | 拒否 | **`-s` が権限プロファイルより優先され**、`go test` が失敗 |
| `codex exec`（`-s` なし）に上の権限プロファイル | — | 可 | 拒否 | `go test` が通る（`TEST_RC=0`）、ワークスペースへの書き込みは拒否 |
| `codex exec -c sandbox_mode="read-only"`（`-s` の代わり）に上の権限プロファイル | — | 可 | 拒否 | `go test` が通る、ワークスペースへの書き込みは拒否（プロファイルが効く。プロファイルを解さない場合は `read-only` に倒れる） |

そのほかに分かったこと:

* `-c` の値は TOML として読まれ、読めないと文字列として扱われる。`"C:\Users\..."` のように基本文字列でバックスラッシュをエスケープしないと `\U` が不正なエスケープになり、`invalid type: string ..., expected a sequence` で Codex が起動しない。値は TOML の文字列として正しくエスケープする（§2.3）。
* Windows の elevated sandbox は、`writable_roots` やプロファイルで渡したディレクトリに、`CodexSandboxUsers` と実行ごとの SID の変更（M）の ACL を足し、終わっても残す（ワークスペースと `%TEMP%` にも同じ ACL が付いている。Codex 自身の仕組み）。その後に、そのディレクトリを渡さずに動かした sandbox からは書き込みが拒否されたので、残った ACL だけでは書けない。reifu は ACL を消さない（Codex の管理するもので、消すとワークスペースと同じ扱いが崩れるため）。
* `GOCACHE` に書けない構成でも、`go test` がキャッシュ済みの結果だけで通ることがある（読み取りはできる）。一方 `go vet` は書けなかったキャッシュの項目を開こうとして失敗する。キャッシュに書けないときの失敗は一定しないので、書けるようにするのが確実。
* `codex features list` に権限プロファイルを切り替える機能の名前はない（調べて使えるかを判断する手がかりはない）。

### 1.2 Claude・Gemini・agy

* **Claude Code**: reifu は Claude Code のネイティブの sandbox を Unix 系（WSL2・macOS・Linux）でだけ有効にする（`compiler.ClaudeSandboxEnabled`）。Windows では sandbox がなく、この問題は起きない（仕様 041 M1 の Claude のランでも起きていない）。Unix 系の Claude の sandbox がホームのキャッシュへの書き込みを拒むかは確かめていない（未確認。手元に確かめる環境がないため）。本仕様の範囲外とし、§5 の M2 で起きるかを記録する手順だけを残す。
* **Gemini CLI**: sandbox は `sandbox.gemini_sandbox` で明示したときだけ、Unix 系でだけ有効。範囲外。
* **agy**: reifu は sandbox を指定しない。範囲外。

### 1.3 In-Scope

* `.reifu.jsonc` の `workflow.cache_dirs`（言語のキャッシュの名前の一覧）と検証（§2.1）。名前ごとの場所を調べるコマンドは reifu のコードの固定の表に持ち、設定ではその名前を選ぶだけにする（§2.1）。プリセットの設定として持ち、go-cli に `GOCACHE`・`GOMODCACHE`・`GOTMPDIR` を入れる（§2.6）。
* 組み込みの `codex` を使う実行の開始時に、キャッシュの場所を調べ、安全な場所かを確かめる（§2.2）。
* Codex の実装担当（`workspace-write`）に `sandbox_workspace_write.writable_roots` で、読み取り専用で起動する Codex（レビュー担当、または `sandbox.mode=read-only`）に権限プロファイルで、キャッシュへの書き込みを許す（§2.3）。権限プロファイルへの置き換えは、実機で確かめた Windows だけで行う（macOS・Linux では `-s read-only` のまま。§2.3・§2.7）。
* キャッシュを使えない構成で、reifu が理由を警告し、`run` の Codex のレビュー担当に「実行できなかった確認は未確認として扱う」と伝える（§2.4）。生成するレビューのプロンプトにも同じ決まりを足す。

### 1.4 Out-of-Scope（変えないこと）

* Claude・Gemini・agy の起動引数と sandbox（§1.2）。
* `runner.agents.codex` で差し替えたカスタムの Codex（指定した引数をそのまま使う。仕様 041 と同じ）。
* go-cli 以外の言語のキャッシュ（`rust-cli` の `CARGO_HOME`、`python-uv` の `uv cache dir`、`ts-*` の npm のキャッシュなど）の表への追加とプリセットへの追加。設定の形（名前の一覧）と表は広げられるようにしておき、実機で確かめてから別の仕様で表とプリセットに足す。
* 利用者が設定で任意のコマンドを書いてキャッシュの場所を調べること（§2.1 の「任意のコマンドにしない理由」）。そのための承認の仕組み（ADR-017 の gate の承認の記録の拡張）も作らない。
* 検証のときに `GOCACHE` などを空の一時ディレクトリやワークスペースの中のディレクトリに向けること（毎回フルビルドになりステップの時間切れになる。フェーズ 17・18 の注意。既存のキャッシュをそのまま使う）。
* reifu がキャッシュのディレクトリを作ること（ないときは警告して使わない。§2.2・§2.7）。
* `reifu sync` が書き出す `.codex/config.toml` への `writable_roots` の書き出し（キャッシュの場所は利用者ごとのホームのパスで、リポジトリに入れると機密スキャンの `home-path` に当たり、ほかの利用者の環境とも合わないため。ランの起動引数にだけ使う）。
* `feature`・`spec review` のレビュー担当のプロンプトへの注意の追加（文書のレビューで、テストの実行が主ではないため。キャッシュの引数自体は当てる）。
* Codex の版の確認（権限プロファイルを解さない古い Codex への対応。§2.7）。

## 2. 詳細仕様

### 2.1 設定（`.reifu.jsonc` の `workflow.cache_dirs`）

```jsonc
"workflow": {
  // Codex の sandbox で書き込みを許す、言語のキャッシュ（仕様 042）。名前は reifu の固定の表から選ぶ
  "cache_dirs": ["GOCACHE", "GOMODCACHE", "GOTMPDIR"]
}
```

* `model.WorkflowModel` に `CacheDirs []string`（`json:"cache_dirs,omitempty"`）を足す。
* **固定の表**（新しいファイル `internal/model/cache_dirs.go`。例: `model.CacheDirProbes map[string]CacheDirProbe`、`CacheDirProbe{Command []string; Env []string}`）。本仕様で入れるのは次の 3 つだけ。

  | 名前 | 調べるコマンド | 起動時に足す環境変数 |
  | --- | --- | --- |
  | `GOCACHE` | `go env GOCACHE` | `GOTOOLCHAIN=local` |
  | `GOMODCACHE` | `go env GOMODCACHE` | `GOTOOLCHAIN=local` |
  | `GOTMPDIR` | `go env GOTMPDIR` | `GOTOOLCHAIN=local` |

  検証（`model`）と調べる処理（`runner`）は同じ表を使う。ほかの言語は、実機で確かめてから別の仕様でこの表に足す（§1.4）。
* **任意のコマンドにしない理由**: キャッシュの場所を調べるコマンドは、reifu が sandbox の外で起動する。`workspace-write` の Codex の実装担当は `.reifu.jsonc` を書き換えられる（`builtinReviewProtectedPaths` はレビューモードの見直しを止めるだけで、書き込みは止めない）。任意のコマンドを書けると、次の `reifu run`・`--resume` で reifu が sandbox の外でそのコマンドを動かすことになり、sandbox の外に出る道になる。ADR-017 は同じ理由で `gate_steps` に人の承認を求めている。承認の仕組みを足す代わりに、コマンドをコードに固定し、設定では名前を選ぶだけにする。エージェントが `.reifu.jsonc` を書き換えても、選べるのは表の名前（Go のキャッシュ）だけで、外す方向（書き込みを許す場所が減る）にしか効かない。
* **置き場所を `workflow` にする理由**: 言語ごとの値（`verify_steps`・`gitignore`）と同じ所に置く。`preset apply` は `workflow` をプリセットの値で丸ごと置き換えるので、プリセットを切り替えるとキャッシュの一覧も切り替わる（`internal/app/preset_apply.go`。コードは変えない。手で足した一覧が消える場合の戻し方は §2.6）。`sandbox` に置かないのは、`sandbox` が `reifu sync` で各エージェントの設定ファイルに書き出され、`agents.overrides` の対象でもあるため（キャッシュの場所は書き出さない。§1.4）。
* **書かなければ何もしない**: `cache_dirs` がない・空なら、Codex の引数は今と同じ（既定値はない。言語に依存するため）。
* **検証**（`ReifuConfig.Validate`。既存の `workflow.verify_steps` の検証の隣）:
  * 各要素は固定の表にある名前（大文字小文字を区別して完全一致）。表にない名前はエラーで、使える名前を並べて示す（例: `unknown cache "CARGO_HOME" (known: GOCACHE, GOMODCACHE, GOTMPDIR)`。新しい reifu の名前を古い reifu が黙って無視しないため）。
  * 重複は不可。
  * エラーは `invalid("workflow.cache_dirs[1]", ...)` の形で位置が分かるように出す（表にない名前・重複のエラー）。
  * 要素の数の上限は表の名前の数で決まる（重複不可のため）。
  * **文字列でない要素**（オブジェクト `{ "name": ..., "command": [...] }`・数・配列・`null` など）: `CacheDirs []string` のまま持ち、独自の `UnmarshalJSON` は作らない。`.reifu.jsonc` の読み込み（`jsonc.Unmarshal`）の段階で Go の JSON の型エラーになり、`ReifuConfig.Validate` には届かない。エラーの文言（`workflow.cache_dirs[i]` の位置や使える名前が出るか）は問わず、決めるのは「読み込みのエラーで止まり、`run`・`--dry-run` を含めてキャッシュのコマンドも Codex も起動されない」ことだけ（設定の読み込みに失敗したときの既存の終了コード・表示のまま。任意のコマンドを書かせないための確認なので、止まることが分かれば足りる。位置つきの文言のために要素の型を独自にすると、表の名前の検証と二重になるため採らない）。

### 2.2 キャッシュの場所を調べる

* **調べる時と回数**: 仕様 041 §2.2 の Codex を調べる処理（`probeCodexScope`。`run` の `preflight`、`feature`・`spec review`・`lessons extract` の `lookPath` の後）と同じ時に、同じ条件（組み込みの `codex` を使う、dry-run でない）で、`workflow.cache_dirs` が空でなければ 1 回だけ調べる。結果は Codex の調べた引数と同じく実行の状態に持ち、最終レビューでは調べ直さない。`--resume` では再開した実行の開始時に調べ直す（ラン記録に保存しない）。dry-run（`run`・`feature`・`spec review`・`lessons extract`）ではコマンドを起動しない。
* **起動**: 各名前について、固定の表のコマンドをシェルを通さずに起動する。
  * 実行ファイルは `exec.LookPath(command[0])` で探す。`exec.ErrDot`（PATH の相対の項目で見つかった）や、解決した実行ファイルの場所がプロジェクトルートの中（§2.2 の 7 と同じ比べ方）なら起動せずに失敗にする（sandbox の中のエージェントが書けるワークスペースの `go` を、reifu が sandbox の外で動かさないため）。Windows の `.cmd`・`.bat` は `reifu hook verify` と同じく `sysenv.PrepareCommand` を通す。
  * 作業ディレクトリはホーム（`os.UserHomeDir()` を解決したもの）。環境はエージェントと同じ `agentEnvironment` に、表の環境変数（`GOTOOLCHAIN=local`）を足したもの（同じ名前があれば置き換える。Windows では名前の大文字小文字を区別しない `sysenv.EnvNameEqual`）。**理由**: プロジェクトルートで `go` を動かすと、`go.mod`・`go.work` の `toolchain` の行で Go が別のツールチェーンに切り替わる。ツールチェーンは `GOMODCACHE`（本仕様で sandbox が書けるようになる場所）に置かれるので、エージェントが置いたものを reifu が sandbox の外で動かすおそれがある。`GOTOOLCHAIN=local` で切り替えを止め、プロジェクトの `go.mod` を読まないホームで動かす（ホームは sandbox から書けない）。`go env` の値は環境変数と利用者の Go の設定（`go env -w`。`os.UserConfigDir()` の下の `go/env`）で決まり、作業ディレクトリによらない。
  * 標準入力は空。名前ごとに 10 秒で打ち切る（Codex を調べる処理と同じ差し替えられる上限）。標準出力は 64 KiB まで読み、超えたら失敗。標準エラーは理由の表示に使う先頭だけを残す。テストでは起動を差し替える（仕様 041 の `codexProbeRunner` と同じ形の関数。打ち切りは差し替えた関数が `context.DeadlineExceeded` を返す形で、実時間を待たない）。
* **値**: 標準出力の最初の行の前後の空白（`\r` を含む）を除いたもの。空なら、その名前は「指定なし」として黙って飛ばす（例: `GOTMPDIR` が未設定なら `go env GOTMPDIR` は空を返す）。
* **安全な場所かを確かめる**（新しい関数。例: `fsx.ValidateExternalWritableDir(path, root, home string, sensitive []sysenv.SensitiveDir) (string, error)`。OS の差異は `internal/fsx`・`internal/sysenv` に置き、`internal/runner` に入れない）:
  1. 絶対パスで、制御文字を含まない。
  2. `os.Stat` で存在するディレクトリ（ないときは「存在しない」で失敗。reifu はキャッシュのディレクトリを作らない。§2.7）。
  3. `filepath.EvalSymlinks` で解決し、以降は解決したパスで比べ、Codex にも解決したパスを渡す（リンクでホームなどを指させないため）。
  4. ボリュームのルート（`C:\`・`/`）ではない。
  5. ホーム（`os.UserHomeDir()` を解決したもの）と同じではなく、ホームを中に含まない（ホームの全体やその祖先に書き込みを許さないため）。
  6. **機密の場所と重ならない**（同じ・祖先・中のどれでもない）。機密の場所の一覧は `internal/sysenv` の関数（例: `sysenv.AgentSensitiveDirs(home string, getenv func(string) string) []sysenv.SensitiveDir`、`type SensitiveDir struct{ Path, Label string }`）が返す。`Label` は種類を表す reifu の固定の短い英語（例: `Codex home`・`agent home`・`SSH config`・`user config`・`login items`・`PowerShell profile`・`PATH entry`）で、パスを含めない。重なったときの理由は `overlaps a sensitive directory (<Label>)` にする。各項目は存在すれば `filepath.EvalSymlinks` で解決し、なければ `filepath.Clean` した絶対パスで比べる。
     * **Codex のホーム**: `CODEX_HOME` があればその絶対パス、なければ `<home>/.codex`（`internal/codextrust` の `DefaultStore` と同じ求め方）。ここに書けると、Codex が自分の `config.toml` を書き換えて sandbox の設定を外せる（読み取り専用のレビュー担当でも）。
     * **ほかのエージェントのホーム**: `<home>/.claude`・`<home>/.gemini`（ここの設定のフックやコマンドは、利用者が次にそのエージェントを使うときに sandbox の外で動く）。
     * **SSH の設定**: `<home>/.ssh`。
     * **利用者の設定のディレクトリ**: `os.UserConfigDir()`（Windows は `%AppData%`。ログオン時に動く「スタートアップ」フォルダーと Go の `go/env` を含む。macOS は `~/Library/Application Support`、Linux は `$XDG_CONFIG_HOME` または `~/.config`（`autostart` と Go の `go/env` を含む））と `<home>/.config`。
     * **macOS のログイン項目**: `<home>/Library/LaunchAgents`（macOS のときだけ。OS の判定は差し替えられる形）。
     * **PowerShell のプロファイル**（Windows のときだけ）: `<home>/Documents/PowerShell`（PowerShell 7）と `<home>/Documents/WindowsPowerShell`（Windows PowerShell 5.1）。利用者が PowerShell を開くと、ここのプロファイルが sandbox の外で動く。OneDrive などでドキュメントの場所が移されている場合の場所は標準ライブラリでは求めきれないので含めない（§2.7）。Unix 系の `pwsh` のプロファイル（`~/.config/powershell`）は `<home>/.config` に含まれる。
     * **PATH の項目**: `getenv("PATH")` を `filepath.SplitList` で分けた各項目のうち、絶対パスのもの（相対の項目と空の項目は無視する。相対の項目の実行ファイルは `exec.ErrDot` で使わない）。**理由**: reifu は次のランで sandbox の外から `exec.LookPath` で `go`（§2.2 の起動）・`codex`・gate のコマンドを探して動かす。キャッシュの場所が PATH の項目と同じかその祖先だと、エージェントはそこに `go.exe` などを置け、次のランの reifu が sandbox の外でそれを動かす。中（PATH の項目の下）は実行ファイルの置き場所にならないが、ほかの項目と同じく同じ・祖先・中のどれでも拒む（比べ方を 1 つにし、安全側に倒す）。本番の `getenv` は `os.Getenv`。`agentEnvironment` はプロセスの環境から 1 つの変数を除くだけなので、エージェント・gate・reifu 自身が使う PATH と同じになる。PATH の項目が存在しなければ `filepath.Clean` した絶対パスで比べる（あとから作られて PATH に効くため）。
     * Go の既定のキャッシュ（Windows の `%LocalAppData%\go-build`、macOS の `~/Library/Caches/go-build`、Linux の `~/.cache/go-build`、`~/go/pkg/mod`）はどれにも重ならない（`~/go/bin` が PATH にあっても `~/go/pkg/mod` はその祖先でも中でもない）。ホームそのものを PATH に入れている環境では、ホームの中のキャッシュがすべて「PATH の項目の中」として拒まれる（安全側。警告の理由で分かる）。
     * **この一覧で止める理由**: 一覧は網羅ではない。任意のコマンドを書けないので（§2.1）、値を決めるのは利用者自身の Go の設定（環境変数・`go env -w`）だけで、エージェントは選べない。それでも設定の誤りで返ったときに sandbox の外でコードが動く道（エージェントの設定・ログオン時の実行・シェルのプロファイル・SSH・reifu が次のランで探す実行ファイル）になる代表的な場所を拒む。ホームの中のほかの場所（例: `~/Documents` の PowerShell 以外の下）は、設定の誤りで返っても利用者の文書を書き換えられることはありうるが、拒まない（§2.5）。
  7. プロジェクトルート（解決したもの）と重ならない（ルートと同じ・ルートの祖先・ルートの中のどれでもない。読み取り専用のレビュー担当にプロジェクトへの書き込みを許さないため。ルートの中は `workspace-write` ではもともと書ける）。
  8. 比べるときは、Windows と macOS では大文字小文字を区別しない。
  9. **今の利用者が sandbox の外で、すでに書けるディレクトリである**。1〜8 をすべて通ったあとに、そのディレクトリに `os.CreateTemp(dir, ".reifu-write-check-*")` で一時ファイルを作り、閉じてすぐ消して確かめる（作れなければ「今の利用者が書けない」で失敗、消せなければ消すのを 1 回試したうえで失敗）。**理由**: Windows の elevated sandbox は、渡したディレクトリに `CodexSandboxUsers` の変更（M）の ACL を管理者権限で足し、終わっても残す（§1.1）。1〜8 は禁止する場所の一覧なので、`go env -w`・環境変数 `GOCACHE`・`GOENV` の誤りで `C:\Windows\Temp`・`C:\Program Files\Go`・ほかの利用者のディレクトリ・`/etc`・`/usr/local` などが返ると通ってしまい、利用者自身が書けない場所に sandbox だけが書ける権限が残る。sandbox に利用者自身が持たない権限を与えないために、この確認を足す。キャッシュのディレクトリなので、一時ファイルを作って消す副作用は小さい。1〜8 の後に行うので、ホーム・機密の場所・プロジェクトルートなどに一時ファイルを作ることはない。
* **重複**: 解決したパスが同じ（8 の比べ方で）ものは 1 つにまとめ、設定の順を保つ。
* **失敗したとき**（実行ファイルが見つからない・プロジェクトルートの中にある・起動できない・非ゼロ終了・打ち切り・出力が上限を超える・安全でない場所）: その名前を使わずに続け、`warning: codex sandbox cannot use cache <name>: <理由>` を 1 行出す（理由は 1 行・200 バイトに切り詰める。出す先は仕様 041 の Codex の警告と同じ。`lessons extract --json` では `warnings`）。ランは止めない。失敗した名前は「使えないキャッシュ」として実行の状態に持つ（§2.4）。
* ログ・警告に出すのは名前と理由だけ。解決したパスは出さない（ホームのパスを含み、ログが機密スキャンに当たるため）。理由の文にもパスを入れない（例: `directory does not exist`・`overlaps a sensitive directory (Codex home)`・`overlaps a sensitive directory (PATH entry)`・`overlaps the project root`。種類は `SensitiveDir.Label` から出す）。

### 2.3 Codex の起動引数

調べて使えるキャッシュのディレクトリ（以下「書けるキャッシュ」）が 1 つ以上あるとき、組み込みの `codex` の `AgentCommand` に、役割（`-s` の値）に応じて次を当てる。仕様 041 の `withCodexScope` を広げ、調べた結果（`--disable` などの引数と書けるキャッシュ）を受け取る形にする（例: `withCodexScope(agent, scope codexScopeResult)`）。カスタムのエージェント・`codex` 以外には何もしない。

* **`-s workspace-write`**: `-` の前（仕様 041 の `--disable`・`-c mcp_servers...` の後）に、次を足す。

  ```text
  -c sandbox_workspace_write.writable_roots=["<dir1>","<dir2>"]
  ```

  利用者の `~/.codex/config.toml` の `writable_roots` は、このランでは上書きされる（`-c` は値を置き換える。グローバルの設定でランが変わらない方がよい。「薄いグローバル」原則）。
* **`-s read-only`**（読み取り専用のレビュー担当、または `sandbox.mode=read-only`）で、**OS が Windows のとき**: `-s read-only` の 2 要素を `-c sandbox_mode="read-only"` に置き換え（同じ位置）、`-` の前に次を足す。

  ```text
  -c default_permissions="reifu_read_only"
  -c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","<dir1>"="write","<dir2>"="write"}
  ```

  * `-s` を残すと権限プロファイルが効かない（§1.1）。`-c sandbox_mode="read-only"` を残すのは、権限プロファイルを解さない Codex でも読み取り専用に倒れるようにするため。
  * **読み取り専用の担当に書き込みを許す範囲と理由**: 書けるのは、書けるキャッシュのディレクトリと `:tmpdir`（Codex が解決する一時ディレクトリ。Windows では `%TEMP%`）だけ。ワークスペース・ホーム・ほかの場所は今と同じく読み取りだけで、ネットワークも今と同じく使えない（§1.1）。`:tmpdir` を入れるのは、`go test` が作業ディレクトリと `t.TempDir()` を一時ディレクトリに作るため（`GOTMPDIR` だけでは `t.TempDir()` が残る）。これらはレビューの対象（プロジェクトの変更）ではなく、`workspace-write` の担当はもともと `%TEMP%` に書ける。キャッシュに書けると、悪意のある項目でのちのビルドを汚すことはありうる（§2.5）。これは本仕様で `workspace-write` の実装担当に許す範囲と同じだが、読み取り専用の担当にとっては今までなかった書き込みである（§2.5 に扱いを書く）。
  * プロファイルの名前 `reifu_read_only` は reifu の固定の値（利用者のプロファイルの名前と衝突しないように `reifu_` を付ける）。
* **`-s read-only` で、OS が Windows 以外（macOS・Linux・WSL2）のとき**: キャッシュの引数を足さず、`-s read-only` も置き換えない（今と同じ引数）。**理由**: 権限プロファイルの効き方を実機で確かめたのは Windows だけで（§1.1・§2.7）、プロファイルの解し方が OS ごとに違うと、読み取り専用のはずのレビュー担当がワークスペースに書けるおそれがある。しかも、ワークスペースの変化を見つけて失敗にする処理があるのは最終レビュー（`final_review.go` の `snapshotWorktree` の前後比較）だけで、フェーズのレビューにはない（§2.5）。M2 で確かめたら、別の仕様で広げる。
  * この OS では、書けるキャッシュの名前を読み取り専用の担当にとっては「使えないキャッシュ」として扱う（§2.4 の注意の対象にする）。警告は §2.4 のとおり、読み取り専用の Codex を実際に起動するときだけ出す。
  * OS の判定は `internal/sysenv` に関数を足して行い（例: `sysenv.IsWindows()`）、`internal/runner` は差し替えられる変数（例: `codexReadOnlyProfileOS = sysenv.IsWindows`）を通して調べた時に 1 回だけ呼ぶ。結果は調べた結果の構造体に持ち（例: `codexScopeResult.ReadOnlyProfile bool`）、`withCodexScope` はその値だけを見る（テストでは OS によらず両方の分岐を確かめられる）。
* **`-s danger-full-access`**: 何も足さない（もともと書ける）。
* **書けるキャッシュがない**（`cache_dirs` が空、すべて失敗、すべて「指定なし」）: 今と同じ引数（`-s read-only` も置き換えない）。
* **TOML の文字列**: `<dir>` は TOML の基本文字列にする（`"` で囲み、`\` を `\\`、`"` を `\"` にする。制御文字は §2.2 で拒否済み）。例: `C:\Users\me\AppData\Local\go-build` → `"C:\\Users\\me\\AppData\\Local\\go-build"`。
* **当てる所**: 仕様 041 で `withCodexScope` を当てるすべての所（`run` の実装担当・レビュー担当・**最終レビュー**で作り直すレビュー担当、`feature`、`spec review`、`lessons extract`）。最終レビューは `--fix` のランでも読み取り専用で作り直すので、`-s read-only` の形（Windows ではプロファイル、ほかの OS では今と同じ引数）が当たる。
* **dry-run の計画**（`RunPlan`・`FeaturePlan` の `agent.argv`、`--json`）: 調べないので、今と同じ引数のまま（`-s read-only` も置き換えない。仕様 041 の `--disable` と同じ扱い）。
* `reifu status` などのエージェントを起動しない表示では調べず、今と同じ引数を表示する。

並びの例（実装担当、`workspace-write`）:

```text
codex exec -s workspace-write -c sandbox_workspace_write.network_access=true -c approval_policy="never"
  --disable computer_use ... -c sandbox_workspace_write.writable_roots=["C:\\Users\\me\\AppData\\Local\\go-build","C:\\Users\\me\\go\\pkg\\mod"] -
```

並びの例（レビュー担当、読み取り専用、Windows。ほかの OS では今と同じ `-s read-only` の引数）:

```text
codex exec -c sandbox_mode="read-only" -c sandbox_workspace_write.network_access=true -c approval_policy="never"
  --disable computer_use ... -c default_permissions="reifu_read_only"
  -c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","C:\\Users\\me\\AppData\\Local\\go-build"="write","C:\\Users\\me\\go\\pkg\\mod"="write"} -
```

### 2.4 キャッシュを使えないときの扱い

* **警告（調べた時）**: §2.2 の失敗ごとに 1 行。ランは止めない。
* **警告（Windows 以外で読み取り専用の Codex を起動するとき）**: `ReadOnlyProfile=false` で書けるキャッシュが 1 つ以上あるとき、`-s read-only` の組み込みの `codex` を**実際に起動する直前**に、その実行（`run` のラン、`feature`・`spec review`・`lessons extract` の 1 回の実行）で最初の 1 回だけ、`warning: codex read-only sandbox does not use cache dirs on this OS (unverified): <names>` を出す（名前だけ。パスは出さない）。読み取り専用の Codex を起動しない実行（レビュー担当が Claude、レビューも最終レビューもない、`lessons extract` が `workspace-write` の実装担当だけを動かす、など）では出さない。起動するのは、読み取り専用のフェーズのレビュー（指摘のみ）、最終レビュー、`sandbox.mode=read-only` の担当、`feature`・`spec review` の読み取り専用のレビュー担当。
* **レビュー担当にとって使えないキャッシュ**: §2.2 で失敗した名前に加え、そのレビュー担当が `-s read-only` で起動し、OS が Windows 以外なら書けるキャッシュの名前も含める（§2.3）。`--fix` のフェーズのレビュー（`workspace-write`）では §2.2 の失敗だけ。最終レビューは常に読み取り専用で起動するので、OS が Windows 以外なら書けるキャッシュも含む。
* **`run` のレビュー担当への注意**: 「レビュー担当にとって使えないキャッシュ」が 1 つ以上あり、レビュー担当が組み込みの `codex` のとき、`run` のフェーズのレビュー（指摘のみ・`--fix`・差し戻し後の再レビューを含む）と最終レビューのプロンプトの末尾に、次の節を足す（`<names>` は使えないキャッシュの名前をカンマ区切り）。

  ```markdown
  ## reifu からの注意（Codex の sandbox）

  この実行では、Codex の sandbox からキャッシュ（<names>）に書き込めない可能性があります（理由は reifu の警告に出ています）。テストやビルドを実行できなかったときは、その確認を確認済みとせず「未確認」として扱い、実行できなかったコマンドと理由を報告に書いてください。
  ```

  * 「指定なし」（空の出力）だけのときは足さない（書く必要がないため）。`cache_dirs` が空のプリセットでも足さない（キャッシュが要るかを reifu は知らないため。一般の決まりは下のレビューのプロンプトで伝える）。
  * 実装担当には足さない（実装担当の検証の失敗は、今と同じくゲート・完了報告で扱う）。
* **生成するレビューのプロンプト**: `internal/template/embedded/prompts/review.md.tmpl` の「最終検証」の項に、「sandbox などで実行できなかった確認は確認済みとせず、未確認として実行できなかったコマンドと理由を書く」を足す（どのエージェント・プリセットにも効く）。本リポジトリの `prompts/review.md` にも同じ文を足す。既存のプロジェクトのプロンプトは `preset apply` まで変わらない（今のプロンプトの更新の扱いと同じ）。

### 2.5 互換性・セキュリティ

* `.reifu.jsonc` に省略できる `workflow.cache_dirs` が増えるだけで、既存の設定はそのまま読める。`.reifu.state.json`・ラン記録・`RunEvent` の形は変えない。
* **sandbox の外で動くコマンド**: reifu が sandbox の外で起動するのは、固定の表のコマンド（`go env <名前>`）だけ（§2.1）。エージェントが `.reifu.jsonc` を書き換えても、任意のコマンドは動かせない。`go` は PATH から探し、PATH の相対の項目・プロジェクトルートの中のものは使わない。ツールチェーンの切り替えは `GOTOOLCHAIN=local` で止め、プロジェクトの `go.mod` を読まないホームで動かす（§2.2）。PATH そのもの（利用者の環境）は信頼するが、それは sandbox が PATH の項目に書けないときに限って成り立つ。本仕様が作る書き込み先は PATH の絶対パスの項目と重ならないことを確かめる（§2.2 の 6）。
* 書き込みを許すのは、調べたキャッシュのディレクトリ（§2.2 の 1〜9 を満たすもの）と、Windows の読み取り専用の担当の `:tmpdir` だけ。ホームの全体・その祖先・機密の場所（Codex のホーム・ほかのエージェントのホーム・`~/.ssh`・利用者の設定のディレクトリ・macOS のログイン項目・Windows の PowerShell のプロファイル・PATH の項目）に重なる場所・ボリュームのルート・プロジェクトルートに重なる場所・今の利用者が sandbox の外で書けない場所は許さない。
* **読み取り専用の担当の安全網**: 権限プロファイルへの置き換えは Windows だけにする（§2.3）。Windows では M1 でワークスペースに書けないことを確かめる。そのうえで、最終レビューは `final_review.go` の前後の `snapshotWorktree` の比較で、ワークスペースが変わったら `Git worktree changed during final review` で失敗にする（既存の処理。コードは変えない）。フェーズのレビュー（指摘のみ）には、ワークスペースの変化を見つけて失敗にする処理はない（`runner.go` の `snapshotWorktree` は失敗したフェーズの記録と再開の照合のためのもの）。そのため、確かめていない OS にはプロファイルを当てない。プロファイルが効かずに書き込みが起きたと疑われるときは、`workflow.cache_dirs` を消すと今の `-s read-only` の引数に戻る（HOWTO に書く）。
* **共有されるキャッシュを汚す危険（`GOCACHE`・`GOMODCACHE`）**: どちらも利用者のほかのプロジェクトと共有され、sandbox の外で動く gate（`go test` など）・`reifu hook verify` の外での実行・利用者のほかのビルドも使う。sandbox の中のエージェントがここに書けると、次のことがありうる。これは実装担当にとっても、読み取り専用のレビュー担当（Windows）にとっても今回新しく増える範囲である。
  * `GOCACHE`: Go はキャッシュの項目を中身で確かめずに使う。悪意のあるコンパイル済みの出力やテストの結果を置かれると、sandbox の外のビルドがそれをリンクしたり、テストが通ったことにしたりするおそれがある。
  * `GOMODCACHE`: 展開済みのモジュールや、ツールチェーン（`golang.org/toolchain@...`。`toolchain` の行で切り替えるときに Go が動かす）を書き換えて置かれるおそれがある。Go はモジュールを取ってくるときに `go.sum`・チェックサムのデータベースで確かめ、ディレクトリを読み取り専用で展開するが、展開済みのものを使うたびには確かめない。
  * **それでも許す理由**: 要件が「Codex が自分の作業を実行して確かめられる」ことで、`go vet`・`go test` はキャッシュに書けないと失敗が一定しない（§1.1）。空の一時ディレクトリに向ける案は時間切れになる（§1.4）。
  * **確かめ方・戻し方**: 汚れが疑われるときは、`go clean -cache`（`GOCACHE` を消す。次のビルドは時間がかかる）、`go mod verify`（`go.sum` にあるモジュールを確かめる）、`go clean -modcache`（ツールチェーンを含むモジュールのキャッシュを消す）を使う。疑わしいランのあとは gate を動かす前にこれらを行う。ADR-034 と HOWTO に書く。
  * reifu 自身の `go env` は `GOTOOLCHAIN=local` で動かすので、`GOMODCACHE` に置かれたツールチェーンを動かさない（§2.2）。
* **ホームの中のほかの場所**: §2.2 の 6 の一覧にない場所（例: `~/Documents` の下）が設定の誤りで返ったときは書き込みを許してしまう。値を決めるのは利用者自身の Go の設定だけで（§2.1）、ログオン時の実行・エージェントの設定・シェルのプロファイル・PATH の項目のような sandbox の外でコードが動く代表的な場所は拒むので、これ以上は絞らない（ADR-034 に書く）。シェルの設定ファイル（`~/.bashrc`・`~/.profile` など）はホームの直下のファイルで、書き込み先はホームそのものにならない（§2.2 の 5）ので書けない。
* キャッシュのパスはランの起動引数にだけ使い、ファイルに書かず、ログ・警告に出さない。

### 2.6 プリセット

* `internal/template/embedded/presets/go-cli.jsonc` の `workflow` に、`"cache_dirs": ["GOCACHE", "GOMODCACHE", "GOTMPDIR"]` を足す。
* 本リポジトリの `.reifu.jsonc` の `workflow` にも同じものを足す（本リポジトリの Codex のランで使うため）。
* ほかのプリセットには足さない（§1.4。表に Go 以外の名前がないため）。
* **`preset apply` で一覧が消える・変わる場合**: `preset apply` は `workflow` を丸ごと置き換える（§2.1）。go-cli 以外のプリセット（例: Go の補助ツールを持つ `ts-*` のプロジェクト）で手で `cache_dirs` を足していた場合、`preset apply` で消え、Codex の中の `go vet` などが再び `Access is denied` で失敗する（警告は出ない。キャッシュの設定がないため）。戻し方（HOWTO に書く）:
  1. 切り替える前に `reifu preset apply <name> --dry-run` で `workflow` が変わることを確かめる。
  2. 適用したら、`.reifu.jsonc` の `workflow` に `cache_dirs` を手で足し直してコミットする（`reifu run --dry-run` が設定を検証するので、名前の誤りが分かる）。
  3. ランの途中なら、足し直したあとに `--resume` する（再開時に調べ直す。§2.2）。
  * 既存の go-cli のプロジェクトでは、`reifu preset apply go-cli` で `cache_dirs` が入る（手で足してもよい）。

### 2.7 既知の制限

* 確かめたのは Windows 11 の Codex CLI 0.172.0（elevated sandbox）だけ。macOS・Linux の Codex でも `workspace-write` の `writable_roots` は当てる（Codex の共通の設定で、ワークスペースの外に書ける場所を足すだけ。読み取り専用の担当の境界は変えない）。権限プロファイルの効き方は確かめていないので、Windows 以外では読み取り専用の担当に当てない（§2.3）。そのため Windows 以外の Codex のレビュー担当は、今と同じくテストを実行できないことがあり、§2.4 の注意で未確認として扱わせる。§5 の M2 で確かめたら、別の仕様で広げる。
* §2.2 の 9（今の利用者が書けるか）は、reifu を管理者の端末（Windows の昇格した PowerShell）や root で動かすと、システムのディレクトリにも書けてしまうので効かない。1〜8 の確認だけが残る。reifu を管理者・root で動かさないことを HOWTO に書く。
* **キャッシュのディレクトリがまだないとき**: 新しい端末や依存のないプロジェクトでは、`GOMODCACHE`（ときには `GOCACHE`）がまだないことがある。reifu はディレクトリを作らないので、`warning: codex sandbox cannot use cache GOMODCACHE: directory does not exist` が出て、レビュー担当への注意も入る（依存のないプロジェクトでは実際には困らないこともある）。警告を消すには、sandbox の外で一度 `go mod download`（依存があるとき）を実行するか、`go env GOMODCACHE` の場所にディレクトリを作る（HOWTO に書く）。
* 権限プロファイル（`default_permissions`・`permissions.<name>`）を知らない古い Codex で、`-c` の知らないキーが起動エラーになるかは確かめていない。起動しなくなったときは、`workflow.cache_dirs` を消すと今の引数に戻る（HOWTO に書く）。
* パスに空白を含む場合の Windows のコマンドラインの受け渡しは、単体テストで引数の値を確かめるだけで、実機では確かめていない。
* §2.2 の 6 の機密の場所の一覧は網羅ではない（§2.5）。
* Windows の PowerShell のプロファイルは `<home>/Documents` の下だけを拒む。OneDrive の「ドキュメント」のバックアップなどでドキュメントの場所が移されていると（例: `<home>/OneDrive/Documents`）、移った先は求めず拒まない（場所はシェルのフォルダーの設定にあり、標準ライブラリでは求めきれないため）。HOWTO に、`go env` のキャッシュの場所をドキュメントの下に置かないことを書く。
* PATH の項目は reifu を起動したときのプロセスの PATH で確かめる。ランのあとで利用者が PATH を足した場合、その場所は次のランの開始時に確かめ直される（調べるのは実行の開始時だけで、前のランで渡した場所の ACL は §1.1 のとおり残るが、渡さなければ書けない）。

## 3. テスト設計

### 3.1 受け入れ基準との対応

| ID | 確かめること | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `workflow.cache_dirs` の検証: 省略・空は可、表の 3 つの名前は可。表にない名前（`CARGO_HOME`・大文字小文字だけ違う `gocache`・空文字列・コマンドの形のもの）・重複は `Validate` のエラーで位置（`workflow.cache_dirs[i]`）と使える名前が出る。要素がオブジェクト（旧い形 `{ "name": ..., "command": [...] }`）・数は `jsonc.Unmarshal` で `ReifuConfig` に読む段階でエラーになる（文言は比べない。エラーであることだけを確かめる）。JSON の読み書きで省略が保たれる。固定の表の各項目のコマンドが `go env <名前>` で、環境に `GOTOOLCHAIN=local` がある | `internal/model/model_test.go` | `TestWorkflowCacheDirsValidate` | 単体（表駆動） |
| T2 | 安全な場所の確認: 絶対パスでない・ない（理由が「存在しない」）・ファイル・ボリュームのルート・ホームと同じ・ホームの祖先・プロジェクトルートと同じ・ルートの祖先・ルートの中はエラー、ホームの中の別のディレクトリは可で、確認のあとに一時ファイル（`.reifu-write-check-*`）が残らない。**機密の場所**: 渡した一覧の項目と同じ・その中（例: `<codex home>/cache`）・その祖先はエラーで、理由が `overlaps a sensitive directory (<Label>)`（渡した `Label` が出て、パスが出ない）。`sysenv.AgentSensitiveDirs` は差し替えた `getenv` で `CODEX_HOME` があればそれを、なければ `<home>/.codex` を返し、`.ssh`・`.claude`・`.gemini`・`.config`・`os.UserConfigDir()` 相当を含む。macOS の扱いのときだけ `Library/LaunchAgents` を、Windows の扱いのときだけ `Documents/PowerShell`・`Documents/WindowsPowerShell` を含む。差し替えた `getenv("PATH")`（`filepath.SplitList` の区切りで、絶対パス 2 つ・相対の項目・空の項目を含む）の絶対パスの項目だけが `PATH entry` として入り、相対・空の項目は入らない。**PATH の項目**: 一時ディレクトリ `<tmp>/bin` を PATH の項目にした一覧で、`<tmp>`（祖先）・`<tmp>/bin`（同じ）・`<tmp>/bin/sub`（中）を `ValidateExternalWritableDir` に渡すとエラー、`<tmp>/cache`（兄弟）は可。各 `Label` にパスの区切り文字が入らない。リンクは解決したパスで判定（ホームや Codex のホームを指すリンクはエラー、リンクを作れない環境ではそのケースを飛ばす理由をコメントに書く）、Windows で大文字小文字だけ違うホームもエラー。**今の利用者が書けないディレクトリはエラー**（Unix では `0o555` にした一時ディレクトリ。root で動くときは書けてしまうので飛ばし、理由をコメントに書く。Windows ではディレクトリの読み取り専用の属性はファイルの作成を止めず、ACL を変えるには標準ライブラリの外の手段が要るので飛ばし、理由をコメントに書く）。ホーム・機密の場所・ルートに重なる場所では一時ファイルを作らない（1〜8 で先に失敗する） | `internal/fsx/fsx_test.go`・`internal/sysenv/sysenv_test.go` | `TestValidateExternalWritableDir`・`TestAgentSensitiveDirs` | 単体（一時ディレクトリをホーム・ルート・機密の場所に見立てる） |
| T3 | キャッシュの場所を調べる: 起動の関数が受け取る実行ファイル・引数が固定の表どおり、作業ディレクトリがホーム、環境が `agentEnvironment` に `GOTOOLCHAIN=local` を足したもの（元の環境の `GOTOOLCHAIN=auto` は置き換わる）。最初の行を使う（`\r\n` の除去）、空なら黙って飛ばす、解決したパスが同じものはまとめる。失敗（実行ファイルが見つからない・`exec.ErrDot`・実行ファイルがプロジェクトルートの中・起動エラー・非ゼロ終了・`context.DeadlineExceeded`・64 KiB を超える出力・安全でない場所・存在しないディレクトリ・**差し替えた `getenv` の PATH の項目の祖先**（理由が `overlaps a sensitive directory (PATH entry)`））では、その名前だけ使わずに警告し、ほかの名前は使う。実行ファイルがルートの中のときは起動の関数が呼ばれない。警告にパスが出ない。`cache_dirs` が空なら起動しない。OS の判定（差し替えた `codexReadOnlyProfileOS`）が調べた結果の `ReadOnlyProfile` に入り、調べた時には `does not use cache dirs on this OS` の警告を出さない | `internal/runner/codex_scope_test.go` | `TestCodexCacheDirsProbe` | 単体（差し替えた起動の関数・実行ファイルを探す関数・OS の判定・一時ディレクトリ） |
| T4 | 引数を当てる: `workspace-write` は `-c sandbox_workspace_write.writable_roots=[...]` を `--disable`・`-c mcp_servers...` の後、`-` の前に足す（`ReadOnlyProfile` の値によらない）。`read-only`（レビュー担当・`sandbox.mode=read-only`）は `ReadOnlyProfile=true`（Windows）なら `-s read-only` を `-c sandbox_mode="read-only"` に置き換えて `default_permissions` と `permissions.reifu_read_only.filesystem`（`:root` は read、`:tmpdir` とキャッシュは write）を足し、**対照**として `ReadOnlyProfile=false`（Windows 以外）なら引数は今と同じ（`-s read-only` が残り、`default_permissions`・`permissions.`・`writable_roots` がない）。`danger-full-access` は何もしない。書けるキャッシュがないと引数は今と同じ（`-s read-only` も残る）。TOML の文字列のエスケープ（`\` と `"`）。カスタムのエージェント・`codex` 以外は変わらない | `internal/runner/codex_scope_test.go` | `TestWithCodexScopeCacheDirs` | 単体（表駆動） |
| T5 | 実行の開始時に 1 回だけ調べ、`run` の実装担当に `writable_roots`、レビュー担当（指摘のみ）と**最終レビュー**（`--fix` のランを含む）に権限プロファイルが渡る（OS の判定を Windows の扱いに差し替える）。`feature`・`spec review`・`lessons extract` でも当たる（表駆動で 1 本にまとめてよい）。`run --dry-run`・`feature --dry-run`・`spec review --dry-run`・`lessons extract --dry-run` ではキャッシュのコマンドが呼ばれず（偽の `go` の呼ばれた回数が 0）、計画の `agent.argv` に `writable_roots`・`default_permissions` が入らず `-s` が残る。Codex を使わない再開では調べない | `internal/runner/runner_test.go`・`internal/runner/lessons_test.go` | `TestRunCodexCacheDirsApplied`・`TestDryRunDoesNotProbeCacheDirs` | 結合（偽の `codex` と、受け取った引数と呼ばれた回数を記録して一時ディレクトリのパスを返す偽の `go` のスクリプトを PATH の先頭（プロジェクトの外の一時ディレクトリ）に置く。偽の `go` が返すキャッシュのディレクトリは、PATH に足したディレクトリとは別の `t.TempDir()`（兄弟）にし、PATH の項目の祖先・同じ・中にしない） |
| T6 | 使えないキャッシュがあり、レビュー担当が組み込みの `codex` なら、フェーズのレビューと最終レビューのプロンプトに注意の節が入り、警告が出る。OS の判定を Windows 以外の扱いに差し替えると、すべて使えるときでも読み取り専用のフェーズのレビューと最終レビューには書けるキャッシュの名前で注意の節が入り、`--fix` のフェーズのレビューには入らない。同じ扱いで `does not use cache dirs on this OS` の警告が、読み取り専用の Codex を起動するランで 1 回だけ出る（レビューが複数回でも 1 回）。**対照**: すべて使える（Windows の扱い）・「指定なし」だけ・`cache_dirs` が空・レビュー担当が Claude・カスタムの Codex では節が入らない。レビュー担当が Claude のラン、`lessons extract`（`workspace-write` の実装担当だけ）では Windows 以外の扱いでも `does not use cache dirs on this OS` の警告が出ない。実装担当のプロンプトには入らない | `internal/runner/runner_test.go`・`internal/runner/lessons_test.go` | `TestCodexReviewerCacheNotice`・`TestCodexReadOnlyCacheWarningOnlyWhenLaunched` | 結合（偽の `codex` が受け取った標準入力を記録） |
| T7 | go-cli のプリセットに `["GOCACHE","GOMODCACHE","GOTMPDIR"]` の `cache_dirs` があり検証を通る、ほかの内蔵プリセットにはない。生成するレビューのプロンプトに未確認の決まりがある | `internal/template/engine_test.go` | `TestPresetCacheDirs`・既存のレビューのプロンプトのテストに 1 項目を足す | 単体 |

### 3.2 ケース

* **正常系**: 書けるキャッシュが 1〜3 個、役割ごとの引数、すべての入口と最終レビュー。
* **異常系**: キャッシュのコマンドの実行ファイルが見つからない・起動失敗・非ゼロ終了・打ち切り・出力の上限超え、ないディレクトリ、検証のエラー（表にない名前・重複）、読み込みのエラー（旧い形のオブジェクトの要素）。
* **境界値**: 表の 3 つすべて、出力がちょうど 64 KiB と超え、空の出力、`\r\n` の行末、同じディレクトリを指す 2 つの名前、機密の場所の直下と祖先、PATH の項目の同じ・祖先・中・兄弟、PATH の相対・空の項目。
* **セキュリティ回帰**: 設定で任意のコマンドを書けない（表にない名前は検証のエラー、オブジェクトの形は読み込みのエラー）、PATH の相対の項目やプロジェクトルートの中の `go` を起動しない、`GOTOOLCHAIN=local` で起動しホームを作業ディレクトリにする、ホーム・その祖先・機密の場所（Codex のホーム・PowerShell のプロファイル・PATH の項目など）に重なる場所・ボリュームのルート・プロジェクトルートに重なる場所・今の利用者が書けない場所を拒む、リンクを解決して判定する、TOML の値に `"`・`\` を含めても構造が変わらない、警告・ログにパスを出さない、読み取り専用の担当でワークスペースに書けない形（`:root` が read）であること、Windows 以外では読み取り専用の担当の `-s read-only` を置き換えないこと。

### 3.3 差し替えるもの

* **外部プロセス**: Codex は既存の偽の `codex` スクリプト。キャッシュのコマンドは、単体テストでは起動の関数と実行ファイルを探す関数を差し替え、結合テストでは呼ばれた回数を記録して一時ディレクトリのパスを返す偽の `go` のスクリプト（プロジェクトの外の一時ディレクトリに置き、PATH の先頭に足す）。
* **時計・待ち時間**: 10 秒の打ち切りは、差し替えた起動の関数が `context.DeadlineExceeded` を返す形で確かめ、実時間を待たない。
* **OS の判定**: 読み取り専用の担当にプロファイルを当てるかは、差し替えられる変数 `codexReadOnlyProfileOS` で決める。T3〜T6 は Windows の扱いと Windows 以外の扱いの両方を、実行している OS によらず確かめる。`sysenv.AgentSensitiveDirs` の OS ごとの項目（macOS の `Library/LaunchAgents`）も差し替えた OS の判定で確かめる。
* **ファイルシステム・環境変数**: ホーム・プロジェクトルート・機密の場所は一時ディレクトリで差し替える（`fsx.ValidateExternalWritableDir` はホームと機密の場所を引数で受け取る。`runner` 側でホームと機密の場所を求める所は差し替えられるようにする）。`CODEX_HOME` は `getenv` の差し替えで渡し、テストのプロセスの環境変数を変えない。

### 3.4 手動確認

* **M1**（Windows・実際の Codex）: 実際の Codex の sandbox で `reifu hook verify` が最後まで通ること、読み取り専用のレビュー担当が対象パッケージのテストを実行でき、ワークスペースには書けないことは、偽のスクリプトでは確かめられない。§5 の手順で確かめる。
* **M2**（記録だけ）: macOS・Linux の Codex での効き方と、Unix 系の Claude Code の sandbox でキャッシュに書けるかは、手元に環境がないため自動テストにしない。確かめられる環境があれば §5 の手順で記録し、なければ「未確認」と書く。
* **文書の照合**: `docs/design/02`・`03`・ADR-034・`HOWTO.md` が本仕様と一致することは、Phase 55 の文書の照合で読み比べて確かめる。

## 4. 受け入れ基準

- [ ] `.reifu.jsonc` の `workflow.cache_dirs` で固定の表のキャッシュの名前を選べ、書かなければ今と同じ引数になり、表にない名前・重複は検証で、任意のコマンドの形（文字列でない要素）は設定の読み込みで止まる（T1）。
- [ ] キャッシュの場所を調べるコマンドは固定の表のものだけで、PATH の相対の項目・プロジェクトルートの中の実行ファイルは起動せず、`GOTOOLCHAIN=local` でホームを作業ディレクトリにして起動する（T1・T3）。
- [ ] キャッシュの場所は、ホームの全体・その祖先・機密の場所（Codex のホーム・ほかのエージェントのホーム・`~/.ssh`・利用者の設定のディレクトリ・macOS のログイン項目・Windows の PowerShell のプロファイル・PATH の絶対パスの項目）に重なる場所・ボリュームのルート・プロジェクトルートに重なる場所・ないディレクトリ・今の利用者が sandbox の外で書けないディレクトリなら使わず、リンクは解決したパスで判定する（T2・T3）。
- [ ] 組み込みの `codex` を使う実行の開始時に 1 回だけ調べ、dry-run と Codex を使わない再開では調べない。調べるのに失敗してもランは止まらず、名前と理由の警告が出る（パスは出ない）（T3・T5）。
- [ ] Codex の実装担当（`workspace-write`）に `writable_roots` で書けるキャッシュが渡り、読み取り専用で起動する Codex（フェーズのレビュー・最終レビュー・`sandbox.mode=read-only`）には、Windows では、ワークスペースを読み取り専用に保ったまま、キャッシュと一時ディレクトリにだけ書ける権限プロファイルが渡る。Windows 以外では読み取り専用の担当の引数は今と同じ（`-s read-only`）で、読み取り専用の Codex を起動する実行でだけ警告が 1 回出る（T3・T4・T5・T6）。
- [ ] 使えないキャッシュ（Windows 以外の読み取り専用の担当では書けるキャッシュも含む）があるとき、`run` の Codex のレビュー担当に「実行できなかった確認は未確認として扱う」注意が渡り、生成するレビューのプロンプトにも同じ決まりがある（T6・T7）。
- [ ] go-cli のプリセットと本リポジトリの設定に `GOCACHE`・`GOMODCACHE`・`GOTMPDIR` の `cache_dirs` がある（T7）。
- [ ] Claude・Gemini・agy・カスタムの Codex の起動引数は変わらない（T4・T5）。
- [ ] `docs/design/02`・`03`・ADR-034・`HOWTO.md` が本仕様と一致し、共有されるキャッシュを汚す危険と戻し方、`preset apply` で一覧が消えたときの戻し方、キャッシュのディレクトリがないときの扱いが書かれている（Phase 55 の文書の照合）。
- [ ] Windows の実際の Codex で、実装担当の `reifu hook verify` が通り、読み取り専用のレビュー担当が対象パッケージのテストを実行でき、ワークスペースには書けないことを手動で確かめた（M1）。

## 5. 手動確認の手順

### M1（Windows・実際の Codex）

道具は `<reifu の親ディレクトリ>/.ai-workspace/agent-manual-check/`（PATH の先頭に置く `codex.exe` ラッパー。`exec` の引数をプロジェクト外に記録する）を使う。確認の合計は数分に収め、長いランは待たない（フェーズは数行の変更で終わるものにする）。

**前提**: `go env GOCACHE` と `go env GOMODCACHE` の場所がどちらも存在すること（ないときは sandbox の外でディレクトリを作るか `go mod download` を実行しておく。§2.7）。reifu は管理者でない PowerShell で動かす。

1. reifu を本ブランチからビルドする。一時プロジェクト（`go-cli`、`go.mod` と 1 つのパッケージとテスト、Git の最初のコミット済み）を作る。既存の一時プロジェクトを使うなら `reifu preset apply go-cli` で `cache_dirs` を入れてコミットする。
2. `reifu run --dry-run --json --agent codex --reviewer codex` で、Codex の引数に `writable_roots`・`default_permissions` がなく、`-s` が残ることを確かめる。
3. 1 フェーズだけのプロンプト（関数を 1 つ足してテストを書き、`reifu hook verify` を実行して結果を報告する。Claude 専用のツールを指示しない）で、`codex.exe` ラッパーを PATH の先頭に置いて `reifu run --agent codex --reviewer codex --phase <フェーズ名> --force` を実行する。
   * 実装担当の引数に `-c sandbox_workspace_write.writable_roots=[...]`（`go env GOCACHE`・`GOMODCACHE` のパス）があり、Codex の中の `reifu hook verify` が `Access is denied` なしで通り、`REIFU_IMPLEMENT: complete` になることを確かめる。
   * レビュー担当の引数で `-s read-only` が `-c sandbox_mode="read-only"` に置き換わり、`default_permissions="reifu_read_only"` と `permissions.reifu_read_only.filesystem` があることを確かめる。レビューのログで、対象パッケージの `go test` が実行され結果が出ていることを確かめる。
   * `warning: codex sandbox cannot use cache` が出ないことを確かめる（出たら理由を記録する。前提のディレクトリがないときは前提を満たしてやり直す）。
4. 読み取り専用のレビュー担当がワークスペースに書けないことを、ラッパーで記録したレビュー担当の引数をそのまま使った `codex sandbox -c sandbox_mode="read-only" -c default_permissions="reifu_read_only" -c permissions.reifu_read_only.filesystem=... -- powershell -NoProfile -Command "Set-Content -Path probe.txt -Value x"` で確かめる（拒否され、ファイルができない。モデルを呼ばない）。同じ引数で `go test ./...` が通ることも確かめる。あわせて、同じ引数で Codex のホーム（`$env:CODEX_HOME` または `~\.codex`）に書けないことを `Set-Content -Path <Codex のホーム>\probe.txt -Value x` で確かめる（拒否される）。
5. 使えないキャッシュの扱いを確かめる: 同じ PowerShell で `$env:GOMODCACHE = $HOME` を設定してから（ホームを返させる。依存のないプロジェクトなので Go はここに書かない）、`reifu run --agent codex --reviewer codex --phase <フェーズ名> --force` を実行する。`warning: codex sandbox cannot use cache GOMODCACHE: ...` が出て、警告にパスが出ないこと、レビュー担当の標準入力（ラッパーで記録）に「reifu からの注意（Codex の sandbox）」の節があることを確かめる。実装が終わったら（レビューの開始を確かめたら）止めてよい。終わったら `Remove-Item Env:GOMODCACHE` で戻す。
6. 任意のコマンドを書けないことを確かめる: 一時プロジェクトの `.reifu.jsonc` の `cache_dirs` を `[{ "name": "BAD", "command": ["powershell", "-NoProfile", "-Command", "$HOME"] }]` に変えて `reifu run --dry-run --agent codex` を実行し、設定の読み込みのエラー（JSON の型のエラー。文言は問わない。§2.1）で非ゼロ終了して止まり、計画が出ないことを確かめる（コマンドは起動されない）。確かめたら元に戻す。
7. 結果（Codex の版、各手順の結果、引数）を本仕様の「M1 の結果」に記録する。

### M2（記録だけ）

* macOS または Linux で Codex を使える環境があれば、M1 の手順 3 を行い、実装担当に `writable_roots` が渡って `reifu hook verify` が通ること、レビュー担当の引数が `-s read-only` のままで `does not use cache dirs on this OS` の警告と注意の節が出ることを記録する。あわせて、M1 の手順 4 の `codex sandbox` の確認（権限プロファイルでワークスペースに書けず、`go test` が通るか）を手で行い記録する（別の仕様でプロファイルを Windows 以外に広げる判断の材料）。なければ「未確認（環境なし）」と書く。
* Unix 系（WSL2 など）で Claude Code を使える環境があれば、go-cli の一時プロジェクトで `reifu run --agent claude` を 1 フェーズ実行し、`go vet` がキャッシュへの書き込みで失敗するかを記録する（失敗するなら別の仕様で扱う）。なければ「未確認（環境なし）」と書く。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `54_codex_cache_dirs_core.md` | `workflow.cache_dirs` の設定と固定の表と検証、`sysenv.AgentSensitiveDirs`、`fsx.ValidateExternalWritableDir`（機密の場所と今の利用者が書けるかの確認を含む）、キャッシュの場所を調べる処理（実行ファイルの確認・`GOTOOLCHAIN=local`・ホームでの起動）と OS の判定、役割ごとの Codex の引数（`withCodexScope` の拡張。読み取り専用の担当の置き換えは Windows だけ）、すべての入口と最終レビューへの当て方、dry-run では調べないこと | full（固定） | T1〜T5 |
| `55_codex_cache_dirs_presets_and_docs.md` | go-cli のプリセットと本リポジトリの設定、使えないキャッシュがあるときのレビュー担当への注意、Windows 以外で読み取り専用の Codex を起動するときの警告、生成するレビューのプロンプトと `prompts/review.md` の決まり、`HOWTO.md`・ADR-034・設計書の照合、手動確認の手順を残す | light | T6・T7・文書の照合・M1/M2（手順を残す） |

* **分ける理由**: Phase 54 は sandbox の境界・外部プロセス・パスの検査を変えるので全面のレビューに固定し、ステップの制限時間（未設定で 30 分。Windows の `go test -count=1 ./internal/runner/` は数分かかる。仕様 040）に収まる大きさにする。Phase 54 の時点では、どのプリセットにも `cache_dirs` がないので、既存のランの引数は変わらない（`cache_dirs` を書いたプロジェクトだけで効く）。Phase 55 で go-cli に入れて公開し、同じフェーズでプリセットのテストと案内を整える。Windows 以外の読み取り専用の警告は、出すかを「読み取り専用の Codex を起動する時」で決めるので、同じく起動する時に決まるレビュー担当への注意と一緒に Phase 55 に置く（Phase 54 は `ReadOnlyProfile` を持つだけ）。
* **任意のコマンドを固定の表にした影響**: 承認の仕組み（ADR-017 の拡張）を作らないので、Phase 54 の大きさは前の版とほぼ同じ（検証は表との照合で前より小さく、機密の場所の一覧と実行ファイルの確認が増える）。
* **Phase 54 の大きさの見込み**: 学び（設定・起動引数の変更に外部プロセスを調べる処理や複数の入口までまとめたフェーズ）の形に当たるが、入口ごとに調べる仕組み（仕様 041 の `probeCodexFor`）と、偽のエージェントのスクリプトの補助関数はすでにあり、本フェーズはそれに相乗りする。実装と単体テスト（T1〜T4）で 15〜18 分ほど、T5 と `go test -count=1 ./internal/runner/`（Windows で数分）で 10 分ほどと見込み、30 分にほぼ収まる見込みとする。収めるために、T5 は表駆動で 1 本（dry-run 側を含めて 2 本まで）にまとめ、入口ごとの偽のスクリプトの準備には既存の補助関数を使うことを完了条件に入れる。**前提: Phase 54 を実行する前に、制限時間を 45 分にする**（人が `workflow.step_timeout` を `45m` にするか、`reifu run --timeout 45m` で始める）。見込みが 30 分の端にあるため。この前提を置き、フェーズは分け直さない（T1・T2 だけを先に分けると 1/3 未満の小さなフェーズになる）。Phase 54 の完了条件にも書く。
