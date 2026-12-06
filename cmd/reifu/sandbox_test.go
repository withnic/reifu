package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const networkMaster = ".reifu.jsonc"

func checkNetworkReport(t *testing.T, out string, access, changed, synced bool) {
	t.Helper()
	var got map[string]bool
	parseCLIJSON(t, out, &got)
	want := map[string]bool{"network_access": access, "changed": changed, "synced": synced}
	if len(got) != len(want) {
		t.Fatalf("network report = %v, want %v", got, want)
	}
	for key, value := range want {
		if actual, ok := got[key]; !ok || actual != value {
			t.Fatalf("network report = %v, want %v", got, want)
		}
	}
}

func TestSandboxNetworkEdits(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"existing", "{\n  // project\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1,\n\n  \"sandbox\": {\n    \"network_access\": /* switch */ false, // keep\n    \"mode\": \"workspace-write\"\n  }\n}\n",
			"{\n  // project\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1,\n\n  \"sandbox\": {\n    \"network_access\": /* switch */ true, // keep\n    \"mode\": \"workspace-write\"\n  }\n}\n"},
		{"missing key", "{\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1,\n  \"sandbox\": {\n    \"mode\": \"workspace-write\", // keep\n\n  }\n}\n",
			"{\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1,\n  \"sandbox\": {\n    \"mode\": \"workspace-write\", // keep\n\n    \"network_access\": true\n  }\n}\n"},
		{"missing sandbox", "{\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1 // keep\n\n}\n",
			"{\n  \"project\": {\"preset\": \"minimal\"},\n  \"version\": 1, // keep\n\n  \"sandbox\": {\"network_access\": true}\n}\n"},
		{"empty sandbox", `{"version": 1, "project": {"preset": "minimal"}, "sandbox": {/*keep*/}}` + "\n",
			`{"version": 1, "project": {"preset": "minimal"}, "sandbox": {/*keep*/ "network_access": true}}` + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			s := cliTest{t: t, root: root, workDir: root}
			s.write(networkMaster, tc.before)
			out, stderr := s.run(0, "sandbox", "network", "--json")
			checkNetworkReport(t, out, false, false, false)
			if stderr != "" || s.read(networkMaster) != tc.before {
				t.Fatalf("query changed master or wrote stderr: %q", stderr)
			}
			out, stderr = s.run(0, "sandbox", "network", "on", root, "--json")
			checkNetworkReport(t, out, true, true, true)
			if got := s.read(networkMaster); got != tc.after || stderr != "" {
				t.Fatalf("master = %q, want %q; stderr = %q", got, tc.after, stderr)
			}
			master := filepath.Join(root, networkMaster)
			stamp := time.Unix(1700000000, 0)
			if err := os.Chtimes(master, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			state := s.read(".reifu.state.json")
			if err := fsx.WithFileLock(root, func() error {
				out, _ = s.run(0, "sandbox", "network", "on", "--json")
				checkNetworkReport(t, out, true, false, false)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(master)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(stamp) || s.read(networkMaster) != tc.after || s.read(".reifu.state.json") != state {
				t.Fatal("same-value request rewrote project files")
			}
		})
	}
}

func TestSandboxNetworkSyncAndStatus(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, presets: t.TempDir()}
	out, _ := s.run(0, "help", "sandbox", "network")
	contains(t, out, "sandbox network")
	out, _ = s.run(0, "status", "--json")
	var report model.StatusReport
	parseCLIJSON(t, out, &report)
	if report.Sandbox != nil {
		t.Fatalf("sandbox present without a master: %+v", report.Sandbox)
	}
	s.run(0, "init", root, "--preset", "minimal")
	const codex = ".codex/config.toml"
	contains(t, s.read(codex), "network_access = true")
	out, _ = s.run(0, "sandbox", "network", "off", "--json")
	checkNetworkReport(t, out, false, true, true)
	contains(t, s.read(codex), "network_access = false")
	out, _ = s.run(0, "status", "--json")
	parseCLIJSON(t, out, &report)
	if report.Sandbox == nil || report.Sandbox.Mode != "workspace-write" || report.Sandbox.NetworkAccess {
		t.Fatalf("unexpected sandbox status: %+v", report.Sandbox)
	}
	out, _ = s.run(0, "sandbox", "network", "on", "--json")
	checkNetworkReport(t, out, true, true, true)
	contains(t, s.read(codex), "network_access = true")

	drifted := strings.Replace(s.read(codex), `sandbox_mode = "workspace-write"`, `sandbox_mode = "read-only"`, 1)
	s.write(codex, drifted)
	_, drift := s.run(2, "sync")
	contains(t, drift, "DRIFTED")
	out, conflict := s.run(2, "sandbox", "network", "off", "--json")
	checkNetworkReport(t, out, false, true, false)
	contains(t, conflict, "CONFLICT")
	_, syncConflict := s.run(2, "sync")
	if conflict != syncConflict || s.read(codex) != drifted {
		t.Fatalf("toggle stderr = %q, sync stderr = %q", conflict, syncConflict)
	}
	contains(t, s.read(networkMaster), `"network_access":false`)
}

func TestSandboxNetworkInvalidMaster(t *testing.T) {
	for _, tc := range []struct{ name, contents string }{
		{"missing", ""},
		{"directory", ""},
		{"syntax", `{"version":`},
		{"validation", `{"version": 2}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			s := cliTest{t: t, root: root, workDir: root}
			if tc.name == "directory" {
				if err := os.Mkdir(filepath.Join(root, networkMaster), 0755); err != nil {
					t.Fatal(err)
				}
			} else if tc.contents != "" {
				s.write(networkMaster, tc.contents)
			}
			out, stderr := s.run(1, "sandbox", "network", "on", "--json")
			if out != "" {
				t.Fatalf("unexpected stdout: %q", out)
			}
			contains(t, stderr, networkMaster)
			missing(t, filepath.Join(root, ".reifu.state.json"))
			missing(t, filepath.Join(root, ".codex"))
			switch tc.name {
			case "missing":
				missing(t, filepath.Join(root, networkMaster))
			case "directory":
				info, err := os.Stat(filepath.Join(root, networkMaster))
				if err != nil || !info.IsDir() {
					t.Fatalf("master directory changed: %v", err)
				}
			default:
				if s.read(networkMaster) != tc.contents {
					t.Fatal("invalid master was changed")
				}
			}
		})
	}
}

func TestSandboxNetworkHomeDir(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, homeDir: root}
	const master = `{"version": 1, "project": {"preset": "minimal"}}` + "\n"
	s.write(networkMaster, master)
	out, _ := s.run(0, "sandbox", "network", "--json")
	checkNetworkReport(t, out, false, false, false)
	_, stderr := s.run(1, "sandbox", "network", "on", "--json")
	contains(t, stderr, "home directory")
	if s.read(networkMaster) != master {
		t.Fatal("home directory master was changed")
	}
	missing(t, filepath.Join(root, ".reifu.state.json"))
}

func TestRunNetworkNotice(t *testing.T) {
	for _, preset := range []string{"minimal", "go-cli", "rust-cli", "ts-web", "ts-electron", "python-uv", "kotlin-android"} {
		t.Run(preset, func(t *testing.T) {
			s := phaseCLI(t)
			s.write(networkMaster, strings.Replace(s.read(networkMaster), `"preset":"minimal"`, `"preset":"`+preset+`"`, 1))
			const notice = "エージェントのネットワークが許されていません（sandbox.network_access: false）。依存をダウンロードできずに止まることがあります。許すには `reifu sandbox network on` を実行してください。\n"
			want := notice
			if preset == "minimal" {
				want = ""
			}
			out, stderr := s.run(0, "run", "--allow-dirty", "--dry-run", "--stream-json")
			events := parseRunEvents(t, out)
			if len(events) != 1 || events[0].Type != model.EventRunPlan || events[0].NetworkAccess == nil || *events[0].NetworkAccess || stderr != want {
				t.Fatalf("dry-run stdout = %q, stderr = %q", out, stderr)
			}
			out, stderr = s.run(0, "run", "--allow-dirty", "--phase", "01_first", "--no-review", "--no-commit", "--stream-json")
			events = parseRunEvents(t, out)
			if events[0].Type != model.EventRunStarted || events[0].NetworkAccess == nil || *events[0].NetworkAccess ||
				events[len(events)-1].Type != model.EventRunCompleted || stderr != want {
				t.Fatalf("run stdout = %q, stderr = %q", out, stderr)
			}
			s.run(0, "sandbox", "network", "on")
			out, stderr = s.run(0, "run", "--allow-dirty", "--dry-run", "--force", "--stream-json")
			events = parseRunEvents(t, out)
			if len(events) != 1 || events[0].NetworkAccess == nil || !*events[0].NetworkAccess || stderr != "" {
				t.Fatalf("enabled dry-run stdout = %q, stderr = %q", out, stderr)
			}
		})
	}
}

func TestKotlinAndroidPresetCLI(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "android-app")
	s := cliTest{t: t, root: root, workDir: tmp, homeDir: tmp, presets: filepath.Join(tmp, "presets")}
	s.run(0, "new", root, "--preset", "kotlin-android", "--strict")
	contains(t, s.read(".reifu.jsonc"), `"preset":"kotlin-android"`)
	contains(t, s.read(".reifu.jsonc"), `"local.properties"`)
	contains(t, s.read(".reifu.jsonc"), `"app/google-services.json"`)
	contains(t, s.read(".claude/settings.json"), "Bash(./gradlew *)")
	if strings.Contains(s.read(".claude/settings.json"), "Bash(*)") {
		t.Fatalf("--strict should not emit Bash(*): %s", s.read(".claude/settings.json"))
	}
	contains(t, s.read("docs/design/03_architecture.md"), "「E. Kotlin（Android）」")
	contains(t, s.read("docs/design/04_architecture_rules.md"), "### E. Kotlin（Android）")
	contains(t, s.read(".gitignore"), "local.properties")
	contains(t, s.read(".gitignore"), "app/build/")

	exported := filepath.Join(tmp, "exported")
	s.run(0, "preset", "export", "kotlin-android", "--out", exported)
	raw, err := os.ReadFile(filepath.Join(exported, "kotlin-android.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(raw), `"step_timeout": "60m"`)

	initRoot := filepath.Join(tmp, "existing-android")
	if err := os.MkdirAll(initRoot, 0755); err != nil {
		t.Fatal(err)
	}
	si := cliTest{t: t, root: initRoot, workDir: initRoot, homeDir: tmp, presets: s.presets}
	si.run(0, "init", "--preset", "kotlin-android")
	contains(t, si.read(".reifu.jsonc"), `"preset":"kotlin-android"`)
}
