# 050: bare 親ディレクトリの状態管理・引き継ぎ・知見整理（`STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/`）

## 1. 背景・目的

仕様 033 の `reifu worktree sync-root` は bare 親ディレクトリ（`BareRoot`）直下に薄い入口ファイル・権限ガードレール・スキルリンクを展開する仕組みを提供しているが、複数ワークツリーを横断して作業・引き継ぎを行う際の軽量な現在地管理と完了後の知見整理の仕組みまでは規定していなかった。

本仕様では、bare 親ディレクトリ直下に以下の運用ドキュメント群とルールを組み込み、`reifu worktree sync-root` / `add` / `remove` で一貫して扱えるようにする。

- **`STATUS.md`（最大 80 行以内）**: Markdown テーブル形式でワークツリーごとの状態・現在地・残タスク・次の 1 手を可視化する。コンテキスト節約のため、作業開始時はまず `STATUS.md` のみを読み、作業の区切りごとに上書き更新する。
- **`HANDOFF.md`**: セッション・エージェント間の引き継ぎ用ドキュメント。直近の進捗、決定事項、要約・調査ログを記録し、ディレクトリ移動や AI エージェント切り替え時の記憶断絶を防ぐ。
- **完了時の後処理ルール（`knowledge/`・`INDEX.md`・`STATUS.md`）**: 親ディレクトリ側やタスク完了時に「知見を `knowledge/` 配下へ抽出 → `INDEX.md` を更新 → `STATUS.md` を完了状態に更新・処理」するルールを入口ファイルへ明記し、受け皿のひな形を用意する。

### In-Scope
- `reifu worktree sync-root` の入口ファイル（`AGENTS.md` / `CLAUDE.md` / `GEMINI.md` / `.agents/rules/reifu-agent.md`）文面を拡張し、開始時の `STATUS.md` 先読み、区切りごとの `STATUS.md`（最大 80 行以内）・`HANDOFF.md` 更新、完了時の後処理（`knowledge/` 抽出・`INDEX.md` 更新・`STATUS.md` 完了更新）を明記
- 既存の `sync-root` 入口ファイル（旧既定文面と完全一致するもの）を新文面へ安全に自動移行（ユーザー独自編集ファイルは従来どおり拒否して保護）
- `reifu worktree sync-root` で `BareRoot` 直下に `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge/` が未存在の場合のみ非破壊でひな形生成（既存ファイル・ディレクトリは上書きしない）
- `reifu worktree add` / `remove`（bare 構成かつ `BareRoot/STATUS.md` が存在する場合）で `STATUS.md` の Markdown テーブル行を自動同期（`add` で行の追加／再アクティブ化、`remove` で状態列を `完了` へ更新）
- `STATUS.md` が 80 行を超えた場合の `stderr` 警告（`--json` の `stdout` を汚染しない）
- JSON 出力モデルの拡張（`WorktreeSyncRootResult.CreatedDirs`、`WorktreeAddResult.StatusUpdated`、`WorktreeRemoveResult.StatusUpdated`。いずれも `omitempty` で後方互換維持）
- `reifu new` / `reifu init` が生成する `CORE.md` テンプレート（`internal/template/embedded/common/CORE.md.tmpl`）および `reifu` 自身の `CORE.md` へ、bare ワークツリー親の `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge/` 運用・完了時後処理ルールを追記（ワークツリー内から起動したエージェントおよび `reifu` で生成した全アプリにも一貫して適用する）
- 関連ドキュメント（`docs/specs/README.md`・`docs/design/data_modeling/04_cli_and_api.md`・`README.md`・`HOWTO.md`・`.agents/skills/reifu/SKILL.md`）の更新

### Out-of-Scope
- 通常リポジトリ（non-bare）での `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` ファイルの自動生成
- `STATUS.md` 内の完了行の自動削除・アーカイブ（情報欠損を防ぐため、80 行超過時は警告のみ出し整理はエージェント／ユーザーに委ねる）
- 新規 CLI サブコマンドの追加

---

## 2. 詳細仕様

### 2.1 `reifu worktree sync-root` の入口ファイルと移行

`internal/worktree/sync_root.go` の `rootInstruction` を以下の内容とする（トークン消費を抑えた簡潔な入口を維持）：

```markdown
# Git bare ワークツリー管理

このディレクトリは Git bare リポジトリとワークツリーをまとめる親ディレクトリです。

- **開始時**: コンテキスト節約のためまず `STATUS.md` のみを読み、必要に応じて `HANDOFF.md` や `INDEX.md` を参照してください。
- **作業対象**: 対象ワークツリーが決まったら、そのワークツリーの `CORE.md`・設定・スキルを正本として読んでください。変更作業は `reifu worktree add` で専用ワークツリーを作成して行い、`main/` は参照に使ってください。
- **区切り更新**: 作業の区切りごとに `STATUS.md`（最大80行以内）を上書き更新し、セッション・エージェント間の引き継ぎ事項（直近の進捗・決定事項・要約/調査ログ）は `HANDOFF.md` に記録してください。
- **完了時の後処理**: 親ディレクトリ側やタスクの完了時は以下を行ってください。
  1. 得られた知見を `knowledge/` 配下へ抽出する
  2. `INDEX.md` を更新する
  3. `STATUS.md` を完了状態に更新・処理する
```

- **既存入口ファイルの扱い**:
  - 未存在: `fsx.WriteNewFileAtomic` で新規作成し、`WrittenFiles` に含める。
  - 新 `rootInstruction` と一致: 変更なし。
  - 旧 `rootInstruction`（仕様 033 の既定文面）と一致: `fsx.WriteFileAtomic` で新 `rootInstruction` へ上書き更新し、`WrittenFiles` に含める。
  - 上記いずれにも一致しない（ユーザー独自編集）: 従来どおりエラーを返し上書きしない。

### 2.2 `reifu worktree sync-root` のひな形生成（非破壊）

`BareRoot` 直下の以下 4 項目について、パス境界・シンボリックリンク検査（`fsx.PathWithoutLinks`）を行ったうえで未存在時のみ生成する：

1. **`STATUS.md`**（未存在時のみ）:
   - `repo.Entries` の非 bare ワークツリーを初期行として Markdown テーブルを生成する。
   - 列構成: `| ワークツリー | ブランチ | 状態 | 現在地 | 残タスク | 次の1手 |`
   - 保護ブランチ（`isProtectedBranch` が真）の初期行は状態 `参照`・現在地 `基準ブランチ（直接編集しない）`・残タスク `-`・次の1手 `-`。
   - それ以外の非 bare ワークツリーの初期行は状態 `作業中`・現在地 `-`・残タスク `-`・次の1手 `-`（detached の場合、ブランチ列は `(detached)`）。
   - 既に通常ファイルとして存在する場合は上書きしない。シンボリックリンク・ディレクトリの場合はエラー。
2. **`HANDOFF.md`**（未存在時のみ）:
   - セクション `## 直近の進捗`・`## 決定事項`・`## 要約・調査ログ` を持つ最小ひな形を生成する。
   - 既に通常ファイルとして存在する場合は上書きしない。シンボリックリンク・ディレクトリの場合はエラー。
3. **`INDEX.md`**（未存在時のみ）:
   - `STATUS.md`・`HANDOFF.md` への基本リンクと `## 知見（`knowledge/`）` テーブル（`| ファイル | 概要 | 更新日 |`）を持つ最小ひな形を生成する。
   - 既に通常ファイルとして存在する場合は上書きしない。シンボリックリンク・ディレクトリの場合はエラー。
4. **`knowledge/`**（未存在時のみ）:
   - ディレクトリを `fsx.EnsureDirWithinRoot(repo.BareRoot, "knowledge")` で作成し、`WorktreeSyncRootResult.CreatedDirs` に `"knowledge"` を記録する。
   - 既に通常ディレクトリとして存在する場合は何もしない（`CreatedDirs` に含めない）。通常ファイルやシンボリックリンクの場合はエラー。

`--dry-run` 時はこれらファイル・ディレクトリおよび `.reifu.lock` を一切作成せず、実ランと同一の `WrittenFiles` / `CreatedDirs` / `LinkedSkills` を返す。

### 2.3 `reifu worktree add` / `remove` での `STATUS.md` 自動同期

- **適用条件**: `repo.BareRoot != ""` かつ `BareRoot/STATUS.md` が存在する場合のみ実行する（通常リポジトリ、および `STATUS.md` 未導入の bare 構成では何もしない）。
- **テーブル解析・更新（`internal/worktree/status_file.go`）**:
  - 最初の Markdown パイプテーブル（ヘッダ行＋セパレータ行 `| --- | ... |` を持ち、列数が 3 以上）を対象とする。
  - テーブルが見つからない独自書式の `STATUS.md` は書き換えずスキップする（`StatusUpdated: false`）。
  - セル比較時は前後空白とバッククォート（`` ` ``）を剥がして照合する。セル出力時は改行を空白化し `|` を `\|` にエスケープする。
  - **`add` 時（`upsertStatusRow`）**:
    - 1 列目がワークツリー名 `result.Name` と一致する行があれば、2 列目を `` `<branch>` `` に更新し、3 列目が `完了`・空・`-` の場合は `作業中` に更新する（4 列目以降のユーザー記入内容は保持）。
    - 一致する行がなければテーブル末尾に新行（`| `<name>` | `<branch>` | 作業中 | - | - | - |`、列数に応じて調整）を追記する。
  - **`remove` 時（`markStatusRemoved`）**:
    - 1 列目が `entry.Name` と一致する行（なければ 2 列目が `entry.Branch` と一致する行。ただし `entry.Branch != ""` のときのみ）を探す。
    - 見つかった場合、3 列目を `完了` に更新する。4 列目（現在地）が `-` または空のときのみ `ワークツリー削除済み` を補う（ユーザーが記入済みの現在地・残タスク・次の 1 手は保持）。
    - 見つからない場合は変更しない（`StatusUpdated: false`）。
- **排他・原子性・`--dry-run`**:
  - 実ランでは `fsx.WithFileLock(repo.BareRoot, ...)` で排他し、ロック内で `STATUS.md` を再読み込みして `fsx.WriteFileAtomic` で書き出す。
  - `--dry-run` 時はロック取得や書き込みを行わず、`STATUS.md` の内容から更新有無を判定して `StatusUpdated` に設定する。
- **80 行上限警告**:
  - `add` / `remove` で更新した `STATUS.md` の行数が 80 行を超えた場合、`Warnings`（CLI の `stderr`）へ警告を出力する（エラーにはしない。`--json` の `stdout` を汚さない）。

### 2.4 JSON 出力・CLI 表示の拡張

- `internal/model/worktree.go`:
  - `WorktreeSyncRootResult`: `CreatedDirs []string \`json:"created_dirs,omitempty"\`` を追加。
  - `WorktreeAddResult`: `StatusUpdated bool \`json:"status_updated,omitempty"\`` を追加。
  - `WorktreeRemoveResult`: `StatusUpdated bool \`json:"status_updated,omitempty"\`` を追加。
- `internal/app/worktree_cmd.go`:
  - `worktree sync-root`: `CreatedDirs` が 1 件以上ある場合、`Dirs: ...` を出力。
  - `worktree add` / `remove`: `StatusUpdated` が `true` の場合、通常出力へ `STATUS.md` の更新（`--dry-run` 時は更新予定）を明示し、`Warnings: c.Stderr` を渡す。

### 2.5 生成 `CORE.md` テンプレートと `reifu` 自身の `CORE.md`

ワークツリー内から起動したエージェント（`reifu` 自身および `reifu new` / `reifu init` で生成されたすべてのアプリ）でも同じ運用が機能するよう、以下を追記する：

- `internal/template/embedded/common/CORE.md.tmpl`:
  - §2「プロジェクト内完結」に、bare ワークツリー親の `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge/` の運用更新を例外として明記。
  - §3「自律実行における行動規範」に、bare ワークツリー親に `STATUS.md` 等がある場合の開始時 `STATUS.md` 先読み、区切りごとの `STATUS.md`（最大 80 行以内）・`HANDOFF.md` 更新、およびタスク完了時後処理（`knowledge/` 抽出 → `INDEX.md` 更新 → `STATUS.md` 完了更新）を追記。
- `CORE.md`（`reifu` 自身）: 同趣旨のルールを §4 へ追記。

### 2.6 セキュリティ制約

- `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge` はすべて `fsx.PathWithoutLinks(repo.BareRoot, ...)` でシンボリックリンク・親ディレクトリ脱出を拒否する。
- `STATUS.md` の読み込みは `os.Lstat` で通常ファイルかつサイズ上限（`maxStatusSize = 1 << 20` バイト）以内であることを確認し、`fsx.OpenRegular` で開く。
- ファイル書き込みは `fsx.WriteNewFileAtomic` / `fsx.WriteFileAtomic` を用い、改行は LF 統一・BOM なし UTF-8 とする。
- `--json` 出力時の `stdout` は単一 JSON のみとし、80 行超過警告等は必ず `stderr` へ出す。

---

## 3. 受け入れ基準

- [x] `reifu worktree sync-root` が `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` を未存在時のみ非破壊生成し、入口ファイルに開始時 `STATUS.md` 先読み・区切り更新・完了時後処理ルールを出力する（T1, T3, T5）
- [x] `reifu worktree sync-root` が旧既定の入口ファイルを新文面へ安全に自動更新し、ユーザー独自編集の入口ファイルや既存の `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` は保護する（T3）
- [x] `reifu worktree sync-root --dry-run` が一切書き込まず、実ランと一致する `WrittenFiles` / `CreatedDirs` / `LinkedSkills` を返す（T3, T5）
- [x] `reifu worktree add` / `remove` が bare 構成かつ `STATUS.md` 存在時にテーブル行を自動同期し（`add` で追加／再アクティブ化、`remove` で `完了` 更新）、既存メモ・独自書式・`--dry-run`・通常リポジトリで非破壊に振る舞う（T1, T4, T5）
- [x] `STATUS.md` が 80 行を超える場合に警告が `Warnings`（`stderr`）へ出力され、`--json` の `stdout` を汚染しない（T1, T4）
- [x] `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge` がシンボリックリンクや不正種別の場合に拒否される（T2, T3, T4）
- [x] `reifu new` / `reifu init` の生成 `CORE.md` テンプレート（全プリセット共通）および `reifu` 自身の `CORE.md` に、bare ワークツリー親の `STATUS.md`・`HANDOFF.md`・`INDEX.md`・`knowledge/` 運用および完了時後処理ルールが含まれている（T6）
- [x] `docs/specs/README.md`・`docs/design/data_modeling/04_cli_and_api.md`・`README.md`・`HOWTO.md`・`.agents/skills/reifu/SKILL.md` が最新仕様へ更新されている

---

## 4. テスト設計

| ID | 対象 | 置き場所 | テスト名 | 種別 |
| --- | --- | --- | --- | --- |
| T1 | `STATUS.md` 初期生成・`upsertStatusRow`・`markStatusRemoved`・セルエスケープ・独自書式スキップ・80 行超過判定 | `internal/worktree/status_file_test.go` | `TestRenderInitialStatus`, `TestUpsertStatusRow`, `TestMarkStatusRemoved`, `TestStatusLineCount` | Small |
| T2 | `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge` の種別不正・シンボリックリンク・サイズ超過拒否 | `internal/worktree/status_file_test.go` | `TestSyncStatusSecurityRejectsLinksAndOversize` | Small |
| T3 | `SyncRoot` のひな形生成・既存保持・旧入口ファイル自動移行・独自入口ファイル保護・`--dry-run` 一致・2 回目冪等性 | `internal/worktree/worktree_test.go` | `TestSyncRoot`, `TestSyncRootMigratesLegacyEntryAndPreservesDocs` | Medium |
| T4 | `Add` / `Remove` による `STATUS.md` 自動同期・`--dry-run` 非破壊・`STATUS.md` 未存在時スキップ・80 行超過警告 | `internal/worktree/worktree_test.go` | `TestAddAndRemoveSyncStatusFile` | Medium |
| T5 | CLI 結合（bare 構成で `sync-root` → `add` → `remove` の JSON 出力と `STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/` 生成・更新） | `cmd/reifu/worktree_test.go` | `TestWorktreeCLI` | Medium |
| T6 | 生成 `CORE.md` テンプレートのワークツリー親運用ルール（`STATUS.md` / `HANDOFF.md` / `INDEX.md` / `knowledge/`） | `internal/template/engine_test.go` | `TestCoreMDLayoutTemplate` | Small |

- **差し替えるもの**: すべてのテストで `t.TempDir()` と隔離 Git 環境変数を使い、実時間は待たない。
- **手動確認**: なし（すべて自動テストで検証可能）。
