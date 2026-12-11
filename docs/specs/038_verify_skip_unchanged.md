# 038: `reifu hook verify` を、変更がなければ飛ばす

## 1. 背景・目的

Claude Code の `Stop` フックと Gemini CLI の `AfterAgent` フック（`.reifu.jsonc` の `hooks.verify_command` から `reifu sync` で書き出す）は、応答が終わるたびに `reifu hook verify` を走らせる。ファイルを何も変えていない会話だけの応答でも、機密スキャン・フォーマット・vet・全テストを一通り回していて遅い。今の `hook verify` が飛ばすのは、`stop_hook_active` が真のとき・`BLOCKED_REPORT.md` があるとき・`workflow.require_files` がまだないときだけ（`internal/app/hook_cmd.go`）。

本仕様では、検証に合格したときの作業ツリーの状態の指紋（ハッシュ）を `.reifu/` に保存し、次に呼ばれたときに指紋が同じなら検証を飛ばす。迷う箇所は「検証する」側に倒す（指紋を取れない・保存した状態が読めない・設定や reifu が変わった・`reifu run` のゲートから呼ばれた、のいずれでも検証する）。

### 1.1 In-Scope

* `reifu hook verify` の指紋による省略、合格時の保存、失敗時に保存しないこと
* 必ず検証するフラグ `--force` と、同じ意味の環境変数 `REIFU_VERIFY_FORCE`
* `reifu run` のゲート（`workflow.gate_steps`）から起動するコマンドに `REIFU_VERIFY_FORCE=1` を渡すこと
* 指紋の計算と保存を受け持つ新しいパッケージ `internal/verifycache`
* `HOWTO.md`・`README.md`・`docs/design/02`・`03`・ADR の更新

### 1.2 Out-of-Scope（変えないこと）

* `hook verify` の既存の省略条件（`stop_hook_active`・`BLOCKED_REPORT.md`・`require_files`・未定義の npm スクリプト）、終了コード、機密スキャンと検証ステップの中身と順序
* `reifu run` のゲートの判定・承認・コミット前の機密スキャン（`scanBeforeCommit`）
* `.reifu.jsonc` のスキーマ（新しい設定キーは足さない）
* `hook verify` に `--json` を足すこと（§2.6）

## 2. 詳細仕様

### 2.1 実行の流れ

`reifu hook verify [--force] [dir]` は次の順で動く。1〜3 と 5 以降は今と同じ。

1. `stop_hook_active` が真なら Exit 0（今と同じ）。
2. `BLOCKED_REPORT.md` があれば Exit 0（今と同じ）。
3. `.reifu.jsonc` を読み、`workflow.require_files` の 1 つでもなければ Exit 0（今と同じ）。
4. **指紋の確認（新規）**: `.reifu.jsonc` があり構文として読めた（`parseErr == nil`）ときは、指紋（前の指紋）を計算する。`--force` でなく環境変数 `REIFU_VERIFY_FORCE` が空で、前の指紋を取れ（§2.3 の「取れない」に当たらない）、保存した指紋と一致すれば、標準エラーに 1 行（§2.6）出して Exit 0。機密スキャンも検証ステップも走らせない。
   それ以外（一致しない・強制・指紋を取れない・`.reifu.jsonc` がないか読めない）は、検証の前に保存した状態を消す（§2.5）。
5. 機密スキャン → 設定の検証 → `UV_NO_SYNC` の確認 → `workflow.verify_steps` の順に実行する（今と同じ）。
6. **保存（新規）**: 5 がすべて合格して Exit 0 になり、4 で前の指紋を取れたときだけ、もう一度指紋（後の指紋）を計算する。後の指紋を取れて前の指紋と同じなら保存する。`--force`・`REIFU_VERIFY_FORCE` のときも同じ（強制は比べないだけで、合格すれば保存する）。

* 前後の指紋が違うのは、検証ステップが作業ツリーを書き換えたとき（例: `gofmt -s -w .` が整形した）。書き換えたあとの状態に対して全ステップが通ったとは言えないため保存しない。次の呼び出しでもう一度検証し、書き換えがなければそこで保存される。
* 機密スキャンで error が出た・設定の検証に失敗した・ステップが失敗したなど、Exit 0 以外で終わるときは保存しない。
* `.reifu.jsonc` がない（`master == nil`）とき・構文エラーのときは、指紋を計算せず保存もしない（今と同じく、スキャンのあと Exit 0 またはエラー）。

### 2.2 指紋の中身

指紋は SHA-256 の 16 進 64 文字。次の要素を順に、それぞれ「要素の名前・長さ・中身」の形で区切ってハッシュへ流し込む（要素の境目をずらして別の状態と一致させないため）。中身はメモリに貯めず、ストリームで流す。

| # | 要素 | 中身 |
| --- | --- | --- |
| 1 | 形式 | 固定の文字列 `reifu-verify-state/1` |
| 2 | reifu の版 | `CurrentVersionInfo()` の `version`・`commit`・`dirty`・`go_version`・`os`・`arch` |
| 3 | reifu の実行ファイル | `os.Executable()` のファイルの中身の SHA-256（`dev` ビルドや `go run` でも、作り直せば変わるため） |
| 4 | 設定 | `.reifu.jsonc` の生のバイト列（`workflow.verify_steps`・`require_files`・`scan`・`project.preset` など検証に関わるものをすべて含む。Git が無視していても変われば再検証する） |
| 5 | 機密スキャンの利用者情報 | `scanIdentity()` が返す `scan.Identity` を次の形で流す: `Homes` の要素数、各要素を「長さ・中身」の順で並べたもの、続けて `Users` の要素数と各要素を同じ形で並べたもの（要素の順は `scan.Identity` の順のまま。並べ替えない） |
| 6 | HEAD | `git rev-parse --verify --quiet HEAD` の出力（最初のコミットの前は空） |
| 7 | 状態の一覧 | `git status --porcelain=v1 -z --untracked-files=all --ignore-submodules=none` |
| 8 | インデックスの差分 | `git diff --cached --binary --full-index --no-color --no-renames --no-textconv --no-ext-diff` |
| 9 | 作業ツリーの差分 | `git diff-files -p --binary --full-index --no-color --no-renames --no-textconv --no-ext-diff`（Git 2.50 の `git diff` は `--no-optional-locks`／`GIT_OPTIONAL_LOCKS=0` を付けてもインデックスを更新して書き直すため、インデックスに書き込まない `diff-files` を使う。パッチの出力は `git diff` と同じ） |
| 10 | 未追跡ファイル | `git ls-files --others --exclude-standard -z` の各パス（バイト順に並べる）について、パス・種類・中身（§2.3） |

* **範囲を機密スキャンと揃える**: 飛ばす対象の機密スキャン（`scan.Open`）は `git rev-parse --show-toplevel` の最上位でリポジトリ全体を見る。指紋の範囲がこれより狭いと、プロジェクトの外の兄弟ディレクトリの変更（秘密情報の追加など）を見落として飛ばしてしまう。そのため、最初に `git rev-parse --show-toplevel` を取り、プロジェクトルートと最上位が同じディレクトリでなければ「取れない」（§2.3）とし、毎回検証する。比べ方は、両方を `os.Stat` して `os.SameFile` で同じディレクトリかを見る（Windows の大文字小文字・区切り文字・シンボリックリンクやジャンクションの違いで誤らないため。文字列では比べない）。こうすると、7〜10 の `-- .` の pathspec・除外・`.gitmodules` の判定は、最上位から見た範囲（機密スキャンと同じ）になる。モノレポのサブディレクトリにある reifu プロジェクトは省略しない（今と同じく毎回検証する）。
* **Git の起動**: すべて `git --no-optional-locks --no-replace-objects -c core.fsmonitor=false <コマンド>` の形で、作業ディレクトリをプロジェクトルート（＝最上位）にして起動する。環境に `GIT_OPTIONAL_LOCKS=0` を足す（`git status` がインデックスを書き換えて指紋の計算そのものが状態を変えないようにする）。引数はこの形に固定する（`--no-textconv`・`--no-ext-diff`・`--no-replace-objects` は、`.gitattributes`・`.git/config`・`refs/replace/` の設定で差分の出力を変えさせないため。仕様 037 と同じ。`-c core.fsmonitor=false` は、`.git/config` の `core.fsmonitor` で `git status`・`git diff`・`git diff-files` に作業ツリーの変更を見落とさせないため）。
* **除外**: 7〜10 には、`internal/runner` の `sourcePaths()` と同じく `-- . :!<p> :(exclude,icase)<p>`（`<p>` は `model.RuntimePaths` の各要素）の pathspec を付ける。`.reifu/`（保存した状態そのものを含む）・`.reifu.run.json`・`.reifu.state.json`・`.reifu.lock`・`.reifu.tmp.*`・`BLOCKED_REPORT.md` は、`.gitignore` の有無にかかわらず指紋に入らない。
* **Git が無視するファイル**（`.gitignore` などに一致する未追跡ファイル）は指紋に入らない。依存のキャッシュ（`node_modules/` など）・ビルド成果物・`.env` を読まないため。これらの変化では再検証しない（§2.8）。
* **Git の実行の上限**: 指紋の計算全体を 10 秒の `context` で打ち切る。打ち切ったら「取れない」（§2.3）。上限の値はパッケージの外から差し替えられるようにし、テストでは Git の起動を差し替えて打ち切りを確かめる（実時間を待たない）。

### 2.3 未追跡ファイルの読み方と、指紋を取れないとき

* 各パスは既存の機密スキャン（`internal/scan/git.go` の `untracked`）と同じ手順で確かめる。
  1. 末尾の `/` を除く（未追跡の入れ子のリポジトリは `dir/` の形で出るため）。
  2. 親ディレクトリ（`filepath.Dir`）が `.` でなければ、親だけをルートからの相対パスとして `fsx.ValidateWithinRoot` で確かめる。最後の要素には `ValidateWithinRoot` を使わない（`ValidateWithinRoot` は最後の要素がシンボリックリンクでもリンク先まで解決するため、ルートの外を指す未追跡のリンクがあるだけで失敗してしまう）。
  3. 最後の要素は `os.Lstat` で種類を見る。
  * 通常のファイル: 中身を少しずつ読んでハッシュへ流す（ファイル全体を一度にメモリに読まない）。
  * シンボリックリンク: リンク先がルートの内か外かによらず、リンク先を辿らず `os.Readlink` の文字列をハッシュへ流す（リンク先の中身は指紋に入らない。リンク先の文字列を変えれば指紋が変わる）。
  * それ以外（ディレクトリ・デバイスなど）: 種類だけを流す。
* 未追跡ファイルから読んだバイト数の合計が上限（既定 64 MiB。パッケージの外から差し替えられる）を超えたら、その時点で読むのをやめて「取れない」にする。

次のときは指紋を「取れない」とし、今と同じく毎回検証して保存しない。標準エラーには何も出さない（今と同じ出力に保つ）。

* Git 管理でない（`scan.Open` が `scan.ErrNotRepository` を返す。既存の判定を使う）。
* プロジェクトルートが Git の最上位（`git rev-parse --show-toplevel`）と同じディレクトリでない（§2.2「範囲を機密スキャンと揃える」）。最上位のパスを `os.Stat` できないときも同じ。
* Git の起動の失敗・非ゼロ終了・打ち切り。
* 最上位（＝ルート）の直下に `.gitmodules` がある（サブモジュールの中の変更は親の `git diff` に中身が出ないため）。`.gitmodules` は `os.Lstat` で見て、ファイルの種類によらずあれば「取れない」とする。
* 未追跡ファイルの読み込みの失敗、親ディレクトリがルートの外に解決されるパス（途中のディレクトリがルートの外を指すリンク・ジャンクション）、読み込みの上限の超過。
* 実行ファイルのパスが取れない・読めない。

### 2.4 保存する状態（`.reifu/verify-state.json`）

```json
{"version":1,"fingerprint":"<SHA-256 の 16 進 64 文字>"}
```

* 置き場所はプロジェクトルートの `.reifu/verify-state.json`（Git 管理外。`.reifu/` は `.gitignore` と `model.RuntimePaths` に含まれる）。ワークツリーごとに別のファイルになる。
* **機密**: 保存するのは版と指紋だけ。ファイルの中身・パスの一覧・利用者情報・設定の値・時刻を平文で残さない。
* **パスの確かめ方（`Load`・`Save`・`Clear` で共通）**: `fsx.PathWithoutLinks(root, ".reifu/verify-state.json")` でパスを得る。途中の要素（`.reifu` を含む）がシンボリックリンク・ジャンクションならエラーとし、リンクを辿らない（`.reifu` がルートの外を指すとき、外のファイルを読む・消す・書くことを防ぐ）。既存の `fsx.OpenRegular` は `os.Stat` でリンクを辿るため、状態ファイルには使わない。
* **書き込み**: 上のパスの確かめ方でリンクがないことを確かめたうえで、`fsx.EnsureDirWithinRoot(root, ".reifu")` で `.reifu/` を用意し、もう一度 `fsx.PathWithoutLinks` で確かめてから（作成の前後で `.reifu` がリンクに差し替わっていないか）、`fsx.WriteFileAtomic`（同じディレクトリの一時ファイル＋`Sync()`＋`os.Rename`）で書く。`.reifu.lock` は取らない（中身は 1 つの値だけで、同時に 2 つの `hook verify` が合格して書いても、どちらも合格した状態の指紋であり、アトミックな置き換えで壊れた中身は読まれない）。
* **書き込みの失敗**（パスにリンクがあって拒否したときを含む）: 検証の結果は変えない（Exit 0 のまま）。何も書かない。標準エラーに `warning: could not save verify state <path>: <err>` を 1 行出す。
* **読み込み**: 上のパスの確かめ方でリンクがないことを確かめ、最後の要素を `os.Lstat` で見て通常のファイルのときだけ開き（シンボリックリンク・ディレクトリ・それ以外は開かない）、4 KiB まで読む。次のときは「一致しない」として検証する: パスの途中にリンクがある・ファイルがない・通常のファイルでない・4 KiB を超える・JSON として読めない・`version` が `1` でない・`fingerprint` が小文字の 16 進 64 文字でない。エラーにはせず、何も出さない。

### 2.5 保存した状態を消す

* §2.1 の 4 で検証を走らせると決めたとき（一致しない・比べない・`--force`）は、機密スキャンの前に `.reifu/verify-state.json` を消す。検証が途中で失敗・中断しても、前の合格の状態が残らないようにする（例: `--force` で同じ状態を検証して失敗したのに、次の呼び出しで前の合格を使って飛ばすことを防ぐ）。
* 消す前に §2.4 の「パスの確かめ方」で確かめ、最後の要素を `os.Lstat` で見て通常のファイルのときだけ `os.Remove` する。パスの途中にリンクがある・最後の要素が通常のファイルでない（シンボリックリンク・ディレクトリなど）ときは消さず、「消せなかった」として下の警告を出す（ルートの外のファイルやリンク先を消さないため）。
* ファイルがなければ何もしない。消せなかったときは標準エラーに `warning: could not remove verify state <path>: <err>` を 1 行出して検証を続ける（検証そのものは止めない）。
* `.reifu.jsonc` がない・構文エラー・指紋を取れないときも消す（古い状態を使い回さないため。Git 管理でないプロジェクトではファイル自体が普通はない）。

### 2.6 出力

* **飛ばしたとき**: 標準エラーに次の 1 行を出して Exit 0。標準出力には何も出さない。

  ```text
  reifu hook verify: skipped (no changes since the last passing verification; use --force to verify anyway)
  ```

* 飛ばしたときは、前の合格時に出た機密スキャンの警告（warning）も出さない（error があれば合格していない）。
* **`--json`**: `hook verify` には `--json` がなく、今回も足さない。フックの標準出力の JSON の取り決めを壊さないよう、どの経路でも標準出力は空に保つ（今と同じ）。コンパニオンなど機械で読む側は終了コードで判断する。
* `--help` の使い方の行を `Usage: reifu hook <verify> [--force] [dir]` にする。

### 2.7 必ず検証する指定と、ほかの経路

* **`--force`**: 保存した指紋と比べずに検証する。合格し、前後の指紋が同じなら保存する（§2.1 の 6）。`--force` は `[dir]` の前に書く（既存の `flag` の解析と同じ）。
* **`REIFU_VERIFY_FORCE`**: 空でなければ `--force` と同じ。フラグを足せない呼び出し元（ゲートのコマンド・利用者のスクリプト）のため。
* **`reifu run` のゲート**: ゲートはコミットの前の検査で、利用者は `workflow.gate_steps` に `reifu hook verify` を書けるため、ゲートから起動するコマンド（`runGateCommand`。実装の後・差し戻し修正の後・レビュー後の再検査の `verifyReview` のすべて）の環境に `REIFU_VERIFY_FORCE=1` を足す（`cmd.Dir` を設定したあとに `cmd.Env = append(cmd.Environ(), "REIFU_VERIFY_FORCE=1")`。`os.Environ()` から作ると、`Env` が nil のときに Go が非 Windows で足す `PWD=<Dir>` が付かず、`$PWD` を読むゲートのコマンドの動きが変わるため。既存の `internal/runner/on_finish.go` と同じ書き方）。ゲートでは飛ばさない（安全側）。ゲートのコマンドとして承認する内容（`reifu gate approve` が記録するもの）は変えない。reifu 自身のプロセスの環境は変えないので、ラン中のエージェントの `Stop` フックでは飛ばせる。
* **エージェントのフック**（Claude Code の `Stop`・Gemini CLI の `AfterAgent`）: 飛ばしてよい。応答のあとの自己検査で、コミットの前の検査はゲートと `scanBeforeCommit` が受け持つ。
* **エージェントや利用者が手で回す `reifu hook verify`**（Codex・agy への指示、`CORE.md` の「コミットの前に `reifu hook verify` が秘密情報を探す」）: 飛ばしてよい。飛ばすのは前の合格と同じ状態（HEAD・ステージ・作業ツリー・未追跡ファイル・設定・reifu・利用者情報が同じ）のときだけで、指紋の範囲は機密スキャンの範囲（Git の最上位から見たリポジトリ全体）と同じなので（§2.2。最上位でないプロジェクトは飛ばさない）、機密スキャンの結果も同じになるため。ほかの理由で確かめ直したいときは `--force` を使う（`HOWTO.md` に書く）。
* `reifu feature`・`reifu spec review`・`reifu lessons extract` は `hook verify` を呼ばない（変えない）。

### 2.8 互換性・限界・セキュリティ

* 今の `hook verify` との違いは「合格した状態と同じなら飛ばす」ことと、`.reifu/verify-state.json` を書くことだけ。`.reifu/` は既存のランタイムの置き場所で、`reifu init` の `.gitignore` に入っている。
* **検出しない変化**（ドキュメントに書き、`--force` を案内する）: Git が無視するファイル（依存のキャッシュ・`.env` など）、作業ツリーの外（Go・Node などのツールチェーン、依存のキャッシュ、OS の設定）、環境変数（`UV_NO_SYNC` など）の変化。
* **セキュリティの位置づけ**: 指紋の省略は応答ごとの自己検査を速くするためのもので、コミットの前の強制ではない。作業ツリーに書けるエージェントは `.reifu/` も書けるので、指紋のファイルを作って検査を飛ばすことはできる（今も `BLOCKED_REPORT.md` を置けば飛ばせるのと同じ）。コミットの前の検査はゲート（`REIFU_VERIFY_FORCE=1` で必ず検証）と `scanBeforeCommit` が受け持つ。
* **機密**: 保存するのは指紋だけ（§2.4）。Git の出力・ファイルの中身は標準エラーやログへ出さない。
* **外部プロセス**: Git だけを固定の引数で起動する（§2.2）。シェルを通さない。
* **ファイル**: 未追跡ファイルはルートの内側だけ読み、シンボリックリンクを辿らず、読む量に上限を設ける（§2.3）。

### 2.9 パッケージの構成

* `internal/verifycache`（新規。`internal/app` から使う）
  * `Fingerprint(ctx, root string, in Inputs) (string, error)`: §2.2・§2.3。指紋を取れないときは `ErrUnavailable` を包んだエラーを返す。`Inputs` には設定のバイト列・版の文字列・実行ファイルのパス・利用者情報の `scan.Identity`（§2.2 の要素 5 の形で流す）を渡す（`os.Executable` や `CurrentVersionInfo` を直接呼ばない。テストで差し替えるため）。Git の起動・上限の時間・未追跡ファイルの読み込みの上限は、テストで差し替えられる形にする（例: `Options` の項目）。
  * `Load(root string) (string, bool)`・`Save(root, fingerprint string) error`・`Clear(root string) error`: §2.4・§2.5。3 つとも `fsx.PathWithoutLinks` でパスの途中のリンクを拒否し、最後の要素を `os.Lstat` で確かめる。`Save` のディレクトリ作成は `fsx.EnsureDirWithinRoot(root, ".reifu")`。
  * Git の除外は `model.RuntimePaths` から作る（`internal/runner` へは依存しない）。ファイル操作は `internal/fsx` を使う。最上位との比較（§2.2）は `os.Stat`＋`os.SameFile`。
* `internal/app/hook_cmd.go`: §2.1 の流れ・`--force`・`REIFU_VERIFY_FORCE`・§2.6 の出力。版と実行ファイルのパスは `CLI` から渡し、テストでは差し替えられるようにする（例: `CLI` の非公開の項目、または関数の引数）。
* `internal/runner/gate.go`: `runGateCommand` の環境に `REIFU_VERIFY_FORCE=1` を足す。

## 3. テスト設計

| ID | 対象 | 置き場所 | テスト名の案 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | 同じ状態なら同じ指紋。HEAD の移動・ステージした変更・ステージしていない変更・未追跡ファイルの追加／中身の変更／削除・実行ビットの変更・設定のバイト列・版・実行ファイルの中身・利用者情報（`Homes` の要素の追加・`Users` の中身の変更・要素を `Homes` から `Users` へ移す）のそれぞれで指紋が変わる。最初のコミットの前（HEAD なし）でも取れる | `internal/verifycache/fingerprint_test.go` | `TestFingerprintDetectsChanges` | 結合（一時ディレクトリの Git リポジトリ・表駆動） |
| T2 | `model.RuntimePaths`（`.reifu/` の中・`.reifu.run.json`・`BLOCKED_REPORT.md` など）と Git が無視するファイルの変化では指紋が変わらない。`.reifu/verify-state.json` を書いても変わらない。指紋の計算でインデックスや作業ツリーが変わらない | `internal/verifycache/fingerprint_test.go` | `TestFingerprintIgnoresRuntimeAndIgnoredFiles` | 結合 |
| T3 | `.gitattributes` と `.git/config` で出力を空にする textconv のドライバや外部 diff を設定しても、追跡済みファイルの変更で指紋が変わる。`git replace` で HEAD を別の木に置き換えても、作業ツリーの変更で指紋が変わる。`.git/config` に `core.fsmonitor`（変更なしと答えるフック）を設定しても、作業ツリーの変更で指紋が変わる | `internal/verifycache/fingerprint_test.go` | `TestFingerprintIgnoresDiffDrivers` | 結合 |
| T4 | 取れないとき: Git 管理でない・プロジェクトルートが Git の最上位のサブディレクトリ（最上位にある兄弟ディレクトリへ未追跡ファイルを足しても飛ばさないこと、つまり前も後も「取れない」ことを確かめる）・最上位の直下に `.gitmodules` がある・Git の起動の失敗・非ゼロ終了・打ち切り（差し替えた Git が `context.DeadlineExceeded` を返す）・未追跡ファイルの合計が上限を超える（上限を小さく差し替え、上限を超えた直後で読むのをやめる）・未追跡ファイルの親ディレクトリがルートの外を指すリンク（その下のファイルが未追跡に出る形）。取れるとき（対照）: ルートの外を指す未追跡のシンボリックリンクがあっても指紋は取れ、リンク先の中身を変えても指紋は変わらず、リンク先の文字列を変えると指紋が変わる（シンボリックリンクを作れない環境では `t.Skip`）。境界値: 合計がちょうど上限なら取れる、上限＋1 で取れない | `internal/verifycache/fingerprint_test.go` | `TestFingerprintUnavailable` | 結合（Git の起動を差し替え・一時ディレクトリ） |
| T5 | 保存と読み込み: 往復できる。ファイルがない・JSON でない・`version` 違い・指紋が 64 文字でない／大文字／16 進でない・4 KiB 超・ディレクトリ・シンボリックリンクはいずれも読めない扱い。`Clear` はファイルがなくても成功し、状態ファイルがシンボリックリンクのときはリンク先を消さずエラーを返す。`.reifu` がルートの外のディレクトリを指すリンク（Windows はジャンクションでもよい）のとき、外に置いた正しい形の状態ファイルを `Load` は読まず（一致しない）、`Clear` は外のファイルを消さずエラーを返し、`Save` は外に書かずエラーを返す（リンクを作れない環境では `t.Skip`）。保存したファイルの中身が `version` と `fingerprint` だけで、未追跡ファイルに置いた目印の文字列・そのパス・利用者情報を含まない。一時ファイルが残らない | `internal/verifycache/store_test.go` | `TestStoreRoundTripAndCorrupt` | 単体（一時ディレクトリ） |
| T6 | 1 回目は検証して保存、変更なしの 2 回目は飛ばす（ステップが `.reifu/` の下に書く回数のファイルで、走ったかどうかを確かめる。標準エラーに skip の行・標準出力は空・Exit 0）。追跡済みファイル・未追跡ファイルを変えると 3 回目は検証する | `internal/app/hook_cmd_test.go` | `TestHookVerifySkipsUnchanged` | 結合（一時 Git リポジトリ・ステップは一時ディレクトリのスクリプト） |
| T7 | 失敗したら保存しない（次も検証する）。合格して保存したあと `--force` で失敗させると状態が消え、次の `--force` なしの呼び出しでも検証する。機密スキャンの error（ダミーの秘密情報）で Exit 2 のときも保存しない | `internal/app/hook_cmd_test.go` | `TestHookVerifyFailureNotSaved` | 結合 |
| T8 | 状態が同じでも検証するとき: `.reifu.jsonc` を変えた（`.gitignore` に入れて Git の状態が変わらない形でも）・版の入力を差し替えた・保存した状態を壊した（JSON でない・指紋の長さ違い） | `internal/app/hook_cmd_test.go` | `TestHookVerifyRerunsWhenKeyChanges` | 結合 |
| T9 | `--force` と `REIFU_VERIFY_FORCE=1` は変更がなくても検証し、合格すれば保存する。`--help` の使い方の行に `--force` が入る | `internal/app/hook_cmd_test.go` | `TestHookVerifyForce` | 結合 |
| T10 | Git 管理でないプロジェクトは毎回検証し、`.reifu/verify-state.json` を作らない。ステップが追跡済みのファイルを書き換えたとき（`gofmt` の代わり）は保存せず、次の呼び出しで検証し、書き換えがなければそこで保存する | `internal/app/hook_cmd_test.go` | `TestHookVerifyNonGitAndSelfModifying` | 結合 |
| T11 | 既存の省略が先に効く対照: `stop_hook_active`・`BLOCKED_REPORT.md`・`require_files` がないときは指紋を計算せず（Git の起動を差し替えて呼ばれないことを確かめる、または状態ファイルを作らない）、ステップも走らない。`.reifu.jsonc` がないときは保存しない | `internal/app/hook_cmd_test.go` | `TestHookVerifyExistingSkipsFirst` | 結合 |
| T12 | ゲートのコマンドの環境に `REIFU_VERIFY_FORCE=1` が入る（ゲートのスクリプトが環境変数をログに書く）。reifu のプロセス自身の環境（`os.Getenv`）とエージェントの起動の環境には足さない。非 Windows ではゲートのスクリプトが見る `PWD` がプロジェクトルートになる | `internal/runner/gate_test.go` | `TestGateSetsVerifyForce` | 結合（偽のエージェント・一時 Git リポジトリ） |
| M1 | 実際の Claude Code の `Stop` フックで、会話だけの応答のあとに skip の行が出て速く終わり、ファイルを変えた応答のあとは検証が走る。reifu 自身のリポジトリ（`go run ./cmd/reifu hook verify`）でも飛ばせる | 手動 | §5 の手順 | 手動 |
| M2 | `HOWTO.md`・`README.md`・`docs/design/02`・`03`・ADR-032 が本仕様と一致する | 手動 | Phase 50 のタスクで文書を照合する | 手動 |

* **ケース**:
  * 正常系: T1・T6（変更なしで飛ばす・変更ありで検証）、T9（強制）。
  * 異常系: T4（Git の失敗・打ち切り・サブモジュール）、T5（壊れた状態）、T7（失敗・スキャンの error）、T8（壊れた状態での再検証）。
  * 境界値: T4（未追跡の合計がちょうど上限／上限＋1）、T1（HEAD なし）、T5（4 KiB ちょうど／超え）、T10（検証の前後で指紋が変わる）。
  * セキュリティ回帰: T3（textconv・外部 diff・replace refs で変更を隠せない）、T4（サブディレクトリのプロジェクトで外側の変更を見落として飛ばさない・ルートの外を指す未追跡のシンボリックリンクを辿らない・巨大な未追跡ファイルを全部読まない）、T5（保存した状態に中身・パス・利用者情報を残さない、シンボリックリンクの状態ファイルを読まない、`.reifu` がルートの外を指すリンクのとき外を読まず・消さず・書かない）、T12（ゲートでは飛ばさない）。
* **差し替えるもの**:
  * Git: 指紋の結合テストは一時ディレクトリの実リポジトリ（`git init`・`user.name` などはリポジトリのローカル設定で与える）。失敗・打ち切りは Git の起動を差し替えた偽物（エラーや `context.DeadlineExceeded` を即座に返す）で確かめ、10 秒を実際に待たない。
  * 読み込みの上限: 64 MiB の代わりに数バイト〜数十バイトに差し替える。
  * 版・実行ファイル: `Inputs` と `CLI` の差し替えられる入力に、テスト用の文字列と一時ファイルを渡す。
  * 検証ステップ: 既存の `hook_cmd_test.go` と同じく一時ディレクトリのスクリプト（Windows は `.bat`、それ以外は `sh`）。回数は `.reifu/` の下のファイル（指紋に入らない）に書く。
  * エージェント・ゲート: 既存の runner テストの偽のエージェントのスクリプトとゲートのスクリプト。
  * 時計: 使わない（指紋と保存は時刻を持たない）。
* **手動確認（M1）**: 実際のエージェントのフックの呼ばれ方・体感の速さは自動テストにできない。
* **手動確認（M2）**: 文書どうしの意味の一致は語句の照合では確かめられない。手順は §5。

## 4. 受け入れ基準

- [x] 合格したときだけ、HEAD・状態の一覧・インデックスと作業ツリーの差分・未追跡ファイルの中身・設定・reifu の版と実行ファイル・利用者情報から作る指紋を `.reifu/verify-state.json` に保存する（T1・T5・T6）。
- [x] 指紋が保存したものと同じなら、機密スキャンと検証ステップを走らせず、標準エラーに 1 行出して Exit 0。標準出力は空（T6）。
- [x] 失敗・中断したときは保存せず、検証を始める前に前の状態を消す（T7）。
- [x] 検証ステップが作業ツリーを書き換えたときは保存しない（T10）。
- [x] `.reifu.jsonc` の変更・reifu の版や実行ファイルの変更・保存した状態の破損では、状態が同じでも検証する（T1・T8）。
- [x] `--force` と `REIFU_VERIFY_FORCE` で必ず検証する（T9）。
- [x] Git 管理でない・プロジェクトルートが Git の最上位でない・Git の失敗や打ち切り・サブモジュール・未追跡ファイルの上限超過では毎回検証し、保存しない（T4・T10）。
- [x] 状態ファイルの読み込み・保存・消去はパスの途中のリンクを辿らず、ルートの外のファイルを読む・書く・消すことがない（T5）。
- [x] `model.RuntimePaths` と Git が無視するファイルは指紋に入らず、指紋の計算でインデックスを書き換えない（T2）。
- [x] textconv・外部 diff・replace refs で変更を隠せず、ルートの外を指す未追跡のシンボリックリンクは辿らずにリンク先の文字列だけを指紋に入れる（外を指すリンクがあっても指紋は取れる）（T3・T4）。
- [x] 保存する状態は版と指紋だけで、ファイルの中身・パス・利用者情報を平文で残さない（T5）。
- [x] 既存の省略（`stop_hook_active`・`BLOCKED_REPORT.md`・`require_files`）が指紋の確認より先に効く（T11）。
- [x] `reifu run` のゲートのコマンドには `REIFU_VERIFY_FORCE=1` を渡し、ゲートでは飛ばさない（T12）。
- [x] `HOWTO.md`・`README.md`・`docs/design/02`・`03`・ADR-032 が本仕様と一致する（M2）。
- [x] 実際の Claude Code の `Stop` フックで、変更のない応答のあとに飛ばし、変更のある応答のあとに検証することを手動で確かめた（M1。§5 の手順 5 は未確認。理由は §5 の結果に書く）。

## 5. 手動確認の手順

### M1

1. 一時的な `go-cli` のプロジェクト（`reifu new` で作り、最初のコミットを済ませたもの）で Claude Code を起動する。
2. ファイルを変える依頼をして応答を終える。`Stop` フックで検証が走ることを確かめる（`.reifu/verify-state.json` ができる）。
3. 「今の状態を説明して」のようにファイルを変えない依頼をする。フックの出力（`claude --verbose` かトランスクリプト）に `reifu hook verify: skipped` の行が出て、すぐに終わることを確かめる。
4. ファイルを 1 行変える依頼をする。検証が走ることを確かめる。
5. reifu 自身のワークツリーでも 2〜4 を行い、`go run ./cmd/reifu hook verify` で飛ばせることを確かめる。
6. `reifu hook verify --force` を手で回し、変更がなくても検証が走ることを確かめる。

結果（2026-12-11、Windows 11、このブランチの `3f424f7` からビルドした reifu を PATH の先頭に置いて確かめた）:

* 手順 1〜4・6 は合格。手順 2 で `.reifu/verify-state.json`（95 バイト）ができ、手順 3 では更新時刻が変わらず、手順 4 と 6 では更新時刻が新しくなった。検証ステップの出力は標準エラーに出て、標準出力は空だった。
* 手順 5 は未確認。reifu 自身の `go test ./...` は、検証を飛ばす機能とは関係なく、Windows では終わるまでに時間がかかりすぎた。原因は Go のテスト結果キャッシュの判定で、前回のテストが触れたファイルの記録（`cmd/reifu` だけで約 68 万件の `stat`。テストの一時ディレクトリが毎回変わるため、キャッシュは必ず外れる）を毎回確かめ直す。この判定だけで 10 分を超え、テストを始める前に止まった（`-count=1` を付ければ判定を飛ばし、全体で約 4 分）。`main` でも同じように時間がかかる。`verify_steps` の `-count=1` 化、全体テストのゲートへの移し替え、フックでは変更に関係するテストだけを回すことは、別の仕様で扱う。

### M2

Phase 50 で、`HOWTO.md` の「クロスプラットフォーム検証フック」の節・`README.md` のコマンド表・`docs/design/02` の `hook verify` の行とランタイムのファイルの説明・`03` のコンポーネントとディレクトリ構成・§4.6 のゲート・ADR-032 を本仕様の §2 と読み比べ、食い違いがあれば文書を直す。

## 6. フェーズ

| フェーズ | 内容 | レビュー | テスト |
| --- | --- | --- | --- |
| `49_verify_fingerprint.md` | `internal/verifycache`（指紋の計算・保存・読み込み・消去） | full（固定） | T1〜T5 |
| `50_verify_skip_cli_and_docs.md` | `hook verify` への組み込み・`--force`・`REIFU_VERIFY_FORCE`・ゲートの環境・文書・ADR-032 | full（固定） | T6〜T12・M1（手順を残す）・M2（文書を照合する） |
