# 026_layered_architecture — デスクトップアプリと CLI を 3 層レイヤードにする

## 1. 背景・目的

作るプロジェクトの構成が、エージェントによってばらばらになる。ロジックがファイル・プロセス・UI と混ざると、テストで偽の実装に差し替えられず（025 の「実時間を待たない」も守りにくい）、直すときの影響も読みにくい。UI があるデスクトップアプリと CLI は、3 層レイヤードアーキテクチャ（UI 分離）に決める。

```text
Presentation（ui/）  →  Application/Domain（core/）  ←  Infrastructure（infra/）
```

## 2. スコープ

### In-Scope
* `AGENTS.md` のテンプレートの「3. 自律実行における行動規範」に 3 層の決まりを足す（全プリセット。UI があるデスクトップアプリと CLI に当てはめる）
* `docs/design/03_architecture.md` のテンプレートの「2. コンポーネント分割と依存方向」に、`go-cli`・`rust-cli`・`ts-electron` では 3 層の図・各層の役割・ディレクトリを書く。`minimal`・`ts-web` は今までの書き込み欄のままにし、コメントで決まりを示す
* `prompts/phase0.md`（03 の説明）と `prompts/review.md`（依存の向きを破っていないか）のテンプレート

### Out-of-Scope
* reifu 自身の構成（reifu は `internal/sysenv`・`internal/fsx` に環境依存を隔離する別の決まりで作られている）
* 既存のプロジェクトの書き換え（reifu はこれらのファイルを上書きしない）
* 依存の向きを機械で検査すること（リンターの設定など。必要になったら別に決める）
* `ts-web`（Web アプリは今回の対象外）

## 3. 詳細仕様

* **core/**: ユースケースとドメインのロジック。ファイル・プロセス・ネットワーク・時計・UI フレームワークに依存しない。外とのやり取りはインターフェースとして `core/` に定義し、テストは偽の実装で回す。
* **infra/**: `core/` のインターフェースの実装。`core/` に依存してよいが、Presentation には依存しない。
* **ui/（Presentation）**: CLI では引数の解釈・出力の整形・終了コード。Electron では Renderer と Preload のブリッジ。`infra/` を直接呼ばない。
* **エントリーポイント**（`cmd/<name>/main.go`・`src/main.rs`・Electron の Main プロセス `src/main/`）で `infra/` の実装を `core/` に渡して組み立てる。Electron の IPC ハンドラーは Main プロセスに置く。
* ディレクトリ: `go-cli` は `internal/ui`・`internal/core`・`internal/infra`、`rust-cli` は `src/ui`・`src/core`・`src/infra`、`ts-electron` は `src/ui`・`src/preload`・`src/core`・`src/infra`・`src/main`。

## 4. 受け入れ基準

- [x] 新しく作る `AGENTS.md` に 3 層の決まりが入り、`review.md` が依存の向きを確かめる（テスト）
- [x] `go-cli`・`rust-cli`・`ts-electron` の `03_architecture.md` に 3 層の図が入り、ほかのプリセットには入らない（テスト）
