package template

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
)

func TestPresetsLoadAndRenderBuiltins(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	list, err := presets.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 11 {
		t.Fatalf("unexpected builtin count: %+v", list)
	}
	for _, name := range []string{"go-cli", "go-library", "go-wails", "ts-web", "ts-electron", "rust-cli", "rust-tauri", "rust-rune", "python-uv", "kotlin-android", "minimal"} {
		t.Run(name, func(t *testing.T) {
			_, cfg, err := presets.Load(name)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Project.Name = `App "quoted" {{ .Raw }}`
			files, err := Render(cfg, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, required := range []string{
				"CORE.md", "CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md",
				".gitattributes", ".gitignore", ".reifu.jsonc",
				"docs/design/01_project_overview.md", "docs/design/02_data_modeling.md",
				"docs/design/03_architecture.md", "docs/design/04_architecture_rules.md", "docs/specs/README.md", "docs/adr/README.md",
				"docs/prompts/stage1_local.md", "docs/prompts/stage2_expand.md", "docs/prompts/stage3_pivot.md",
				"prompts/README.md", "prompts/phase0.md", "prompts/add_feature.md", "prompts/spec_review.md", "prompts/review.md",
			} {
				if len(files[required]) == 0 {
					t.Errorf("missing rendered file %s", required)
				}
			}
			core := string(files[CorePath])
			const heading = "## 5. コードのコメント"
			before, after, found := strings.Cut(core, heading)
			comments, _, commands := strings.Cut(after, "## Development commands")
			if !found || !commands || strings.Count(core, heading) != 1 || !strings.Contains(before, "## 4. テストの回し方") {
				t.Fatal("unexpected CORE.md section order")
			}
			references, _, _ := strings.Cut(before, "## 2.")
			if !strings.Contains(references, "docs/adr/README.md") || strings.Contains(references, "設計判断メモ") ||
				!strings.Contains(before, "設計判断は `docs/adr/` へ") {
				t.Error("CORE.md does not direct design decisions to ADRs")
			}
			for _, phrase := range []string{"2 行以内", "直上に 1 行だけ", "変更前と変更後", "`docs/adr/`", "マジックナンバー",
				"同じ変更で直すか消す", "ライセンス表記", "リンター・コンパイラへの指示", "自動生成されたコードのコメント"} {
				if !strings.Contains(comments, phrase) {
					t.Errorf("comment rules missing %q", phrase)
				}
			}
			// Test design (037 §2.1): the spec carries it, phases cite its IDs, and both reviews check it.
			addFeatureTestDesign := []string{"**テスト設計**（必須）", "`T1`・`T2`", "差し替えるもの", "**手動確認**", "`full（固定）`", "1 段階だけ下げる",
				"テスト設計の ID（例: `T3`〜`T5`）", "テスト設計のすべての ID を、いずれかのフェーズに割り当てる"}
			specReviewTestDesign := []string{"仕様書にテスト設計があり、受け入れ基準のすべてがいずれかのテストまたは手動確認に対応しているか",
				"実時間を待たない形か", "テスト設計のすべての ID が、いずれかのフェーズの完了条件に割り当てられているか", "手動確認に回した項目に理由と手順があるか"}
			for path, phrases := range map[string][]string{
				"docs/adr/README.md":             {"NNN_<topic>.md", "Date:", "## Status", "## Context", "## Decision", "## Consequences", "Superseded by ADR-NNN", "docs/design/03_architecture.md"},
				"docs/design/03_architecture.md": {"## 6. ハマりどころ・環境制約メモ", "docs/adr/", "├── adr/"},
				"prompts/phase0.md":              {"docs/adr/001_*.md", "`docs/adr/`、"},
				"prompts/add_feature.md":         append([]string{"docs/adr/"}, addFeatureTestDesign...),
				"prompts/spec_review.md":         specReviewTestDesign,
				"prompts/review.md": {"docs/adr/", "`CORE.md` §5 のコメントの決まり", "偽の時計",
					"割り当てられた ID のテストが、書かれた置き場所・種別・差し替え方で実装されているか", "テスト設計のない古い仕様書では従来どおり",
					"sandbox などで実行できなかった確認は確認済みとせず、未確認として実行できなかったコマンドと理由を書く"},
			} {
				for _, phrase := range phrases {
					if !bytes.Contains(files[path], []byte(phrase)) {
						t.Errorf("%s missing %q", path, phrase)
					}
				}
			}
			if bytes.Count(files["docs/adr/README.md"], []byte(cfg.Project.Name)) != 1 ||
				bytes.Contains(files["docs/design/03_architecture.md"], []byte("設計判断・ハマりどころメモ（ADR）")) {
				t.Error("unexpected ADR heading or old architecture section")
			}
			guide, err := FeatureGuide(cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, phrase := range append([]string{"--no-docs", "docs/adr/", "共通規範が ADR を指定するプロジェクトでは作成", "旧構成では従来の `docs/design/03_architecture.md` に書く"}, addFeatureTestDesign...) {
				if !bytes.Contains(guide, []byte(phrase)) {
					t.Errorf("FeatureGuide missing %q", phrase)
				}
			}
			reviewGuide, err := FeatureGuide(cfg, true)
			if err != nil {
				t.Fatal(err)
			}
			checks, _, found := bytes.Cut(reviewGuide, []byte("## プロジェクト固有の確認観点"))
			if !found {
				t.Error("FeatureGuide(review) lacks the project-specific heading")
			}
			for _, phrase := range specReviewTestDesign {
				if !bytes.Contains(checks, []byte(phrase)) {
					t.Errorf("FeatureGuide(review) missing %q before the project-specific heading", phrase)
				}
			}
			checkTestSizeDocs(t, name, files, guide)
			if _, exists := files[SubagentPath]; exists {
				t.Errorf("%s should be opt-in and omitted from default Render", SubagentPath)
			}
			for _, attr := range []string{"* text=auto eol=lf\n", "*.bat text eol=crlf\n", "*.cmd text eol=crlf\n"} {
				if !bytes.Contains(files[".gitattributes"], []byte(attr)) {
					t.Errorf(".gitattributes missing %q:\n%s", attr, files[".gitattributes"])
				}
			}
			if _, ok := files["prompts/phases/.gitkeep"]; !ok {
				t.Error("missing prompts/phases/.gitkeep")
			}
			// Phases are sized to the step timeout and, with a gate, its fixes (ADR-017).
			timeout := map[string]string{"go-cli": "30m", "go-library": "30m", "go-wails": "60m", "rust-cli": "30m", "rust-tauri": "60m", "rust-rune": "60m", "python-uv": "30m", "minimal": "30m", "ts-web": "45m", "ts-electron": "60m", "kotlin-android": "60m"}[name]
			if cfg.Workflow.StepTimeout != timeout {
				t.Errorf("step_timeout = %q, want %q", cfg.Workflow.StepTimeout, timeout)
			}
			// Only ts-electron has Start and Package; Start follows Run (019).
			var steps []string
			for _, command := range cfg.Workflow.Commands {
				steps = append(steps, command.Step+"="+command.Run)
			}
			startAt := slices.Index(steps, "Start=npm start")
			hasPackage := slices.Contains(steps, "Package=npm run package")
			if name == "ts-electron" {
				if startAt < 1 || steps[startAt-1] != "Run=npm run dev" || !hasPackage || !slices.Contains(cfg.Permissions.StrictAllowCommands, "npm start") {
					t.Errorf("ts-electron commands = %q", steps)
				}
				if !strings.Contains(cfg.Workflow.SetupNote, "`build/icon.png`") {
					t.Errorf("ts-electron setup_note lacks the icon: %s", cfg.Workflow.SetupNote)
				}
			} else if startAt >= 0 || hasPackage || strings.Contains(cfg.Workflow.SetupNote, "icon.png") {
				t.Errorf("%s commands = %q", name, steps)
			}
			for _, prompt := range []string{"prompts/phase0.md", "prompts/add_feature.md"} {
				text := string(files[prompt])
				if !strings.Contains(text, "`workflow.step_timeout`（"+timeout+"）で打ち切ります") {
					t.Errorf("%s lacks the phase sizing:\n%s", prompt, text)
				}
				if !strings.Contains(text, "偽の時計") {
					t.Errorf("%s lacks the no-real-time test rule:\n%s", prompt, text)
				}
				if !strings.Contains(text, "実機確認") || !strings.Contains(text, "数分に収め") {
					t.Errorf("%s lacks the short manual check rule:\n%s", prompt, text)
				}
				if prompt == "prompts/phase0.md" && !strings.Contains(text, "§5 の依存の向きの検査を含める") {
					t.Errorf("phase0 does not ask Phase 1 to add the dependency check:\n%s", text)
				}
				wantGate := map[string]string{
					"go-cli":         "ゲート（`go vet ./...`・`go test -short ./...`（`small` 以上のフェーズと最後のフェーズ）・`go test ./...`（`medium` 以上のフェーズと最後のフェーズ））を",
					"go-library":     "ゲート（`go vet ./...`・`go test -short ./...`（`small` 以上のフェーズと最後のフェーズ）・`go test ./...`（`medium` 以上のフェーズと最後のフェーズ））を",
					"go-wails":       "ゲート（`npm --prefix frontend run build`・`npm --prefix frontend run typecheck`・`go vet ./...`・`go test -short ./...`（`small` 以上のフェーズと最後のフェーズ）・`npm --prefix frontend test`（`small` 以上のフェーズと最後のフェーズ）・`go test ./...`（`medium` 以上のフェーズと最後のフェーズ））を",
					"rust-cli":       "ゲート（`cargo fmt --check`・`cargo clippy --all-targets`・`cargo test -- --skip medium_`（`small` 以上のフェーズと最後のフェーズ）・`cargo test`（`medium` 以上のフェーズと最後のフェーズ））を",
					"rust-tauri":     "ゲート（`npm run build`・`npm run typecheck`・`cargo fmt --all --check`・`cargo clippy --workspace --all-targets -- -D warnings`・`cargo test --workspace -- --skip medium_`（`small` 以上のフェーズと最後のフェーズ）・`npm test`（`small` 以上のフェーズと最後のフェーズ）・`cargo test --workspace`（`medium` 以上のフェーズと最後のフェーズ））を",
					"rust-rune":      "ゲート（`cargo fmt --all --check`・`cargo clippy --workspace --all-targets -- -D warnings`・`cargo test --workspace -- --skip medium_`（`small` 以上のフェーズと最後のフェーズ）・`cargo test --workspace`（`medium` 以上のフェーズと最後のフェーズ））を",
					"ts-web":         "ゲート（`npm run lint`・`npm test`（`small` 以上のフェーズと最後のフェーズ））を",
					"ts-electron":    "ゲート（`npm run lint`・`npm run typecheck`・`npm test`（`small` 以上のフェーズと最後のフェーズ）・`npm run test:e2e`（`medium` 以上のフェーズと最後のフェーズ））を",
					"python-uv":      "ゲート（`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff format --check .`・`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff check .`・`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m not slow`（`small` 以上のフェーズと最後のフェーズ））を",
					"kotlin-android": "ゲート（`./gradlew lintDebug`・`./gradlew testDebugUnitTest`（`small` 以上のフェーズと最後のフェーズ））を",
				}[name]
				if wantGate != "" {
					if !strings.Contains(text, wantGate) {
						t.Errorf("%s missing gate text %q:\n%s", prompt, wantGate, text)
					}
				} else if strings.Contains(text, "さらに reifu はコミットの前にゲート（") {
					t.Errorf("%s unexpectedly mentions a gate:\n%s", prompt, text)
				}
				if strings.Contains(text, "ゲート（`npm run test:e2e`）を") {
					t.Errorf("%s keeps the gate_steps-only E2E gate text", prompt)
				}
			}
			if gate := cfg.Gate(); gate.Empty() != (name == "minimal") || !slices.Contains(cfg.Permissions.DenyCommands, "reifu gate approve*") {
				t.Errorf("gate = %+v, deny = %q", gate, cfg.Permissions.DenyCommands)
			}
			if !bytes.Contains(files["CORE.md"], []byte("3 層アーキテクチャ（厳守）")) ||
				!bytes.Contains(files["CORE.md"], []byte("docs/design/04_architecture_rules.md")) ||
				!bytes.Contains(files["prompts/review.md"], []byte("04_architecture_rules.md` の 3 層を破っていないか")) {
				t.Errorf("%s lacks the layered architecture rule", name)
			}
			if name == "kotlin-android" {
				if !slices.Equal(cfg.Workflow.RequireFiles, []string{"settings.gradle.kts", "gradlew"}) {
					t.Errorf("kotlin-android require_files = %v", cfg.Workflow.RequireFiles)
				}
				// The unit tests moved from verify_steps to test_sizes.small (043 §2.10).
				wantVerify := [][]string{{"./gradlew", "lintDebug"}}
				if !slices.EqualFunc(cfg.Workflow.VerifySteps, wantVerify, slices.Equal) {
					t.Errorf("kotlin-android verify_steps = %v, want %v", cfg.Workflow.VerifySteps, wantVerify)
				}
				if wantSmall := [][]string{{"./gradlew", "testDebugUnitTest"}}; !slices.EqualFunc(cfg.Workflow.TestSizes["small"], wantSmall, slices.Equal) {
					t.Errorf("kotlin-android test_sizes.small = %v, want %v", cfg.Workflow.TestSizes["small"], wantSmall)
				}
				for _, p := range []string{
					"local.properties", "**/local.properties",
					"keystore.properties", "**/keystore.properties",
					"*.jks", "**/*.jks", "*.keystore", "**/*.keystore",
					"google-services.json", "app/google-services.json", "**/google-services.json",
				} {
					if !slices.Contains(cfg.Permissions.DenyPaths, p) {
						t.Errorf("kotlin-android deny_paths missing %q", p)
					}
				}
				for _, ig := range []string{
					"local.properties", "keystore.properties", "*.jks", "*.keystore",
					"google-services.json", ".gradle/", "app/build/", "*.apk", "*.aab",
				} {
					if !slices.Contains(cfg.Workflow.Gitignore, ig) || !bytes.Contains(files[".gitignore"], []byte(ig+"\n")) {
						t.Errorf("kotlin-android gitignore missing %q", ig)
					}
				}
			}
			rules := files["docs/design/04_architecture_rules.md"]
			for _, part := range []string{
				"# 共通アーキテクチャ規約", "### A. Go", "### B. Rust", "### C. TypeScript",
				"### D. Python", "tests/test_architecture.py",
				"### E. Kotlin（Android / Jetpack Compose）", "### E. Kotlin（Android）", "testDebugUnitTest",
				"## 4. AIエージェント実装時の行動規範", "`shared/` を物置にしない", "## 5. 依存の向きを機械で検査する",
				"dependency-cruiser", "disallowed-methods",
			} {
				if !bytes.Contains(rules, []byte(part)) {
					t.Errorf("%s 04_architecture_rules.md lacks %q", name, part)
				}
			}
			section := map[string]string{
				"go-cli":         "「A. Go」",
				"go-library":     "「A. Go」のライブラリの読み替え",
				"go-wails":       "「A. Go」（Wails の配置）、フロントエンド（`frontend/src/`）は「C. TypeScript」",
				"rust-cli":       "「B. Rust」",
				"rust-tauri":     "「B. Rust」（Tauri の配置）、フロントエンド（ルートの `src/`）は「C. TypeScript」",
				"rust-rune":      "「B. Rust」（Rune の配置）",
				"ts-electron":    "「C. TypeScript」",
				"ts-web":         "「C. TypeScript」",
				"python-uv":      "「D. Python」",
				"kotlin-android": "「E. Kotlin（Android）」",
				"minimal":        "Phase 0 で決めた言語の節",
			}[name]
			if arch := files["docs/design/03_architecture.md"]; section == "" || !bytes.Contains(arch, []byte(section)) {
				t.Errorf("%s 03_architecture lacks %q:\n%s", name, section, arch)
			}
			if !bytes.Contains(files["prompts/review.md"], []byte("偽の時計")) || !bytes.Contains(files["prompts/review.md"], []byte("実時間の完走を待つ手順")) {
				t.Errorf("review.md lacks the no-real-time test rule:\n%s", files["prompts/review.md"])
			}
			if !bytes.Contains(files["prompts/phase0.md"], []byte("{{ .Name }}")) {
				t.Fatal("{{ }} delimiter content was altered")
			}
			for _, rule := range []string{"## 4. テストの回し方", "詳細出力を付けない", "`-race`", "実時間を待たない", "未確認として理由とともに記録し"} {
				if !bytes.Contains(files["CORE.md"], []byte(rule)) {
					t.Fatalf("CORE.md missing the test rule %q:\n%s", rule, files["CORE.md"])
				}
			}
			if bytes.Contains(files["CORE.md"], []byte("agy（Antigravity）を動かさない")) {
				t.Fatalf("CORE.md still has the removed agy rule:\n%s", files["CORE.md"])
			}
			if !bytes.Contains(files["CORE.md"], []byte("## Development commands")) {
				t.Fatalf("CORE.md missing development commands:\n%s", files["CORE.md"])
			}
			for _, ignored := range []string{".claude/settings.local.json", ".gemini/settings.local.json", ".reifu/", ".reifu.run.json"} {
				if !bytes.Contains(files[".gitignore"], []byte(ignored+"\n")) {
					t.Errorf(".gitignore missing %s:\n%s", ignored, files[".gitignore"])
				}
			}
			// Templates must only mention the selected preset's stack, never unrelated stacks.
			joinedDocs := string(files["CORE.md"]) + "\n" + string(files["prompts/phase0.md"]) + "\n" + string(files["prompts/add_feature.md"]) + "\n" + string(files["docs/design/03_architecture.md"])
			switch name {
			case "go-cli":
				for _, unwanted := range []string{"npm init", "package.json", "TypeScript", "ESLint", "Biome", "gradlew", "Jetpack Compose", "wails3"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("go-cli docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "go-library":
				for _, unwanted := range []string{"npm", "package.json", "TypeScript", "go run", "wails", "cargo ", "gradlew"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("go-library docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "go-wails":
				for _, unwanted := range []string{"cargo ", "Cargo.toml", "Electron", "gradlew", "pyproject.toml"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("go-wails docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "ts-web", "ts-electron":
				for _, unwanted := range []string{"go mod", "go.mod", "gofmt", "go vet", "Cargo.toml", "cargo ", "gradlew", "Jetpack Compose"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("%s docs leaked unrelated stack keyword %q", name, unwanted)
					}
				}
			case "rust-tauri":
				for _, unwanted := range []string{"go mod", "go.mod", "gofmt", "Electron", "gradlew", "wails"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("rust-tauri docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "rust-rune":
				for _, unwanted := range []string{"npm", "package.json", "TypeScript", "go mod", "go.mod", "gofmt", "gradlew", "tauri"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("rust-rune docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "rust-cli":
				for _, unwanted := range []string{"npm init", "package.json", "TypeScript", "go mod", "go.mod", "gofmt", "gradlew", "Jetpack Compose", "tauri", "anomalyco"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("rust-cli docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "python-uv":
				for _, unwanted := range []string{"npm init", "package.json", "TypeScript", "go mod", "go.mod", "gofmt", "Cargo.toml", "cargo ", "gradlew", "Jetpack Compose"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("python-uv docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			case "kotlin-android":
				for _, unwanted := range []string{"go mod", "go.mod", "gofmt", "Cargo.toml", "cargo ", "npm init", "package.json", "TypeScript", "ESLint", "Biome", "Electron", "uv sync", "pyproject.toml"} {
					if strings.Contains(joinedDocs, unwanted) {
						t.Errorf("kotlin-android docs leaked unrelated stack keyword %q", unwanted)
					}
				}
			}
			if bytes.Contains(files[".reifu.jsonc"], []byte(`\u0026`)) || bytes.Contains(files[".reifu.jsonc"], []byte(`\u003e`)) {
				t.Fatalf("rendered .reifu.jsonc contains HTML escapes:\n%s", files[".reifu.jsonc"])
			}
			var parsed model.ReifuConfig
			if err := jsonc.Unmarshal(files[".reifu.jsonc"], &parsed); err != nil {
				t.Fatalf("rendered .reifu.jsonc invalid: %v\n%s", err, files[".reifu.jsonc"])
			}
			if err := parsed.Validate(); err != nil {
				t.Fatalf("rendered .reifu.jsonc failed validation: %v", err)
			}
			if !cfg.Sandbox.NetworkAccess || !parsed.Sandbox.NetworkAccess {
				t.Fatalf("%s must enable network access in the builtin and rendered config", name)
			}
			if !slices.Equal(cfg.Permissions.AllowCommands, []string{"*"}) {
				t.Fatalf("%s default allow_commands = %v, want [*]", name, cfg.Permissions.AllowCommands)
			}
			if len(cfg.Permissions.StrictAllowCommands) == 0 {
				t.Fatalf("%s missing strict_allow_commands", name)
			}
			for _, denied := range []string{"git push *", "git reset --hard*", "git clean*", "git branch -D*", "git worktree add*", "git worktree remove*", "rm -rf *", "Remove-Item*-Recurse*", "rd /s*", "rmdir /s*", "del /s*", "reifu update*", "reifu preset apply*"} {
				if !slices.Contains(cfg.Permissions.DenyCommands, denied) || !slices.Contains(parsed.Permissions.DenyCommands, denied) {
					t.Errorf("%s missing default deny_commands entry %q", name, denied)
				}
			}
			if bytes.Contains(files[".reifu.jsonc"], []byte("strict_allow_commands")) {
				t.Fatalf("%s rendered .reifu.jsonc should not include strict_allow_commands:\n%s", name, files[".reifu.jsonc"])
			}
			if parsed.Project.Name != cfg.Project.Name {
				t.Fatalf("project name mismatch: got %q, want %q", parsed.Project.Name, cfg.Project.Name)
			}
			cfg.Workflow.Commands = nil
			noDocs, err := Render(cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			// CORE.md, CLAUDE.md, AGENTS.md, GEMINI.md, docs/agents/agy.md and the
			// three config files are rendered without docs too (spec 032).
			if _, ok := noDocs["docs/adr/README.md"]; ok || !bytes.Contains(noDocs[CorePath], []byte(heading)) {
				t.Fatal("empty commands and docs=false should retain the comment rules and omit the ADR guide")
			}
			want := 8
			for _, entry := range []string{"CORE.md", "CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md"} {
				if len(noDocs[entry]) == 0 {
					t.Errorf("docs=false missing %s", entry)
				}
			}
			if slices.Contains([]string{"ts-electron", "go-wails", "rust-tauri", "rust-rune"}, name) {
				// docs/agents/codex.md + scripts/sandbox/{sandbox.wsb.tmpl,launch.ps1}
				want = 11
				if _, ok := noDocs["docs/agents/codex.md"]; !ok {
					t.Fatalf("%s should render docs/agents/codex.md", name)
				}
			} else if slices.Contains([]string{"go-cli", "rust-cli"}, name) {
				// scripts/sandbox/{sandbox.wsb.tmpl,launch.ps1}
				want = 10
			}
			if len(noDocs) != want {
				t.Fatalf("expected %d files with docs=false, got %d", want, len(noDocs))
			}
		})
	}
}

func TestPythonUVPreset(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	_, cfg, err := presets.Load("python-uv")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "py-app"
	prefix := []string{"uv", "run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify"}
	steps := [][]string{
		append(slices.Clone(prefix), "ruff", "format", "--check", "."),
		append(slices.Clone(prefix), "ruff", "check", "."),
	}
	if !slices.EqualFunc(cfg.Workflow.VerifySteps, steps, slices.Equal) {
		t.Errorf("verify_steps = %q", cfg.Workflow.VerifySteps)
	}
	// The light tests moved from verify_steps to test_sizes.small (043 §2.10).
	small := [][]string{append(slices.Clone(prefix), "pytest", "-m", "not slow")}
	if !slices.EqualFunc(cfg.Workflow.TestSizes["small"], small, slices.Equal) {
		t.Errorf("test_sizes.small = %q", cfg.Workflow.TestSizes["small"])
	}
	if cfg.Hooks.VerifyCommand != "reifu hook verify" || !slices.Equal(cfg.Workflow.RequireFiles, []string{"pyproject.toml"}) ||
		!slices.EqualFunc(cfg.Workflow.GateSteps, steps, slices.Equal) || cfg.Sandbox.Mode != "workspace-write" || !cfg.Sandbox.NetworkAccess {
		t.Errorf("unexpected hooks/workflow/sandbox: %+v / %+v / %+v", cfg.Hooks, cfg.Workflow, cfg.Sandbox)
	}
	denyPaths := []string{
		"/.env", "/.env.*", "/credentials.json", "/token.json",
		"/**/.env", "/**/.env.*", "/**/credentials.json", "/**/token.json",
		".env", "credentials.json", "token.json",
	}
	if !slices.Equal(cfg.Permissions.DenyPaths, denyPaths) {
		t.Errorf("deny_paths = %q", cfg.Permissions.DenyPaths)
	}
	strict := []string{
		"uv --version",
		"uv init --package --no-workspace --author-from none .",
		"uv sync --project .*",
		"uv lock --project .*",
		"uv add --project . --no-sync *",
		"uv remove --project . --no-sync *",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff *",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest*",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python *",
		"reifu version",
		"reifu status*",
		"reifu link --check",
		"reifu hook verify",
	}
	if !slices.Equal(cfg.Permissions.StrictAllowCommands, strict) {
		t.Errorf("strict_allow_commands = %q", cfg.Permissions.StrictAllowCommands)
	}
	for _, rule := range cfg.Permissions.StrictAllowCommands {
		if strings.HasPrefix(rule, "pip") || strings.HasPrefix(rule, "uv pip") {
			t.Errorf("strict list contains %q", rule)
		}
	}

	files, err := Render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	ignore := strings.Split(string(files[".gitignore"]), "\n")
	for _, want := range []string{".venv/", "__pycache__/", "*.py[cod]", ".pytest_cache/", ".ruff_cache/", "*.egg-info/", "dist/", ".coverage", "htmlcov/", "credentials.json", "token.json"} {
		if !slices.Contains(ignore, want) {
			t.Errorf(".gitignore lacks %q:\n%s", want, files[".gitignore"])
		}
	}
	var parsed model.ReifuConfig
	if err := jsonc.Unmarshal(files[".reifu.jsonc"], &parsed); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(parsed.Permissions.AllowCommands, []string{"*"}) || !slices.Equal(parsed.Permissions.DenyPaths, denyPaths) ||
		!slices.EqualFunc(parsed.Workflow.VerifySteps, steps, slices.Equal) || !slices.EqualFunc(parsed.Workflow.TestSizes["small"], small, slices.Equal) {
		t.Errorf("rendered permissions/workflow = %+v / %+v", parsed.Permissions, parsed.Workflow.VerifySteps)
	}

	strictCfg := cfg
	strictCfg.Permissions.AllowCommands = slices.Clone(cfg.Permissions.StrictAllowCommands)
	strictFiles, err := Render(strictCfg, false)
	if err != nil {
		t.Fatal(err)
	}
	var strictParsed model.ReifuConfig
	if err := jsonc.Unmarshal(strictFiles[".reifu.jsonc"], &strictParsed); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(strictParsed.Permissions.AllowCommands, strict) {
		t.Errorf("--strict allow_commands = %q", strictParsed.Permissions.AllowCommands)
	}

	phase0 := string(files["prompts/phase0.md"])
	for _, want := range []string{"Phase 1 の計画に同じ作業単位として転記", "既存の `pyproject.toml` があれば再初期化せず", "--no-workspace", "Phase 0 の実行中は初期化しません"} {
		if !strings.Contains(phase0, want) {
			t.Errorf("phase0 lacks %q:\n%s", want, phase0)
		}
	}
	core := string(files["CORE.md"])
	section := devCommandsSection(core)
	if section == "" {
		t.Fatalf("CORE.md lacks Development commands:\n%s", core)
	}
	for _, want := range []string{
		// uv への統一・ruff・slow の分離（§3.3）
		"`uv add --project . --no-sync`", "`pip install`", "`python -m pip`", "ruff format", "`--fix`",
		"@pytest.mark.slow", "`-m \"not slow\"`", "`hooks.verify_command`", "`workflow.verify_steps`", "`reifu hook verify`",
		"`workflow.test_sizes` の `small` のコマンド", "`slow` は Large", "`workflow.test_sizes.large` から `--extra slow` を省く",
		// Phase 1 の初期セットアップと既存 pyproject.toml の分岐
		"`uv init --package --no-workspace --author-from none .`", "`uv add --project . --no-sync --group reifu-verify ruff pytest`",
		"既存ファイルがあれば再初期化せず", "`UV_CACHE_DIR`", "Phase 1 のタスクに追記",
		// 04 に D 節がない場合の参照先
		"D 節がない場合", "§3.4", "docs/specs/034_python_uv_preset.md",
		// 収集時の規約
		"`conftest.py` を読み込んでから", "`conftest.py` のトップレベル", "そのテストだけが明示的に使う fixture の本体",
		// 対象ファイルを指定する例
		"pytest -m \"not slow\" tests/test_x.py",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("CORE.md Development commands lacks %q:\n%s", want, section)
		}
	}
	if strings.Contains(section, "`workflow.verify_steps` の uv 引数で同期を限定し") {
		t.Errorf("python-uv slow rule still points at workflow.verify_steps:\n%s", section)
	}
	if strings.Contains(section, "\n## Python") || !strings.Contains(section, "\n### Python（uv / ruff / pytest）の決まり\n") {
		t.Errorf("python-uv rules must be a ### subsection of Development commands:\n%s", section)
	}
	for _, other := range []string{"go-cli", "go-library", "go-wails", "rust-cli", "rust-tauri", "rust-rune", "ts-web", "ts-electron", "minimal"} {
		_, otherCfg, err := presets.Load(other)
		if err != nil {
			t.Fatal(err)
		}
		otherCfg.Project.Name = "other"
		otherFiles, err := Render(otherCfg, false)
		if err != nil {
			t.Fatal(err)
		}
		otherCore := string(otherFiles["CORE.md"])
		for _, leaked := range []string{"uv init", "@pytest.mark.slow", "### Python"} {
			if strings.Contains(otherCore, leaked) {
				t.Errorf("%s CORE.md has the python-uv rule %q", other, leaked)
			}
		}
		// 他のプリセットの描画（空行を含む）は Phase 42 以前と同じく、コマンド一覧の最終行と末尾の空行で終わる。
		// test_sizes を持つプリセットは、コマンド一覧の直後に「テストの大きさ」の小節が続き、末尾の空行で終わる（043 §2.11）。
		var last model.CommandStep
		if n := len(otherCfg.Workflow.Commands); n > 0 {
			last = otherCfg.Workflow.Commands[n-1]
		}
		want := "- " + last.Step + " — `" + last.Run + "`\n\n"
		if len(otherCfg.Workflow.TestSizes) > 0 {
			want += "### テストの大きさ\n"
			if !strings.HasSuffix(otherCore, "\n\n") || strings.HasSuffix(otherCore, "\n\n\n") {
				t.Errorf("%s CORE.md tail changed:\n%s", other, strconv.Quote(otherCore[max(0, len(otherCore)-120):]))
			}
			if last.Step == "" || !strings.Contains(otherCore, want) {
				t.Errorf("%s CORE.md lacks the commands followed by the test size subsection %q", other, want)
			}
		} else if last.Step == "" || !strings.HasSuffix(otherCore, want) {
			t.Errorf("%s CORE.md tail changed, want suffix %q:\n%s", other, want, strconv.Quote(otherCore[max(0, len(otherCore)-120):]))
		}
	}
}

// devCommandsSection は CORE.md の `## Development commands` から次の `## ` 見出しの前までを返す。
func devCommandsSection(core string) string {
	_, rest, ok := strings.Cut(core, "\n## Development commands\n")
	if !ok {
		return ""
	}
	if i := strings.Index(rest, "\n## "); i >= 0 {
		rest = rest[:i+1]
	}
	return rest
}

func TestPresetsOverrideAndSecurity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "presets")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	presets := Presets{Dir: dir}

	for _, bad := range []string{"", "../go-cli", `..\go-cli`, "a/b", "bad.name", "_invalid"} {
		if _, _, err := presets.Load(bad); err == nil {
			t.Errorf("accepted unsafe preset name %q", bad)
		}
	}

	// Custom preset (e.g. C++ CMake) works purely via JSONC without any Go code changes.
	custom := `{"version":1,"project":{"preset":"cpp-cmake"},"permissions":{"allow_commands":["ctest *"]},"workflow":{"require_files":["CMakeLists.txt"],"commands":[{"step":"Test","run":"ctest --output-on-failure"}],"verify_steps":[["ctest","--output-on-failure"]],"gitignore":["build/"]}}`
	if err := os.WriteFile(filepath.Join(dir, "cpp-cmake.jsonc"), []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}
	override := `{"version":1,"project":{"preset":"go-cli"},"permissions":{"allow_commands":["go test ./..."]}}`
	if err := os.WriteFile(filepath.Join(dir, "go-cli.jsonc"), []byte(override), 0644); err != nil {
		t.Fatal(err)
	}
	// Invalid filename in custom directory is ignored by List.
	if err := os.WriteFile(filepath.Join(dir, "_ignored.jsonc"), []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}

	list, err := presets.List()
	if err != nil {
		t.Fatal(err)
	}
	sources := make(map[string]string, len(list))
	for _, p := range list {
		sources[p.Name] = p.Source
	}
	if sources["cpp-cmake"] != "custom" || sources["go-cli"] != "custom (overrides builtin)" || sources["_ignored"] != "" {
		t.Fatalf("unexpected preset list: %+v", list)
	}
	_, cfg, err := presets.Load("cpp-cmake")
	if err != nil || len(cfg.Permissions.AllowCommands) != 1 || cfg.Permissions.AllowCommands[0] != "ctest *" {
		t.Fatalf("load custom preset: %+v (%v)", cfg, err)
	}
	cfg.Project.Name = "my-cpp"
	rendered, err := Render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rendered["CORE.md"], []byte("ctest --output-on-failure")) || !bytes.Contains(rendered[".gitignore"], []byte("build/")) {
		t.Fatalf("custom workflow not rendered:\nAGENTS:\n%s\nGITIGNORE:\n%s", rendered["CORE.md"], rendered[".gitignore"])
	}

	// Invalid preset content is rejected.
	if err := os.WriteFile(filepath.Join(dir, "broken.jsonc"), []byte(`{"version":99}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := presets.Load("broken"); err == nil || !strings.Contains(err.Error(), "validate preset") {
		t.Fatalf("expected validation error for broken preset: %v", err)
	}
}

func TestRenderSkillsSectionRoundTrip(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	_, base, err := presets.Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	base.Project.Name = "skills-app"
	disabled := false
	cases := map[string]model.SkillsConfig{
		"omitted":     {},
		"disabled":    {Enabled: &disabled},
		"source only": {Source: "shared/skills"},
		"no targets":  {Targets: []string{}},
		"targets":     {Targets: []string{".claude/skills"}},
	}
	for name, skills := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := base
			cfg.Skills = skills
			files, err := Render(cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			rendered := files[".reifu.jsonc"]
			if hasSkills := bytes.Contains(rendered, []byte(`"skills"`)); hasSkills == (name == "omitted") {
				t.Fatalf("unexpected skills section presence:\n%s", rendered)
			}
			var parsed model.ReifuConfig
			if err := jsonc.Unmarshal(rendered, &parsed); err != nil {
				t.Fatalf("rendered .reifu.jsonc invalid: %v\n%s", err, rendered)
			}
			parsed.ApplyDefaults()
			if err := parsed.Validate(); err != nil {
				t.Fatalf("rendered .reifu.jsonc failed validation: %v\n%s", err, rendered)
			}
			if parsed.SkillsEnabled() != cfg.SkillsEnabled() || parsed.EffectiveSkillsSource() != cfg.EffectiveSkillsSource() ||
				!slices.Equal(parsed.EffectiveSkillsTargets(parsed.Agents.Targets), cfg.EffectiveSkillsTargets(cfg.Agents.Targets)) ||
				(parsed.Skills.Targets == nil) != (cfg.Skills.Targets == nil) {
				t.Fatalf("skills did not round-trip: got %+v want %+v\n%s", parsed.Skills, cfg.Skills, rendered)
			}
		})
	}
}

func TestRenderSourceSpecMode(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	_, cfg, err := presets.Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "spec-app"
	withoutSpec, err := RenderWithOptions(cfg, RenderOptions{Docs: true, HasSourceSpec: false})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(withoutSpec["prompts/phase0.md"], []byte("00_source_spec.md")) {
		t.Fatal("phase0 should not mention 00_source_spec.md when HasSourceSpec is false")
	}
	withSpec, err := RenderWithOptions(cfg, RenderOptions{Docs: true, HasSourceSpec: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(withSpec["prompts/phase0.md"], []byte("docs/specs/000_source_spec.md")) ||
		!bytes.Contains(withSpec["prompts/phase0.md"], []byte("prompts/phases/")) {
		t.Fatalf("phase0 missing source spec or prompts/phases:\n%s", withSpec["prompts/phase0.md"])
	}
}

func TestPhase0PresetRecommendationTemplate(t *testing.T) {
	presets := Presets{Dir: t.TempDir()}
	for _, name := range []string{"minimal", "go-cli", "go-library", "go-wails", "rust-cli", "rust-tauri", "rust-rune", "python-uv", "ts-web", "ts-electron", "kotlin-android"} {
		t.Run(name, func(t *testing.T) {
			_, cfg, err := presets.Load(name)
			if err != nil {
				t.Fatal(err)
			}
			files, err := Render(cfg, true)
			if err != nil {
				t.Fatal(err)
			}
			prompt := string(files["prompts/phase0.md"])
			_, steps, ok := strings.Cut(prompt, "### Step 1:")
			step1, _, next := strings.Cut(steps, "### Step 2:")
			if !ok || !next {
				t.Fatal("missing Phase 0 step boundaries")
			}
			for _, text := range []string{
				"`go-library` — 他プロジェクトから import される Go のライブラリ", "`go-wails` — Wails v3 のデスクトップアプリ（Go + TypeScript）",
				"`go-cli` — Go の CLI", "`rust-cli` — Rust の CLI", "`rust-tauri` — Tauri 2 のデスクトップアプリ（Rust + TypeScript）", "`rust-rune` — GUI フレームワーク Rune", "`python-uv` — Python",
				"`ts-web` — TypeScript の Web アプリ", "`ts-electron` — TypeScript / Electron",
				"`kotlin-android` — Kotlin / Android アプリ（Jetpack Compose / Gradle）",
				"ユーザーと決めてください", "合うものがなければ", "先頭の見出しの直後",
				"<!-- reifu:preset=<name> -->", "のままの場合も記録", "切り替えはユーザーが行います",
				"を書き換えたりしないでください", "reifu preset apply <name>", "shikiban では設計のコミットのとき",
			} {
				if strings.Contains(step1, text) != (name == "minimal") {
					t.Errorf("Phase 0 Step 1 for %s has unexpected occurrence of %q", name, text)
				}
			}
			if !slices.Contains(strings.Split(string(files[".gitignore"]), "\n"), ".reifu.jsonc.bak") {
				t.Error("backup file should be ignored by generated projects")
			}
		})
	}
}

func TestFeatureSpecReviewTemplate(t *testing.T) {
	_, cfg, err := (Presets{}).Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "Example Project"
	cfg.Workflow.StepTimeout = "47m"
	cfg.Workflow.GateSteps = [][]string{{"go", "test", "./..."}}
	const review = "prompts/spec_review.md"
	for _, docs := range []bool{true, false} {
		files, err := Render(cfg, docs)
		if err != nil {
			t.Fatal(err)
		}
		content, exists := files[review]
		if exists != docs {
			t.Fatalf("docs=%t: review template present=%t", docs, exists)
		}
		if !docs {
			continue
		}
		for _, want := range []string{"Example Project", "47m", "go", "プロジェクト固有の確認観点"} {
			if !bytes.Contains(content, []byte(want)) {
				t.Errorf("template missing %q: %s", want, content)
			}
		}
	}
}

func TestEscalationPromptsAndAgentsRules(t *testing.T) {
	_, cfg, err := (Presets{}).Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "Escalation Sample"
	files, err := Render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}

	agents := string(files["CORE.md"])
	for _, want := range []string{
		"## 1. プロジェクト概要と参照ドキュメント",
		"## 2. プロジェクト完結・安全ルール",
		"## 3. 自律実行における行動規範",
		"起点探索（Start-From-Target）",
		"段階的エスカレーション修復（各 Level 最大 3 回・計 3 段階）",
		"FAIL_REASON: <試した方針> | <失敗の直接原因>",
		"## 4. テストの回し方（トークンと時間を節約する）",
		"## Development commands",
	} {
		if !strings.Contains(agents, want) {
			t.Errorf("CORE.md missing %q", want)
		}
	}

	stages := map[string][]string{
		"docs/prompts/stage1_local.md": {
			"# Level 1: 局所修正フェーズ（Start-From-Target）",
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"FAIL_REASON: <試した方針> | <失敗の直接原因>",
		},
		"docs/prompts/stage2_expand.md": {
			"# Level 2: 周辺・構造修正フェーズ",
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"{{NG_HISTORY}}",
			"{{ERROR_LOG}}",
			"FAIL_REASON: <今回変えた構造修正方針> | <失敗の直接原因>",
		},
		"docs/prompts/stage3_pivot.md": {
			"# Level 3: 代替設計ピボットフェーズ（最終段階）",
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"{{NG_HISTORY}}",
			"{{ERROR_LOG}}",
			"BLOCKED_REPORT.md",
			"FAIL_REASON: <Level 3 で試した代替設計> | <失敗の直接原因>",
		},
	}
	for target, wants := range stages {
		raw, ok := files[target]
		if !ok {
			t.Fatalf("missing rendered file %s", target)
		}
		if bytes.Contains(raw, []byte("\r\n")) {
			t.Errorf("%s contains CRLF line endings", target)
		}
		text := string(raw)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", target, want)
			}
		}
		dup := strings.TrimPrefix(target, "docs/")
		if _, leaked := files[dup]; leaked {
			t.Errorf("%s should not also be rendered under %s", target, dup)
		}
	}

	noDocs, err := Render(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	for target := range stages {
		if _, ok := noDocs[target]; ok {
			t.Errorf("%s should be omitted when docs=false", target)
		}
	}
}

func TestRenderNeonSpecialistSubagent(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	cases := []struct {
		preset string
		wants  []string
		forbid []string
	}{
		{
			preset: "go-cli",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Go における", "go test -race", "goroutine", "全体テスト（`go test ./...`）"},
			forbid: []string{"TypeScript", "Promise", "Electron", "Rust", "cargo test", "Coroutines", "gradlew"},
		},
		{
			preset: "go-library",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Go ライブラリにおける", "あなたは Go ライブラリの", "go test -race", "公開パッケージと `internal/` の境界", "全体テスト（`go test ./...`）"},
			forbid: []string{"3 層依存違反", "Infra〜Core", "TypeScript", "npm", "Wails", "Promise", "Electron", "Rust", "cargo test", "Coroutines", "gradlew"},
		},
		{
			preset: "go-wails",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Go / Wails v3 / TypeScript における", "あなたは Go / Wails v3 / TypeScript の", "go test -race", "`frontend/bindings`", "`internal/` への Wails 依存の混入", "`npm --prefix frontend test`"},
			forbid: []string{"Electron", "IPC", "Rust", "cargo test", "Coroutines", "gradlew"},
		},
		{
			preset: "ts-web",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "TypeScript（Web / Node.js）", "Promise", "ジェネリクス", "全体テスト（`npm test`）"},
			forbid: []string{"goroutine", "`go test", "Electron", "Rust", "cargo test", "Coroutines", "gradlew"},
		},
		{
			preset: "ts-electron",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "TypeScript / Electron", "IPC", "contextIsolation: true", "workflow.gate_test_sizes"},
			forbid: []string{"goroutine", "`go test", "Rust", "cargo test", "Coroutines", "gradlew", "workflow.gate_steps"},
		},
		{
			preset: "rust-cli",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Rust における", "Send` / `Sync`", "cargo test <target>", "clippy"},
			forbid: []string{"goroutine", "`go test", "TypeScript", "Promise", "Electron", "Coroutines", "gradlew"},
		},
		{
			preset: "rust-tauri",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Rust / Tauri 2 / TypeScript における", "あなたは Rust / Tauri 2 / TypeScript の", "Send` / `Sync`", "capabilities / permissions の過不足", "Core のクレートへの Tauri 依存の混入", "`cargo test --workspace`・`npm test`"},
			forbid: []string{"goroutine", "`go test", "Electron", "IPC", "Wails", "Coroutines", "gradlew"},
		},
		{
			preset: "rust-rune",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Rust / Rune における", "あなたは Rust / Rune の", "Send` / `Sync`", "`rune::Runtime` の状態の更新", "Core のクレートへの Rune 依存の混入", "全体テスト（`cargo test --workspace`）"},
			forbid: []string{"goroutine", "`go test", "TypeScript", "npm", "Promise", "Electron", "Tauri", "Coroutines", "gradlew"},
		},
		{
			preset: "kotlin-android",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Kotlin / Android", "Coroutines", "StateFlow", "./gradlew :app:testDebugUnitTest --tests <TestClass>", "lintDebug"},
			forbid: []string{"goroutine", "`go test", "TypeScript", "Promise", "Electron", "Rust", "cargo test"},
		},
		{
			preset: "python-uv",
			wants: []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "Python における", "あなたは Python の", "asyncio", "multiprocessing",
				"可変の既定引数", "循環 import", "Core への I/O・モデルの読み込みの混入",
				"`uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest -m \"not slow\" <対象のテストファイル>`"},
			forbid: []string{"goroutine", "`go test", "TypeScript", "Promise", "Electron", "cargo test", "Rust"},
		},
		{
			preset: "minimal",
			wants:  []string{"name: neon-specialist", "model: pro", "effort: medium", "subagent: true", "並行・非同期処理", "対象プロジェクトの"},
			forbid: []string{"goroutine", "`go test", "TypeScript", "Electron", "cargo test", "Coroutines", "gradlew"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			_, cfg, err := presets.Load(tc.preset)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Project.Name = "sample"
			raw, err := RenderSubagent(cfg, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("\r\n")) {
				t.Error("subagent file contains CRLF")
			}
			text := string(raw)
			for _, want := range append(tc.wants, "FAIL_REASON:", "BLOCKED_REPORT.md", "**原因**", "**変更内容**", "**次アクション**") {
				if !strings.Contains(text, want) {
					t.Errorf("%s subagent missing %q:\n%s", tc.preset, want, text)
				}
			}
			for _, bad := range tc.forbid {
				if strings.Contains(text, bad) {
					t.Errorf("%s subagent leaked %q:\n%s", tc.preset, bad, text)
				}
			}

			rulesRaw, err := RenderSubagentRules(cfg)
			if err != nil {
				t.Fatal(err)
			}
			rules := string(rulesRaw)
			for _, want := range []string{
				SubagentRulesHeading,
				"### 委譲トリガー",
				"2回連続で失敗",
				"### 委譲時のコンテキスト圧縮プロトコル",
				"**タスク目的**",
				"**対象ファイル**",
				"**エラー要点**",
				"**試行済みアプローチ（NG 履歴）**",
				"### 完了後の復帰フロー",
				"利用枠・レート制限・モデル未対応等でサブエージェントを起動できない場合",
			} {
				if !strings.Contains(rules, want) {
					t.Errorf("%s subagent rules missing %q", tc.preset, want)
				}
			}
			ruleWants := map[string][]string{
				"python-uv":  {"Python の公開関数・クラス・`Protocol`・パッケージ境界のシグネチャ", "`asyncio` のタスク・スレッドのデッドロック", "型・import のエラー"},
				"rust-cli":   {"Rust の `trait`"},
				"rust-tauri": {"Rust の `trait`", "command と capabilities"},
				"rust-rune":  {"Rust の `trait`", "`rune::Runtime` の状態"},
				"go-cli":     {"Go の `interface`"},
				"go-library": {"公開 API（Go の `interface`", "公開パッケージと `internal/` の境界"},
				"go-wails":   {"Go の `interface`", "サービスとバインディング"},
			}[tc.preset]
			for _, want := range ruleWants {
				if !strings.Contains(rules, want) {
					t.Errorf("%s subagent rules missing %q:\n%s", tc.preset, want, rules)
				}
			}
			if tc.preset != "python-uv" && strings.Contains(rules, "Protocol") {
				t.Errorf("%s subagent rules leaked the python-uv branch:\n%s", tc.preset, rules)
			}
			for _, bad := range tc.forbid {
				if strings.Contains(rules, bad) {
					t.Errorf("%s subagent rules leaked %q:\n%s", tc.preset, bad, rules)
				}
			}
		})
	}

	t.Run("custom preset stack and model override", func(t *testing.T) {
		_, cfg, err := presets.Load("minimal")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Project.Name = "py-app"
		cfg.Project.Preset = "python-api"
		cfg.Workflow.Stack = "Python 3.12 / FastAPI"
		raw, err := RenderSubagent(cfg, "gemini-4-neon", "high")
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, want := range []string{"model: gemini-4-neon", "effort: high", "Python 3.12 / FastAPI における"} {
			if !strings.Contains(text, want) {
				t.Errorf("custom subagent missing %q:\n%s", want, text)
			}
		}
	})
}

func TestRenderCoreLayout(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	_, cfg, err := presets.Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "core-app"
	files, err := Render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	core := string(files["CORE.md"])
	for _, want := range []string{
		"# CORE.md — core-app", "docs/design/01_project_overview.md", "3 層アーキテクチャ（厳守）",
		"## 4. テストの回し方", "実時間を待たない", "## Development commands",
		"**エージェント共通構成**", "Claude Code は `CLAUDE.md`、Codex CLI は `AGENTS.md`、Gemini CLI は `GEMINI.md`",
		"`docs/agents/agy.md` から `reifu sync` で書き出す `.agents/rules/reifu-agent.md`",
		"ワークツリー運用の状態管理・引き継ぎ・完了後処理", "STATUS.md", "HANDOFF.md", "INDEX.md", "knowledge/",
	} {
		if !strings.Contains(core, want) {
			t.Errorf("CORE.md missing %q:\n%s", want, core)
		}
	}
	for _, unwanted := range []string{"単一ソース（SSOT）", "`reifu link` で同期", "Stop", "AfterAgent"} {
		if strings.Contains(core, unwanted) {
			t.Errorf("CORE.md contains %q:\n%s", unwanted, core)
		}
	}
	const verify = "`.reifu.jsonc` の `hooks.verify_command` の検証コマンド（内蔵プリセットでは `reifu hook verify`）"
	for _, entry := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		text := string(files[entry])
		if !strings.Contains(text, "# "+entry+" — core-app") || !strings.Contains(text, "`CORE.md` にある") || !strings.Contains(text, "読み、従うこと") {
			t.Errorf("%s does not point to CORE.md first:\n%s", entry, text)
		}
		hasImport := slices.Contains(strings.Split(text, "\n"), "@CORE.md")
		if hasImport != (entry != "AGENTS.md") {
			t.Errorf("%s @CORE.md line = %v:\n%s", entry, hasImport, text)
		}
		if !strings.Contains(text, verify) {
			t.Errorf("%s does not point to hooks.verify_command:\n%s", entry, text)
		}
	}
	if !strings.Contains(string(files["AGENTS.md"]), "# Codex CLI だけへの指示") || !strings.Contains(string(files["AGENTS.md"]), "**自動検証はない**: Codex CLI には終了時の検証フックがない") {
		t.Errorf("AGENTS.md lacks the Codex instructions:\n%s", files["AGENTS.md"])
	}
	agy := string(files["docs/agents/agy.md"])
	for _, want := range []string{"**最初に `CORE.md` を読む**", "`@CORE.md` は agy では展開されない", "**`AGENTS.md` と `GEMINI.md` の扱い**", "本ファイルの指示を優先する", "**自動検証はない**", verify} {
		if !strings.Contains(agy, want) {
			t.Errorf("agy.md missing %q:\n%s", want, agy)
		}
	}
	// Spec 032 §2.9: generated prompts point to CORE.md.
	for file, want := range map[string]string{
		"prompts/phase0.md":              "まず `CORE.md`",
		"prompts/review.md":              "`CORE.md` のテスト方針",
		"prompts/add_feature.md":         "`CORE.md`（ない場合は `AGENTS.md`）",
		"prompts/spec_review.md":         "`CORE.md`（ない場合は `AGENTS.md`）",
		"docs/prompts/stage1_local.md":   "`CORE.md` の行動規範",
		"docs/prompts/stage2_expand.md":  "`CORE.md` のコンテキスト圧縮プロトコル",
		"docs/prompts/stage3_pivot.md":   "`CORE.md` のコンテキスト圧縮プロトコル",
		"docs/design/03_architecture.md": "├── CORE.md",
	} {
		if !strings.Contains(string(files[file]), want) {
			t.Errorf("%s missing %q", file, want)
		}
	}
	for _, file := range []string{"prompts/phase0.md", "prompts/review.md", "docs/prompts/stage1_local.md", "docs/prompts/stage2_expand.md", "docs/prompts/stage3_pivot.md"} {
		if strings.Contains(string(files[file]), "AGENTS.md") {
			t.Errorf("%s still refers to AGENTS.md", file)
		}
	}
	arch := string(files["docs/design/03_architecture.md"])
	for _, want := range []string{"├── CLAUDE.md", "├── AGENTS.md", "├── GEMINI.md", "agy.md"} {
		if !strings.Contains(arch, want) {
			t.Errorf("03_architecture.md missing %q", want)
		}
	}
}

func TestRenderEntryFileHooks(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	_, base, err := presets.Load("go-cli")
	if err != nil {
		t.Fatal(err)
	}
	base.Project.Name = "hooks-app"
	const claudeAuto = "`.claude/settings.json` の `Stop` フック"
	const geminiAuto = "`.gemini/settings.json` の `AfterAgent` フック"
	const manual = "**自動検証はない**"
	cases := []struct {
		name    string
		hooks   model.HooksModel
		targets []model.AgentName
		noHooks bool
		claude  bool
		gemini  bool
	}{
		{"preset", base.Hooks, base.Agents.Targets, false, true, true},
		{"no hooks", base.Hooks, base.Agents.Targets, true, false, false},
		{"empty verify", model.HooksModel{}, base.Agents.Targets, false, false, false},
		{"windows only", model.HooksModel{VerifyCommandWindows: "reifu hook verify"}, base.Agents.Targets, false, false, false},
		{"unix only", model.HooksModel{VerifyCommandUnix: "reifu hook verify"}, base.Agents.Targets, false, false, false},
		{"both OS", model.HooksModel{VerifyCommandWindows: "a", VerifyCommandUnix: "b"}, base.Agents.Targets, false, true, true},
		{"claude only", base.Hooks, []model.AgentName{model.AgentClaude}, false, true, false},
		{"gemini only", base.Hooks, []model.AgentName{model.AgentGemini, model.AgentCodex}, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			cfg.Hooks = tc.hooks
			cfg.Agents.Targets = tc.targets
			files, err := RenderWithOptions(cfg, RenderOptions{NoHooks: tc.noHooks})
			if err != nil {
				t.Fatal(err)
			}
			for entry, auto := range map[string]bool{"CLAUDE.md": tc.claude, "GEMINI.md": tc.gemini, "AGENTS.md": false, "docs/agents/agy.md": false} {
				text := string(files[entry])
				marker := claudeAuto
				if entry == "GEMINI.md" {
					marker = geminiAuto
				}
				gotAuto := strings.Contains(text, "**自動検証**:") && strings.Contains(text, marker)
				if gotAuto != auto || strings.Contains(text, manual) == auto {
					t.Errorf("%s auto=%v, want %v:\n%s", entry, gotAuto, auto, text)
				}
			}
		})
	}
}

func TestBuiltinPresetsUseCoreLayout(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	for _, name := range []string{"minimal", "go-cli", "go-library", "go-wails", "rust-cli", "rust-tauri", "rust-rune", "python-uv", "ts-web", "ts-electron", "kotlin-android"} {
		_, cfg, err := presets.Load(name)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Links.Targets == nil || len(cfg.Links.Targets) != 0 || cfg.Agents.GeminiContextFile != "GEMINI.md" || cfg.Links.Mode != model.LinkModeAuto {
			t.Errorf("%s links = %+v, gemini_context_file = %q", name, cfg.Links, cfg.Agents.GeminiContextFile)
		}
		if _, err := embedded.ReadFile("embedded/agents/" + name + "/agy.md.tmpl"); err == nil {
			t.Errorf("preset %s must not have agy.md.tmpl (it collides with docs/agents/agy.md)", name)
		}
	}
}

// TestPresetCacheDirs checks T7 of spec 042: only the Go presets name the Go caches.
func TestPresetCacheDirs(t *testing.T) {
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	for _, name := range []string{"go-cli", "go-library", "go-wails", "minimal", "rust-cli", "rust-tauri", "rust-rune", "python-uv", "ts-web", "ts-electron", "kotlin-android"} {
		_, cfg, err := presets.Load(name)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		if strings.HasPrefix(name, "go-") {
			want = []string{"GOCACHE", "GOMODCACHE", "GOTMPDIR"}
		}
		if !slices.Equal(cfg.Workflow.CacheDirs, want) {
			t.Errorf("%s cache_dirs = %q, want %q", name, cfg.Workflow.CacheDirs, want)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("%s does not validate: %v", name, err)
		}
	}
}

// TestPresetTestSizes checks T11 of spec 043: the builtin presets moved their
// tests from verify_steps to test_sizes, and full resolves to the old tests.
func TestPresetTestSizes(t *testing.T) {
	uv := []string{"uv", "run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify"}
	with := func(prefix []string, args ...string) []string { return append(slices.Clone(prefix), args...) }
	cases := []struct {
		name      string
		verify    [][]string
		sizes     model.TestSizes
		gateSteps [][]string
		gateSizes model.TestSizes
		// oldTests are the test commands verify_steps ran before spec 043
		// (for presets added later, what full must resolve to).
		oldTests [][]string
	}{
		{
			name:   "go-cli",
			verify: [][]string{{"gofmt", "-s", "-w", "."}, {"go", "vet", "./..."}},
			sizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}},
				"medium": {{"go", "test", "./..."}},
				"large":  {{"go", "test", "-tags", "large", "./..."}},
			},
			gateSteps: [][]string{{"go", "vet", "./..."}},
			gateSizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}},
				"medium": {{"go", "test", "./..."}},
			},
			oldTests: [][]string{{"go", "test", "./..."}},
		},
		{
			name:   "go-library",
			verify: [][]string{{"gofmt", "-s", "-w", "."}, {"go", "vet", "./..."}},
			sizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}},
				"medium": {{"go", "test", "./..."}},
				"large":  {{"go", "test", "-tags", "large", "./..."}},
			},
			gateSteps: [][]string{{"go", "vet", "./..."}},
			gateSizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}},
				"medium": {{"go", "test", "./..."}},
			},
			oldTests: [][]string{{"go", "test", "./..."}},
		},
		{
			name: "go-wails",
			verify: [][]string{{"npm", "--prefix", "frontend", "run", "build"}, {"npm", "--prefix", "frontend", "run", "typecheck"},
				{"go", "fmt", "./..."}, {"go", "vet", "./..."}},
			sizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}, {"npm", "--prefix", "frontend", "test"}},
				"medium": {{"go", "test", "./..."}, {"npm", "--prefix", "frontend", "test"}},
				"large":  {{"go", "test", "-tags", "large", "./..."}, {"npm", "--prefix", "frontend", "test"}},
			},
			gateSteps: [][]string{{"npm", "--prefix", "frontend", "run", "build"}, {"npm", "--prefix", "frontend", "run", "typecheck"}, {"go", "vet", "./..."}},
			gateSizes: model.TestSizes{
				"small":  {{"go", "test", "-short", "./..."}, {"npm", "--prefix", "frontend", "test"}},
				"medium": {{"go", "test", "./..."}, {"npm", "--prefix", "frontend", "test"}},
			},
			oldTests: [][]string{{"go", "test", "./..."}, {"npm", "--prefix", "frontend", "test"}},
		},
		{
			name:   "rust-cli",
			verify: [][]string{{"cargo", "fmt", "--check"}, {"cargo", "clippy", "--all-targets"}},
			sizes: model.TestSizes{
				"small":  {{"cargo", "test", "--", "--skip", "medium_"}},
				"medium": {{"cargo", "test"}},
				"large":  {{"cargo", "test", "--", "--include-ignored"}},
			},
			gateSteps: [][]string{{"cargo", "fmt", "--check"}, {"cargo", "clippy", "--all-targets"}},
			gateSizes: model.TestSizes{
				"small":  {{"cargo", "test", "--", "--skip", "medium_"}},
				"medium": {{"cargo", "test"}},
			},
			oldTests: [][]string{{"cargo", "test"}},
		},
		{
			name:   "rust-tauri",
			verify: [][]string{{"npm", "run", "build"}, {"npm", "run", "typecheck"}, {"cargo", "fmt", "--all", "--check"}, {"cargo", "clippy", "--workspace", "--all-targets", "--", "-D", "warnings"}},
			sizes: model.TestSizes{
				"small":  {{"cargo", "test", "--workspace", "--", "--skip", "medium_"}, {"npm", "test"}},
				"medium": {{"cargo", "test", "--workspace"}, {"npm", "test"}, {"npm", "run", "test:medium"}},
				"large":  {{"cargo", "test", "--workspace", "--", "--include-ignored"}, {"npm", "test"}, {"npm", "run", "test:medium"}, {"npm", "run", "test:large"}},
			},
			gateSteps: [][]string{{"npm", "run", "build"}, {"npm", "run", "typecheck"}, {"cargo", "fmt", "--all", "--check"}, {"cargo", "clippy", "--workspace", "--all-targets", "--", "-D", "warnings"}},
			gateSizes: model.TestSizes{
				"small":  {{"cargo", "test", "--workspace", "--", "--skip", "medium_"}, {"npm", "test"}},
				"medium": {{"cargo", "test", "--workspace"}, {"npm", "test"}},
			},
			oldTests: [][]string{{"cargo", "test", "--workspace"}, {"npm", "test"}, {"npm", "run", "test:medium"}},
		},
		{
			name:   "rust-rune",
			verify: [][]string{{"cargo", "fmt", "--all", "--check"}, {"cargo", "clippy", "--workspace", "--all-targets", "--", "-D", "warnings"}},
			sizes: model.TestSizes{
				"small":  {{"cargo", "test", "--workspace", "--", "--skip", "medium_"}},
				"medium": {{"cargo", "test", "--workspace"}},
				"large":  {{"cargo", "test", "--workspace", "--", "--include-ignored"}},
			},
			gateSteps: [][]string{{"cargo", "fmt", "--all", "--check"}, {"cargo", "clippy", "--workspace", "--all-targets", "--", "-D", "warnings"}},
			gateSizes: model.TestSizes{
				"small":  {{"cargo", "test", "--workspace", "--", "--skip", "medium_"}},
				"medium": {{"cargo", "test", "--workspace"}},
			},
			oldTests: [][]string{{"cargo", "test", "--workspace"}},
		},
		{
			name:   "ts-web",
			verify: [][]string{{"npm", "run", "lint"}},
			sizes: model.TestSizes{
				"small":  {{"npm", "test"}},
				"medium": {{"npm", "test"}, {"npm", "run", "test:medium"}},
				"large":  {{"npm", "test"}, {"npm", "run", "test:medium"}, {"npm", "run", "test:large"}},
			},
			gateSteps: [][]string{{"npm", "run", "lint"}},
			gateSizes: model.TestSizes{"small": {{"npm", "test"}}},
			// hook verify skips the undefined test:medium script, so full runs npm test as before.
			oldTests: [][]string{{"npm", "test"}, {"npm", "run", "test:medium"}},
		},
		{
			name:   "ts-electron",
			verify: [][]string{{"npm", "run", "lint"}, {"npm", "run", "typecheck"}},
			sizes: model.TestSizes{
				"small":  {{"npm", "test"}},
				"medium": {{"npm", "test"}, {"npm", "run", "test:medium"}},
				"large":  {{"npm", "test"}, {"npm", "run", "test:medium"}, {"npm", "run", "test:large"}},
			},
			gateSteps: [][]string{{"npm", "run", "lint"}, {"npm", "run", "typecheck"}},
			gateSizes: model.TestSizes{
				"small":  {{"npm", "test"}},
				"medium": {{"npm", "test"}, {"npm", "run", "test:e2e"}},
			},
			oldTests: [][]string{{"npm", "test"}, {"npm", "run", "test:medium"}},
		},
		{
			name:   "python-uv",
			verify: [][]string{with(uv, "ruff", "format", "--check", "."), with(uv, "ruff", "check", ".")},
			sizes: model.TestSizes{
				"small": {with(uv, "pytest", "-m", "not slow")},
				"large": {with(uv, "--extra", "slow", "pytest")},
			},
			gateSteps: [][]string{with(uv, "ruff", "format", "--check", "."), with(uv, "ruff", "check", ".")},
			gateSizes: model.TestSizes{"small": {with(uv, "pytest", "-m", "not slow")}},
			oldTests:  [][]string{with(uv, "pytest", "-m", "not slow")},
		},
		{
			name:   "kotlin-android",
			verify: [][]string{{"./gradlew", "lintDebug"}},
			sizes: model.TestSizes{
				"small": {{"./gradlew", "testDebugUnitTest"}},
				"large": {{"./gradlew", "testDebugUnitTest"}, {"./gradlew", "connectedDebugAndroidTest"}},
			},
			gateSteps: [][]string{{"./gradlew", "lintDebug"}},
			gateSizes: model.TestSizes{"small": {{"./gradlew", "testDebugUnitTest"}}},
			oldTests:  [][]string{{"./gradlew", "testDebugUnitTest"}},
		},
		{name: "minimal"},
	}
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg, err := presets.Load(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.Validate(); err != nil {
				t.Fatal(err)
			}
			w := cfg.Workflow
			if !slices.EqualFunc(w.VerifySteps, tc.verify, slices.Equal) {
				t.Errorf("verify_steps = %q, want %q", w.VerifySteps, tc.verify)
			}
			if !w.TestSizes.Equal(tc.sizes) || (tc.sizes == nil) != (w.TestSizes == nil) {
				t.Errorf("test_sizes = %q, want %q", w.TestSizes, tc.sizes)
			}
			if !w.GateTestSizes.Equal(tc.gateSizes) {
				t.Errorf("gate_test_sizes = %q, want %q", w.GateTestSizes, tc.gateSizes)
			}
			if !slices.EqualFunc(w.GateSteps, tc.gateSteps, slices.Equal) {
				t.Errorf("gate_steps = %q, want %q", w.GateSteps, tc.gateSteps)
			}
			for _, step := range w.VerifySteps {
				for _, steps := range w.TestSizes {
					if slices.ContainsFunc(steps, func(s []string) bool { return slices.Equal(s, step) }) {
						t.Errorf("verify_steps still runs the test %q", step)
					}
				}
				if slices.Contains(step, "test") || slices.Contains(step, "pytest") || slices.Contains(step, "testDebugUnitTest") {
					t.Errorf("verify_steps still runs a test: %q", step)
				}
			}
			_, full, err := model.ResolveTestSize(w.TestSizes, model.TestSizeFull)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(full, tc.oldTests, slices.Equal) {
				t.Errorf("full resolves to %q, want the old tests %q", full, tc.oldTests)
			}
			if tc.name == "ts-electron" {
				for _, want := range []string{"`workflow.gate_test_sizes` の `medium`", "`small` のフェーズでは回りません"} {
					if !strings.Contains(w.SetupNote, want) {
						t.Errorf("ts-electron setup_note lacks %q", want)
					}
				}
				if strings.Contains(w.SetupNote, "`workflow.gate_steps`") {
					t.Errorf("ts-electron setup_note still points at workflow.gate_steps: %s", w.SetupNote)
				}
			}
		})
	}
}

// checkTestSizeDocs checks T12 of spec 043 for one preset's rendered files.
func checkTestSizeDocs(t *testing.T, name string, files map[string][]byte, guide []byte) {
	t.Helper()
	addFeature := []string{"種別（Small／Medium／Large／手動）", "以前の「単体」は多くが Small", "`reifu hook verify --size large`",
		"`* **テスト**: small`、`medium`、`full`", "`workflow.test_sizes`", "書かなければ `full` と同じ", "`large` は書けない", "最後のフェーズで reifu が回す",
		"Core ロジック（`* **テスト**: small`）と CLI・外部配線／結合テスト（`* **テスト**: medium`）を別フェーズに分け"}
	for path, phrases := range map[string][]string{
		"prompts/add_feature.md": addFeature,
		"prompts/spec_review.md": {"種別（Small／Medium／Large／手動）", "子プロセス・Git・ローカルのサーバーを使うのに Small になっていないか",
			"`* **テスト**:`", "Medium のテストを割り当てたフェーズが `small` になっていないか", "いつ・誰が回すか"},
		"prompts/review.md": {"種別どおりの大きさ", "Small のテストが子プロセス・Git・ネットワークを使っていないか", "Small のコマンドで外れる形",
			"`workflow.verify_steps`・`workflow.test_sizes`・`workflow.gate_test_sizes`", "`* **テスト**:`", "検証を弱めていないか",
			"`reifu` のゲートで直前に通過済みのコマンドがプロンプトに記載されていれば再実行しない"},
		"prompts/phase0.md": {"Small（1 プロセスの中でメモリか一時ディレクトリだけ）", "Medium（", "Large（", "「テストの大きさ」の規約",
			"`* **テスト**: small`・`medium`・`full`", "`workflow.test_sizes`",
			"Core ロジック（`small`）と CLI・外部配線／結合テスト（`medium`）を別フェーズに分け"},
		"prompts/README.md":              {"`workflow.gate_steps`", "`workflow.gate_test_sizes`", "`reifu gate approve` で承認"},
		"docs/design/03_architecture.md": {"1. **Small**", "2. **Medium**", "3. **Large**", "`workflow.verify_steps` に続けてフェーズの大きさの `workflow.test_sizes` のコマンドを回す"},
		"CORE.md":                        {"`workflow.test_sizes` があれば、自分で回すテストもフェーズの大きさまでに留める"},
	} {
		for _, phrase := range phrases {
			if !bytes.Contains(files[path], []byte(phrase)) {
				t.Errorf("%s missing %q", path, phrase)
			}
		}
	}
	for _, phrase := range addFeature {
		if !bytes.Contains(guide, []byte(phrase)) {
			t.Errorf("FeatureGuide missing %q", phrase)
		}
	}
	for path, old := range map[string]string{
		"prompts/add_feature.md":         "種別（単体／結合／手動）",
		"docs/design/03_architecture.md": "**単体テスト**:",
	} {
		if bytes.Contains(files[path], []byte(old)) {
			t.Errorf("%s keeps the old text %q", path, old)
		}
	}
	for _, path := range []string{"prompts/add_feature.md", "prompts/spec_review.md", "prompts/review.md", "prompts/phase0.md"} {
		for _, tool := range []string{"WebSearch", "`Skill`", "TodoWrite", "apply_patch"} {
			if bytes.Contains(files[path], []byte(tool)) {
				t.Errorf("%s names the agent tool %q", path, tool)
			}
		}
	}

	section := devCommandsSection(string(files[CorePath]))
	if name == "minimal" {
		if strings.Contains(section, "### テストの大きさ") {
			t.Errorf("minimal CORE.md has the test size subsection:\n%s", section)
		}
		return
	}
	common := []string{"### テストの大きさ", "**Small**", "**Medium**", "**Large**", "`REIFU_TEST_SIZE`", "`workflow.test_sizes`",
		"フェーズ計画の最後のフェーズで回る", "`reifu hook verify --size large`", "迷ったら大きい方にする"}
	specific := map[string][]string{
		"go-cli":     {"- small — `go test -short ./...`", "`if testing.Short() { t.Skip(", "`//go:build large`"},
		"go-library": {"- small — `go test -short ./...`", "`if testing.Short() { t.Skip(", "`//go:build large`"},
		"go-wails":   {"- small — `go test -short ./...`・`npm --prefix frontend test`", "`if testing.Short() { t.Skip(", "`//go:build large`", "`frontend/` のテストは Small だけ"},
		"rust-cli":   {"- small — `cargo test -- --skip medium_`", "`medium_` で始める", "`#[ignore = \"large\"]`", "`#![cfg(feature = \"medium\")]`", "`cargo test --features medium`"},
		"rust-tauri": {"- small — `cargo test --workspace -- --skip medium_`・`npm test`", "- medium — `cargo test --workspace`・`npm test`・`npm run test:medium`", "`medium_` で始める", "`#[ignore = \"large\"]`", "`cargo test --workspace --features medium`", "`test:medium`・`test:large` のスクリプト"},
		"rust-rune":  {"- small — `cargo test --workspace -- --skip medium_`", "`medium_` で始める", "`#[ignore = \"large\"]`", "`cargo test --workspace --features medium`", "`rune::Runtime` の単体テスト"},
		"ts-web":     {"- medium — `npm test`・`npm run test:medium`", "`test:medium`・`test:large` のスクリプト"},
		"ts-electron": {"- medium — `npm test`・`npm run test:medium`", "`test:medium`・`test:large` のスクリプト",
			"- small — `npm test`", "- medium — `npm test`・`npm run test:e2e`", "`workflow.gate_test_sizes` の `medium`", "`small` のフェーズでは回らない"},
		"python-uv":      {"`slow` マーカー", "`-m \"not slow and not medium\"`", "`workflow.test_sizes.large` から `--extra slow` を省く"},
		"kotlin-android": {"- large — `./gradlew testDebugUnitTest`・`./gradlew connectedDebugAndroidTest`", "instrumented テスト（`connectedDebugAndroidTest`）を Large"},
	}[name]
	for _, phrase := range append(common, specific...) {
		if !strings.Contains(section, phrase) {
			t.Errorf("%s CORE.md Development commands lacks %q:\n%s", name, phrase, section)
		}
	}
	if name == "ts-electron" {
		codex := files["docs/agents/codex.md"]
		for _, want := range []string{"`workflow.gate_test_sizes` の `medium`", "`small` のフェーズでは回りません"} {
			if !bytes.Contains(codex, []byte(want)) {
				t.Errorf("ts-electron codex.md lacks %q:\n%s", want, codex)
			}
		}
		if bytes.Contains(codex, []byte("workflow.gate_steps")) {
			t.Errorf("ts-electron codex.md still points at workflow.gate_steps:\n%s", codex)
		}
	}
}

// TestPresetParallelTestGuidance checks T1 of spec 047: every preset's CORE.md
// includes the shared test-isolation / parallelism guidance, and the Go
// presets also instruct calling t.Parallel() on independent tests.
func TestPresetParallelTestGuidance(t *testing.T) {
	t.Parallel()
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}
	for _, name := range []string{"go-cli", "go-library", "go-wails", "rust-cli", "rust-tauri", "rust-rune", "ts-web", "ts-electron", "python-uv", "kotlin-android", "minimal"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, cfg, err := presets.Load(name)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Project.Name = "demo"
			files, err := Render(cfg, true)
			if err != nil {
				t.Fatal(err)
			}
			core := string(files[CorePath])
			if !strings.Contains(core, "独立・並列に保って速く回す") {
				t.Errorf("%s CORE.md missing shared parallel test guidance", name)
			}
			hasGoParallel := strings.Contains(core, "`t.Parallel()`")
			if wantGo := strings.HasPrefix(name, "go-"); hasGoParallel != wantGo {
				t.Errorf("%s CORE.md t.Parallel() = %v, want %v", name, hasGoParallel, wantGo)
			}
		})
	}
}

// renderBuiltin loads and renders a builtin preset with docs.
func renderBuiltin(t *testing.T, name string) (model.ReifuConfig, map[string]string) {
	t.Helper()
	_, cfg, err := (Presets{Dir: filepath.Join(t.TempDir(), "presets")}).Load(name)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Project.Name = "demo"
	files, err := Render(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	text := make(map[string]string, len(files))
	for path, content := range files {
		text[path] = string(content)
	}
	return cfg, text
}

// TestGUIPresetVerifyOrder checks T3 of spec 051: the frontend is built before
// anything compiles the backend, and no step starts a GUI.
func TestGUIPresetVerifyOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		preset   string
		build    string   // the frontend build; empty when there is no frontend
		compiles []string // prefixes of the commands that compile the backend
	}{
		{preset: "go-library", compiles: []string{"go vet", "go test"}},
		{preset: "go-wails", build: "npm --prefix frontend run build", compiles: []string{"go vet", "go test", "go build"}},
		{preset: "rust-tauri", build: "npm run build", compiles: []string{"cargo clippy", "cargo test", "cargo build"}},
		{preset: "rust-rune", compiles: []string{"cargo clippy", "cargo test"}},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			t.Parallel()
			cfg, _ := renderBuiltin(t, tc.preset)
			w := cfg.Workflow
			check := func(label string, steps [][]string) {
				var lines []string
				for _, step := range steps {
					lines = append(lines, strings.Join(step, " "))
				}
				first := slices.IndexFunc(lines, func(line string) bool {
					return slices.ContainsFunc(tc.compiles, func(prefix string) bool { return strings.HasPrefix(line, prefix) })
				})
				if first < 0 {
					t.Errorf("%s never compiles the backend: %q", label, lines)
				}
				if build := slices.Index(lines, tc.build); tc.build != "" && (build < 0 || build >= first) {
					t.Errorf("%s builds the frontend at %d, but compiles at %d: %q", label, build, first, lines)
				}
				for _, line := range lines {
					for _, gui := range []string{"wails3", "go run", "npm run tauri", "cargo run", "cargo tauri", "rune"} {
						if strings.HasPrefix(line, gui) {
							t.Errorf("%s may start a GUI or need its CLI: %q", label, line)
						}
					}
				}
			}
			for _, size := range []string{"small", "medium", "large"} {
				check("verify "+size, slices.Concat(w.VerifySteps, w.TestSizes[size]))
			}
			for _, size := range []string{"small", "medium"} {
				check("gate "+size, slices.Concat(w.GateSteps, w.GateTestSizes[size]))
			}
		})
	}
}

// TestLibraryAndGUIPresetRules checks T4 of spec 051: the workflow values,
// permissions and rules that only the library and GUI presets have.
func TestLibraryAndGUIPresetRules(t *testing.T) {
	t.Parallel()
	reifuAllow := []string{"reifu version", "reifu status*", "reifu link --check", "reifu hook verify"}
	const (
		archPath   = "docs/design/03_architecture.md"
		rulesPath  = "docs/design/04_architecture_rules.md"
		phase0Path = "prompts/phase0.md"
		codexPath  = "docs/agents/codex.md"
	)
	goCLICfg, goCLI := renderBuiltin(t, "go-cli")
	cases := []struct {
		preset, heading string
		stack, linter   string
		gateTimeout     string // empty for the default
		requireFiles    []string
		commands        []string
		strictAllow     []string // without the shared reifu commands
		addDeny         []string // on top of go-cli's deny_commands
		addDenyPaths    []string // on top of go-cli's deny_paths
		gitignore       []string
		setupNote       []string
		files           map[string][]string // phrases each file must have
		absent          map[string][]string // phrases each file must not have
		// forbidCommands must not occur in commands, verify_steps, gates or test sizes.
		forbidCommands []string
	}{
		{
			preset: "go-library", heading: "### Go ライブラリの決まり",
			stack: "Go 1.23+（ライブラリ）", linter: "gofmt -s -w . / go vet ./...",
			requireFiles: []string{"go.mod"},
			commands: []string{"Setup=go mod download", "Format=gofmt -s -w .", "Lint=go vet ./...", "Test=go test ./...",
				"Docs=go doc -all .", "Build=go build ./..."},
			strictAllow: []string{"go mod download", "gofmt *", "go vet *", "go doc *", "go test *", "go build *"},
			gitignore:   []string{"*.exe", "*.test", "*.out", "coverage.out"},
			setupNote: []string{"`go mod init <公開する module path>`", "公開 API は小さく", "`internal/`", "doc comment", "`Example` テスト",
				"`/v2`", "後方互換", "`log.Fatal`・`os.Exit`・`panic`"},
			files: map[string][]string{
				CorePath: {"§3 の 3 層と `features/` は、このライブラリには求めない", "公開パッケージはルート", "実装は `internal/` に置く",
					"3 層を求めるほかの記述（`docs/design/`・`prompts/`）よりこの節を優先する"},
				archPath:   {"公開パッケージをルート", "3 層と `features/` は求めない", "internal/parser/"},
				rulesPath:  {"**ライブラリの読み替え", "`os.Exit`・`log.Fatal*`・`fmt.Print*`・`os.Stdout`・`os.Stderr` を使っていないこと"},
				phase0Path: {"公開パッケージと `internal/` の境界（3 層と `features/` は求めない"},
			},
			absent: map[string][]string{
				archPath:   {"機能ごとの縦割りに従う", "features/task/", "Presentation / Core / Infra"},
				phase0Path: {"機能ごとの縦割りに従う"},
			},
			forbidCommands: []string{"go run"},
		},
		{
			preset: "go-wails", heading: "### Wails の決まり",
			stack:        "Go 1.26+ / Wails v3 / TypeScript",
			linter:       "go fmt ./... / go vet ./... / tsc --noEmit（npm --prefix frontend run typecheck）",
			requireFiles: []string{"go.mod", "frontend/package.json"},
			commands: []string{"Setup=go mod download", "Setup frontend=npm --prefix frontend install", "Run=wails3 dev -config ./build/config.yml",
				"Bindings=wails3 task common:generate:bindings", "Format=go fmt ./...", "Lint=go vet ./...",
				"Typecheck=npm --prefix frontend run typecheck", "Test=go test ./...", "Test frontend=npm --prefix frontend test",
				"Build=wails3 build", "Package=wails3 package"},
			strictAllow: []string{"go mod download", "go fmt *", "go vet *", "go test *", "go build *",
				"npm --prefix frontend install", "npm --prefix frontend run build", "npm --prefix frontend run typecheck", "npm --prefix frontend test",
				"wails3 dev -config ./build/config.yml", "wails3 task common:generate:bindings", "wails3 build", "wails3 package", "wails3 doctor"},
			gitignore: []string{".task/", "bin/", "frontend/dist/", "frontend/node_modules/", "*.exe", "*.test", "*.out", "coverage.out"},
			setupNote: []string{"v2 の `wails dev`・`wails.json` は使わない", "`bin/`",
				"プロジェクトの外の空の一時ディレクトリで `wails3 init -n <name> -t <TypeScript の雛形> -mod <module path>`", "`changeme`",
				"`.git/` は除く", "ルートに既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足します",
				"`\"private\": true`", "`tsc --noEmit`", "`vue-tsc --noEmit`", "`svelte-check`", "`vitest run`", "最初のテストを 1 件", "5 系",
				"直後に `wails3 task common:generate:bindings` でバインディングを 1 回作り、`frontend/bindings` をコミット",
				"引数なしの `wails3 generate bindings` は JavaScript を出すので使いません", "`//go:embed`", "Wails に依存しない `internal/`",
				"`ignore ./frontend/node_modules`", "`gofmt -w .` は使いません", "`wails3 doctor`", "GTK / WebKitGTK", "Setup の 2 つを 1 回動かします"},
			files: map[string][]string{
				CorePath: {"Setup の直後に `wails3 task common:generate:bindings`", "`frontend/bindings` をコミット", "`gofmt -w .` は",
					"コードを変えずに不足しているものを報告する", "Setup の 2 つを 1 回動かす", "`frontend/` のテストは Small だけ"},
				archPath:  {"機能ごとの縦割りに従う"},
				rulesPath: {"**Wails の配置", "`github.com/wailsapp/wails`"},
				codexPath: {"GUI の起動はサンドボックスの中で確かめません", "どの形でも GUI を起動しないでください", "`docs/design/03_architecture.md`", "BLOCKED にしない"},
			},
			absent: map[string][]string{
				codexPath: {"確認済み", "確認された", "Electron"},
			},
			forbidCommands: []string{"gofmt", "wails3 generate bindings", "go run"},
		},
		{
			preset: "rust-tauri", heading: "### Tauri の決まり",
			stack:        "Rust / Tauri 2 / TypeScript (Vite)",
			linter:       "cargo fmt --all --check / cargo clippy --workspace --all-targets -- -D warnings / tsc --noEmit（npm run typecheck）",
			gateTimeout:  "30m",
			requireFiles: []string{"Cargo.toml", "src-tauri/Cargo.toml", "package.json"},
			commands: []string{"Setup=npm install", "Run=npm run tauri dev", "Format=cargo fmt --all", "Lint=cargo clippy --workspace --all-targets -- -D warnings",
				"Typecheck=npm run typecheck", "Test=cargo test --workspace", "Test frontend=npm test", "Build frontend=npm run build", "Build=npm run tauri build"},
			strictAllow: []string{"cargo fetch", "cargo check *", "cargo fmt *", "cargo clippy *", "cargo test *", "cargo build *",
				"npm install", "npm run build", "npm run typecheck", "npm test", "npm run test:medium", "npm run test:large", "npm run tauri dev", "npm run tauri build"},
			addDeny:      []string{"cargo publish*"},
			addDenyPaths: []string{"*.key", "**/*.key", "*.pfx", "**/*.pfx", "*.p12", "**/*.p12"},
			gitignore:    []string{"target/", "node_modules/", "dist/", "src-tauri/gen/schemas/", "coverage/", "*.pdb", "*.key", "*.pfx", "*.p12"},
			setupNote: []string{"プロジェクトの外の空の一時ディレクトリで作ります", "`.git/` は除く", "ルートに既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足します",
				"Cargo workspace の `Cargo.toml`", "`src-tauri/` にアプリのクレート", "`\"private\": true`", "`tauri build` は含めない", "`tsc --noEmit`", "`vitest run`", "最初のテストを 1 件",
				"`frontendDist` を `../dist`", "`devUrl` を Vite の開発サーバーの URL", "`strictPort: true`", "`beforeDevCommand` を `npm run dev`", "`beforeBuildCommand` を `npm run build`",
				"`crates/<app>-core`", "capabilities / permissions は必要最小限", "`null` にしない", "command の引数は Rust 側で検証", "`TAURI_SIGNING_PRIVATE_KEY`",
				"前提条件（Prerequisites）を OS ごとに", "WebKitGTK", "`cargo clippy` もコンパイルで失敗"},
			files: map[string][]string{
				CorePath: {"コードを変えずに不足しているものを報告する", "`npm install` を 1 回動かす", "Tauri に依存しないクレート（`crates/<app>-core`）", "CSP を `null` にしない",
					"`TAURI_SIGNING_PRIVATE_KEY` の値と鍵ファイルをコミットしない"},
				archPath:  {"機能ごとの縦割りに従う"},
				rulesPath: {"**Tauri の配置", "**Tauri・Rune:** 上の検査に加え、Core のクレートが `tauri`"},
				codexPath: {"GUI の起動はサンドボックスの中で確かめません", "どの形でも GUI を起動しないでください", "`docs/design/03_architecture.md`", "BLOCKED にしない"},
			},
			absent: map[string][]string{
				CorePath:  {"`cargo test --features medium`"},
				codexPath: {"確認済み", "確認された", "Electron"},
			},
		},
		{
			preset: "rust-rune", heading: "### Rune の決まり",
			stack: "Rust / Rune（anomalyco/rune）", linter: "cargo fmt --all --check / cargo clippy --workspace --all-targets -- -D warnings",
			gateTimeout:  "30m",
			requireFiles: []string{"Cargo.toml"},
			commands: []string{"Setup=cargo fetch", "Run=cargo run", "Snapshot=cargo run -- --snap target/snap.png --scene <name>", "Format=cargo fmt --all",
				"Lint=cargo clippy --workspace --all-targets -- -D warnings", "Test=cargo test --workspace", "Build=cargo build --release"},
			strictAllow: []string{"cargo fetch", "cargo check *", "cargo run *", "cargo fmt *", "cargo clippy *", "cargo test *", "cargo build *", "rune check", "rune doctor"},
			addDeny:     []string{"cargo publish*"},
			gitignore:   []string{"target/", "*.pdb"},
			setupNote: []string{"プロジェクトの外の空の一時ディレクトリで作ります", "`.git/` は除く", "ルートに既にあるファイルは上書きせず、`.gitignore` は足りない行だけを足します",
				"`cargo add rune` を使いません", "rev = \"<40 桁の SHA>\"", "同じ URL・同じ rev", "`git ls-remote https://github.com/anomalyco/rune refs/heads/dev`",
				"CLI は任意", "`cargo install --git https://github.com/anomalyco/rune --rev <rev> rune-cli`", "`rune new <name>`", "`examples/hello` を正とします",
				"`rust-toolchain.toml`", "1.99.1", "MSVC"},
			files: map[string][]string{
				CorePath: {"`cargo add rune` を使わない", "40 桁の rev で固定", "`cargo run -- --snap target/snap.png --scene <name>`", "自分で見て確かめる",
					"`rune::Runtime` の単体テスト", "`--snap` で起動するテストは別プロセスなので Medium"},
				archPath:  {"機能ごとの縦割りに従う"},
				rulesPath: {"**Rune の配置", "`rune`（関連クレートを含む）に依存していない"},
				codexPath: {"GUI の起動はサンドボックスの中で確かめません", "引数なしの `cargo run` は実行しないでください", "`--snap`", "`docs/design/03_architecture.md`", "BLOCKED にしない"},
			},
			absent: map[string][]string{
				CorePath:  {"`cargo test --features medium`"},
				codexPath: {"確認済み", "確認された", "Electron"},
			},
			forbidCommands: []string{"rune check", "rune doctor", "rune dev"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			t.Parallel()
			cfg, files := renderBuiltin(t, tc.preset)
			w := cfg.Workflow
			if w.Stack != tc.stack || w.Linter != tc.linter {
				t.Errorf("stack = %q, linter = %q", w.Stack, w.Linter)
			}
			if w.GateTimeout != tc.gateTimeout {
				t.Errorf("gate_timeout = %q, want %q", w.GateTimeout, tc.gateTimeout)
			}
			var commands, lines []string
			for _, command := range w.Commands {
				commands = append(commands, command.Step+"="+command.Run)
				lines = append(lines, command.Run)
			}
			for label, got := range map[string][2][]string{
				"require_files":         {w.RequireFiles, tc.requireFiles},
				"commands":              {commands, tc.commands},
				"gitignore":             {w.Gitignore, tc.gitignore},
				"strict_allow_commands": {cfg.Permissions.StrictAllowCommands, slices.Concat(tc.strictAllow, reifuAllow)},
				"deny_commands":         {cfg.Permissions.DenyCommands, slices.Concat(goCLICfg.Permissions.DenyCommands, tc.addDeny)},
				"deny_paths":            {cfg.Permissions.DenyPaths, slices.Concat(goCLICfg.Permissions.DenyPaths, tc.addDenyPaths)},
			} {
				if !slices.Equal(got[0], got[1]) {
					t.Errorf("%s = %q, want %q", label, got[0], got[1])
				}
			}
			// A wildcard here would allow publish, exec or any package and task.
			// rust-rune keeps "cargo run *" because --snap needs it.
			for _, allowed := range cfg.Permissions.StrictAllowCommands {
				for _, tool := range []string{"npm", "wails3", "go run", "cargo run"} {
					if strings.HasPrefix(allowed, tool) && strings.Contains(allowed, "*") && !(tc.preset == "rust-rune" && tool == "cargo run") {
						t.Errorf("strict_allow_commands has the wildcard %q", allowed)
					}
				}
			}

			groups := slices.Concat([][][]string{w.VerifySteps, w.GateSteps},
				slices.Collect(maps.Values(w.TestSizes)), slices.Collect(maps.Values(w.GateTestSizes)))
			for _, step := range slices.Concat(groups...) {
				lines = append(lines, strings.Join(step, " "))
			}
			for _, line := range lines {
				for _, bad := range tc.forbidCommands {
					if strings.Contains(line, bad) {
						t.Errorf("command %q uses %q", line, bad)
					}
				}
			}

			for _, phrase := range tc.setupNote {
				if !strings.Contains(w.SetupNote, phrase) {
					t.Errorf("setup_note lacks %q", phrase)
				}
			}
			if strings.Contains(w.SetupNote, "§") {
				t.Errorf("setup_note cites a spec section: %s", w.SetupNote)
			}
			if !strings.Contains(files[phase0Path], w.SetupNote) {
				t.Error("phase0.md lacks the setup_note")
			}
			section := devCommandsSection(files[CorePath])
			if strings.Count(section, "\n"+tc.heading+"\n\n初期セットアップは `.reifu.jsonc` の `workflow.setup_note` に従う。\n") != 1 {
				t.Errorf("CORE.md lacks the subsection %q:\n%s", tc.heading, section)
			}
			for path, phrases := range tc.files {
				for _, phrase := range phrases {
					if !strings.Contains(files[path], phrase) {
						t.Errorf("%s lacks %q", path, phrase)
					}
				}
			}
			for path, phrases := range tc.absent {
				for _, phrase := range phrases {
					if strings.Contains(files[path], phrase) {
						t.Errorf("%s has %q", path, phrase)
					}
				}
			}
		})
	}

	// Controls: go-cli keeps the 3-layer text and no other preset gets a new subsection.
	for path, phrases := range map[string][]string{
		archPath:   {"3 層（Presentation → Core ← Infra）と機能ごとの縦割りに従う", "features/task/"},
		phase0Path: {"3 層と機能ごとの縦割りに従う"},
	} {
		for _, phrase := range phrases {
			if !strings.Contains(goCLI[path], phrase) {
				t.Errorf("go-cli %s lost %q", path, phrase)
			}
		}
	}
	for _, name := range []string{"minimal", "go-cli", "rust-cli"} {
		cfg, files := renderBuiltin(t, name)
		if slices.Contains(cfg.Permissions.DenyCommands, "cargo publish*") {
			t.Errorf("%s denies cargo publish", name)
		}
		for _, tc := range cases {
			if strings.Contains(files[CorePath], tc.heading) {
				t.Errorf("%s CORE.md has %q", name, tc.heading)
			}
		}
	}
}
