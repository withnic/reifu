package template

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

type wsbConfig struct {
	XMLName              xml.Name `xml:"Configuration"`
	VGpu                 string   `xml:"VGpu"`
	Networking           string   `xml:"Networking"`
	AudioInput           string   `xml:"AudioInput"`
	VideoInput           string   `xml:"VideoInput"`
	ProtectedClient      string   `xml:"ProtectedClient"`
	PrinterRedirection   string   `xml:"PrinterRedirection"`
	ClipboardRedirection string   `xml:"ClipboardRedirection"`
	MemoryInMB           int      `xml:"MemoryInMB"`
	MappedFolders        []struct {
		HostFolder    string `xml:"HostFolder"`
		SandboxFolder string `xml:"SandboxFolder"`
		ReadOnly      bool   `xml:"ReadOnly"`
	} `xml:"MappedFolders>MappedFolder"`
	LogonCommand struct {
		Command string `xml:"Command"`
	} `xml:"LogonCommand"`
}

func assertStrictWSB(t *testing.T, raw []byte, wantHostFolder, wantNetworking string) wsbConfig {
	t.Helper()
	var cfg wsbConfig
	if err := xml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("invalid WSB XML: %v\n%s", err, raw)
	}
	if cfg.VGpu != "Enable" ||
		cfg.Networking != wantNetworking ||
		cfg.AudioInput != "Disable" ||
		cfg.VideoInput != "Disable" ||
		cfg.ProtectedClient != "Enable" ||
		cfg.PrinterRedirection != "Disable" ||
		cfg.ClipboardRedirection != "Disable" ||
		cfg.MemoryInMB != 4096 {
		t.Fatalf("unexpected WSB security defaults: %+v", cfg)
	}
	if len(cfg.MappedFolders) != 1 {
		t.Fatalf("expected 1 MappedFolder, got %d", len(cfg.MappedFolders))
	}
	mf := cfg.MappedFolders[0]
	if !mf.ReadOnly {
		t.Fatalf("MappedFolder must be ReadOnly=true: %+v", mf)
	}
	if wantHostFolder != "" && mf.HostFolder != wantHostFolder {
		t.Fatalf("HostFolder = %q, want %q", mf.HostFolder, wantHostFolder)
	}
	if !strings.HasPrefix(mf.SandboxFolder, `C:\Users\WDAGUtilityAccount\`) {
		t.Fatalf("unexpected SandboxFolder: %q", mf.SandboxFolder)
	}
	if cfg.LogonCommand.Command == "" {
		t.Fatal("LogonCommand.Command must not be empty")
	}
	return cfg
}

func assertNoHardcodedHostPath(t *testing.T, name string, content []byte) {
	t.Helper()
	text := string(content)
	lower := strings.ToLower(text)
	for _, marker := range []string{`c:\users\`, `c:/users/`, `/home/`} {
		idx := 0
		for {
			pos := strings.Index(lower[idx:], marker)
			if pos < 0 {
				break
			}
			rest := lower[idx+pos+len(marker):]
			if !strings.HasPrefix(rest, `wdagutilityaccount\`) {
				t.Fatalf("%s contains hardcoded host path near %q", name, text[idx+pos:min(len(text), idx+pos+40)])
			}
			idx += pos + len(marker)
		}
	}
}

func TestSandboxTemplatesForPresets(t *testing.T) {
	t.Parallel()
	const enableCmd = `Enable-WindowsOptionalFeature -FeatureName "Containers-DisposableClientVM" -All -Online`
	targetPresets := []string{"ts-electron", "go-wails", "rust-tauri", "rust-rune", "go-cli", "rust-cli"}
	allPresets := append(slices.Clone(targetPresets), "go-library", "kotlin-android", "minimal", "ts-web", "python-uv")
	presets := Presets{Dir: filepath.Join(t.TempDir(), "presets")}

	for _, name := range allPresets {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, cfg, err := presets.Load(name)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Project.Name = `App "quoted" 'single' {{ .Raw }}`
			files, err := Render(cfg, false)
			if err != nil {
				t.Fatal(err)
			}
			wsb, hasWSB := files[SandboxTemplatePath]
			ps1, hasPS1 := files[SandboxLauncherPath]
			want := slices.Contains(targetPresets, name)
			if hasWSB != want || hasPS1 != want {
				t.Fatalf("%s: hasWSB=%t hasPS1=%t, want %t", name, hasWSB, hasPS1, want)
			}
			if !want {
				return
			}
			assertNoHardcodedHostPath(t, SandboxTemplatePath, wsb)
			assertNoHardcodedHostPath(t, SandboxLauncherPath, ps1)

			substituted := strings.NewReplacer(
				"{{HOST_FOLDER}}", `C:\Temp\artifact`,
				"{{NETWORKING}}", "Disable",
				"{{MEMORY_IN_MB}}", "4096",
			).Replace(string(wsb))
			assertStrictWSB(t, []byte(substituted), `C:\Temp\artifact`, "Disable")

			launcher := string(ps1)
			for _, snippet := range []string{
				enableCmd,
				"-EnableNetwork",
				"-DryRun",
				"-OutputPath",
				"SecurityElement",
				`App "quoted" ''single'' {{ .Raw }}`,
			} {
				if !strings.Contains(launcher, snippet) {
					t.Errorf("%s missing %q", SandboxLauncherPath, snippet)
				}
			}
			for _, dir := range SandboxArtifactDirs(name) {
				if !strings.Contains(launcher, "'"+dir+"'") {
					t.Errorf("%s missing candidate dir %q", SandboxLauncherPath, dir)
				}
			}
		})
	}
}

func TestRepoSandboxFiles(t *testing.T) {
	t.Parallel()
	const enableCmd = `Enable-WindowsOptionalFeature -FeatureName "Containers-DisposableClientVM" -All -Online`
	repoRoot := filepath.Join("..", "..")
	wsbPath := filepath.Join(repoRoot, "scripts", "sandbox", "reifu.wsb.tmpl")
	ps1Path := filepath.Join(repoRoot, "scripts", "sandbox", "launch.ps1")

	wsb, err := os.ReadFile(wsbPath)
	if err != nil {
		t.Fatal(err)
	}
	ps1, err := os.ReadFile(ps1Path)
	if err != nil {
		t.Fatal(err)
	}
	assertNoHardcodedHostPath(t, wsbPath, wsb)
	assertNoHardcodedHostPath(t, ps1Path, ps1)

	substituted := strings.NewReplacer(
		"{{HOST_FOLDER}}", `C:\Temp\reifu-dist`,
		"{{NETWORKING}}", "Disable",
		"{{MEMORY_IN_MB}}", "4096",
	).Replace(string(wsb))
	assertStrictWSB(t, []byte(substituted), `C:\Temp\reifu-dist`, "Disable")

	launcher := string(ps1)
	for _, snippet := range []string{enableCmd, "-Build", "-ArtifactDir", "-EnableNetwork", "-DryRun", "-OutputPath", "SecurityElement"} {
		if !strings.Contains(launcher, snippet) {
			t.Errorf("%s missing %q", ps1Path, snippet)
		}
	}
}

func TestSandboxLauncherDryRun(t *testing.T) {
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
	if runtime.GOOS != "windows" {
		t.Skip("Windows Sandbox launcher test requires Windows")
	}
	shell, err := exec.LookPath("pwsh")
	if err != nil {
		shell, err = exec.LookPath("powershell")
		if err != nil {
			t.Skip("neither pwsh nor powershell found in PATH")
		}
	}

	tmp := t.TempDir()
	artifactDir := filepath.Join(tmp, "dist&test")
	if err := os.MkdirAll(artifactDir, 0755); err != nil {
		t.Fatal(err)
	}

	t.Run("repo launcher", func(t *testing.T) {
		script := filepath.Join("..", "..", "scripts", "sandbox", "launch.ps1")
		for _, tc := range []struct {
			name    string
			network bool
			wantNet string
		}{
			{name: "default", network: false, wantNet: "Disable"},
			{name: "enable-network", network: true, wantNet: "Enable"},
		} {
			outPath := filepath.Join(tmp, "repo-"+tc.name+".wsb")
			args := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-ArtifactDir", artifactDir, "-DryRun", "-OutputPath", outPath}
			if tc.network {
				args = append(args, "-EnableNetwork")
			}
			cmd := exec.Command(shell, args...)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s failed: %v\n%s", tc.name, err, output)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatal(err)
			}
			assertStrictWSB(t, data, artifactDir, tc.wantNet)
		}
	})

	t.Run("rendered project launcher", func(t *testing.T) {
		presets := Presets{Dir: filepath.Join(tmp, "presets")}
		_, cfg, err := presets.Load("go-cli")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Project.Name = `Sample's "App"`
		files, err := Render(cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		proj := filepath.Join(tmp, "sample-project")
		for rel, content := range files {
			dest := filepath.Join(proj, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dest, content, 0644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Join(proj, "dist"), 0755); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(proj, filepath.FromSlash(SandboxLauncherPath))
		outPath := filepath.Join(tmp, "proj-default.wsb")
		cmd := exec.Command(shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-DryRun", "-OutputPath", outPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("rendered launcher failed: %v\n%s", err, output)
		}
		data, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatal(err)
		}
		assertStrictWSB(t, data, filepath.Join(proj, "dist"), "Disable")

		// Verify explicit -ArtifactDir with '&' and -EnableNetwork
		outNet := filepath.Join(tmp, "proj-net.wsb")
		cmd = exec.Command(shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script, "-ArtifactDir", artifactDir, "-EnableNetwork", "-DryRun", "-OutputPath", outNet)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("rendered launcher (-EnableNetwork) failed: %v\n%s", err, output)
		}
		data, err = os.ReadFile(outNet)
		if err != nil {
			t.Fatal(err)
		}
		assertStrictWSB(t, data, artifactDir, "Enable")
	})
}
