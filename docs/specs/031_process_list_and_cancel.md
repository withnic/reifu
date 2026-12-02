# 031: 実行中プロセスの一覧表示（`reifu ps`）とキャンセル（`reifu cancel`）

## 背景・目的

これまで `reifu run` / `reifu feature` / `reifu spec review` / `reifu lessons extract` を別ターミナルやバックグラウンドで起動した場合、現在どのプロジェクトディレクトリで何がどのくらい動いているかを確認する手段がなく、停止するには `Ctrl+C` か OS のプロセス強制終了を使う必要があった。

特に Windows では別プロセスへ POSIX 互換の `SIGINT` / `SIGTERM` を安全に送る手段がなく、強制終了（`Stop-Process` / `taskkill /F`）を行うと子プロセス（エージェント）のクリーンアップやチェックポイント保存・ロック解放が行われない問題があった。

本仕様では、以下を追加する。

1. 実行中の長時間 `reifu` プロセスを一覧表示する **`reifu ps [dir] [--json]`**
2. 実行中のプロセスを別ターミナルから安全にキャンセルする **`reifu cancel [id|pid|dir] [--all] [--force] [--wait] [--timeout <d>] [--json]`**

## 詳細仕様

### 1. 登録対象コマンド

以下のコマンドについて、`--dry-run` でない実実行時にプロセスレジストリへ自動登録し、終了時（正常終了・エラー・キャンセル）に必ず登録を解除する。

- `run`（`reifu run`）
- `feature`（`reifu feature`）
- `spec review`（`reifu spec review`）
- `lessons extract`（`reifu lessons extract`）

### 2. プロセスレジストリとデータ構造（`internal/proc`）

- 保存先: `<cacheDir>/processes/`
  - `<cacheDir>` は既存の `limits` / `gate` と同じ `os.UserCacheDir()/reifu`（テスト時は `CLI.CacheDir` で差し替え可能）。
  - プロジェクトローカル（`.reifu/`）ではなくユーザーキャッシュ配下に集約することで、複数プロジェクトにまたがる実行中プロセスを横断的に一覧・キャンセルできる。
- ファイル構成:
  - `<id>.json`: プロセス情報（`fsx.WriteFileAtomic` でアトミック書き込み）
  - `<id>.cancel`: キャンセル要求マーカー（`reifu cancel` が作成）
- プロセス ID (`id`):
  - `crypto/rand` で生成した 8 桁の小文字 16 進数（`^[0-9a-f]{8}$`）。
  - ID 検証によりパストラバーサル（`..`・区切り文字等）を禁止する。
- `ProcessRecord`（JSON スキーマ）:
  - `schema_version`: `1`
  - `id`: プロセス ID（8 桁 hex）
  - `pid`: OS プロセス ID
  - `command`: `"run"` / `"feature"` / `"spec review"` / `"lessons extract"`
  - `dir`: 対象プロジェクトルートの絶対パス
  - `options`: 起動時に明示指定された主要フラグ一覧（例: `["--agent=codex", "--skip-completed"]`）。`--reply` / `--on-finish` の値は `<set>` に伏せる。
  - `progress`: 実行中の進捗サマリー（例: `2/5 02_cache (implement)`, `review #2`, `waiting_input`, `extracting`）。ランナーのフェーズ／ステップ遷移に応じてリアルタイム更新される。
  - `started_at`: 開始時刻（UTC RFC3339）
  - `process_start`: OS プロセス開始時刻識別子（Windows: `GetProcessTimes` の CreationTime、Linux: `/proc/<pid>/stat` の starttime、取得不可時は `0`）。PID 再利用時の誤認防止に用いる。
  - `canceling`: `.cancel` マーカーが存在する場合 `true`（一覧出力時）
  - `elapsed_ms`: 一覧取得時の経過ミリ秒（0 未満は 0 に丸める）
  - `elapsed`: 人間可読の経過時間（例: `18s`, `4m12s`, `1h05m`）

### 3. 生存確認と古いレコードの自動掃除（`internal/sysenv` + `internal/proc`）

- OS 依存のプロセス生存確認・開始時刻取得・ツリー強制終了は `internal/sysenv` に隔離する。
  - Windows: `OpenProcess` + `GetExitCodeProcess`（`STILL_ACTIVE`）+ `GetProcessTimes` で生存と開始時刻を確認。強制終了は `taskkill /T /F /PID <pid>`（拒否時は既存の `killDescendants` + `TerminateProcess` へフォールバック）。
  - Linux: `/proc/<pid>/stat` で生存と開始時刻（field 22）を確認。強制終了は `syscall.Kill(pid, syscall.SIGTERM)` / `SIGKILL`。
  - macOS / その他 Unix: `syscall.Kill(pid, 0)` で生存確認（`EPERM` は生存扱い、`ESRCH` は終了扱い）。強制終了は `syscall.Kill(pid, syscall.SIGKILL)`。
- `List()` 時、生存していないプロセスの `<id>.json` と `<id>.cancel` を自動削除する（異常終了・電源断で残ったレコードを掃除）。
- テストでは `IsAlive`・`KillProcess`・`Now`・`PollInterval` を差し替え可能とし、実時間待ちや実プロセス起動なしで全ケースを高速に検証できること。

### 4. 協調キャンセルの仕組み

- 実行側プロセスは `proc.Register` により `<id>.json` を書き込み、バックグラウンド goroutine で一定間隔（既定 250ms）ごとに `<id>.cancel` の存在を確認する。
- `<id>.cancel` を検知したら実行用 `context.CancelFunc` を呼び出す。
- これにより `Ctrl+C`（`SIGINT` / `SIGTERM`）と同じ停止経路を通り、実行中エージェントの子プロセスツリー停止（`sysenv.KillTreeOnCancel`）、状態保存、ロック解放、`--on-finish` 実行が安全に行われる。
- 実行終了時は `defer` で監視 goroutine を停止し、`<id>.json` と `<id>.cancel` を削除する。

### 5. `reifu ps` 仕様

```text
Usage: reifu ps [dir] [--json]
```

- 引数 `[dir]` を指定した場合は、`sysenv.NormalizeProjectPath` で正規化したディレクトリに一致するプロセスのみ表示する。省略時はすべてのディレクトリのプロセスを表示する。
- 表示順: `started_at` 昇順（古い順）、同時刻なら `id` 昇順。
- 通常出力:
  - 0 件時: `no running reifu processes`（Exit 0）
  - 1 件以上: タブ揃えテーブル（`ID`, `PID`, `COMMAND`, `ELAPSED`, `STATUS`, `PROGRESS`, `OPTIONS`, `DIR`）。`STATUS` は `running` または `canceling`。
- `--json` 出力:
  - `{"processes": [...]}`（0 件時も空配列 `[]`）。

### 6. `reifu cancel` 仕様

```text
Usage: reifu cancel [id|pid|dir] [--all] [--force] [--wait] [--timeout <duration>] [--json]
```

- 対象解決ルール:
  1. `--all`: 実行中の全プロセスを対象（位置引数との併用は Exit 1）。
  2. 位置引数あり:
     - ID 完全一致 → ID 前方一致（1 件に一意に決まる場合。複数一致は曖昧エラーで Exit 1）
     - 整数として解釈できる場合は PID 一致
     - 上記に一致しなければディレクトリパスとして解決し（相対パス・`.` 対応）、`sysenv.NormalizeProjectPath` 一致のプロセスをすべて対象にする
  3. 位置引数なし（かつ `--all` なし）:
     - カレントディレクトリで実行中のプロセスを対象にする。該当がなければ Exit 1 とし、別ディレクトリで実行中のプロセスがある場合は件数と `reifu ps` / `reifu cancel <id>` / `--all` を案内する。
- 実行動作:
  - 対象が見つからない場合は Exit 1。
  - 通常時: 対象ごとに `<id>.cancel` を作成する。
  - `--wait`: 対象プロセスが終了（`!IsAlive` または `<id>.json` 消失）するまで `--timeout`（既定 `10s`）を上限に待機する。タイムアウトした場合は Exit 1。
  - `--force`: `<id>.cancel` 作成後、`sysenv.KillProcessTree(pid, expectedStart)` で強制終了を試み、終了確認後にレコードを削除する。
- `--json` 出力:
  - `{"canceled": [{"id": "...", "pid": 123, "command": "...", "dir": "...", "forced": false, "stopped": false}]}`

### 7. エッジケース・セキュリティ制約

- 自身のプロセス（`reifu ps` / `reifu cancel` 自体）はレジストリへ登録しない。
- `<id>` は `^[0-9a-f]{8}$` 以外のファイル名を無視し、シンボリックリンク経由の読み込み・削除を行わない（`os.Lstat` で通常ファイルのみ対象）。
- キャッシュディレクトリが取得・作成できない場合、登録失敗は `stderr` に警告を出して本体コマンド（`run` 等）の実行自体は継続する（既存の `limits` と同じ非破壊ポリシー）。
- PID 再利用による別プロセスの誤殺を防ぐため、`--force` 時は `process_start` が一致する場合のみ強制終了する（一致しない場合は既に終了済みとみなす）。

## 受け入れ基準

- [x] `internal/sysenv` にクロスプラットフォームのプロセス生存確認・開始時刻取得・プロセスツリー強制終了が実装されている
- [x] `internal/proc` でプロセス登録・一覧取得（stale 自動掃除含む）・協調キャンセル監視・`--wait`・`--force` が実装され、偽時計・モック関数で実時間待ちなしに単体テストが通る
- [x] `reifu run` / `reifu feature` / `reifu spec review` / `reifu lessons extract` が実行中に登録され、`.cancel` マーカーで協調キャンセルされ、終了時に登録解除される
- [x] `reifu ps [dir] [--json]` で実行中のプロセス一覧（ID / PID / コマンド / 経過時間 / ステータス / ディレクトリ）が表示される
- [x] `reifu cancel [id|pid|dir] [--all] [--force] [--wait] [--json]` で対象を特定してキャンセルできる
- [x] `README.md`・`HOWTO.md`・`docs/design/` が最新仕様に更新されている
- [x] `gofmt -s -w . && go vet ./...`、`go test -race ./...`、`CGO_ENABLED=0 go build ./cmd/reifu`、`reifu hook verify` がすべて成功する
