package worktree

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

func TestParsePorcelain(t *testing.T) {
	output := "worktree /hub/.bare\nbare\n\n" +
		"worktree /hub/main\nHEAD abc\nbranch refs/heads/main\n\n" +
		"worktree /hub/with spaces\nHEAD def\ndetached\nlocked maintenance\nprunable moved\n"
	want := []model.WorktreeEntry{
		{Name: ".bare", Path: filepath.FromSlash("/hub/.bare"), Bare: true},
		{Name: "main", Path: filepath.FromSlash("/hub/main"), Head: "abc", Branch: "main"},
		{Name: "with spaces", Path: filepath.FromSlash("/hub/with spaces"), Head: "def", Detached: true, Locked: true, Prunable: true},
	}
	for _, input := range []string{output, strings.ReplaceAll(output, "\n", "\x00")} {
		if got := ParsePorcelain(input); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
	if got := ParsePorcelain(""); got == nil || len(got) != 0 {
		t.Fatalf("empty list: %#v", got)
	}
}

type fixture struct {
	root, main, hub string
}

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (Git, a shell, the hook built from this test binary).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

func gitFixture(t *testing.T, bare bool) fixture {
	t.Helper()
	skipMedium(t)
	root, err := sysenv.ResolvePath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "unused-gitconfig"))
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_TEMPLATE_DIR", "")
	repo := filepath.Join(root, "repo")
	gitTest(t, root, "init", "-b", "main", repo)
	put(t, repo, "tracked.txt", "committed\n")
	gitTest(t, repo, "add", "tracked.txt")
	gitTest(t, repo, "-c", "user.name=Worktree Test", "-c", "user.email=you@example.com",
		"-c", "commit.gpgsign=false", "commit", "-m", "initial")
	if !bare {
		return fixture{root: root, main: repo}
	}
	hub := filepath.Join(root, "hub")
	bareDir := filepath.Join(hub, ".bare")
	gitTest(t, root, "clone", "--bare", repo, bareDir)
	put(t, hub, ".git", "gitdir: .bare\n")
	main := filepath.Join(hub, "main")
	gitTest(t, hub, "worktree", "add", main, "main")
	return fixture{root: root, main: main, hub: hub}
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	skipMedium(t)
	out, err := git(context.Background(), dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func put(t *testing.T, dir, path, data string) {
	t.Helper()
	abs := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %q absent, got %v", path, err)
	}
}

func configure(t *testing.T, fixture fixture, cfg model.WorktreeConfig) {
	t.Helper()
	data, err := json.Marshal(model.ReifuConfig{
		Version: 1, Project: model.ProjectMeta{Preset: "minimal"}, Worktree: cfg,
		Permissions: model.PermissionsModel{DenyCommands: []string{"git push *"}, DenyPaths: []string{"private.txt"}},
		Hooks:       model.HooksModel{VerifyCommand: "verify-from-source"},
	})
	if err != nil {
		t.Fatal(err)
	}
	put(t, fixture.main, ".reifu.jsonc", string(data))
}

func TestAddBareCopiesAndSetup(t *testing.T) {
	f := gitFixture(t, true)
	repo, err := ResolveRepo(context.Background(), f.hub)
	if err != nil || repo.SourceWorktree != f.main || repo.BareRoot != f.hub {
		t.Fatalf("repo=%+v, err=%v", repo, err)
	}
	configure(t, f, model.WorktreeConfig{Trust: true, CopyFiles: []string{
		"shared.txt", "./shared.txt", "sub\\local.txt", "missing.txt", "tracked.txt",
	}})
	put(t, f.hub, "shared.txt", "hub\r\n")
	put(t, f.main, "shared.txt", "source")
	put(t, f.main, "sub/local.txt", "local")
	put(t, f.hub, "tracked.txt", "override")

	var setups int
	setup := func(_ context.Context, path string, trust bool, result *model.WorktreeAddResult) error {
		setups++
		if !trust || read(t, path, "shared.txt") != "hub\r\n" {
			t.Fatal("setup ran before copying or lost trust")
		}
		result.Linked, result.Synced, result.Trusted = true, true, true
		return nil
	}
	opts := AddOptions{Dir: f.hub, Name: "feature", SetupFunc: setup, DryRun: true}
	plan, err := Add(context.Background(), opts)
	if err != nil || plan.Path != filepath.Join(f.hub, "feature") || !plan.CreatedBranch || !plan.Trusted || setups != 0 ||
		!slices.Equal(plan.CopiedFiles, []string{"shared.txt", "sub\\local.txt"}) ||
		!slices.Equal(plan.SkippedFiles, []string{"missing.txt", "tracked.txt"}) {
		t.Fatalf("plan=%+v, setups=%d, err=%v", plan, setups, err)
	}
	absent(t, plan.Path)
	entries, err := List(context.Background(), f.hub)
	if err != nil || len(entries) != 2 || !entries[0].Bare || entries[1].Branch != "main" {
		t.Fatalf("entries=%+v, err=%v", entries, err)
	}
	opts.DryRun = false
	got, err := Add(context.Background(), opts)
	if err != nil || !got.Linked || !got.Synced || !got.Trusted || setups != 1 ||
		!slices.Equal(got.CopiedFiles, plan.CopiedFiles) || !slices.Equal(got.SkippedFiles, plan.SkippedFiles) {
		t.Fatalf("add=%+v, setups=%d, err=%v", got, setups, err)
	}
	if read(t, got.Path, "sub/local.txt") != "local" || strings.TrimSpace(read(t, got.Path, "tracked.txt")) != "committed" {
		t.Fatal("incorrect copied file or tracked file was overwritten")
	}
	fromMain, err := Add(context.Background(), AddOptions{Dir: f.main, Name: "from-main"})
	if err != nil || fromMain.Path != filepath.Join(f.hub, "from-main") {
		t.Fatalf("add from main=%+v, err=%v", fromMain, err)
	}
}

func TestAddNormalAndBranches(t *testing.T) {
	f := gitFixture(t, false)
	for _, name := range []string{"", ".", "..", "slash/name", "back\\slash", "line\nbreak"} {
		if _, err := Add(context.Background(), AddOptions{Dir: f.main, Name: name}); err == nil {
			t.Fatalf("accepted name %q", name)
		}
	}
	result, err := Add(context.Background(), AddOptions{Dir: f.main, Name: "feature"})
	if err != nil || result.Path != filepath.Join(f.root, "repo-feature") || !result.CreatedBranch {
		t.Fatalf("add=%+v, err=%v", result, err)
	}
	gitTest(t, f.main, "branch", "existing")
	opts := AddOptions{Dir: f.main, Name: "existing", Path: "../custom path", From: "HEAD"}
	if _, err := Add(context.Background(), opts); err == nil {
		t.Fatal("accepted --from with an existing branch")
	}
	opts.From = ""
	result, err = Add(context.Background(), opts)
	if err != nil || result.Path != filepath.Join(f.root, "custom path") || result.CreatedBranch ||
		strings.TrimSpace(gitTest(t, result.Path, "branch", "--show-current")) != "existing" {
		t.Fatalf("existing=%+v, err=%v", result, err)
	}
	for _, dest := range []string{result.Path, filepath.Join(f.main, "tracked.txt")} {
		if _, err := Add(context.Background(), AddOptions{Dir: f.main, Name: "occupied", Path: dest}); err == nil {
			t.Fatalf("accepted occupied path %q", dest)
		}
	}
}

func TestAddRejectsCopyLinks(t *testing.T) {
	f := gitFixture(t, false)
	put(t, f.main, "real/SKILL.md", "local")
	mode, err := fsx.EnsureDirLink(f.main, "real", "alias", model.LinkModeAuto, false)
	if err != nil {
		t.Fatal(err)
	}
	if mode == model.LinkModeCopy {
		t.Fatal("test needs a symlink or junction")
	}
	configure(t, f, model.WorktreeConfig{CopyFiles: []string{"alias/SKILL.md"}})
	opts := AddOptions{Dir: f.main, Name: "unsafe"}
	if _, err := Add(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "link") {
		t.Fatalf("unexpected copy error: %v", err)
	}
	absent(t, filepath.Join(f.root, "repo-unsafe"))
	configure(t, f, model.WorktreeConfig{CopyFiles: []string{"../outside.txt"}})
	if _, err := Add(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "copy_files") {
		t.Fatalf("unexpected traversal error: %v", err)
	}
}

func TestWorktreeHookProcess(t *testing.T) {
	if os.Args[len(os.Args)-1] != "reifu-test-hook-child" {
		return
	}
	if os.Getenv("REIFU_WORKTREE_NAME") == "hook-fails" {
		os.Exit(9)
	}
	var values []string
	for _, suffix := range []string{"PATH", "NAME", "BRANCH", "SOURCE", "BARE_ROOT"} {
		values = append(values, os.Getenv("REIFU_WORKTREE_"+suffix))
	}
	if err := os.WriteFile("hook-result", []byte(strings.Join(values, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPostCreate(t *testing.T) {
	f := gitFixture(t, true)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := []string{exe, "-test.run=^TestWorktreeHookProcess$", "--", "reifu-test-hook-child"}
	configure(t, f, model.WorktreeConfig{PostCreate: command})
	opts := AddOptions{Dir: f.hub, Name: "hook-check", Branch: "feat/hook", From: "main", DryRun: true, HookOutput: io.Discard}
	result, err := Add(context.Background(), opts)
	if err != nil || result.HookRan || !slices.Equal(result.HookCommand, command) {
		t.Fatalf("dry run=%+v, err=%v", result, err)
	}
	absent(t, result.Path)
	opts.DryRun = false
	result, err = Add(context.Background(), opts)
	if err != nil || !result.HookRan {
		t.Fatalf("run=%+v, err=%v", result, err)
	}
	if got, want := read(t, result.Path, "hook-result"), strings.Join([]string{result.Path, opts.Name, opts.Branch, f.main, f.hub}, "\n"); got != want {
		t.Fatalf("hook env %q, want %q", got, want)
	}
	result, err = Add(context.Background(), AddOptions{Dir: f.main, Name: "no-hook", NoHook: true})
	if err != nil || result.HookRan || len(result.HookCommand) != 0 {
		t.Fatalf("no-hook=%+v, err=%v", result, err)
	}
	absent(t, filepath.Join(result.Path, "hook-result"))
	result, err = Add(context.Background(), AddOptions{Dir: f.main, Name: "hook-fails"})
	if err == nil || !strings.Contains(err.Error(), "post_create") || !exitCode(err, 9) || !result.HookRan {
		t.Fatalf("failed hook=%+v, err=%v", result, err)
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveWorktree(t *testing.T) {
	f := gitFixture(t, true)
	added, err := Add(context.Background(), AddOptions{Dir: f.hub, Name: "task", Branch: "feat/remove"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, added.Path, "nested/untracked.txt", "dirty")
	for _, opts := range []RemoveOptions{
		{Dir: f.hub, Name: ".bare", Force: true},
		{Dir: f.hub, Name: "main", Force: true},
		{Dir: added.Path, Name: "task", Force: true},
		{Dir: filepath.Join(added.Path, "nested"), Name: "feat/remove", Force: true},
		{Dir: f.hub, Name: "task"},
	} {
		if _, err := Remove(context.Background(), opts); err == nil {
			t.Fatalf("remove succeeded for %+v", opts)
		}
	}
	// Custom protected_branches protects configured branches such as develop.
	configure(t, f, model.WorktreeConfig{ProtectedBranches: []string{"main", "develop"}})
	dev, err := Add(context.Background(), AddOptions{Dir: f.hub, Name: "develop"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: "develop", Force: true, DeleteBranch: true}); err == nil || !strings.Contains(err.Error(), "protected branch") {
		t.Fatalf("expected protected branch error for develop, got %v", err)
	}
	configure(t, f, model.WorktreeConfig{})
	if _, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: dev.Path, Force: true, DeleteBranch: true}); err != nil {
		t.Fatalf("remove unprotected develop: %v", err)
	}
	plan, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: "feat/remove", Force: true, DeleteBranch: true, DryRun: true})
	if err != nil || plan.Path != added.Path || !plan.BranchDeleted || read(t, added.Path, "nested/untracked.txt") != "dirty" {
		t.Fatalf("plan=%+v, err=%v", plan, err)
	}
	got, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: added.Path, Force: true, DeleteBranch: true})
	if err != nil || !got.BranchDeleted || got.Name != "task" {
		t.Fatalf("remove=%+v, err=%v", got, err)
	}
	absent(t, got.Path)
	if _, err := git(context.Background(), f.hub, "show-ref", "--verify", "--quiet", "refs/heads/feat/remove"); !exitCode(err, 1) {
		t.Fatalf("branch still present: %v", err)
	}
	added, err = Add(context.Background(), AddOptions{Dir: f.hub, Name: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	got, err = Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: "clean", DeleteBranch: true})
	if err != nil || !got.BranchDeleted || got.Path != added.Path {
		t.Fatalf("remove by name=%+v, err=%v", got, err)
	}
	// Unmerged commits block removal by default until merged or --force is passed.
	unmerged, err := Add(context.Background(), AddOptions{Dir: f.hub, Name: "unmerged"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, unmerged.Path, "feature.txt", "work\n")
	gitTest(t, unmerged.Path, "add", "feature.txt")
	gitTest(t, unmerged.Path, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "unmerged work")
	if _, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: "unmerged"}); err == nil || !strings.Contains(err.Error(), "not merged") {
		t.Fatalf("expected unmerged error, got %v", err)
	}
	if _, err := os.Stat(unmerged.Path); err != nil {
		t.Fatalf("unmerged worktree should remain intact: %v", err)
	}
	if _, err := Remove(context.Background(), RemoveOptions{Dir: f.hub, Name: "unmerged", Force: true, DeleteBranch: true}); err != nil {
		t.Fatalf("forced remove of unmerged worktree failed: %v", err)
	}
	absent(t, unmerged.Path)
}

func TestRemoveDeleteBranchFromAnotherWorktree(t *testing.T) {
	f := gitFixture(t, true)
	commit := func(dir, file string) {
		t.Helper()
		put(t, dir, file, "work\n")
		gitTest(t, dir, "add", file)
		gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", file)
	}
	other, err := Add(context.Background(), AddOptions{Dir: f.hub, Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	commit(other.Path, "other.txt")
	feat, err := Add(context.Background(), AddOptions{Dir: f.hub, Name: "feat"})
	if err != nil {
		t.Fatal(err)
	}
	commit(feat.Path, "feat.txt")
	gitTest(t, f.main, "merge", "--ff-only", feat.Branch)
	// feat is merged into main but not into other's HEAD, which git branch -d checks.
	got, err := Remove(context.Background(), RemoveOptions{Dir: other.Path, Name: "feat", DeleteBranch: true})
	if err != nil || !got.BranchDeleted {
		t.Fatalf("remove=%+v, err=%v", got, err)
	}
	absent(t, feat.Path)
	if _, err := git(context.Background(), f.hub, "show-ref", "--verify", "--quiet", "refs/heads/"+feat.Branch); !exitCode(err, 1) {
		t.Fatalf("branch still present: %v", err)
	}
}

func TestRemoveDeleteBranchChecksHeadWithoutBase(t *testing.T) {
	f := gitFixture(t, false)
	gitTest(t, f.main, "branch", "-m", "trunk")
	topic, err := Add(context.Background(), AddOptions{Dir: f.main, Name: "topic"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, topic.Path, "topic.txt", "work\n")
	gitTest(t, topic.Path, "add", "topic.txt")
	gitTest(t, topic.Path, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "topic")
	// No main/master exists, so only HEAD can confirm the merge; the worktree must stay.
	if _, err := Remove(context.Background(), RemoveOptions{Dir: f.main, Name: "topic", DeleteBranch: true}); err == nil || !strings.Contains(err.Error(), "not merged into HEAD") {
		t.Fatalf("expected unmerged HEAD error, got %v", err)
	}
	if _, err := os.Stat(topic.Path); err != nil {
		t.Fatalf("worktree should remain intact: %v", err)
	}
}

func TestWorktreeSelectionAmbiguity(t *testing.T) {
	repo := Repo{
		Dir: t.TempDir(),
		Entries: []model.WorktreeEntry{
			{Name: "same", Branch: "first", Path: filepath.Join("one", "same")},
			{Name: "same", Branch: "second", Path: filepath.Join("two", "same")},
			{Name: "third", Branch: "same", Path: "three"},
		},
	}
	if _, err := repo.selectEntry("same"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("unexpected selection result: %v", err)
	}
}

func TestOpenWorktree(t *testing.T) {
	f := gitFixture(t, false)
	t.Setenv("REIFU_EDITOR", "")
	opts := OpenOptions{Dir: f.main, Name: "main"}
	if _, err := Open(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "worktree.open_command") {
		t.Fatalf("unexpected editor error: %v", err)
	}
	configure(t, f, model.WorktreeConfig{OpenCommand: []string{"config-editor", "-n"}})
	var started []string
	opts.StartFunc = func(argv []string) error { started = argv; return nil }
	for _, item := range []struct {
		editor, environment string
		want                []string
	}{
		{"", "", []string{"config-editor", "-n"}},
		{"", " \t ", []string{"config-editor", "-n"}},
		{"", "env-editor 'two words'", []string{"env-editor", "two words"}},
		{"\"C:\\Program Files\\editor.exe\" -n \"\"", "env-editor", []string{"C:\\Program Files\\editor.exe", "-n", ""}},
	} {
		t.Setenv("REIFU_EDITOR", item.environment)
		opts.Editor = item.editor
		want := append(item.want, f.main)
		got, err := Open(context.Background(), opts)
		if err != nil || !slices.Equal(got.Command, want) || !slices.Equal(started, want) {
			t.Fatalf("open=%+v, started=%q, want=%q, err=%v", got, started, want, err)
		}
	}
	opts.DryRun = true
	opts.StartFunc = func([]string) error { t.Fatal("dry run started an editor"); return nil }
	if _, err := Open(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	opts.Editor = "'unterminated"
	if _, err := Open(context.Background(), opts); err == nil {
		t.Fatal("accepted unterminated quote")
	}
}

func TestSyncRoot(t *testing.T) {
	f := gitFixture(t, true)
	configure(t, f, model.WorktreeConfig{})
	put(t, f.main, ".agents/skills/example/SKILL.md", "skill\n")
	plan, err := SyncRoot(context.Background(), SyncRootOptions{Dir: f.hub, DryRun: true})
	if err != nil || plan.SourceWorktree != f.main || plan.BareRoot != f.hub ||
		!slices.Equal(plan.LinkedSkills, []string{"example"}) {
		t.Fatalf("plan=%+v, err=%v", plan, err)
	}
	absent(t, filepath.Join(f.hub, ".agents"))
	absent(t, filepath.Join(f.hub, "AGENTS.md"))
	absent(t, filepath.Join(f.hub, ".reifu.lock"))
	result, err := SyncRoot(context.Background(), SyncRootOptions{Dir: f.main})
	if err != nil || !slices.Equal(result.WrittenFiles, plan.WrittenFiles) || !slices.Equal(result.LinkedSkills, plan.LinkedSkills) {
		t.Fatalf("sync=%+v, err=%v", result, err)
	}
	for _, file := range []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", ".agents/rules/reifu-agent.md"} {
		got := read(t, f.hub, file)
		if !strings.Contains(got, "CORE.md") || !strings.Contains(got, "reifu worktree add") || len(got) > 900 {
			t.Fatalf("unexpected entry %s: %q", file, got)
		}
	}
	if got := read(t, f.hub, ".agents/rules/reifu-agent.md"); !strings.Contains(got, "generated by reifu worktree sync-root") {
		t.Fatalf("unexpected Antigravity instruction notice: %q", got)
	}
	for _, file := range []string{".claude/settings.json", ".gemini/settings.json", ".codex/rules/reifu.rules"} {
		data := read(t, f.hub, file)
		if strings.Contains(data, "verify-from-source") || strings.Contains(data, "AfterAgent") ||
			strings.Contains(data, "\"Stop\"") || (!strings.Contains(data, "git push") && !strings.Contains(data, "\"push\"")) {
			t.Fatalf("unexpected guardrails in %s: %q", file, data)
		}
	}
	if !strings.Contains(read(t, f.hub, ".gemini/settings.json"), "GEMINI.md") {
		t.Fatal("Gemini entry not configured")
	}
	for _, target := range []string{".agents/skills", ".claude/skills"} {
		if got := read(t, f.hub, filepath.Join(target, "example", "SKILL.md")); got != "skill\n" {
			t.Fatalf("skill=%q", got)
		}
	}
	for _, file := range []string{".reifu.jsonc", "CORE.md"} {
		absent(t, filepath.Join(f.hub, file))
	}
	result, err = SyncRoot(context.Background(), SyncRootOptions{Dir: f.hub})
	if err != nil || len(result.WrittenFiles) != 0 || len(result.LinkedSkills) != 0 {
		t.Fatalf("repeat=%+v, err=%v", result, err)
	}
	put(t, f.hub, "AGENTS.md", "custom")
	if _, err := SyncRoot(context.Background(), SyncRootOptions{Dir: f.hub}); err == nil ||
		read(t, f.hub, "AGENTS.md") != "custom" {
		t.Fatalf("expected existing entry conflict: %v", err)
	}
}

func TestSyncRootRejectsNormalRepo(t *testing.T) {
	f := gitFixture(t, false)
	if _, err := SyncRoot(context.Background(), SyncRootOptions{Dir: f.main}); err == nil || !strings.Contains(err.Error(), "bare") {
		t.Fatalf("unexpected sync error: %v", err)
	}
}

func TestPlainBareCloneAndExplicitHub(t *testing.T) {
	ctx := context.Background()
	f := gitFixture(t, false)
	common := filepath.Join(f.root, "proj.git")
	gitTest(t, f.root, "clone", "--bare", f.main, common)
	main := filepath.Join(f.root, "main")
	gitTest(t, common, "worktree", "add", main, "main")
	configure(t, fixture{main: main}, model.WorktreeConfig{})

	for _, dir := range []string{common, main} {
		for _, dryRun := range []bool{false, true} {
			if _, err := SyncRoot(ctx, SyncRootOptions{Dir: dir, DryRun: dryRun}); err == nil ||
				!strings.Contains(err.Error(), "requires a bare worktree layout") {
				t.Fatalf("sync-root from %q (dry-run=%v): %v", dir, dryRun, err)
			}
		}
	}
	entries, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"main", "proj.git", "repo"}) {
		t.Fatalf("bare clone parent contains unexpected entries: %v", names)
	}
	add, err := Add(ctx, AddOptions{Dir: common, Name: "topic"})
	if err != nil || add.Path != filepath.Join(f.root, "proj-topic") {
		t.Fatalf("add=%+v, err=%v", add, err)
	}

	put(t, f.root, ".git", "gitdir: repo/.git\n")
	repo, err := ResolveRepo(ctx, main)
	if err != nil || repo.BareRoot != "" {
		t.Fatalf("mismatched gitfile: repo=%+v, err=%v", repo, err)
	}
	put(t, f.root, ".git", "gitdir: proj.git\n")
	for _, dir := range []string{f.root, main} {
		repo, err := ResolveRepo(ctx, dir)
		if err != nil || repo.BareRoot != f.root || repo.SourceWorktree != main {
			t.Fatalf("explicit hub from %q: repo=%+v, err=%v", dir, repo, err)
		}
	}
}

func TestRemoveSkillLinks(t *testing.T) {
	root := t.TempDir()
	if n, err := removeSkillLinks(root); err != nil || n != 0 {
		t.Fatalf("without state: removed %d, err %v", n, err)
	}
	for _, dir := range []string{".agents/skills/linked", ".agents/skills/copied", ".claude/skills"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"linked", "copied"} {
		if err := os.WriteFile(filepath.Join(root, ".agents", "skills", name, "SKILL.md"), []byte("skill\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fsx.EnsureDirLink(root, ".agents/skills/linked", ".claude/skills/linked", model.LinkModeAuto, false); err != nil {
		t.Fatal(err)
	}
	if _, err := fsx.EnsureDirLink(root, ".agents/skills/copied", ".claude/skills/copied", model.LinkModeCopy, false); err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(model.ReifuState{ManagedSkills: map[string][]string{".claude/skills": {"linked", "copied", "missing"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".reifu.state.json"), state, 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := removeSkillLinks(root)
	if err != nil {
		t.Fatal(err)
	}
	_, linked, _ := fsx.InspectDirEntry(root, ".claude/skills/linked")
	wantRemoved := 1
	if !linked {
		// Without link support EnsureDirLink falls back to a copy, which stays.
		if _, err := os.Lstat(filepath.Join(root, ".claude", "skills", "linked")); err == nil {
			wantRemoved = 0
		}
	}
	if n != wantRemoved {
		t.Fatalf("removed %d links, want %d", n, wantRemoved)
	}
	if wantRemoved == 1 {
		if _, err := os.Lstat(filepath.Join(root, ".claude", "skills", "linked")); !os.IsNotExist(err) {
			t.Fatalf("skill link remains: %v", err)
		}
	}
	for _, kept := range []string{".agents/skills/linked/SKILL.md", ".agents/skills/copied/SKILL.md", ".claude/skills/copied/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(kept))); err != nil {
			t.Fatalf("%s was removed: %v", kept, err)
		}
	}
}
