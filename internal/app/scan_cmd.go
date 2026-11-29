package app

import (
	"context"
	"errors"
	"flag"
	"os"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
)

func (c CLI) scanIdentity() scan.Identity {
	home := c.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return scan.UserIdentity(home, os.Getenv)
}

func (c CLI) scanChanges(args []string) error {
	f := c.flags("scan", "[dir]")
	var options scan.Options
	f.StringVar(&options.Range, "range", "", "scan commits in <rev>..<rev>")
	f.BoolVar(&options.Unpushed, "unpushed", false, "scan commits that have not been pushed")
	asJSON := f.Bool("json", false, "emit one JSON result")
	strict := f.Bool("strict", false, "exit 2 for warnings as well as errors")
	root, err := c.projectRoot(f, "scan", args)
	if err != nil {
		return err
	}
	var rangeSet bool
	f.Visit(func(opt *flag.Flag) {
		rangeSet = rangeSet || opt.Name == "range"
	})
	if rangeSet && (options.Range == "" || options.Unpushed) {
		return errors.New("--range requires a range and cannot be combined with --unpushed")
	}
	options.Identity = c.scanIdentity()
	result, err := scan.Scan(context.Background(), root, options)
	if err != nil {
		return err
	}
	if *asJSON {
		err = writeJSON(c.Stdout, result)
	} else {
		err = result.Write(c.Stdout)
	}
	if err != nil {
		return err
	}
	if result.Errors > 0 || *strict && result.Warnings > 0 {
		return &model.ExitError{Code: model.ExitDrift}
	}
	return nil
}
