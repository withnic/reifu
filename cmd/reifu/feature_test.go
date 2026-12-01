package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/model"
)

const featureAnswer = "Use the local cache."

func TestFeatureAgentProcess(t *testing.T) {
	if os.Getenv("REIFU_CLI_TEST_FEATURE") != "1" {
		return
	}
	prompt, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case os.Args[len(os.Args)-1] == "review":
		fmt.Println("REIFU_REVIEW: pass")
	case os.Getenv("REIFU_CLI_TEST_FEATURE_CANCEL") == "1":
		interrupt := make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt)
		fmt.Println("feature agent ready")
		<-interrupt
	case !bytes.Contains(prompt, []byte(featureAnswer)):
		fmt.Println("- Where should the data be stored?")
		fmt.Println("REIFU_FEATURE: need_input")
	default:
		for _, file := range []string{"docs/specs/001_cache.md", "prompts/phases/03_cache.md"} {
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("# Local cache\n"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Println("REIFU_FEATURE: ready")
	}
	os.Exit(0)
}

func featureCLI(t *testing.T) cliTest {
	t.Helper()
	s := phaseCLI(t)
	s.cacheDir = t.TempDir()
	t.Setenv("REIFU_CLI_TEST_FEATURE", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := json.Marshal(model.ReifuConfig{
		Version: 1, Project: model.ProjectMeta{Preset: "minimal"},
		Runner: model.RunnerConfig{Agent: "designer", Reviewer: "checker", Agents: map[string][]string{
			"designer": {exe, "-test.run=^TestFeatureAgentProcess$", "--", "design"},
			"checker":  {exe, "-test.run=^TestFeatureAgentProcess$", "--", "review"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(cfg)+"\n")
	s.write(".gitignore", ".reifu/\n")
	s.git("add", ".")
	s.git("commit", "-qm", "configure feature agent")
	return s
}

func runFeatureCLI(s cliTest, input io.Reader, want model.ExitCode, args ...string) (string, string) {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	cli := app.CLI{
		Stdin: input, Stdout: &stdout, Stderr: &stderr, WorkDir: s.workDir,
		HomeDir: s.homeDir, CacheDir: s.cacheDir,
	}
	if cli.HomeDir == "" {
		cli.HomeDir = testHomeDir
	}
	args = append([]string{"feature", "--dir", s.root}, args...)
	if got := cli.Run(args); got != want {
		s.t.Fatalf("feature %q exited %d, want %d\nstdout: %s\nstderr: %s", args, got, want, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

func featureEvents(t *testing.T, output string, terminal model.FeatureEventType) model.FeatureEvent {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	var event model.FeatureEvent
	for i, line := range lines {
		event = model.FeatureEvent{}
		parseCLIJSON(t, line, &event)
		if event.SchemaVersion != 1 || event.Timestamp.IsZero() || event.Type == "" || event.ElapsedMS < 0 {
			t.Fatalf("invalid event envelope: %+v", event)
		}
		switch event.Type {
		case model.EventFeaturePlan, model.EventFeatureWaitingInput, model.EventFeatureCompleted, model.EventFeatureFailed:
			if i != len(lines)-1 || event.Type != terminal {
				t.Fatalf("unexpected terminal event: %s in %s", event.Type, output)
			}
		}
	}
	if event.Type != terminal || !strings.HasSuffix(output, "\n") {
		t.Fatalf("missing final %s event: %s", terminal, output)
	}
	return event
}

func TestFeatureCompanionCLI(t *testing.T) {
	for _, mode := range []string{"--json", "--stream-json"} {
		t.Run(mode, func(t *testing.T) {
			s := featureCLI(t)
			s.workDir = t.TempDir()
			files := cliTest{t: t, root: s.workDir}
			files.write("request.md", "Add a cache.\n")
			files.write("reply.md", featureAnswer+"\n")
			var initial, resume []string
			switch mode {
			case "--json":
				initial = []string{"Add", "a cache."}
				resume = []string{"--reply-file", "reply.md"}
			case "--stream-json":
				initial = []string{"--file", "request.md"}
				resume = []string{"--reply", featureAnswer}
			}
			readSession := func(output string, eventType model.FeatureEventType) model.FeatureSession {
				t.Helper()
				if mode == "--json" {
					var session model.FeatureSession
					parseCLIJSON(t, output, &session)
					return session
				}
				event := featureEvents(t, output, eventType)
				if event.Session == nil || event.SessionID != event.Session.SessionID || event.Status != event.Session.Status {
					t.Fatalf("invalid session event: %+v", event)
				}
				if eventType == model.EventFeatureWaitingInput && (len(event.Questions) != 1 || event.Message == "") {
					t.Fatalf("missing question payload: %+v", event)
				}
				return *event.Session
			}
			before := s.git("rev-parse", "HEAD")
			out, _ := runFeatureCLI(s, nil, model.ExitOK, append([]string{mode, "--review-retries=0", "--fix"}, initial...)...)
			waiting := readSession(out, model.EventFeatureWaitingInput)
			if waiting.Status != model.FeatureWaitingInput || len(waiting.PendingQuestions) != 1 ||
				waiting.PendingQuestions[0] != "Where should the data be stored?" || strings.TrimSpace(waiting.Request) != "Add a cache." {
				t.Fatalf("unexpected waiting session: %+v", waiting)
			}
			if got := s.git("rev-parse", "HEAD"); got != before {
				t.Fatalf("waiting session committed: %s", got)
			}

			out, _ = runFeatureCLI(s, nil, model.ExitOK, append([]string{mode, "--resume", "--session", waiting.SessionID}, resume...)...)
			done := readSession(out, model.EventFeatureCompleted)
			if done.Status != model.FeatureCompleted || done.SessionID != waiting.SessionID ||
				len(done.PendingQuestions) != 0 || len(done.SpecFiles) != 1 || len(done.PhaseFiles) != 1 ||
				len(done.Turns) != 3 || strings.TrimSpace(done.Turns[1].Message) != featureAnswer ||
				done.ReviewVerdict != "pass" || done.ReviewRetries != 0 || !done.ReviewFix {
				t.Fatalf("unexpected completed session: %+v", done)
			}
			if head := s.git("rev-parse", "--short", "HEAD"); done.Commit == "" || done.Commit != head || strings.HasPrefix(before, head) {
				t.Fatalf("commit = %q, HEAD = %q, initial = %q", done.Commit, head, before)
			}
			if got := s.git("status", "--porcelain"); got != "" {
				t.Fatalf("dirty after feature commit: %s", got)
			}
		})
	}
}

type featureTestTerminal struct{ io.Reader }

func (featureTestTerminal) IsTerminal() bool { return true }

func TestFeatureInteractiveCLI(t *testing.T) {
	s := featureCLI(t)
	input := featureTestTerminal{strings.NewReader("Add a cache.\r\n.\r\n" + featureAnswer + "\nKeep it small.\n\n\n")}
	out, errOut := runFeatureCLI(s, input, model.ExitOK)
	contains(t, errOut, "Describe the feature:")
	contains(t, errOut, "1. Where should the data be stored?")
	contains(t, errOut, "Answer the questions:")
	contains(t, out, "Spec: docs/specs/001_cache.md")
	contains(t, out, "Phase: prompts/phases/03_cache.md")
	contains(t, out, "Commit: "+s.git("rev-parse", "--short", "HEAD"))
	var session model.FeatureSession
	parseCLIJSON(t, s.read(".reifu/features/latest.json"), &session)
	if len(session.Turns) != 3 || session.Turns[1].Message != featureAnswer+"\nKeep it small." {
		t.Fatalf("answer was not preserved: %+v", session.Turns)
	}
}

func TestFeaturePipedInputCLI(t *testing.T) {
	s := featureCLI(t)
	out, errOut := runFeatureCLI(s, strings.NewReader("Add a cache.\n"), model.ExitOK)
	contains(t, out, "waiting for input")
	contains(t, out, `reifu feature --dir "`+s.root+`" --resume --session `)
	if strings.Contains(errOut, "Answer the questions:") {
		t.Fatalf("piped input prompted for an answer: %q", errOut)
	}
	var waiting model.FeatureSession
	parseCLIJSON(t, s.read(".reifu/features/latest.json"), &waiting)
	if waiting.Request != "Add a cache.\n" {
		t.Fatalf("piped request = %q", waiting.Request)
	}
	terminal := featureTestTerminal{strings.NewReader(featureAnswer + "\n")}
	out, _ = runFeatureCLI(s, terminal, model.ExitOK, "--single-turn", "--allow-dirty", "Add a disk cache.")
	contains(t, out, `" --allow-dirty --resume --session `)
	parseCLIJSON(t, s.read(".reifu/features/latest.json"), &waiting)
	if waiting.Status != model.FeatureWaitingInput {
		t.Fatalf("single-turn session = %+v", waiting)
	}
	runFeatureCLI(s, nil, model.ExitOK, "--session", waiting.SessionID, "--reply", featureAnswer)
}

func TestFeatureInteractiveEOFCLI(t *testing.T) {
	s := featureCLI(t)
	out, errOut := runFeatureCLI(s, featureTestTerminal{strings.NewReader("")}, model.ExitOK, "Add a cache.")
	contains(t, errOut, "Answer the questions:")
	contains(t, out, "waiting for input")
	out, _ = runFeatureCLI(s, featureTestTerminal{strings.NewReader(featureAnswer)}, model.ExitOK, "--resume")
	contains(t, out, "completed")
}

func TestFeatureDryRunCLI(t *testing.T) {
	s := featureCLI(t)
	out, _ := runFeatureCLI(s, nil, model.ExitOK, "--dry-run")
	contains(t, out, "Agent designer")
	contains(t, out, "Reviewer checker")
	out, _ = runFeatureCLI(s, nil, model.ExitOK, "--dry-run", "--json", "--timeout=0", "--notify", "--no-review", "--no-commit")
	var plan model.FeaturePlan
	parseCLIJSON(t, out, &plan)
	if plan.Agent.Name != "designer" || plan.StepTimeout != "" || !plan.NoReview || !plan.NoCommit || plan.Session.Notify != model.NotifyEnd {
		t.Fatalf("unexpected dry-run plan: %+v", plan)
	}
	out, _ = runFeatureCLI(s, nil, model.ExitOK, "--dry-run", "--stream-json")
	event := featureEvents(t, out, model.EventFeaturePlan)
	if event.Plan == nil || event.Plan.ReviewRetries != 3 {
		t.Fatalf("unexpected dry-run event: %+v", event)
	}
	missing(t, filepath.Join(s.root, ".reifu"))
	out, _ = s.run(model.ExitOK, "help", "feature")
	contains(t, out, "Usage: reifu feature")
}

func TestFeatureInputFileGuardsCLI(t *testing.T) {
	s := featureCLI(t)
	s.workDir = t.TempDir()
	files := cliTest{t: t, root: s.workDir}
	out, _ := runFeatureCLI(s, nil, model.ExitOK, "--json", "Add a cache.")
	var waiting model.FeatureSession
	parseCLIJSON(t, out, &waiting)
	for _, tc := range []struct {
		name, file, data, diagnostic string
	}{
		{"directory", ".", "", "regular file"},
		{"oversize", "large.txt", strings.Repeat("a", (256<<10)+1), "256 KiB"},
		{"nul", "nul.txt", "a\x00b", "NUL"},
		{"invalid UTF-8", "invalid.txt", "\xff", "UTF-8"},
		{"blank", "blank.txt", " \n", "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.file != "." {
				files.write(tc.file, tc.data)
			}
			for _, args := range [][]string{
				{"--file", tc.file},
				{"--session", waiting.SessionID, "--reply-file", tc.file},
			} {
				out, errOut := runFeatureCLI(s, nil, model.ExitGeneral, append([]string{"--stream-json"}, args...)...)
				contains(t, errOut, tc.diagnostic)
				featureEvents(t, out, model.EventFeatureFailed)
			}
		})
	}
}

func TestFeatureArgumentGuardsCLI(t *testing.T) {
	s := featureCLI(t)
	for _, tc := range []struct {
		args       []string
		diagnostic string
	}{
		{[]string{"--session", "../outside"}, "run ID"},
		{[]string{"--json", "--stream-json"}, "mutually exclusive"},
		{[]string{"--file", "request.txt", "request"}, "mutually exclusive"},
		{[]string{"--resume", " "}, "new request"},
		{[]string{"--resume", "--file", ""}, "new request"},
		{[]string{"--reply", ""}, "saved feature session"},
		{[]string{"--resume", "--reply", "", "--reply-file", "reply.txt"}, "mutually exclusive"},
		{[]string{"--review-retries", "10"}, "0"},
		{[]string{"--timeout=-1s"}, "nonnegative"},
		{[]string{"--dry-run", " "}, "empty"},
	} {
		_, errOut := runFeatureCLI(s, nil, model.ExitGeneral, tc.args...)
		contains(t, errOut, tc.diagnostic)
	}
	tty := featureTestTerminal{strings.NewReader("must not be read")}
	_, errOut := runFeatureCLI(s, tty, model.ExitGeneral, "--cancel-on-stdin-eof")
	contains(t, errOut, "interactive mode")
	_, errOut = runFeatureCLI(s, tty, model.ExitGeneral, "--json")
	contains(t, errOut, "empty")
	_, errOut = runFeatureCLI(s, strings.NewReader("must not be read"), model.ExitGeneral, "--cancel-on-stdin-eof", "--json")
	contains(t, errOut, "requires request text or --file")
	for _, tc := range []struct{ input, diagnostic string }{
		{"", "empty"},
		{" \n", "empty"},
		{strings.Repeat("a", (256<<10)+1), "256 KiB"},
		{"a\x00b", "NUL"},
		{"\xff", "UTF-8"},
	} {
		_, errOut = runFeatureCLI(s, strings.NewReader(tc.input), model.ExitGeneral)
		contains(t, errOut, tc.diagnostic)
		_, errOut = runFeatureCLI(s, featureTestTerminal{strings.NewReader(tc.input)}, model.ExitGeneral)
		contains(t, errOut, tc.diagnostic)
	}
	missing(t, filepath.Join(s.root, ".reifu", "features"))
	s.homeDir = s.root
	out, errOut := runFeatureCLI(s, nil, model.ExitGeneral, "--stream-json", "--dry-run")
	contains(t, errOut, "home directory")
	featureEvents(t, out, model.EventFeatureFailed)
}

type featureCancelOutput struct {
	bytes.Buffer
	closeInput func() error
}

func (w *featureCancelOutput) Write(p []byte) (int, error) {
	var event model.FeatureEvent
	if err := json.Unmarshal(p, &event); err == nil && event.Type == model.EventFeatureLog &&
		strings.Contains(event.Text, "feature agent ready") {
		if err := w.closeInput(); err != nil {
			return 0, err
		}
	}
	return w.Buffer.Write(p)
}

func TestFeatureCancelOnStdinEOFCLI(t *testing.T) {
	s := featureCLI(t)
	t.Setenv("REIFU_CLI_TEST_FEATURE_CANCEL", "1")
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	out := featureCancelOutput{closeInput: writer.Close}
	var stderr bytes.Buffer
	cli := app.CLI{
		Stdin: input, Stdout: &out, Stderr: &stderr,
		WorkDir: s.root, HomeDir: testHomeDir, CacheDir: s.cacheDir,
	}
	code := cli.Run([]string{"feature", "--stream-json", "--cancel-on-stdin-eof", "--timeout=5s", "Add a cache."})
	if code != model.ExitDrift {
		t.Fatalf("exit = %d, stdout: %s, stderr: %s", code, &out, &stderr)
	}
	event := featureEvents(t, out.String(), model.EventFeatureFailed)
	contains(t, event.Error, "canceled")
	if event.Session == nil || event.SessionID == "" || event.Session.Commit != "" {
		t.Fatalf("invalid canceled session: %+v", event)
	}
}

func TestFeatureSpecReviewTemplateCLI(t *testing.T) {
	base := t.TempDir()
	s := cliTest{t: t, workDir: base}
	s.run(model.ExitOK, "new", "new-project", "--preset", "minimal")
	if err := os.Mkdir(filepath.Join(base, "existing"), 0755); err != nil {
		t.Fatal(err)
	}
	s.run(model.ExitOK, "init", "existing", "--preset", "minimal")
	for _, name := range []string{"new-project", "existing"} {
		s.root = filepath.Join(base, name)
		contains(t, s.read("prompts/spec_review.md"), "## プロジェクト固有の確認観点")
	}
}
