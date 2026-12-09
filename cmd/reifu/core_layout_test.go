package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	entryAutoClaude = "`.claude/settings.json` の `Stop` フック"
	entryAutoGemini = "`.gemini/settings.json` の `AfterAgent` フック"
	entryManual     = "**自動検証はない**"
	agyRule         = ".agents/rules/reifu-agent.md"
)

func TestNewCoreLayout(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "core-app")
	s := cliTest{t: t, root: root, presets: filepath.Join(base, "presets"), workDir: base}
	s.run(0, "new", root, "--preset", "go-cli")

	noDocs := filepath.Join(base, "without-docs")
	s.run(0, "new", noDocs, "--no-docs")
	missing(t, filepath.Join(noDocs, adrReadme))

	contains(t, s.read("CORE.md"), "# CORE.md — core-app")
	for _, file := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md"} {
		contains(t, s.read(file), "CORE.md")
	}
	for _, file := range []string{"CLAUDE.md", "GEMINI.md"} {
		if sameFile(t, filepath.Join(root, file), filepath.Join(root, "AGENTS.md")) {
			t.Fatalf("%s is linked to AGENTS.md", file)
		}
	}
	contains(t, s.read("CLAUDE.md"), entryAutoClaude)
	contains(t, s.read("GEMINI.md"), entryAutoGemini)
	contains(t, s.read("AGENTS.md"), entryManual)
	rule := s.read(agyRule)
	if !strings.HasPrefix(rule, "---\ntrigger: always_on\n---\n") {
		t.Fatalf("%s lacks the trigger:\n%s", agyRule, rule)
	}
	contains(t, rule, "**最初に `CORE.md` を読む**")
	var gemini struct {
		Context struct {
			FileName string `json:"fileName"`
		} `json:"context"`
	}
	if err := json.Unmarshal([]byte(s.read(".gemini/settings.json")), &gemini); err != nil {
		t.Fatal(err)
	}
	if gemini.Context.FileName != "GEMINI.md" {
		t.Fatalf("context.fileName = %q", gemini.Context.FileName)
	}
	contains(t, s.read(".reifu.jsonc"), `"gemini_context_file":"GEMINI.md"`)
	contains(t, s.read(".reifu.jsonc"), `"targets":[]}`)
	s.run(0, "link", "--check", root)
	s.run(0, "status", "--quiet", root)

	for _, flag := range []string{"--no-hooks", "--no-settings"} {
		t.Run(flag, func(t *testing.T) {
			other := cliTest{t: t, root: filepath.Join(base, strings.TrimPrefix(flag, "--")), presets: s.presets, workDir: base}
			other.run(0, "new", other.root, "--preset", "go-cli", flag)
			for _, file := range []string{"CLAUDE.md", "GEMINI.md"} {
				text := other.read(file)
				if !strings.Contains(text, entryManual) || strings.Contains(text, "**自動検証**:") {
					t.Fatalf("%s %s does not ask to verify by hand:\n%s", flag, file, text)
				}
			}
			if flag == "--no-settings" {
				missing(t, filepath.Join(other.root, filepath.FromSlash(agyRule)))
			} else {
				contains(t, other.read(agyRule), "trigger: always_on")
			}
		})
	}
}

func TestSetupCustomPresetEntryFiles(t *testing.T) {
	base := t.TempDir()
	presets := filepath.Join(base, "presets")
	if err := os.MkdirAll(presets, 0755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"plain":    `{"version":1,"project":{"preset":"plain"}}`,
		"adr-link": `{"version":1,"project":{"preset":"adr-link"},"links":{"targets":["docs/adr/README.md"]}}`,
		"linked":   `{"version":1,"project":{"preset":"linked"},"links":{"mode":"auto","targets":["CLAUDE.md","GEMINI.md"]}}`,
	} {
		if err := os.WriteFile(filepath.Join(presets, name+".jsonc"), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	s := cliTest{t: t, root: filepath.Join(base, "plain-app"), presets: presets, workDir: base}
	s.run(0, "new", s.root, "--preset", "plain")
	contains(t, s.read(".reifu.jsonc"), `"gemini_context_file":"GEMINI.md"`)

	collision := filepath.Join(base, "adr-collision")
	_, diagnostic := s.run(1, "init", collision, "--preset", "adr-link", "--force")
	contains(t, diagnostic, "link destination")
	contains(t, diagnostic, adrReadme)
	missing(t, collision)

	// A preset exported before spec 032 still links the entry files.
	linked := filepath.Join(base, "linked-app")
	_, stderr := s.run(1, "new", linked, "--preset", "linked")
	contains(t, stderr, "links.targets contains CLAUDE.md")
	contains(t, stderr, "remove it from the preset's links.targets (use [])")
	missing(t, linked)
	if err := os.Mkdir(linked, 0755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", linked, "--preset", "linked"}, {"init", linked, "--preset", "linked", "--dry-run"}} {
		_, stderr = s.run(1, args...)
		contains(t, stderr, "links.targets contains CLAUDE.md")
		if entries, err := os.ReadDir(linked); err != nil || len(entries) != 0 {
			t.Fatalf("init wrote files: %v %v", entries, err)
		}
	}
}

func TestInitExistingEntryFiles(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "existing")
	s := cliTest{t: t, root: root, presets: filepath.Join(base, "presets"), workDir: base}
	if err := os.MkdirAll(filepath.Join(root, "docs", "agents"), 0755); err != nil {
		t.Fatal(err)
	}
	s.write("CLAUDE.md", "my claude notes\n")
	s.write("docs/agents/agy.md", "my agy notes\n")
	_, stderr := s.run(1, "init", root, "--preset", "go-cli")
	contains(t, stderr, "initialize CLAUDE.md: file exists (use --force)")
	missing(t, filepath.Join(root, "CORE.md"))
	s.run(0, "init", root, "--preset", "go-cli", "--force")
	contains(t, s.read("CLAUDE.md"), "@CORE.md")
	if s.read("docs/agents/agy.md") != "my agy notes\n" {
		t.Fatal("init --force replaced docs/agents/agy.md")
	}
	contains(t, s.read(agyRule), "my agy notes")
}

func TestInitExistingAgyRule(t *testing.T) {
	base := t.TempDir()
	reference := cliTest{t: t, root: filepath.Join(base, "reference"), presets: filepath.Join(base, "presets"), workDir: base}
	reference.run(0, "new", reference.root, "--preset", "go-cli")
	generated := reference.read(agyRule)

	prepare := func(t *testing.T, name, rule string) cliTest {
		t.Helper()
		s := cliTest{t: t, root: filepath.Join(base, name), presets: reference.presets, workDir: base}
		if err := os.MkdirAll(filepath.Join(s.root, ".agents", "rules"), 0755); err != nil {
			t.Fatal(err)
		}
		s.write(agyRule, rule)
		return s
	}
	const message = "initialize .agents/rules/reifu-agent.md: file exists (use --force)"

	t.Run("different content", func(t *testing.T) {
		s := prepare(t, "different", "my own agy rule\n")
		before := presetSnapshot(t, s.root)
		for _, args := range [][]string{{"init", s.root, "--preset", "go-cli", "--dry-run"}, {"init", s.root, "--preset", "go-cli"}} {
			_, stderr := s.run(1, args...)
			contains(t, stderr, message)
			if !reflect.DeepEqual(before, presetSnapshot(t, s.root)) {
				t.Fatalf("%q wrote files", args)
			}
			missing(t, filepath.Join(s.root, ".reifu.lock"))
		}
		s.run(0, "init", s.root, "--preset", "go-cli", "--force")
		if s.read(agyRule) != generated {
			t.Fatalf("init --force did not replace %s:\n%s", agyRule, s.read(agyRule))
		}
		s.run(0, "status", "--quiet", s.root)
	})
	t.Run("same content", func(t *testing.T) {
		s := prepare(t, "same", generated)
		s.run(0, "init", s.root, "--preset", "go-cli")
		s.run(0, "status", "--quiet", s.root)
	})
	t.Run("no settings", func(t *testing.T) {
		s := prepare(t, "no-settings", "my own agy rule\n")
		s.run(0, "init", s.root, "--preset", "go-cli", "--no-settings")
		if s.read(agyRule) != "my own agy rule\n" {
			t.Fatal("init --no-settings changed the agy rule")
		}
	})
}
