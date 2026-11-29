package app

import (
	"errors"
	"fmt"

	"github.com/withnic/reifu/internal/codextrust"
)

func (c CLI) codex(args []string) error {
	const usage = "Usage: reifu codex trust [dir] [--json] [--dry-run]"
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	if args[0] != "trust" {
		return errors.New(usage)
	}
	f := c.flags("codex trust", "[dir]")
	asJSON := f.Bool("json", false, "emit the trust result as JSON")
	dryRun := f.Bool("dry-run", false, "show the proposed change without writing")
	root, err := c.projectRoot(f, "codex trust", args[1:])
	if err != nil {
		return err
	}
	result, err := codextrust.DefaultStore(c.HomeDir).Trust(root, *dryRun)
	if *asJSON && result.ConfigPath != "" {
		return errors.Join(err, writeJSON(c.Stdout, result))
	}
	if err != nil {
		return err
	}
	switch {
	case result.Changed:
		_, err = fmt.Fprintf(c.Stdout, "Codex の設定（%s）に、このプロジェクトを信頼することを書きました\n", result.ConfigPath)
	case result.Trust == codextrust.Trusted:
		_, err = fmt.Fprintln(c.Stdout, "信頼済みです")
	default:
		_, err = fmt.Fprintf(c.Stdout, "Codex の設定（%s）に以下を追加します\n%s", result.ConfigPath, result.Addition)
	}
	return err
}
