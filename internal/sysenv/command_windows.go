package sysenv

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
)

// PrepareCommand validates the tokens that cmd.exe would otherwise interpret.
func PrepareCommand(path string, args []string) (CommandFactory, error) {
	var commandLine string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".bat", ".cmd":
		var err error
		path, args, commandLine, err = batchCommand(path, args)
		if err != nil {
			return nil, err
		}
	}
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, path, args...)
		// Keep console Ctrl+C delivery under the CLI's control.
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
			CmdLine:       commandLine,
		}
		return cmd
	}, nil
}

func batchCommand(path string, args []string) (string, []string, string, error) {
	var quoted []string
	for i, arg := range append([]string{path}, args...) {
		if strings.ContainsAny(arg, "\"&|<>()^%!") || strings.ContainsFunc(arg, unicode.IsControl) {
			return "", nil, "", fmt.Errorf("unsafe Windows batch command token at index %d", i)
		}
		quoted = append(quoted, `"`+arg+`"`)
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	shell := filepath.Join(root, "System32", "cmd.exe")
	if _, err := exec.LookPath(shell); err != nil {
		return "", nil, "", fmt.Errorf("resolve Windows batch interpreter: %w", err)
	}
	// /s strips the outer quotes. cmd.exe needs a raw command line because
	// it does not parse the usual Windows argv escaping performed by os/exec.
	args = []string{"/d", "/s", "/c", `"` + strings.Join(quoted, " ") + `"`}
	return shell, args, `"` + shell + `" ` + strings.Join(args, " "), nil
}

func EnvNameEqual(a, b string) bool { return strings.EqualFold(a, b) }
