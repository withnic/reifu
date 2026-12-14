package fsx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

func TestPathBoundary(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeFixture(t, outside, "outside.md", "outside")
	for _, name := range []string{"../escape", "sub/../file", "sub\\..\\file", "sub/.. /file", outside, "C:relative", "\\\\server\\share", "file:stream", "", "."} {
		if err := ValidateWithinRoot(root, name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if err := ValidateWithinRoot(root, "new/sub/file"); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(root, "external")
	makeDirectoryLink(t, outside, dirLink)
	if err := ValidateWithinRoot(root, "external/outside.md"); err == nil {
		t.Fatal("accepted external symlink")
	}
	if err := WriteFileAtomic(root, "external/new", []byte("unsafe")); err == nil {
		t.Fatal("wrote through external symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatalf("external path was touched: %v", err)
	}
	writeFixture(t, root, "AGENTS.md", "agents")
	if _, err := EnsureLink(root, "AGENTS.md", "external/outside.md", model.LinkModeHard, true); err == nil {
		t.Fatal("linked through external symlink")
	}
	if _, err := EnsureLink(root, "external/outside.md", "alias.md", model.LinkModeHard, true); err == nil {
		t.Fatal("used external symlink as source")
	}
	assertFile(t, outside, "outside.md", "outside")
	dir := filepath.Join(root, "nested")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	makeDirectoryLink(t, dir, filepath.Join(root, "local"))
	if err := WriteFileAtomic(root, "local/new.txt", []byte("inside")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, "new.txt", "inside")
	for name, valid := range map[string]bool{"local": false, "local/new.txt": false, "external/outside.md": false,
		"../escape": false, "nested/new.txt": true, "missing/new.txt": true} {
		if _, err := PathWithoutLinks(root, name); (err == nil) != valid {
			t.Errorf("PathWithoutLinks(%q): %v", name, err)
		}
	}
	if err := EnsureDirWithinRoot(root, ".claude/hooks"); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDirWithinRoot(root, ".claude/hooks"); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDirWithinRoot(root, "external/sub"); err == nil {
		t.Fatal("created directory through external symlink")
	}
	if err := EnsureDirWithinRoot(root, "AGENTS.md/sub"); err == nil {
		t.Fatal("accepted file component as directory")
	}

	// Absolute link targeting an aliased path to root (like macOS /var -> /private/var
	// or Windows 8.3 short paths) must resolve cleanly within canonical root.
	aliasBase := t.TempDir()
	realRoot := filepath.Join(aliasBase, "real")
	aliasRoot := filepath.Join(aliasBase, "alias")
	if err := os.MkdirAll(filepath.Join(realRoot, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	makeDirectoryLink(t, realRoot, aliasRoot)
	makeDirectoryLink(t, filepath.Join(aliasRoot, "nested"), filepath.Join(realRoot, "via-alias"))
	if err := WriteFileAtomic(aliasRoot, "via-alias/ok.txt", []byte("canonical")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(realRoot, "nested"), "ok.txt", "canonical")
}

func TestWriteFileAtomic(t *testing.T) {
	root := t.TempDir()
	if err := WriteFileAtomic(root, "name.txt", []byte("\xef\xbb\xbf日本語\r\nsecond\rthird")); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "name.txt", "日本語\nsecond\nthird")
	path := filepath.Join(root, "name.txt")
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(root, "name.txt", []byte("updated")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("mode changed to %o", info.Mode().Perm())
	}
	if err := WriteFileAtomic(root, "name.txt", []byte{0xff}); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
	assertFile(t, root, "name.txt", "updated")
	dir := filepath.Join(root, "dir")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	staged, err := stageFile(root, strings.NewReader("new"), 0644)
	if err != nil {
		t.Fatal(err)
	}
	if err := publish(staged, dir, true); err == nil {
		t.Fatal("replaced directory with regular file")
	}
	assertNoTemps(t, root)
}

func TestEnsureLink(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "AGENTS.md", "canonical")
	writeFixture(t, root, "CLAUDE.md", "edited")
	if _, err := EnsureLink(root, "AGENTS.md", "CLAUDE.md", model.LinkModeHard, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected refusal to replace: %v", err)
	}
	assertFile(t, root, "CLAUDE.md", "edited")
	for i := 0; i < 2; i++ {
		mode, err := EnsureLink(root, "AGENTS.md", "CLAUDE.md", model.LinkModeHard, i == 0)
		if err != nil || mode != model.LinkModeHard {
			t.Fatalf("hard link: %q (%v)", mode, err)
		}
	}
	src, err := os.Stat(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	dst, err := os.Stat(filepath.Join(root, "CLAUDE.md"))
	if err != nil || !os.SameFile(src, dst) {
		t.Fatalf("not a hard link: %v", err)
	}
	rep, err := CheckLink(root, "AGENTS.md", "CLAUDE.md")
	if err != nil || rep.Status != model.LinkStatusOK || rep.Mode != model.LinkModeHard {
		t.Fatalf("check hard link: %+v (%v)", rep, err)
	}
	// Explicit mode conversion from hard link to copy must require force and replace the link.
	if _, err := EnsureLink(root, "AGENTS.md", "CLAUDE.md", model.LinkModeCopy, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected mode mismatch refusal: %v", err)
	}
	if mode, err := EnsureLink(root, "AGENTS.md", "CLAUDE.md", model.LinkModeCopy, true); err != nil || mode != model.LinkModeCopy {
		t.Fatalf("convert hard link to copy: %q (%v)", mode, err)
	}
	rep, err = CheckLink(root, "AGENTS.md", "CLAUDE.md")
	if err != nil || rep.Status != model.LinkStatusCopy || rep.Mode != model.LinkModeCopy {
		t.Fatalf("check copy link: %+v (%v)", rep, err)
	}
	if _, err := EnsureLink(root, "AGENTS.md", "AGENTS.md", model.LinkModeHard, true); err == nil {
		t.Fatal("accepted linking file to itself")
	}
	assertNoTemps(t, root)
}

func TestCheckLinkStates(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "AGENTS.md", "canonical\n")
	rep, err := CheckLink(root, "AGENTS.md", "MISSING.md")
	if err != nil || rep.Status != model.LinkStatusMissing {
		t.Fatalf("missing link: %+v (%v)", rep, err)
	}
	writeFixture(t, root, "DIFF.md", "other\n")
	rep, err = CheckLink(root, "AGENTS.md", "DIFF.md")
	if err != nil || rep.Status != model.LinkStatusDifferent {
		t.Fatalf("different link: %+v (%v)", rep, err)
	}
	writeFixture(t, root, "COPY.md", "canonical\n")
	rep, err = CheckLink(root, "AGENTS.md", "COPY.md")
	if err != nil || rep.Status != model.LinkStatusCopy || rep.Mode != model.LinkModeCopy {
		t.Fatalf("copy link: %+v (%v)", rep, err)
	}
	if err := WithFileLock(filepath.Join(root, "nonexistent"), func() error { return nil }); err == nil {
		t.Fatal("lock succeeded on missing root")
	}
}

func TestEnsureLinkFallback(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "AGENTS.md", "canonical")
	writeFixture(t, root, "GEMINI.md", "existing")
	var attempts []string
	hard := func(_, path string) error {
		attempts = append(attempts, "hard")
		return &os.LinkError{Op: "link", New: path, Err: syscall.EXDEV}
	}
	symlink := func(rel, path string) error {
		attempts = append(attempts, "symlink")
		if rel != "AGENTS.md" {
			t.Errorf("relative link %q", rel)
		}
		return &os.LinkError{Op: "symlink", New: path, Err: os.ErrPermission}
	}
	mode, err := ensureLink(root, "AGENTS.md", "GEMINI.md", model.LinkModeAuto, true, hard, symlink)
	if err != nil || mode != model.LinkModeCopy || strings.Join(attempts, ",") != "hard,symlink" {
		t.Fatalf("fallback: %q %v %v", mode, err, attempts)
	}
	assertFile(t, root, "GEMINI.md", "canonical")
	mode, err = EnsureLink(root, "AGENTS.md", "GEMINI.md", model.LinkModeCopy, false)
	if err != nil || mode != model.LinkModeCopy {
		t.Fatalf("copy idempotency: %q %v", mode, err)
	}
	assertNoTemps(t, root)
}

func TestCopyPublication(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "AGENTS.md", "original\r\n")
	mode, err := EnsureLink(root, "AGENTS.md", "copy.md", model.LinkModeCopy, false)
	if err != nil || mode != model.LinkModeCopy {
		t.Fatalf("new copy: %q (%v)", mode, err)
	}
	assertFile(t, root, "copy.md", "original\n")

	staged, err := stageFile(root, strings.NewReader("late copy"), 0644)
	if err != nil {
		t.Fatal(err)
	}
	if err := publish(staged, filepath.Join(root, "copy.md"), false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected existing copy to be protected: %v", err)
	}
	assertFile(t, root, "copy.md", "original\n")
	assertNoTemps(t, root)
}

func TestForceLinkFailurePreservesDestination(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "AGENTS.md", "canonical")
	writeFixture(t, root, "GEMINI.md", "existing")
	failedHardLink := func(_, _ string) error { return syscall.EXDEV }
	_, err := ensureLink(root, "AGENTS.md", "GEMINI.md", model.LinkModeHard, true, failedHardLink, os.Symlink)
	if !errors.Is(err, syscall.EXDEV) {
		t.Fatalf("expected forced hard link to fail: %v", err)
	}
	assertFile(t, root, "GEMINI.md", "existing")
	assertNoTemps(t, root)
}

func TestFileLock(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".reifu.lock")
	writeFixture(t, root, ".reifu.lock", "expired")
	expired := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, expired, expired); err != nil {
		t.Fatal(err)
	}
	callbackErr := errors.New("callback result")
	err := WithFileLock(root, func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		metadata := strings.Fields(string(data))
		if len(metadata) != 2 || metadata[0] != fmt.Sprint(os.Getpid()) {
			return fmt.Errorf("unexpected lock metadata %q", data)
		}
		if parsed, err := time.Parse(time.RFC3339Nano, metadata[1]); err != nil || !strings.HasSuffix(parsed.Format(time.RFC3339Nano), "Z") {
			return fmt.Errorf("unexpected lock timestamp %q", metadata[1])
		}
		if err := os.Chtimes(path, expired, expired); err != nil {
			return err
		}
		err = withFileLock(root, 80*time.Millisecond, func() error {
			t.Error("contender ran while stale-looking lock was active")
			return nil
		})
		if !errors.Is(err, ErrLockTimeout) {
			return fmt.Errorf("expected lock timeout: %v", err)
		}
		return callbackErr
	})
	if !errors.Is(err, callbackErr) {
		t.Fatalf("lock callback result: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("lock not cleaned up: %v", err)
	}
	if err := WithFileLock(root, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func writeFixture(t *testing.T, root, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, root, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || string(data) != want {
		t.Fatalf("%s: got %q (%v), want %q", name, data, err, want)
	}
}

func assertNoTemps(t *testing.T, root string) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(root, ".reifu.tmp.*"))
	if err != nil || len(names) != 0 {
		t.Fatalf("temporary files: %v (%v)", names, err)
	}
}

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (here, cmd.exe for a junction).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

func makeDirectoryLink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err == nil {
		return
	}
	if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
		t.Fatal(err)
	}
	// Creating a junction does not require the Windows symlink privilege.
	// Both exercise the filesystem boundary with real redirections.
	skipMedium(t)
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create junction: %v (%s)", err, output)
	}
}

func TestNamedFileLock(t *testing.T) {
	root := t.TempDir()
	const named = ".reifu/run.lock"
	if err := EnsureDirWithinRoot(root, ".reifu"); err != nil {
		t.Fatal(err)
	}
	err := WithNamedFileLock(root, named, func() error {
		expired := time.Now().Add(-2 * lockTimeout)
		if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(named)), expired, expired); err != nil {
			return err
		}
		return WithFileLock(root, func() error {
			err := withNamedFileLock(root, named, 80*time.Millisecond, func() error {
				t.Error("reclaimed live named lock with stale metadata")
				return nil
			})
			if !errors.Is(err, ErrLockTimeout) {
				return fmt.Errorf("expected named lock timeout: %v", err)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := WithNamedFileLock(root, named, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRegular(t *testing.T) {
	root := t.TempDir()
	if _, err := OpenRegular(filepath.Join(root, "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file error = %v", err)
	}
	if file, err := OpenRegular(root); err == nil {
		_ = file.Close()
		t.Fatal("opened a directory")
	}

	// Readers must not see transient errors while a writer atomically replaces the file.
	if err := WriteFileAtomic(root, "state.json", []byte("0\n")); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i := range 200 {
			if err := WriteFileAtomic(root, "state.json", fmt.Appendf(nil, "%d\n", i)); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		default:
		}
		file, err := OpenRegular(filepath.Join(root, "state.json"))
		if err != nil {
			t.Fatalf("read during atomic replace: %v", err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// T2 (spec 042): the checks on an external directory a sandbox may write.
func TestValidateExternalWritableDir(t *testing.T) {
	base := t.TempDir()
	mk := func(parts ...string) string {
		t.Helper()
		dir := filepath.Join(parts...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	home := mk(base, "home")
	root := mk(home, "proj", "root")
	codexHome := mk(home, ".codex")
	deep := mk(home, "a", "deep")
	mk(home, "later")
	notYet := filepath.Join(home, "later", "not-yet")
	pathBase := t.TempDir()
	bin := mk(pathBase, "bin")
	file := filepath.Join(home, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sensitive := []sysenv.SensitiveDir{
		{Path: codexHome, Label: "Codex home"},
		{Path: deep, Label: "agent home"},
		{Path: notYet, Label: "SSH config"},
		{Path: bin, Label: "PATH entry"},
	}
	volumeRoot := filepath.VolumeName(base) + string(filepath.Separator)

	for _, tc := range []struct {
		name, path, want string
	}{
		{"relative", filepath.Join("home", "cache"), "not an absolute path"},
		{"control character", home + "\nx", "contains a control character"},
		{"missing", filepath.Join(home, "missing"), "directory does not exist"},
		{"file", file, "not a directory"},
		{"volume root", volumeRoot, "is a volume root"},
		{"home", home, "is the home directory"},
		{"home ancestor", base, "contains the home directory"},
		{"sensitive same", codexHome, "overlaps a sensitive directory (Codex home)"},
		{"sensitive inside", mk(codexHome, "cache"), "overlaps a sensitive directory (Codex home)"},
		{"sensitive ancestor", filepath.Join(home, "a"), "overlaps a sensitive directory (agent home)"},
		{"missing sensitive compared cleaned", filepath.Join(home, "later"), "overlaps a sensitive directory (SSH config)"},
		{"PATH entry ancestor", pathBase, "overlaps a sensitive directory (PATH entry)"},
		{"PATH entry same", bin, "overlaps a sensitive directory (PATH entry)"},
		{"PATH entry inside", mk(bin, "sub"), "overlaps a sensitive directory (PATH entry)"},
		{"root", root, "overlaps the project root"},
		{"root ancestor", filepath.Join(home, "proj"), "overlaps the project root"},
		{"root inside", mk(root, "sub"), "overlaps the project root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateExternalWritableDir(tc.path, root, home, sensitive)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("ValidateExternalWritableDir() = %q, %v; want error %q", got, err, tc.want)
			}
			if strings.Contains(err.Error(), base) || strings.Contains(err.Error(), pathBase) {
				t.Fatalf("error carries a path: %v", err)
			}
		})
	}

	requireNoWriteCheck := func(t *testing.T, dirs ...string) {
		t.Helper()
		for _, dir := range dirs {
			if left, _ := filepath.Glob(filepath.Join(dir, ".reifu-write-check-*")); len(left) > 0 {
				t.Fatalf("write check files left: %q", left)
			}
		}
	}
	// The refused places are rejected before the write check (1-8 first).
	requireNoWriteCheck(t, home, base, codexHome, deep, root, pathBase, bin)

	for _, name := range []string{"cache", "sibling of PATH entry"} {
		dir := mk(home, "cache")
		if name != "cache" {
			dir = mk(pathBase, "cache")
		}
		got, err := ValidateExternalWritableDir(dir, root, home, sensitive)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, err := sysenv.ResolvePath(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s: resolved = %q, want %q", name, got, want)
		}
		requireNoWriteCheck(t, dir)
	}

	for _, link := range []struct{ name, target, want string }{
		{"link to home", home, "is the home directory"},
		{"link to Codex home", codexHome, "overlaps a sensitive directory (Codex home)"},
	} {
		t.Run(link.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(link.target, path); err != nil {
				// Windows without Developer Mode or admin rights cannot create
				// symlinks; try a directory junction, and skip when a sandbox
				// denies that too (the resolution is covered on other platforms).
				if runtime.GOOS != "windows" {
					t.Skipf("cannot create a symlink: %v", err)
				}
				skipMedium(t) // a junction starts cmd
				if out, jerr := exec.Command("cmd", "/c", "mklink", "/J", path, link.target).CombinedOutput(); jerr != nil {
					t.Skipf("cannot create a symlink or junction: %v: %s", jerr, out)
				}
			}
			if _, err := ValidateExternalWritableDir(path, root, home, sensitive); err == nil || err.Error() != link.want {
				t.Fatalf("error = %v, want %q", err, link.want)
			}
		})
	}

	t.Run("home spelled with another case", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("only Windows is checked: a case-sensitive file system has no such directory")
		}
		if _, err := ValidateExternalWritableDir(strings.ToUpper(home), root, home, sensitive); err == nil || err.Error() != "is the home directory" {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("not writable by the current user", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			// The read-only attribute of a Windows directory does not stop
			// creating files in it, and changing the ACL needs means outside
			// the standard library.
			t.Skip("cannot make a directory unwritable with the standard library on Windows")
		}
		if os.Geteuid() == 0 {
			// root writes regardless of the mode bits.
			t.Skip("running as root")
		}
		dir := mk(home, "readonly")
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if _, err := ValidateExternalWritableDir(dir, root, home, sensitive); err == nil || err.Error() != "not writable by the current user" {
			t.Fatalf("error = %v", err)
		}
	})
}
