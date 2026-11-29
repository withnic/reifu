//go:build !linux && !darwin && !windows

package sysenv

import "os"

func IsTerminal(*os.File) bool { return false }
