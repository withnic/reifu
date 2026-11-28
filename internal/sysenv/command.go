package sysenv

import (
	"context"
	"os/exec"
)

type CommandFactory func(context.Context) *exec.Cmd
