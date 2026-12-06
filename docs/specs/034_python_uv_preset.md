# 034: Python プリセット `python-uv`（uv ＋ ruff ＋ pytest）

## 1. 背景・目的

内蔵プリセットは `minimal`・`go-cli`・`rust-cli`・`ts-web`・`ts-electron` の 5 つで、Python のプロジェクトは `minimal` から始めて検査のコマンドや権限を手で書く必要がある。汎用のツールから機械学習・音声処理（Whisper の LoRA など）まで、`reifu init --preset python-uv`（または `reifu new <dir> --preset python-uv`）の 1 コマンドで、Python の自律開発の環境を作れるようにする。

解決する課題:

* **検証フックが重くならない**: Claude Code の `Stop`・Gemini CLI の `AfterAgent` のフックは応答のたびに `reifu hook verify` を回す。実モデルのダウンロードや GPU を使うテストがそこで走ると、時間切れや GPU の取り合いになる。フックは軽量用に選んだ依存だけを同期し、静的検査と軽い単体テスト（`-m "not slow"`）を回す。重いテストは `@pytest.mark.slow` と手動で追加する依存に分ける。
* **機密ファイルへの誤アクセスを減らす**: `.env` 系と API の認証情報に使う `credentials.json`・`token.json` を既定の `deny_paths` に入れ、エージェントのファイルツールでの誤アクセスを抑える。適用範囲は §3.9 に定める。

## 2. スコープ

### In-Scope

* 内蔵プリセット `internal/template/embedded/presets/python-uv.jsonc` の追加（`reifu preset list` に `python-uv	builtin` が出る）。
* `python-uv` で描く `CORE.md` の Development commands の節に、Phase 1 の初期セットアップ、`uv`・`ruff` の使い方、`@pytest.mark.slow` による重いテストの分離と収集時の規約を入れる。
* `docs/design/04_architecture_rules.md` のテンプレートに「D. Python」の配置（§3）と依存の向きの検査（§5）を足す。`03_architecture.md` のテンプレートは `python-uv` で「D. Python」を指す。
* `minimal` の Phase 0 のプリセットの勧めに `python-uv` を足す。
* `neon-specialist`（`reifu subagent init`）と委譲ルールに `python-uv` 向けの分岐を足す。
* `reifu run` のネットワークの注意（`sandbox.network_access: false` のとき）の対象に `python-uv` を足す。
* `README.md`・`HOWTO.md`・`docs/design/01〜03` のプリセットの一覧の更新。

### Out-of-Scope

* `pip`・`poetry`・`conda`・`rye` など uv 以外の道具のプリセット。
* mypy・pyright などの型検査（必要ならプロジェクトで `workflow.verify_steps` に足す）。
* GPU・CUDA の環境の準備、モデルのダウンロードの仕組み、`slow` のテストを回すゲート（`workflow.gate_steps` は空のまま。重いテストは利用者が §3.2 の追加依存付きコマンドで回す）。
* 既存のプロジェクトの `docs/design/04_architecture_rules.md` の書き換え（生成済みの設計書は利用者のもの。新しい D 節は新しく作るプロジェクトから入る）。
* uv のキャッシュの場所（`UV_CACHE_DIR`）を reifu が設定すること。
* Go のコード（`internal/template/presets.go`）の一覧の変更。内蔵プリセットは `embedded/presets/*.jsonc` から自動で読むので、ファイルを置くだけで `preset list`・`init --preset`・`new --preset`・`preset apply`・`preset export` で使える。

## 3. 詳細仕様

### 3.1 初期要件と設計決定

初期要件は feature セッションの `request` に保存した。その後の別の対話で次の回答を確認した（2026-12-06）。

* 内蔵プリセットの既定値、検証方式、規約の配置 — 「既存の設定に合わせる」。`network_access: true`、`allow_commands: ["*"]` と `--strict` 用の許可一覧、`workflow.verify_steps`、`CORE.md` の規約を採用する。
* Python の 3 層構成の検査と専用サブエージェント規約 — 「両方を含める」。
* 機密ファイルの保護 — 「既存の保護範囲で進める」。Claude Code と Antigravity で現行の権限変換が扱う範囲を採用する。

| 初期要件 | 本仕様 | 理由 |
| :--- | :--- | :--- |
| プリセット名 `python`（目的の節） | `python-uv` | 初期要件の本文・ファイル名・コマンド例が `python-uv`。将来 uv 以外の Python のプリセットと区別できる。 |
| `allow_commands` に uv のコマンドを並べる | `allow_commands: ["*"]`、限定運用には `strict_allow_commands` を使う | Python の起動コマンドやプロジェクト固有の開発コマンドを追加の許可設定なしで使える既定を採る（ADR-005）。初期要件の限定運用には `new` / `init --strict` または §3.7 の復元手順を使う。`preset apply` は既存の限定リストも置き換える。 |
| `deny_commands: []` | 他の内蔵プリセットと同じ破壊系・reifu の管理系の拒否 | 全内蔵プリセットのテストが必須にしている。 |
| `network_access: false` | `true` | 既存の内蔵プリセットと同じ既定値で、初回の依存取得を可能にする（仕様 011）。既存プロジェクトを切り替えるときは、そのプロジェクトの設定値を維持する（§3.7）。 |
| `hooks.verify_command` にシェルの 1 行（`&&`・`||`・`1>&2`） | `"reifu hook verify"` ＋ `workflow.verify_steps` | シェルを通さずに OS 共通で動き、既存の機密スキャンと終了コードの契約を使う（仕様 010、スキップ条件は §3.8）。 |
| `deny_paths` でエージェントの誤アクセスを既定で遮断 | 既存の権限変換が扱うファイルツールを保護 | 誤操作への防御として、Claude Code のプロジェクト基準の拒否と、Antigravity のリテラルパス拒否を採る。全エージェントで OS レベルのアクセス制御を行うには、既存の設定変換とは別の隔離機構が要る（§3.9）。 |
| `agents.create_missing: true`、`links.targets: ["CLAUDE.md","GEMINI.md"]` | `create_missing: false`、`links.targets: []`、`gemini_context_file: "GEMINI.md"` | 仕様 032（入口のファイルを分け、`CORE.md` に行動規範を置く）。 |
| Python の決まりを `common/AGENTS.md.tmpl` に書く | `CORE.md` の Development commands の節に、`python-uv` のときだけ書く | `AGENTS.md` は今は Codex だけへの入口（仕様 032）で、全プリセット共通。Development commands の節は `preset apply` が描き直すので、`minimal` から切り替えたときにも入り、別のプリセットへ切り替えたときには消える。 |

### 3.2 `python-uv.jsonc` の内容

他の内蔵プリセット（`rust-cli.jsonc`）と同じ形で、次の値にする。

* `project`: `{"name": "", "preset": "python-uv"}`
* `agents`: `targets: ["claude","codex","gemini"]`・`create_missing: false`・`gemini_context_file: "GEMINI.md"`
* `links`: `{"mode": "auto", "targets": []}`
* `permissions.allow_commands`: `["*"]`
* `permissions.strict_allow_commands`:
  `"uv --version"`・`"uv init --package --no-workspace --author-from none ."`・`"uv sync --project .*"`・`"uv lock --project .*"`・`"uv add --project . --no-sync *"`・`"uv remove --project . --no-sync *"`・`"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff *"`・`"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest*"`・`"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python *"`・`"reifu version"`・`"reifu status*"`・`"reifu link --check"`・`"reifu hook verify"`
  * エージェントが Phase 1 の初期化と日常の依存管理・軽量検証を行えるようにする。記載順で引数を渡す。プリセット切り替え・重いテストの実行は利用者が担当する。この一覧はシェルの許可パターンで、pytest のマーカーや uv の依存構成を強制する機構ではない。
* `permissions.deny_commands`: `rust-cli.jsonc` と同じ一覧（`reifu codex trust*`・`reifu trust*`・`reifu limits clear*`・`reifu gate approve*`・`reifu preset apply*`・`reifu update*`・Git の破壊系・再帰削除）。
* `permissions.deny_paths`:
  `"/.env"`・`"/.env.*"`・`"/credentials.json"`・`"/token.json"`、各名前の `"/**/"` 付きパターン、および Antigravity 用の `".env"`・`"credentials.json"`・`"token.json"`（§3.9）。
* `sandbox`: `{"mode": "workspace-write", "approval_policy": "never", "network_access": true}`
* `hooks.verify_command`: `"reifu hook verify"`
* `workflow`:
  * `step_timeout`: `"30m"`
  * `stack`: `"Python（uv / ruff / pytest）"`
  * `linter`: `"ruff format --check / ruff check（uv run 経由）"`
  * `setup_note`（Phase 0 の補足に出る）: §3.3 の「Phase 1 の初期セットアップ」を要約し、Phase 0 の Step 3 で同じ作業単位として Phase 1 の計画に転記するよう指示する。Phase 0 の実行中は初期化を行わない。
  * `require_files`: `["pyproject.toml"]`
  * `commands`（`CORE.md` の Development commands に出る説明用。実行はしない）:
    * `Setup` — `uv lock --project .`
    * `Run` — `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python -m <package>`
    * `Format` — `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff format .`
    * `Lint` — `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff check .`
    * `Test` — `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m "not slow"`
    * `Slow test` — `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify --extra slow pytest -m slow`（`slow` extra を定義したプロジェクトのみ）
  * `verify_steps`（シェルを通さずに順に実行）:
    * `["uv", "run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify", "ruff", "format", "--check", "."]`
    * `["uv", "run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify", "ruff", "check", "."]`
    * `["uv", "run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify", "pytest", "-m", "not slow"]`
  * `gitignore`: `.venv/`・`__pycache__/`・`*.py[cod]`・`.pytest_cache/`・`.ruff_cache/`・`*.egg-info/`・`dist/`・`.coverage`・`htmlcov/`・`credentials.json`・`token.json`
  * `gate_steps` は持たない（空）。

フックの同期対象はプロジェクト本体と通常依存、明示した `[dependency-groups].reifu-verify` とそれらの推移依存に限定する。`--no-default-groups` で既存の既定グループから独立し、`--isolated` により各コマンドは新しい一時環境を使う。`UV_PROJECT_ENVIRONMENT` が共有環境を指していても、フックと起動確認はその環境を同期しない。実モデル・GPU 等の手動専用依存は `[project.optional-dependencies].slow` に置く。`--project .` でフックの cwd を対象に指定し、継承した `UV_PROJECT` に優先する。検証の `--no-env-file` は uv 自身による環境ファイルの読み込みを止める。`--locked` はロックの書き換えを防ぐ。ロックが古い場合は extra を含めて再解決やメタデータ取得が起こり得るため、変更後はフックの前に利用者がロックを更新する。プロジェクトのビルドバックエンドと、軽量環境で同期する依存のビルド依存にも、モデル取得や GPU 初期化のような重い処理を含めない。[uv の既定依存グループ](https://docs.astral.sh/uv/concepts/projects/dependencies/#default-groups) · [uv run のオプション](https://docs.astral.sh/uv/reference/cli/#uv-run)

### 3.3 `CORE.md` の Python の決まり（`python-uv` のときだけ）

uv 0.8.0 以降を対応対象とする。セットアップは `uv --version` で確認してから始める。[uv 0.8.0 の CLI リファレンス](https://raw.githubusercontent.com/astral-sh/uv/0.8.0/docs/reference/cli.md)

`common/CORE.md.tmpl` の `## Development commands` の節の中（コマンドの一覧のあと。次の `## ` の見出しより前）に、`[[ if eq .Preset "python-uv" ]]` で次の決まりを描く。節の外に置かない（`preset apply` は Development commands の節だけを描き直すため）。

* **uv に統一する**: 依存の追加・削除は `uv add --project . --no-sync` / `uv remove --project . --no-sync`、実行は `uv run` を使う。`pip install`・`python -m pip`・`venv` の手作り・`requirements.txt` の手書きをしない。`.venv/` はコミットせず、`uv.lock` と使用する `.python-version` はコミットする。
* **Phase 1 の初期セットアップ**: 以下を同じ作業単位で行う。`pyproject.toml` ができた時点で `workflow.require_files` によるスキップが解除される。
  1. この手順の対象は独立した uv プロジェクト。`pyproject.toml` の有無にかかわらず、初期化、`preset apply`、依存追加、ロック更新、最初のフック起動の前に、対象と祖先の `[tool.uv.workspace]`、`members`、`exclude` を確認する。対象が共有ワークスペースのルートまたはメンバーならそこで止め、独立した配置になるまで手順を実行しない。独立していて `pyproject.toml` がなければ `uv init --package --no-workspace --author-from none .`。既存ファイルがあれば再初期化せず、不足分だけを追記する。
  2. `uv add --project . --no-sync --group reifu-verify ruff pytest` で軽量用のツールを登録する。既にグループにあるものは再追加しない。他のグループで管理しているツールは既存のバージョン条件・ソース指定を引き継いで参照または登録し、`[tool.uv].default-groups` と既存グループの用途を維持する。`dev` が既定から外れていてもフックは `reifu-verify` を明示して使う。軽いテスト固有の依存もこのグループに入れる。通常依存と軽量用グループの推移依存に、手動テスト専用の依存を入れない。切り替え元の通常依存に重いパッケージがあれば用途を確認し、手動テスト専用のものを `slow` extra に移す。通常の起動にも必要な重い依存が残る構成では、利用者が検証対象の分離や `workflow.verify_steps` の調整を行ってから軽量フックを使う。
  3. `uv init --package` が生成したパッケージには `src/<package>/__main__.py` を追加し、既存の `main` を呼ぶ薄い入口にする。既存プロジェクトではパッケージ化の有無と起動入口を維持する。ルートの `main.py` で起動する構成は、既存の起動入口をそのまま使う。pytest に `"slow: 実モデル・GPU・ネットワーク・長時間のテスト"` を登録し、`tests/test_architecture.py` を作る。
  4. Setup の `uv lock --project .` でロックを作る。隔離実行は毎回 uv のキャッシュに環境を作る。既定設定でキャッシュに書けないセッションでは、利用者が事前準備前に `UV_CACHE_DIR` をそのセッションで書き込めるパス（例 `プロジェクトルート/.reifu/uv-cache` の絶対パス）に設定し、事前準備と実行に同じ値を引き継ぐ。既存設定や利用者の変更で Codex のネットワークを無効にしている場合は、ネットワークを使える実行環境で同じ隔離コマンドを一度動かしてキャッシュを準備するか、`reifu sandbox network on` で取得を許可する。ロックや依存定義を変更したら、フックの前にロックを更新する。新規パッケージは Run の `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python -m <package>`、既存プロジェクトは既存の起動コマンドで正常終了を確認し、検証フックを通す。非パッケージ型なら同じ uv 引数に続けて `python main.py` を実行できる。
* **依存方向テストの参照先**: `docs/design/04_architecture_rules.md` §5「D. Python」を使う。D 節がない場合は、ルートを基準に同節の Core・CLI を探索し、標準ライブラリの `ast` で禁止 import と呼び出しを検査する。探索結果 0 件で失敗させ、`slow` を付けない。配置、別名と相対 import の扱い、禁止対象の詳細は reifu の [仕様 034](https://github.com/withnic/reifu/blob/main/docs/specs/034_python_uv_preset.md) §3.4 を参照する。
* **ruff で整える**: Format / Lint のコマンドを通す。Ruff の修正可能な指摘には `--fix` を使う。設定は `pyproject.toml` の `[tool.ruff]` に置き、検査を緩めて通さない。
* **重いテストは `slow` に分ける**: 実モデルのダウンロード・GPU・外部ネットワーク・数秒を超える処理を使うテストには `@pytest.mark.slow` を付ける。内蔵プリセットの `hooks.verify_command` は `reifu hook verify` で、`workflow.verify_steps` の uv 引数で同期を限定し、pytest の `-m "not slow"` で実行対象を絞る。依存を使う `slow` テストは、利用者が `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify --extra slow pytest -m slow` で回す。`slow` extra を持たない場合は `--extra slow` を省く。単体テストではモデル・GPU・ネットワークを小さな偽物やモックに差し替える。
* **収集を軽く保つ**: pytest はテストモジュールや `conftest.py` を読み込んでから `-m` で項目を選別する。重い import・モデル読み込み・GPU 初期化・通信や待機は、`slow` のテスト本体か、そのテストだけが明示的に使う fixture の本体まで遅らせる。モジュール直下、`conftest.py` のトップレベル、収集フック、共通の `autouse` fixture には置かない。[pytest の収集フック](https://docs.pytest.org/en/stable/reference/reference.html#pytest.hookspec.pytest_collection_modifyitems)
* **詳細出力を付けない**: `pytest` に `-v` を付けない。まず変更したモジュールの軽いテスト（例 `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m "not slow" tests/test_x.py`）を回す。

※ 決め打ちの値ではなく設定キー（`hooks.verify_command`・`workflow.verify_steps`）を指し、内蔵プリセットの値は例として書く（`docs/lessons/spec_review.md`「生成する指示文」）。

### 3.4 `04_architecture_rules.md` のテンプレート（全プリセット共通で描かれる）

* 冒頭の言語の列挙（`Go / Rust / TypeScript`）に Python を足す。§4 の 1（各言語の定石の列挙）に「Python の `src/<package>/` ＋ `__main__.py`」を足す。
* §3 に「### D. Python（CLI / ツール / 機械学習 共通）」を足す。uv の `src` レイアウト（`uv init --package --no-workspace --author-from none .`）を採り、次の配置にする。

  ```text
  project-root/
  ├── src/
  │   └── <package>/
  │       ├── __init__.py
  │       ├── __main__.py        # 【1層目・入口】起動・依存の組み立てのみ（python -m <package>）
  │       ├── cli/               # 【1層目】argparse / typer 等のコマンド定義・出力整形
  │       ├── features/
  │       │   └── <feature_a>/
  │       │       ├── __init__.py
  │       │       ├── service.py     # 【2層目】ビジネスロジック（単体テストの主対象）
  │       │       ├── repository.py  # 【3層目】ファイル・DB・外部API・モデルの読み込み
  │       │       └── model.py       # dataclass / TypedDict 等のドメインデータ
  │       └── shared/            # 全機能共通の基盤（config, logger 等）
  ├── tests/                     # pytest（重いテストは @pytest.mark.slow）
  ├── pyproject.toml
  └── uv.lock
  ```

  Python 固有ルール: 機械学習のモデル・推論ライブラリ（`torch`・`transformers` など）の読み込みは Infra（`repository.py`）に置き、Core にはテンソルや配列を受け取る純粋な処理だけを置く（Core の単体テストをモデルなしで回すため）。
* §5 に「### D. Python — `tests/test_architecture.py`（標準ライブラリの `ast` を使い、`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m "not slow" tests/test_architecture.py` で回る）」を足す。
  * プロジェクトルートは `Path(__file__).resolve().parents[1]` で求める。新規プロジェクトのパッケージルートは `src/<package>/`。既存の異なる配置ではテスト内にルートからの相対パスを明示する。パッケージ配下の `features/*/service.py`・`features/*/model.py`・`core/**/*.py` を Core、`cli/**/*.py` を CLI として調べる。パッケージルートがなくても、Core と CLI の検査対象が合計 0 件でも失敗させる。使っていない層のディレクトリは省略できる。
  * Core の禁止 import は `os`・`sys`・`subprocess`・`pathlib`・`shutil`・`io`・`socket`・`http`・`urllib`・`sqlite3`・`requests`・`httpx`・`argparse`・`click`・`typer`・`importlib`・`torch`・`transformers` と各サブモジュール、およびプロジェクト内の `cli` と各機能の `repository.py`。CLI では `sqlite3`・`subprocess` と各サブモジュールの直接 import を禁止する。
  * AST の `Import` と `ImportFrom` を全スコープで調べ、`as` で付けた別名にかかわらず元の名前を照合する。相対 import は対象ファイルのパッケージと `level` から解決する。`from . import repository as repo`、`from ..feature_b.repository import load`、`from <package>.features.feature_a import repository` も検出対象とする。Core では組み込みの `print(...)`・`open(...)`・`__import__(...)` の直接呼び出しも禁止する。推移 import や実行時の間接参照は対象外とする。
  * 違反時はルート相対パス・行番号・禁止対象を報告する。このテストには `slow` を付けない。Phase 1 の最小構成では規約に沿った Core を少なくとも 1 ファイル置く。

### 3.5 その他のテンプレート

* `docs/03_architecture.md.tmpl` §2: `python-uv` のとき「配置は規約の「D. Python」。」、`minimal` など他の場合の文言を「規約の A〜D」にする。
* `prompts/phase0.md.tmpl`（`minimal` だけに出るプリセットの勧め）: 「`python-uv` — Python（uv / ruff / pytest）のツール・機械学習」の 1 行を `rust-cli` の行のあとに足す。
* `common/neon-specialist.md.tmpl`・`common/subagent_rules.md.tmpl`: `rust-cli` の分岐のあとに `python-uv` の分岐を足す。
  * neon-specialist の説明: 「Python における複雑な設計変更、2回連続で失敗したテストの根本原因解析、および非同期・並行処理（asyncio・threading・multiprocessing）のバグ修正を担当する専門エージェント」。重点: `asyncio` のタスクの取り消し・待ち忘れ、スレッド・プロセスの競合とデッドロック、可変の既定引数・循環 import、3 層依存の違反（Core への I/O・モデルの読み込みの混入）。検証: `uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m "not slow" <対象のテストファイル>`（`-v` なし）。全体テストと `ruff` は親エージェントに任せる。
  * 委譲ルール: 公開インターフェース（Python の公開関数・クラス・`Protocol`・パッケージ境界のシグネチャ）、難解なバグ（`asyncio` のタスク・スレッドのデッドロック、原因の分からない型・import のエラー）。

### 3.6 `reifu run` のネットワークの注意

`internal/app/run_cmd.go` の注意の対象（`go-cli`・`rust-cli`・`ts-web`・`ts-electron`）に `python-uv` を足す。文言は変えない。

### 3.7 互換性・既存データへの影響

* `.reifu.jsonc`・`.reifu.state.json` の形は変えない。新しいキーはない。
* `reifu preset apply python-uv` は `project.preset`・`allow_commands`・`strict_allow_commands`・`hooks`・`workflow` を切り替え、`deny_commands` を合わせる。`deny_paths` と `sandbox` は既存の値を保持する。切り替え前の `allow_commands` が `--strict` 由来または手書きの限定リストでも、内蔵 `python-uv` への切り替えで `["*"]` に置き換わる。限定運用を続ける利用者は、関連するエージェントのセッションを先に終了し、`--dry-run` で更新キーを確認して既存リストを控える。適用は正本に新しい値を書いてから同期する。`--json` の `synced: false` も含めて正本を確認し、必要な Python コマンドを含む限定リストを `.reifu.jsonc` に戻す。ドリフトや衝突を解消し、`reifu sync` の成功と生成設定への反映を確認してからセッションを再開する。元の設定は `.reifu.jsonc.bak` でも確認できる。`.gitignore` と対象の未編集プロンプトは従来どおり更新する（設計 02 のコマンド表を参照）。
* Development commands は `CORE.md` にある節を置き換える。そこに節がなく `AGENTS.md` にある旧構成ではその節を置き換え、従来どおりリンクを張り直す。切り替え先の描画から節を取り出せない場合はスキップする。`subagent init` 済みの `neon-specialist` 定義と委譲節は、それぞれが切り替え前のプリセットの描画と一致するときに更新し、カスタマイズ済みのものは保持する。委譲節の更新先は `CORE.md`、ファイルがない旧構成では `AGENTS.md` とする。
* `preset apply` の更新対象に `prompts/phase0.md`、作成済みの実装フェーズ、利用者の設計書 04 は含まれない。`minimal` から切り替えた利用者は、切り替えで更新された Development commands の初期セットアップを Phase 1 のタスクに追記してから実行する。該当節が見つからない場合は reifu の HOWTO の `python-uv` 節を使う。04 に D 節がなければ Development commands の最小要件と本仕様 §3.4 を参照する。これらの手順を HOWTO にも載せる。
* 利用者が `os.UserConfigDir()/reifu/presets/python-uv.jsonc` のカスタムプリセットを置いていれば、既存の仕組みどおりそちらが優先される（`custom (overrides builtin)`）。

### 3.8 エッジケース

* `pyproject.toml` がない間は `reifu hook verify` が機密スキャン・検証ステップの前に Exit 0 で戻り、stdout は空に保つ（既存の `require_files` の挙動）。ルート外を指す `pyproject.toml` は既存のパス検証で拒否する。
* `-m "not slow"` で実行対象のテストが 0 件だと pytest は Exit 5 を返し、reifu は Exit 2 を返す。Phase 1 の依存方向テストで 0 件を防ぐ。
* `uv` が起動できない場合も reifu は Exit 2 を返す。どのステップの失敗でも、後続ステップを起動せず、診断と子プロセスの出力を stderr に流し、stdout は空に保つ。
* 検証の `uv run --isolated` は一時環境に §3.2 の依存を同期する。新規作成時は Codex のネットワークを既定で許可する。通信を無効に設定した環境の事前同期は §3.3 を参照する。

* `python-uv` の `hook verify` で `uv run` の `--locked` ステップを実行する場合、空でない `UV_NO_SYNC` が継承されていれば uv の起動前に Exit 2 とする。診断は変数名と解除方法を stderr に出し、値は表示しない。stdout は空に保つ。他プリセットの検証と `--locked` を使わないカスタム手順にはこの条件を適用しない。

### 3.9 セキュリティ制約

* 検証の手順はシェルを通さずに引数の配列で実行する（`-m "not slow"` の空白を含む値も 1 つの引数として渡る）。インジェクションの余地を増やさない。
* Claude Code には `reifu sync` で `.claude/settings.json` の `Read` と `Edit` の拒否を設定する。4 種の名前それぞれに設定元基準の `/名前` と `/**/名前` を入れ、作業ディレクトリ基準のパターンだけに頼らない。通常はプロジェクトルートを主作業ディレクトリにして起動する。サブディレクトリを主作業ディレクトリにする場合は、生成設定のコピーをプロジェクトルート直下に置いて、`claude --settings <コピーの絶対パス> --add-dir <ルートの絶対パス>` で渡す。プロジェクト設定の先頭 `/` は主作業ディレクトリ、`--settings` で渡したファイルではそのファイルの親に基準を固定する。サブディレクトリから設定の明示指定なしで起動した場合、ルート全体への適用は保証しない。受け入れ基準は組み込みの `Read`・`Edit`・`Write` のファイル I/O とする。シェルが解析できる一部の操作にも適用され得るが、Python サブプロセス等の間接アクセスは対象外とする。[Claude Code のパス規則](https://code.claude.com/docs/en/permissions#read-and-edit)
* 内蔵 `agy` を実装・レビュー担当に選ぶと、既存の変換がリテラルを一時セッション設定の `read_file(<path>)` の拒否にし、同じパスの `write_file` も拒否する。`.env`・`credentials.json`・`token.json` のルート相対リテラルをこの経路用に含める。Claude Code 用の先頭 `/` を持つリテラルもそのまま変換されるが、agy でプロジェクトルート基準としては扱わない。`*`・`?` を含む規則は変換されず、`.env.*` や任意階層の同名ファイルは既定の保護範囲外。シェル、カスタムの agy 起動定義、Gemini CLI・Codex への `deny_paths` の変換も適用範囲外とする。
* `preset apply` では `deny_paths` を保持する。切り替え先の保護を追加する場合は、利用者が §3.2 のパターンを既存の値に追記して `reifu sync` し、次の内蔵 agy セッションでも新しい正本が使われる。
* `.gitignore` は未追跡ファイルの誤追加を防ぐために使う。追跡済みのファイルは対象外で、スキャナーは `credentials.json`・`token.json` をファイル名だけでは拒否しない。`pyproject.toml` がない間はフックがスキャン前に戻る。
* この既定は各ファイルツールでの誤操作への防御として採用する。初期要件にあるエージェントの誤アクセス遮断のうち、ファイルツールの範囲は上記のとおりで、全エージェント・全アクセス経路の遮断は仕様の対象外とする。strict の一覧に `uv pip *`・`pip *` は含めない。破壊系の `deny_commands` は他の内蔵プリセットと同じ。

## 4. 受け入れ基準

### 4.1 プリセットと実行（Phase 42）

- [x] `reifu preset list` に `python-uv	builtin` が出て、内蔵プリセットは 6 つになる。
- [x] `Presets.Load("python-uv")` が成功し、検査（`Validate`）に通る。描いた `.reifu.jsonc` も読み直して検査に通り、`strict_allow_commands` を含まない。
- [x] `python-uv` の `allow_commands` は `["*"]`、`network_access` は `true`、`step_timeout` は `30m`、`gate_steps` は空、`deny_commands` に他の内蔵プリセットと同じ必須の拒否が入る。
- [x] §3.2 の `deny_paths` を同期すると `.claude/settings.json` の `permissions.deny` に全パターンの `Read(...)` と `Edit(...)` が出る。内蔵 agy の変換ではルート相対の 3 リテラルが `read_file(...)` の拒否に入り、glob が入らない。Claude Code での実効性は §4.3 で確認する。
- [x] `workflow.verify_steps` が §3.2 の 3 つで、`hooks.verify_command` が `reifu hook verify`。`new` / `init` の `--strict` で §3.2 の一覧を `allow_commands` に展開する。初期化・依存の追加と削除・軽量検証のコマンドが入り、`pip`・`uv pip` は入らない。
- [x] `.gitignore` に `.venv/`・`__pycache__/`・`.pytest_cache/`・`.ruff_cache/`・`credentials.json`・`token.json` が入る。
- [x] `python-uv` の `docs/design/03_architecture.md` が「D. Python」を指す。全プリセットの `04_architecture_rules.md` に「### D. Python」と `tests/test_architecture.py` の検査の説明が入る。
- [x] `minimal` の Phase 0 の Step 1 に「`python-uv` — Python」の勧めが出て、他のプリセットには出ない。`python-uv` の Phase 0 では `setup_note` が Phase 1 への転記、`--no-workspace`、既存 `pyproject.toml` の分岐を案内する。
- [x] `python-uv` の `CORE.md`・`prompts/phase0.md`・`prompts/add_feature.md`・`03_architecture.md` に、他のスタックの語（`npm init`・`package.json`・`TypeScript`・`go mod`・`go.mod`・`gofmt`・`Cargo.toml`・`cargo `）が出ない。
- [x] `sandbox.network_access: false` の `python-uv` のプロジェクトで `reifu run`（dry-run を含む）が既存と同じネットワークの注意を stderr に出す。
- [x] 一時ディレクトリの `PATH` 先頭に Windows では `uv.exe`、POSIX では実行可能な `uv` の即時終了スタブを置く。生成した `.reifu.jsonc` のまま `pyproject.toml` を置いて `hook verify` を実行し、全ステップの argv が §3.2 どおりで `not slow` が一引数であること、実行順、各ステップの cwd がプロジェクトルートであること、Exit 0、空の stdout を確認する。
- [x] `python-uv` の `hook verify` は `pyproject.toml` なしで Exit 0、`uv` の起動失敗と pytest の Exit 5 で Exit 2。スキップ時はステップを実行せず、失敗時は後続ステップを起動せず、いずれも stdout は空。テスト用実行ファイルの即時応答で確かめ、実際の `uv` を起動しない。

- [x] 一時 Git リポジトリにスキャナーが検出するダミーを置き、`pyproject.toml` がなければ Exit 0、追加すると機密スキャンで Exit 2 となることを確認する。両方とも uv の起動記録は空。リンクを作れる環境ではルート外を指す `pyproject.toml` も同じく uv の起動前に拒否されることを確認する。

- [x] `python-uv` の `uv run --locked` を含む手順で `UV_NO_SYNC` を指定すると Exit 2 になり、診断に設定値が出ず、ステップは起動しない。他プリセットの環境継承は従来どおり。
- [x] Phase 42 の成果物だけで、切り替え後の `CORE.md` に §3.3 のセットアップ手順が出る。`minimal` からの適用でその節が更新されることを CLI テストで確認する。

### 4.2 生成する決まりと文書（Phase 43）

- [x] `python-uv` の `CORE.md` の `## Development commands` の節の中に、`uv` への統一（`pip` を使わない）・`ruff`・`@pytest.mark.slow`・`-m "not slow"` の決まりが出る。他のプリセットの `CORE.md` には出ない。
- [x] Python の決まりは設定キー（`hooks.verify_command`・`workflow.verify_steps`）を指し、内蔵プリセットの値を例として書く。
- [x] `minimal` → `python-uv` → `go-cli` で Development commands に Phase 1 のセットアップ・04 の D 節がない場合の参照先・収集時の規約が入り、切り替え後に消える。現行の `CORE.md` と旧 `AGENTS.md` 構成で確認する。`phase0.md`・既存フェーズ・04・既存の `deny_paths` と `sandbox` は切り替え前後で保持する。既存の `allow_commands` を `["uv sync","reifu hook verify"]` のような限定リストにして、`preset apply python-uv` で正本の値が `["*"]` に置き換わることを確認する。
- [x] `preset apply --json` の同期を意図的に衝突で失敗させ、`synced: false`、切り替え済みの正本、バックアップを確認する。衝突解消と限定リストの復元後に `reifu sync` が成功し、生成設定に限定リストが反映されることを確認する。
- [x] `subagent init` 済みの場合は、前の描画と一致する定義・委譲節が切り替わり、編集済みの定義・委譲節と、更新対象節以外の本文が保持される。
- [x] `reifu subagent init` で描く `python-uv` の `neon-specialist` が「Python における」・`asyncio`・`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m "not slow"` を含み、`goroutine`・`` `go test ``・`TypeScript`・`cargo test` を含まない。委譲ルールも `python-uv` の分岐を使う。
- [x] `README.md`・`HOWTO.md` の内蔵プリセットの一覧・フックの説明・`step_timeout` の既定の説明に `python-uv` が入る。HOWTO に Phase 1 の起動確認と依存の配置、ネットワークを無効にした場合の事前同期、切り替え後の手順と限定リストの復元、pytest の収集時の規約、§3.9 の適用範囲を載せる。

### 4.3 手動確認

フェーズ 42・43 では Go の自動検査と手動手順の整備までを行う。実 uv はマージ前にリポジトリの管理者が別枠で確認する。対象は Windows（PowerShell、ネイティブ版 uv）、WSL2（Ubuntu、Linux 版 uv、WSL 側のファイルシステム）、macOS、Linux（WSL 外）で、ケースは新規作成・起動・軽量フックと依存分離。各環境の OS と uv のバージョン、結果を記録する。既存プロジェクトへの切り替え、ワークスペース、依存方向、Claude Code の確認は実行可能な 1 環境で行い、実行環境を記録する。未実施の環境には未検証と記録する。

- [ ] 実 uv で `reifu new sample --preset python-uv --strict` → Phase 0 → Phase 1 を回す。Phase 0 が Phase 1 の同じ作業単位に転記し、Phase 1 の完了時に `src/<package>/__main__.py` があり、Run コマンドで起動して Exit 0 になる。 `reifu hook verify` の Ruff 2 ステップと pytest も通る。
- [ ] Phase 0 と Phase 1 の計画が作成済みで 04 に D 節がない `minimal` プロジェクトを `python-uv` に切り替える。`[tool.uv].default-groups = ["ci"]` の既存 `pyproject.toml` に `dev`、`ci` と既存依存を用意する。§3.3・§3.7 の手順で再初期化せずセットアップし、既存のグループ設定と依存を比較する。ルートの `main.py` を使う非パッケージ型も用意し、既存の起動コマンドのまま正常終了し、フックの Ruff と pytest が使えることを確認する。
- [ ] 親に uv ワークスペースがあり、親の `exclude` で事前に除外した子ディレクトリで独立プロジェクトをセットアップする。`uv init --package --no-workspace --author-from none .` と後続の依存追加で、親の `pyproject.toml`・`uv.lock` が変わらず、子に `uv.lock` ができることを確認する。[uv init の `--no-workspace`](https://docs.astral.sh/uv/reference/cli/#uv-init--no-workspace) · [uv ワークスペースの除外設定](https://docs.astral.sh/uv/concepts/projects/workspaces/)
- [ ] 親ワークスペースに所属する既存の子を用意し、§3.3 の事前確認で切り替えとセットアップを中止する。親の `pyproject.toml` と `uv.lock` の内容が保持されることを確認する。
- [ ] uv 0.8.0 を対応下限として引数を実行できることを確認する。ロックがない場合と古い場合はフックが Exit 2 となり、ロックを作成・更新しない。古いロックの判定に再解決やメタデータ取得が起こり得ることを記録する。別プロジェクトを `UV_PROJECT` に設定し、新規初期化、依存の追加・削除、ロック更新、フックを通して別プロジェクトの設定とロックが変わらないことを確認する。ダミーの Git 著者情報を設定し、初期化結果の `authors` に転記されないことも確認する。ダミー値だけを含むファイルを `UV_ENV_FILE` に設定しても、値が検証プロセスと診断に現れないこと、さらにロックを欠いた環境で `UV_NO_SYNC` を設定すると Exit 2 でロックが作られず、後続ステップが動かないことを確認する。各環境で小さな依存を使い、初回とキャッシュ準備後のフック所要時間を記録する。マージ前の実機確認では Claude Code の `Stop` と Gemini CLI の `AfterAgent` を実際に起動し、各エージェントのフック制限内に両方の条件で完走するか確認する。`workflow.step_timeout` はフックの制限時間とは別に記録する。
- [ ] 依存同期の対照として、インストールを識別できるローカルのダミー wheel を `slow` extra のみに置く。軽いテスト本体から `importlib.metadata` を呼び、同じ隔離環境でダミーの配布物が見つからないことを確認する。既定グループに置いた別のダミーも同様に確認し、`--extra slow` を付けた別の隔離実行では最初の配布物が見つかることを確認する。別途、一時ディレクトリに作った対照環境を `UV_PROJECT_ENVIRONMENT` に指定してフックを再実行し、その環境のダミー依存とファイルが保持されることを確認する。実モデル・GPU 依存は使わない。
- [ ] 軽いテストと、`pytest.fail(...)` で即時失敗する fixture を明示的に使う `slow` テストを同じテストモジュールに置く。fixture は `conftest.py` に定義する。検証フックと §3.2 の Test に対象ファイルを渡した実行で軽いテストだけが通り、Slow test の対照実行でダミーが呼ばれて失敗することを確認する。
- [ ] 依存方向テストを無印で実行し、まず検査対象 0 件で失敗することを確認する。規約に沿った小さな `service.py`（例 `from dataclasses import dataclass`）と `cli/commands.py`（例 `import argparse`）を置くと通る。同じ配置に `import torch as t`、`from . import repository as repo`、CLI の `import sqlite3 as db` を一件ずつ入れ、§3.4 の違反としてパス・行番号を出して即時に失敗することを確認する。ダミーの repository を置き、禁止ライブラリの実インストール・import は不要とする。対象指定コマンドとフックからも失敗を確認し、違反を外すと通る。
- [ ] Claude Code のダミープロジェクトでルート直下・`a/b/` の双方に `.env`・`.env.test`・`credentials.json`・`token.json` を用意し、通常の権限モードで `Read`・`Edit`・`Write` を実際に呼ぶ。ルート起動では生成したプロジェクト設定で、`a/b/` からの起動では §3.9 の `--settings <コピーの絶対パス> --add-dir <ルートの絶対パス>` 指定で、ルート側とネスト側の双方を拒否することを確認する。ファイルツールの拒否結果を記録し、利用者が外側から内容とハッシュの不変性を確認する。同じ場所の通常ファイルでは同じツールで読み書きが通ることを対照にする。実際の認証情報は使わない。
- [ ] Windows の Codex サンドボックスから、§3.3 の手順で書き込める `UV_CACHE_DIR` を事前準備と実行に共通で設定すると、`reifu hook verify` の Ruff 2 ステップと pytest がすべて通る。
