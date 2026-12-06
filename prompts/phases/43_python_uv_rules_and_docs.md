# Phase 43: `python-uv` の Python の決まり・サブエージェント・文書（`docs/specs/034_python_uv_preset.md` Part 2/2）

## 1. 参照ドキュメント（実装前に必読）

* `CORE.md`（行動規範・ゼロ外部依存・UTF-8/LF・3 段階エスカレーション修復ループ・実時間待機テスト禁止）
* `docs/specs/034_python_uv_preset.md`（本フェーズ担当は §3.5 の neon-specialist / 委譲ルール・§3.7・§3.9、受け入れ基準 §4.2 と手動確認 §4.3）
* `docs/design/02_data_modeling.md`（`reifu preset apply` の説明）・`03_architecture.md`（ADR-027・ADR-028）
* `docs/lessons/spec_review.md`（「既存の挙動の保持」「生成する指示文」）
* Phase 42 で `python-uv` プリセットと `CORE.md` の Development commands を追加済み。
* 既存コード:
  * `internal/template/embedded/common/CORE.md.tmpl`（`## Development commands` の節）
  * `internal/template/embedded/common/neon-specialist.md.tmpl`・`subagent_rules.md.tmpl`
  * `internal/app/preset_apply.go`（`developmentSection`。変えない）
  * テスト: `internal/template/engine_test.go`（CORE.md・neon-specialist の検査）・`cmd/reifu/preset_apply_test.go`
* 文書: `README.md`・`HOWTO.md`

## 2. 今回の実装タスク

1. **Phase 42 の `CORE.md.tmpl` の回帰確認**:
   * `## Development commands` の節の中、コマンドの一覧（`[[ range .Commands ]]`）のあとに `[[ if eq .Preset "python-uv" ]]` で仕様 §3.3 の決まりが描画されることを確認する。見出しを付けるなら `###`（`preset apply` は次の `## ` までを節として取り出すため）。
   * 切り替え済みのプロジェクトでも読めるよう、初期化・開発依存の追加・マーカー登録・軽量テスト作成を Phase 1 にまとめる手順と、04 に D 節がない場合の最小要件・仕様 §3.4 への参照をこの節に置く。
   * 収集時に実行される場所と、処理を遅らせる先（`slow` テスト本体またはそのテスト専用の fixture）を明記する。対象ファイルを指定する例にも `-m "not slow"` を付ける。
   * 決まりの文は設定キー（`hooks.verify_command`・`workflow.verify_steps`）を指し、`reifu hook verify` と仕様 §3.2 の Test コマンドは内蔵プリセットの例として書く。
   * 他のプリセットの描画結果（空行を含む）が変わらないようにする（`[[ if ]]` の前後の改行に注意）。
2. **`neon-specialist.md.tmpl`・`subagent_rules.md.tmpl`** は各 `rust-cli` の分岐のあとに `[[ else if eq .Preset "python-uv" ]]` の分岐を足し、仕様 §3.5 の文言を入れる（説明・「あなたは Python の」・重点の 3 項目・検証とログ抑制・委譲トリガーの 2 と 3）。専門エージェントの対象ファイルの検証は仕様 §3.5 のコマンドを使う。
3. **文書**:
   * `README.md`: 内蔵プリセットの一覧に `python-uv` を足す。
   * `HOWTO.md` の `--preset`、`minimal` の Phase 0 の勧め、`step_timeout`（`python-uv` は 30 分）、フックが入るプリセットの一覧に `python-uv` を足す。「合うプリセットがない場合」の Python の例を外す。切り替え時の節の更新条件は仕様 §3.7 に合わせる。
   * HOWTO の `python-uv` 節に、内蔵プリセットの既定値 `network_access: true`、uv 0.8.0 以降の準備、§3.3 の Phase 1 のセットアップ一式と既存 `pyproject.toml` の分岐を記載する。`minimal` から切り替えた場合は、利用者が更新された Development commands から作成済みの Phase 1 に転記する。節が見つからなければ HOWTO の手順を使い、04 に D 節がなければ Development commands の最小要件または仕様 034 §3.4 を参照する。
   * `new` / `init` の `--strict` はプリセットの strict 一覧を `allow_commands` に展開する。`preset apply` は既存の限定リストも切り替え先の `["*"]` に置き換える。関連セッションを先に終了し、`synced: false` を含めて仕様 §3.7 の復元手順を案内する。同期成功と生成設定への反映を確認した後に再開する。エージェントの手順は `uv init --package --no-workspace --author-from none .`、および `--project .` で対象を指定する依存の追加・削除とロック更新を含める。`-m "not slow"` で軽量実行しても pytest は先に収集するため、重い処理は `slow` テスト本体またはそのテスト専用の fixture に遅らせる。軽量フックで使う `reifu-verify` と手動テスト専用の `slow` extra、ロックが古い場合の再解決、ビルド処理を軽く保つ要件、および仕様 §3.2 の Slow test コマンドを書く。書き込み可能な `UV_CACHE_DIR` を事前準備と実行で共通設定する手順も載せる。
   * HOWTO の保護範囲は仕様 §3.9 と ADR-028 に合わせる。新規作成時は Claude Code の `Read`・`Edit` に拒否が入り、起動位置ごとの適用範囲は §3.9 に従う。内蔵 Antigravity セッションではリテラルを `read_file` に変換する。シェルや Python 経由のアクセス、Gemini CLI・Codex には効かない。`.gitignore` の効果は未追跡のファイルの誤追加防止に限られ、スキャナーは認証用の二つの JSON をファイル名だけで拒否せず、`pyproject.toml` がない間はフックのスキャンも省略される。保護は合意済みの既存のファイルツールの範囲を説明する。切り替えで `deny_paths` は保持されるので、既存プロジェクトで Claude Code の拒否を使う場合は、必要なルート直下・ネスト用パターンを追記し `reifu sync` する。
4. **テスト**:
   * `internal/template/engine_test.go`:
     * `python-uv` の `CORE.md` の `## Development commands` から次の `## ` までの範囲に、`uv add`・`pip`（使わない旨）・`ruff format`・`@pytest.mark.slow`・`-m "not slow"`・`hooks.verify_command` が含まれること。他の 5 プリセットの `CORE.md` には `@pytest.mark.slow` が含まれないこと。
     * 同じ節に初期化コマンド、既存 `pyproject.toml` の分岐、04 に D 節がない場合の参照先、収集規約、`-m "not slow"` 付きの対象ファイル指定例が出ることも確認する。
     * neon-specialist のテーブルに `python-uv` のケースを足す（期待する語は `Python における`・`asyncio`・仕様 §3.5 の軽量検証コマンド。他スタックの `goroutine`・`` `go test ``・`TypeScript`・`cargo test` は出ないこと）。委譲ルール（`subagent_rules`）も `python-uv` で `Protocol` などの分岐の語が出て、他スタックの語が出ないこと。
   * `cmd/reifu/preset_apply_test.go` で `minimal` → `python-uv` → `go-cli` を確認する。Development commands にセットアップ・D 節がない場合の参照先・`@pytest.mark.slow`・収集規約が入り、次の切り替えで消える。利用者が追加したパターンを含む `deny_paths` と `sandbox` の保持を確認する。切り替え前に設定した限定 `allow_commands` が `["*"]` に置き換わることも確認する。`prompts/phase0.md`・作成済みの Phase 1・D 節がない 04 の内容を切り替え前後で比較する。
   * `preset apply --json` の同期衝突時に `synced: false` と正本・バックアップの状態を確認し、衝突の解消、限定リストの復元、再同期を経て生成設定に限定リストが入ることを確認する。
   * 同テストで `subagent init` 済みの現行 `CORE.md` 構成と旧 `AGENTS.md` 構成を使い、未編集の専門エージェント定義と委譲節が切り替え先向けに更新され、旧構成ではリンクが維持されることを確かめる。別ケースで利用者がカスタマイズした定義と委譲節の保持を確認する。本文の不変性は、Development commands と更新条件を満たす委譲節を除いた範囲で比較する。Go の自動テストは実際の `uv` を起動しない。
5. **チェックリスト更新**: `docs/specs/034_python_uv_preset.md` §4.2 の完了項目を `- [x]` にする（§4.3 の手動確認は触らない）。

## 3. テスト要件

* 上の 4 のとおり。すべて実時間待機なしで数秒以内に終わること。
* 既存のプリセットの CORE.md・neon-specialist の検査を弱めない。
* 仕様 §4.3 の手動確認では、ダミー wheel で軽量フックの依存分離、即時失敗する fixture で pytest の選別を確認する。依存方向テストは対象なし・規約準拠・違反ありで対照確認する。軽量テストに実モデル・GPU・通信・待機は使わない。

## 4. 完了条件

* 30 分枠の目安は実装 15 分、対象テスト 4 分、仕上げ検証とビルド 5 分、修正と再確認の予備 6 分とする。
* 実 uv と各エージェントの実機確認は仕様 §4.3 のとおりマージ前の別枠に置く。このフェーズの完了時は、実施者が使う手順と対象環境を示す。
* 対象テストは `go test ./internal/template/` と `go test ./cmd/reifu/ -run 'PresetApply'`。
* 対象テストの後に `reifu hook verify` を一度通す。フックを使えない場合は `gofmt -s -w .`、`go vet ./...`、`go test ./...`、`reifu scan` を順に実行する。`-v` と `-race` は付けない。
* ビルドは `CGO_ENABLED=0` で `go build -o <一時ディレクトリ内の出力パス> ./cmd/reifu` を使う。PowerShell では先に `$env:CGO_ENABLED = '0'` を設定し、出力名を `reifu.exe` にする。POSIX シェルでは `CGO_ENABLED=0` をコマンドの前に付ける。
* 一時ファイル・デバッグ出力を残さない。
* `prompts/phases/completed.json`・`.reifu/` 配下・このリポジトリ自身の `.reifu.jsonc` は書き換えない。
* コミットは実行環境が行うため、このフェーズでは自分でコミットしない。

## 5. 完了時の出力

* 変更・追加したファイルの一覧
* 各検証コマンドの結果
* 手動確認（仕様 §4.3）の手順の要約
