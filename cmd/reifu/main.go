package main

import (
	"os"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/fsx"
)

func main() {
	fsx.CleanPreviousExecutable()
	cli := app.CLI{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	os.Exit(int(cli.Run(os.Args[1:])))
}
