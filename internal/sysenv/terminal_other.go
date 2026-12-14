//go:build !linux && !darwin && !windows

package sysenv

import (
	"io"
	"os"
)

func IsTerminal(*os.File) bool { return false }

func PrepareVirtualTerminal(io.Writer) (bool, func()) { return false, func() {} }
