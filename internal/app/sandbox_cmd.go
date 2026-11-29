package app

import (
	"errors"
	"fmt"
	"github.com/withnic/reifu/internal/model"
	"os"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

func (c CLI) sandbox(args []string) error {
	const usage = "Usage: reifu sandbox network [on|off] [dir] [--json]"
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	if len(args) == 0 || args[0] != "network" {
		return errors.New(usage)
	}
	f := c.flags("sandbox network", "[on|off] [dir]")
	asJSON := f.Bool("json", false, "emit a JSON network report")
	operands, err := c.parseFlags(f, "sandbox network", "[on|off] [dir]", args[1:])
	if err != nil {
		return err
	}
	var setting string
	if len(operands) != 0 && (operands[0] == "on" || operands[0] == "off") {
		setting, operands = operands[0], operands[1:]
	}
	if len(operands) > 1 {
		return errors.New(usage)
	}
	dir := ""
	if len(operands) == 1 {
		dir = operands[0]
	}
	root, err := c.resolveDir(dir)
	if err != nil {
		return err
	}
	// Querying is read-only, like `status` and `link --check`.
	if setting != "" {
		if err := c.rejectHomeDir(root); err != nil {
			return err
		}
	}

	var report struct {
		NetworkAccess bool `json:"network_access"`
		Changed       bool `json:"changed"`
		Synced        bool `json:"synced"`
	}
	valid := false
	var overridden []string
	read := func() ([]byte, error) {
		valid = false
		data, err := readRegular(root, syncer.MasterPath)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, fmt.Errorf("read %s: %w", syncer.MasterPath, os.ErrNotExist)
		}
		cfg, err := parseProjectConfig(data)
		if err != nil {
			return nil, err
		}
		valid = true
		report.NetworkAccess = cfg.Sandbox.NetworkAccess
		overridden = overridden[:0]
		for _, agent := range model.OverrideAgents {
			if o, ok := cfg.Agents.Overrides[agent]; ok && o.Sandbox != nil && o.Sandbox.NetworkAccess != nil {
				overridden = append(overridden, string(agent))
			}
		}
		return data, nil
	}
	if _, err := read(); err != nil {
		return err
	}
	if len(overridden) != 0 {
		if _, err := fmt.Fprintf(c.Stderr, "warning: agents.overrides sets sandbox.network_access for %s; it wins over the shared value\n", strings.Join(overridden, ", ")); err != nil {
			return err
		}
	}
	enabled := setting == "on"
	if setting != "" && report.NetworkAccess != enabled {
		err = fsx.WithFileLock(root, func() error {
			// Another writer may have changed the master since the first read.
			data, err := read()
			if err != nil || report.NetworkAccess == enabled {
				return err
			}
			env, err := sysenv.Detect(root)
			if err != nil {
				return err
			}
			updated, err := jsonc.SetNetworkAccess(data, enabled)
			if err != nil {
				return fmt.Errorf("edit %s: %w", syncer.MasterPath, err)
			}
			if err := fsx.WriteFileAtomic(root, syncer.MasterPath, updated); err != nil {
				return err
			}
			report.NetworkAccess = enabled
			report.Changed = true
			options := syncer.Options{TargetOS: string(env)}
			if !*asJSON {
				options.Warnings = c.Stderr
			}
			_, err = syncer.SyncLocked(root, options)
			report.Synced = err == nil
			return err
		})
	}
	if *asJSON && valid {
		return errors.Join(err, writeJSON(c.Stdout, report))
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Stdout, "sandbox.network_access: %t\n", report.NetworkAccess)
	return err
}
