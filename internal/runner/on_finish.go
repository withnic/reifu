package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

const onFinishEnv = "REIFU_ON_FINISH"
const onFinishLogName = "on_finish.log"
const defaultOnFinishTimeout = 60 * time.Second

// ResolveOnFinish resolves the user's command before the run starts.
func ResolveOnFinish(workDir, command string) (sysenv.CommandFactory, error) {
	if command == "" {
		return nil, nil
	}
	argv, err := splitFinishCommand(command)
	if err != nil {
		return nil, fmt.Errorf("on-finish: %w", err)
	}
	if strings.EqualFold(filepath.Ext(argv[0]), ".ps1") {
		return nil, errors.New("on-finish: invoke .ps1 files with powershell -NoProfile -File")
	}
	path, err := resolveExecutable(workDir, argv[0])
	if err != nil {
		return nil, fmt.Errorf("on-finish executable %q: %w", argv[0], err)
	}
	if strings.EqualFold(filepath.Ext(path), ".ps1") {
		return nil, errors.New("on-finish: invoke .ps1 files with powershell -NoProfile -File")
	}
	makeCommand, err := sysenv.PrepareCommand(path, argv[1:])
	if err != nil {
		return nil, fmt.Errorf("on-finish: %w", err)
	}
	return makeCommand, nil
}

func splitFinishCommand(command string) ([]string, error) {
	if strings.ContainsAny(command, "\r\n\x00") {
		return nil, errors.New("command contains a newline or NUL")
	}
	var argv []string
	var arg strings.Builder
	var quoted, started bool
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case c == '\\' && i+1 < len(command) && command[i+1] == '"':
			arg.WriteByte('"')
			i++
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ' ' || c == '\t'):
			if started {
				argv = append(argv, arg.String())
				arg.Reset()
				started = false
			}
			continue
		default:
			arg.WriteByte(c)
		}
		started = true
	}
	if quoted {
		return nil, errors.New("unclosed double quote")
	}
	if started {
		argv = append(argv, arg.String())
	}
	if len(argv) == 0 || argv[0] == "" {
		return nil, errors.New("empty command")
	}
	return argv, nil
}

type finishedPhase struct {
	Name            string            `json:"name"`
	Status          model.PhaseStatus `json:"status"`
	ImplementCommit string            `json:"implement_commit,omitempty"`
	ReviewCommit    string            `json:"review_commit,omitempty"`
}

type finishedRun struct {
	SchemaVersion int               `json:"schema_version"`
	Event         string            `json:"event"`
	RunID         string            `json:"run_id"`
	Root          string            `json:"root"`
	Status        model.PhaseStatus `json:"status"`
	ExitCode      model.ExitCode    `json:"exit_code"`
	Error         string            `json:"error,omitempty"`
	StartedAt     time.Time         `json:"started_at"`
	FinishedAt    time.Time         `json:"finished_at"`
	Completed     int               `json:"completed"`
	Total         int               `json:"total"`
	Phases        []finishedPhase   `json:"phases"`
}

// Finish runs the prepared command once, after the caller writes the final CLI output.
// The context controls the command independently of cancellation of the run itself.
func (r Result) Finish(ctx context.Context, exitCode model.ExitCode) {
	if r.finish != nil {
		r.finish(ctx, exitCode)
	}
}

func (e *execution) finishCommand(ctx context.Context, runErr error, exitCode model.ExitCode) {
	summary := e.run.Summary()
	payload := finishedRun{
		SchemaVersion: 1, Event: "run_finished", RunID: e.run.RunID, Root: e.Root,
		Status: e.terminalEvent(runErr).Status, ExitCode: exitCode,
		StartedAt: e.run.StartedAt.UTC(), FinishedAt: e.finishedAt,
		Completed: summary.Completed, Total: summary.Total, Phases: make([]finishedPhase, 0, summary.Total),
	}
	if runErr != nil {
		payload.Error = runErr.Error()
	}
	for _, p := range e.run.Phases {
		payload.Phases = append(payload.Phases, finishedPhase{
			Name: p.Name, Status: p.Status, ImplementCommit: p.ImplementCommit, ReviewCommit: p.ReviewCommit,
		})
	}
	logRel := e.run.RunDir + "/" + onFinishLogName
	if err := e.runFinishCommand(ctx, payload, logRel); err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: on-finish: %s (see %s)\n", strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error()), logRel)
	}
}

func (e *execution) openRunLog(rel string) (*os.File, error) {
	path, err := projectPath(e.Root, rel)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("append log %q: target must be a regular file", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
}

func (e *execution) runFinishCommand(ctx context.Context, payload finishedRun, logRel string) error {
	var input bytes.Buffer
	if err := json.NewEncoder(&input).Encode(payload); err != nil {
		return err
	}
	logFile, err := e.openRunLog(logRel)
	if err != nil {
		return err
	}
	timeout := e.OnFinishTimeout
	if timeout <= 0 {
		timeout = defaultOnFinishTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := e.OnFinish(ctx)
	cmd.Dir = e.Root
	cmd.Env = append(cmd.Environ(),
		"REIFU_RUN_ID="+payload.RunID,
		"REIFU_RUN_STATUS="+string(payload.Status),
		"REIFU_ROOT="+payload.Root,
		"REIFU_COMPLETED="+strconv.Itoa(payload.Completed),
		"REIFU_TOTAL="+strconv.Itoa(payload.Total),
		"REIFU_EXIT_CODE="+strconv.Itoa(int(payload.ExitCode)),
	)
	cmd.Stdin = &input
	var out io.Writer = logFile
	if e.EventSink != nil {
		out = io.MultiWriter(logFile, e.Diagnostics)
	} else if e.Progress != nil && e.Progress != io.Discard {
		out = io.MultiWriter(logFile, e.Progress)
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	sysenv.KillTreeOnCancel(cmd)
	runErr := cmd.Run()
	closeErr := logFile.Close()
	if runErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return runErr
	}
	return closeErr
}
