package app

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/sysenv"
)

func TestVersionCheck(t *testing.T) {
	for _, tc := range []struct {
		name, current, latest string
		status                int
		flags                 string
		wantText              string
		comparable, update    bool
	}{
		{"newer", "v1.9.9", "v1.10.0", 200, "", "新しい版があります", true, true},
		{"equal", "1.10.0", "v1.10.0", 200, "", "は最新です", true, false},
		{"ahead", "1.10.3", "v1.10.0", 200, "", "は最新です", true, false},
		{"development", "dev", "v1.10.0", 200, "", "比べられません", false, false},
		{"not numeric", "1.10.0-pre", "v1.10.0", 200, "", "比べられません", false, false},
		{"http failure", "1.0.0", "v1.1.0", 503, "", "", false, false},
		{"bad tag", "1.0.0", "invalid", 200, "", "", false, false},
		{"prerelease", "1.0.0", "v1.1.0", 200, `,"prerelease":true`, "", false, false},
		{"draft", "1.0.0", "v1.1.0", 200, `,"draft":true`, "", false, false},
		{"oversize", "1.0.0", "v1.1.0", 200, strings.Repeat(" ", releaseLimit), "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", "unused")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" {
					t.Error("request carried an authorization header")
				}
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"tag_name":%q,"html_url":%q%s}`, tc.latest, "http://"+r.Host+"/release", tc.flags)
			}))
			defer server.Close()
			c, out, stderr := testUpdateCLI(t, server, tc.current)
			for _, jsonOutput := range []bool{false, true} {
				out.Reset()
				stderr.Reset()
				args := []string{"version", "--check"}
				if jsonOutput {
					args = append(args, "--json")
				}
				code := c.Run(args)
				if tc.wantText == "" {
					if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "確かめられませんでした") {
						t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
					}
					continue
				}
				if code != 0 || stderr.Len() != 0 {
					t.Fatalf("exit %d stderr %q", code, stderr)
				}
				if !jsonOutput {
					if !strings.Contains(out.String(), tc.wantText) {
						t.Fatalf("stdout %q", out)
					}
					continue
				}
				want := versionCheck{strings.TrimPrefix(tc.current, "v"), strings.TrimPrefix(tc.latest, "v"), tc.update, server.URL + "/release", tc.comparable}
				var got versionCheck
				if err := json.Unmarshal(out.Bytes(), &got); err != nil || got != want {
					t.Fatalf("got %q, want %+v: %v", out, want, err)
				}
			}
		})
	}
}

func testUpdateCLI(t *testing.T, server *httptest.Server, version string) (CLI, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	oldVersion := Version
	t.Cleanup(func() { Version = oldVersion })
	Version = version
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	return CLI{
		Stdout: stdout, Stderr: stderr,
		updates: &updateOptions{endpoint: server.URL, client: server.Client()},
	}, stdout, stderr
}

func TestUpdateCommand(t *testing.T) {
	skipMedium(t) // builds and starts reifu
	name, extension := "reifu", ".tar.gz"
	if runtime.GOOS == "windows" {
		name, extension = "reifu.exe", ".zip"
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(t.TempDir(), name)
	cmd := exec.Command(goTool, "build", "-buildvcs=false", "-ldflags", "-X github.com/withnic/reifu/internal/app.Version=v1.0.1", "-o", built, "../../cmd/reifu")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build temporary executable: %v\n%s", err, output)
	}
	binary, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	archive := testArchive(t, extension, name, binary)
	for _, tc := range []struct {
		name, latest                   string
		args                           []string
		badChecksum, readOnly, managed bool
		staleBackup                    bool
		wantError                      string
		downloads                      int32
	}{
		{name: "checksum mismatch", latest: "1.0.1", badChecksum: true, wantError: "SHA-256", downloads: 2},
		{name: "successful replacement", latest: "1.0.1", downloads: 2},
		{name: "replacement over leftover backup", latest: "1.0.1", staleBackup: true, downloads: 2},
		{name: "wrong installed version", latest: "1.0.2", wantError: "版が一致しません", downloads: 2},
		{name: "read-only location", latest: "1.0.1", readOnly: true, wantError: "入れたときの方法で更新してください"},
		{name: "go install location", latest: "1.0.1", managed: true, wantError: "go install github.com/withnic/reifu/cmd/reifu@latest"},
		{name: "preview", latest: "1.0.1", args: []string{"--dry-run"}},
		{name: "up-to-date", latest: "1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			old := []byte("original executable")
			if err := os.WriteFile(path, old, 0755); err != nil {
				t.Fatal(err)
			}
			if tc.readOnly {
				if err := os.Chmod(path, 0555); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Chmod(path, 0755); err != nil {
						t.Error(err)
					}
				})
			}
			if tc.managed {
				t.Setenv("GOBIN", dir)
			}
			if tc.staleBackup {
				if err := os.WriteFile(path+".old", []byte("leftover backup"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			resolved, err := sysenv.ResolvePath(path)
			if err != nil {
				t.Fatal(err)
			}
			asset := fmt.Sprintf("reifu_%s_%s_%s%s", tc.latest, runtime.GOOS, runtime.GOARCH, extension)
			var downloads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base := "http://" + r.Host
				switch r.URL.Path {
				case "/":
					fmt.Fprintf(w, `{"tag_name":"v%s","html_url":"%s/release","assets":[{"name":%q,"browser_download_url":"%s/archive"},{"name":"checksums.txt","browser_download_url":"%s/checksums"}]}`, tc.latest, base, asset, base, base)
				case "/checksums":
					downloads.Add(1)
					sum := sha256.Sum256(archive)
					if tc.badChecksum {
						sum[0] ^= 1
					}
					fmt.Fprintf(w, "%x  %s\n", sum, asset)
				case "/archive":
					downloads.Add(1)
					w.Write(archive)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			c, out, stderr := testUpdateCLI(t, server, "v1.0.0")
			c.updates.executable = func() (string, error) { return path, nil }
			code := c.Run(append([]string{"update", "--json"}, tc.args...))
			if tc.wantError != "" {
				if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), tc.wantError) {
					t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
				}
			} else if code != 0 || stderr.Len() != 0 {
				t.Fatalf("exit %d stdout %q stderr %q", code, out, stderr)
			}
			updated := tc.wantError == "" && tc.downloads != 0
			if tc.wantError == "" {
				want := updateResult{From: "1.0.0", To: tc.latest, Path: resolved, Updated: updated}
				if len(tc.args) != 0 {
					want.Asset = asset
				}
				var got updateResult
				if err := json.Unmarshal(out.Bytes(), &got); err != nil || got != want {
					t.Fatalf("got %q, want %+v: %v", out, want, err)
				}
			}
			want := old
			if updated {
				want = binary
			}
			assertExecutableBytes(t, path, want)
			if downloads.Load() != tc.downloads {
				t.Fatalf("downloads %d, want %d", downloads.Load(), tc.downloads)
			}
			backup := path + ".old"
			if updated && runtime.GOOS == "windows" {
				assertExecutableBytes(t, backup, old)
				if output, err := exec.Command(path, "version", "--json").CombinedOutput(); err != nil {
					t.Fatalf("restart updated executable: %v: %s", err, output)
				}
			}
			if tc.staleBackup && runtime.GOOS != "windows" {
				// Only Windows keeps and cleans .old; elsewhere it is unrelated.
				if err := os.Remove(backup); err != nil {
					t.Fatal(err)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != name {
				t.Fatalf("unexpected files after update and startup: %v: %v", entries, err)
			}
		})
	}
}

func assertExecutableBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s differs from expected executable: %v", path, err)
	}
}

func TestExtractExecutableFormats(t *testing.T) {
	for _, ext := range []string{".zip", ".tar.gz"} {
		t.Run(ext, func(t *testing.T) {
			want := []byte("test executable")
			archive := testArchive(t, ext, "reifu", want)
			binary, err := extractExecutable(archive, ext, "reifu")
			if err != nil || !bytes.Equal(binary, want) {
				t.Fatalf("extract executable: %q, %v", binary, err)
			}
			if _, err := extractExecutable(archive, ext, "reifu.exe"); err == nil {
				t.Fatal("extracted an executable with the wrong name")
			}
		})
	}
}

func TestVerifyChecksum(t *testing.T) {
	archive := []byte("archive")
	sum := fmt.Sprintf("%x", sha256.Sum256(archive))
	other := fmt.Sprintf("%x", sha256.Sum256([]byte("other")))
	for _, tc := range []struct {
		name, checksums string
		ok              bool
	}{
		{"match", other + "  reifu_1.0.0_linux_amd64.zip\n" + sum + "  a.zip\n", true},
		{"binary marker and upper case", strings.ToUpper(sum) + " *a.zip\r\n", true},
		{"mismatch", other + "  a.zip\n", false},
		{"missing", sum + "  b.zip\n", false},
		{"duplicate", sum + "  a.zip\n" + sum + "  a.zip\n", false},
		{"suffix name", sum + "  xa.zip\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifyChecksum([]byte(tc.checksums), archive, "a.zip"); (err == nil) != tc.ok {
				t.Fatalf("verifyChecksum: %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

func TestExtractExecutableRejectsOversizeAndNonRegular(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	a := tar.NewWriter(gz)
	if err := a.WriteHeader(&tar.Header{Name: "reifu", Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}); err != nil {
		t.Fatal(err)
	}
	if err := a.WriteHeader(&tar.Header{Name: "./reifu", Mode: 0755, Size: binaryLimit + 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Write(make([]byte, binaryLimit+1)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(a.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := extractExecutable(archive.Bytes(), ".tar.gz", "reifu"); err == nil || !strings.Contains(err.Error(), "展開上限") {
		t.Fatalf("oversize executable was accepted: %v", err)
	}
	if _, err := extractExecutable(testArchive(t, ".zip", "reifu", nil), ".zip", "reifu"); err == nil {
		t.Fatal("empty executable was accepted")
	}
}

func testArchive(t *testing.T, extension, name string, binary []byte) []byte {
	t.Helper()
	var archive bytes.Buffer
	if extension == ".zip" {
		z := zip.NewWriter(&archive)
		for _, entry := range []string{"../" + name, name} {
			w, err := z.Create(entry)
			if err != nil {
				t.Fatal(err)
			}
			data := binary
			if entry != name {
				data = []byte("unsafe entry")
			}
			if _, err := w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		gz := gzip.NewWriter(&archive)
		a := tar.NewWriter(gz)
		for _, entry := range []string{"../" + name, name} {
			data := binary
			if entry != name {
				data = []byte("unsafe entry")
			}
			if err := a.WriteHeader(&tar.Header{Name: entry, Mode: 0755, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return archive.Bytes()
}

func TestUpdateNotice(t *testing.T) {
	skipMedium(t) // hook verify starts Git
	t.Setenv("CODEX_HOME", t.TempDir())
	var requests atomic.Int32
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v1.0.1","html_url":"http://%s/release"}`, r.Host)
	}))
	defer server.Close()
	t.Setenv("CI", "")
	t.Setenv("REIFU_NO_UPDATE_CHECK", "")
	c, out, stderr := testUpdateCLI(t, server, "v1.0.0")
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	cacheDir := t.TempDir()
	c.updates.cacheDir = func() (string, error) { return cacheDir, nil }
	c.updates.now = func() time.Time { return now }
	c.updates.isTerminal = func() bool { return true }
	c.WorkDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(c.WorkDir, ".reifu.jsonc"), []byte(`{"version":1,"project":{"preset":"minimal"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(wantCode int, wantNotice bool, args ...string) {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := c.Run(args); int(code) != wantCode || strings.Contains(stderr.String(), "新しい版 v1.0.1 があります") != wantNotice {
			t.Fatalf("%v: exit %d stdout %q stderr %q", args, code, out, stderr)
		}
		if wantNotice && strings.Count(stderr.String(), "\n") != 1 {
			t.Fatalf("expected one line, got %q", stderr)
		}
	}

	run(0, false, "status", "--json")
	run(2, false, "status", "--quiet")
	run(0, false, "hook", "verify")
	t.Setenv("REIFU_NO_UPDATE_CHECK", "1")
	run(0, false, "status")
	t.Setenv("REIFU_NO_UPDATE_CHECK", "")
	t.Setenv("CI", "0")
	run(0, false, "status")
	t.Setenv("CI", "")
	c.updates.isTerminal = func() bool { return false }
	run(0, false, "status")
	c.updates.isTerminal = func() bool { return true }
	Version = "dev"
	run(0, false, "status")
	Version = "v1.0.0"
	if requests.Load() != 0 {
		t.Fatalf("excluded calls fetched %d releases", requests.Load())
	}

	run(0, true, "status")
	now = now.Add(24*time.Hour - time.Second)
	run(0, false, "status")
	now = now.Add(time.Second)
	run(0, true, "status")
	fail.Store(true)
	now = now.Add(24 * time.Hour)
	run(0, false, "status")
	run(0, false, "status")
	if requests.Load() != 3 || stderr.Len() != 0 {
		t.Fatalf("requests %d stderr %q", requests.Load(), stderr)
	}
	data, err := os.ReadFile(filepath.Join(cacheDir, "reifu", updateCacheName))
	var cache updateCache
	if err != nil || json.Unmarshal(data, &cache) != nil || !cache.CheckedAt.Equal(now) || cache.Result != nil {
		t.Fatalf("failed check cache %q: %v", data, err)
	}
}
