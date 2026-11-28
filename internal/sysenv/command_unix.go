//go:build !windows

package sysenv

import (
	"context"
	"os/exec"
)

func PrepareCommand(path string, args []string) (CommandFactory, error) {
	return func(ctx context.Context) *exec.Cmd { return exec.CommandContext(ctx, path, args...) }, nil
}

func EnvNameEqual(a, b string) bool { return a == b }
