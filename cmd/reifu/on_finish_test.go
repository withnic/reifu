package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/model"
)

type finishCapture struct {
	Env    map[string]string
	Root   string
	Input  json.RawMessage
	State  json.RawMessage
	Output string
}

func captureOnFinish(t *testing.T) {
	t.Helper()
	capture := finishCapture{Env: make(map[string]string)}
	for _, key := range []string{"RUN_ID", "ROOT", "RUN_STATUS", "COMPLETED", "TOTAL", "EXIT_CODE", "ON_FINISH"} {
		capture.Env[key] = os.Getenv("REIFU_" + key)
	}
	var err error
	capture.Root, err = os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	capture.Input, err = io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	capture.State, err = os.ReadFile(".reifu.run.json")
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(os.Getenv("REIFU_TEST_FINISH_OUTPUT"))
	if err != nil {
		t.Fatal(err)
	}
	capture.Output = string(output)
	file, err := os.OpenFile(os.Args[len(os.Args)-1], os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(file).Encode(capture); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "finish stdout")
	fmt.Fprintln(os.Stderr, "finish stderr")
	if os.Getenv("REIFU_TEST_FINISH_FAIL") == "1" {
		os.Exit(9)
	}
	os.Exit(0)
}

// The CLI and completion callback use the same test executable, with a
// wrapper mode that selects the CLI only when its first operand is "run".
func TestOnFinishEntryProcess(t *testing.T) {
	if os.Getenv("REIFU_TEST_FINISH_MODE") == "" {
		return
	}
	if i := slices.Index(os.Args, "--"); i >= 0 && i+1 < len(os.Args) && os.Args[i+1] == "run" {
		cli := app.CLI{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, CacheDir: os.Getenv("REIFU_TEST_CACHE_DIR")}
		os.Exit(int(cli.Run(os.Args[i+1:])))
	}
	captureOnFinish(t)
}

func finishInvocation(exe, capture string) string {
	return fmt.Sprintf(`"%s" -test.run=^TestOnFinishEntryProcess$ -- "%s"`, exe, capture)
}

func startFinishCLI(t *testing.T, dir, stdout, envCommand string, args ...string) (*exec.Cmd, io.WriteCloser, string) {
	t.Helper()
	skipMedium(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestOnFinishEntryProcess$", "--", "run"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(),
		"REIFU_ON_FINISH="+envCommand, "REIFU_TEST_FINISH_MODE=capture",
		"REIFU_TEST_FINISH_OUTPUT="+stdout, "REIFU_CLI_TEST_CHECK_FINISH_ENV=1")
	stderr := filepath.Join(filepath.Dir(stdout), "stderr")
	for _, stream := range []struct {
		path   string
		target *io.Writer
	}{{stdout, &cmd.Stdout}, {stderr, &cmd.Stderr}} {
		f, err := os.Create(stream.path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		*stream.target = f
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	return cmd, in, stderr
}

func getFinishFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func waitFinishCLI(t *testing.T, cmd *exec.Cmd, stderr string, want model.ExitCode) string {
	t.Helper()
	err := cmd.Wait()
	diagnostics := getFinishFile(t, stderr)
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != int(want) {
		t.Fatalf("wanted exit %d, got %v\n%s", want, err, diagnostics)
	}
	return diagnostics
}

func TestRunOnFinishCLI(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, status, errorText string
		code                    model.ExitCode
		completed, total        int
		flags                   []string
	}{
		{"completed", "completed", "", 0, 2, 2, []string{"--json"}},
		{"failed", "failed", "exit status 7", 2, 0, 2, nil},
		{"blocked", "blocked", "BLOCKED_REPORT.md", 2, 0, 2, nil},
		{"canceled", "failed", "context canceled", 2, 0, 2, []string{"--cancel-on-stdin-eof"}},
		{"timed out", "failed", "context deadline exceeded", 2, 0, 2, []string{"--timeout=300ms"}},
		{"all skipped", "completed", "", 0, 0, 0, nil},
		{"one skipped", "completed", "", 0, 1, 1, []string{"--json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := phaseCLI(t)
			switch tc.name {
			case "failed":
				t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "1")
			case "blocked":
				t.Setenv("REIFU_CLI_TEST_BLOCK", "1")
			case "timed out", "canceled":
				t.Setenv("REIFU_CLI_TEST_WAIT", "1")
			case "all skipped":
				s.run(0, "run", "--on-finish=")
			case "one skipped":
				s.run(0, "run", "--phase", "01_first", "--on-finish=")
			}
			dir := t.TempDir()
			captureFile := filepath.Join(dir, "captured")
			stdout := filepath.Join(dir, "stdout")
			flags := []string{"--stream-json"}
			if slices.Contains(tc.flags, "--json") {
				flags = nil
			}
			cmd, in, stderr := startFinishCLI(t, s.root, stdout, finishInvocation(exe, captureFile), append(flags, tc.flags...)...)
			if tc.name == "canceled" {
				deadline := time.Now().Add(10 * time.Second)
				for !strings.Contains(getFinishFile(t, stdout), "<agent-ready>") {
					if time.Now().After(deadline) {
						t.Fatal("agent never became ready")
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			if err := in.Close(); err != nil {
				t.Fatal(err)
			}
			diagnostics := waitFinishCLI(t, cmd, stderr, tc.code)
			if slices.Contains(tc.flags, "--json") {
				if strings.Contains(diagnostics, "finish stdout") || strings.Contains(diagnostics, "finish stderr") {
					t.Fatalf("finish output leaked to stderr in --json mode: %q", diagnostics)
				}
			} else {
				contains(t, diagnostics, "finish stdout")
				contains(t, diagnostics, "finish stderr")
			}
			if tc.name == "all skipped" {
				contains(t, diagnostics, "実行するフェーズがない")
			}

			var capture finishCapture
			parseCLIJSON(t, getFinishFile(t, captureFile), &capture)
			var payload struct {
				SchemaVersion              int `json:"schema_version"`
				Event, Root, Status, Error string
				RunID                      string         `json:"run_id"`
				ExitCode                   model.ExitCode `json:"exit_code"`
				StartedAt                  time.Time      `json:"started_at"`
				FinishedAt                 time.Time      `json:"finished_at"`
				Completed, Total           int
				Phases                     []map[string]string
			}
			parseCLIJSON(t, string(capture.Input), &payload)
			if payload.SchemaVersion != 1 || payload.Event != "run_finished" || payload.RunID == "" ||
				payload.Root != s.root || capture.Root != s.root || payload.Status != tc.status ||
				payload.ExitCode != tc.code || payload.Completed != tc.completed || payload.Total != tc.total ||
				payload.StartedAt.IsZero() || payload.FinishedAt.Before(payload.StartedAt) || payload.Phases == nil || len(payload.Phases) != tc.total {
				t.Fatalf("unexpected payload: %s", capture.Input)
			}
			for key, want := range map[string]string{
				"RUN_ID": payload.RunID, "ROOT": s.root, "RUN_STATUS": tc.status, "COMPLETED": strconv.Itoa(tc.completed),
				"TOTAL": strconv.Itoa(tc.total), "EXIT_CODE": strconv.Itoa(int(tc.code)), "ON_FINISH": finishInvocation(exe, captureFile),
			} {
				if capture.Env[key] != want {
					t.Errorf("%s=%q, want %q", key, capture.Env[key], want)
				}
			}
			var fields map[string]json.RawMessage
			parseCLIJSON(t, string(capture.Input), &fields)
			_, hasError := fields["error"]
			wantFields := 11
			if tc.errorText != "" {
				wantFields++
			}
			if hasError != (tc.errorText != "") || !strings.Contains(payload.Error, tc.errorText) || len(fields) != wantFields {
				t.Fatalf("unexpected error/fields in payload: %s", capture.Input)
			}
			var saved model.RunState
			parseCLIJSON(t, string(capture.State), &saved)
			if saved.RunID != payload.RunID || len(saved.Phases) != tc.total || saved.Summary().Completed != tc.completed || saved.Summary().Status != model.PhaseStatus(tc.status) {
				t.Fatalf("unexpected checkpoint at command start: %s", capture.State)
			}
			finishLog := s.read(saved.RunDir + "/on_finish.log")
			contains(t, finishLog, "finish stdout")
			contains(t, finishLog, "finish stderr")
			for i, phase := range payload.Phases {
				record := saved.Phases[i]
				if len(phase) < 2 || phase["name"] != record.Name || phase["status"] != string(record.Status) {
					t.Fatalf("unexpected phase: %v", phase)
				}
				for key, want := range map[string]string{"implement_commit": record.ImplementCommit, "review_commit": record.ReviewCommit} {
					value, ok := phase[key]
					if value != want || ok != (want != "") || (tc.name == "one skipped" && !ok) {
						t.Fatalf("phase %v: %s=%q, want %q", phase, key, value, want)
					}
				}
				for key := range phase {
					if !slices.Contains([]string{"name", "status", "implement_commit", "review_commit"}, key) {
						t.Fatalf("unexpected phase key %q", key)
					}
				}
			}
			if actual := getFinishFile(t, stdout); actual != capture.Output {
				t.Fatalf("stdout changed after finish command started: %q vs %q", actual, capture.Output)
			}
			if slices.Contains(tc.flags, "--json") {
				var printed model.RunState
				parseCLIJSON(t, capture.Output, &printed)
				if printed.RunID != payload.RunID || printed.Summary().Total != tc.total || printed.Summary().Completed != tc.completed ||
					(tc.name == "one skipped" && printed.Phases[0].Name != "02_second") {
					t.Fatalf("unexpected --json result: %s", capture.Output)
				}
			} else {
				events := parseRunEvents(t, capture.Output)
				last := events[len(events)-1]
				want := model.EventRunCompleted
				if tc.code != 0 {
					want = model.EventRunFailed
				}
				if last.Type != want || last.Error != payload.Error || last.RunID != payload.RunID || string(last.Status) != payload.Status {
					t.Fatalf("unexpected terminal event at command start: %+v", last)
				}
			}
		})
	}
}

func TestRunOnFinishSelectionCLI(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		code model.ExitCode
	}{
		{"override", 0}, {"disabled", 0}, {"unset", 0}, {"dry-run", 0},
		{"missing", 1}, {"unclosed", 1}, {"newline", 1}, {"blank", 1}, {"empty executable", 1},
		{"ps1", 1}, {"unknown config key", 0}, {"bad config", 1}, {"nonzero", 0},
		{"Windows batch", 0}, {"Windows batch metacharacters", 1},
	} {
		if strings.HasPrefix(tc.name, "Windows") && runtime.GOOS != "windows" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			s := phaseCLI(t)
			dir := t.TempDir()
			stdout := filepath.Join(dir, "stdout")
			capture := filepath.Join(dir, "captured")
			fromEnv := filepath.Join(dir, "env-captured")
			env := finishInvocation(exe, fromEnv)
			args := []string{"--no-commit", "--no-review", "--phase=01_first", s.root}
			switch tc.name {
			case "override":
				// Resolve the explicit relative command from the launcher, while the callback runs in the project.
				name := filepath.Base(exe)
				data, err := os.ReadFile(exe)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), data, 0755); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--on-finish", finishInvocation("./"+name, capture))
			case "disabled":
				args = append(args, "--on-finish=")
			case "unset":
				env = ""
			case "dry-run":
				args = append(args, "--dry-run")
			case "missing":
				args = append(args, "--dry-run", "--on-finish=./does-not-exist")
			case "unclosed":
				args = append(args, `--on-finish="unclosed`)
			case "newline":
				args = append(args, "--on-finish=bad\nargument")
			case "blank":
				args = append(args, "--on-finish= \t ")
			case "empty executable":
				args = append(args, `--on-finish="" arg`)
			case "ps1":
				args = append(args, "--on-finish=ignored.ps1")
			case "unknown config key":
				env = ""
				raw := strings.Replace(s.read(".reifu.jsonc"), `"runner":{`, `"runner":{"on_finish":`+strconv.Quote(finishInvocation(exe, capture))+",", 1)
				s.write(".reifu.jsonc", raw)
			case "bad config":
				s.write(".reifu.jsonc", "{{")
			case "nonzero":
				t.Setenv("REIFU_TEST_FINISH_FAIL", "1")
				args = append(args, "--on-finish", finishInvocation(exe, capture))
			case "Windows batch", "Windows batch metacharacters":
				if err := os.WriteFile(filepath.Join(dir, "test hook.cmd"), []byte("@echo off\r\n\"%~1\" -test.run=^^TestOnFinishEntryProcess$ -- \"%~2\"\r\n"), 0600); err != nil {
					t.Fatal(err)
				}
				command := fmt.Sprintf(`"./test hook.cmd" "%s" "%s"`, exe, capture)
				if tc.code != 0 {
					command += " unsafe&argument"
				}
				args = append(args, "--on-finish", command)
			}

			cmd, in, stderr := startFinishCLI(t, dir, stdout, env, args...)
			in.Close()
			diagnostics := waitFinishCLI(t, cmd, stderr, tc.code)
			missing(t, fromEnv)
			switch tc.name {
			case "override", "nonzero", "Windows batch":
				var got finishCapture
				parseCLIJSON(t, getFinishFile(t, capture), &got)
			default:
				missing(t, capture)
			}
			if tc.name == "nonzero" {
				contains(t, diagnostics, "warning: on-finish: exit status 9")
			}
			if tc.code != 0 || tc.name == "dry-run" {
				missing(t, filepath.Join(s.root, ".reifu.run.json"))
				missing(t, filepath.Join(s.root, "implement-01_first.txt"))
			}
		})
	}
}
