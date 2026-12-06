package main

import (
	"os"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/sysenv"
)

func main() {
	fsx.CleanPreviousExecutable()
	sysenv.SanitizeProcessPath()
	cli := app.CLI{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	os.Exit(int(cli.Run(os.Args[1:])))
}
