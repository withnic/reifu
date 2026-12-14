package app

import (
	"errors"
	"fmt"
	"io"

	"github.com/withnic/reifu/internal/gate"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
)

// GateReport is the output of reifu gate --json and the gate in status.
type GateReport = model.GateStatus

func (c CLI) gateStore() (gate.Store, error) {
	dir, err := c.limitsDir()
	if err != nil {
		return gate.Store{}, err
	}
	return gate.Store{Dir: dir}, nil
}

// gateReport reads the project's gate and its approval.
func (c CLI) gateReport(root string, cfg model.ReifuConfig) (GateReport, error) {
	report := GateReport{Gate: cfg.Gate()}
	if report.Gate.Steps == nil {
		report.Gate.Steps = [][]string{}
	}
	store, err := c.gateStore()
	if err != nil {
		return report, err
	}
	approval, ok, err := store.Approved(root)
	if ok {
		approved := approval.Gate
		at := approval.ApprovedAt
		report.Approved, report.ApprovedAt = &approved, &at
	}
	report.IsApproved = report.Gate.Empty() || (ok && approval.Equal(report.Gate))
	return report, err
}

func (c CLI) gateCommand(args []string) error {
	const usage = "Usage: reifu gate [dir] [--json]\n       reifu gate approve [dir] [--json]"
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	approve := len(args) > 0 && args[0] == "approve"
	if approve {
		args = args[1:]
	}
	name := "gate"
	if approve {
		name = "gate approve"
	}
	f := c.flags(name, "[dir]")
	asJSON := f.Bool("json", false, "emit the gate and its approval as JSON")
	root, err := c.projectRoot(f, name, args)
	if err != nil {
		return err
	}
	data, err := readRegular(root, syncer.MasterPath)
	if err != nil {
		return err
	}
	if data == nil {
		return fmt.Errorf("%s not found in %q", syncer.MasterPath, root)
	}
	cfg, err := parseProjectConfig(data)
	if err != nil {
		return err
	}
	if approve {
		if err := c.approveGate(root, cfg); err != nil {
			return err
		}
	}
	report, err := c.gateReport(root, cfg)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.Stdout, report)
	}
	return printGate(c.Stdout, report)
}

// approveGate records the project's current gate as approved. An empty gate
// needs no approval and is not recorded.
func (c CLI) approveGate(root string, cfg model.ReifuConfig) error {
	g := cfg.Gate()
	if g.Empty() {
		return nil
	}
	store, err := c.gateStore()
	if err != nil {
		return err
	}
	if store.Dir == "" {
		return errors.New("no location for gate approvals")
	}
	return store.Approve(root, g)
}

func printGate(w io.Writer, report GateReport) error {
	if report.Gate.Empty() {
		_, err := fmt.Fprintln(w, "gate: none")
		return err
	}
	state := "approved"
	if !report.IsApproved {
		state = "not approved (run \"reifu gate approve\")"
	}
	if _, err := fmt.Fprintf(w, "gate: %s, retries %d, timeout %s\n", state, report.Gate.Retries, report.Gate.Timeout); err != nil {
		return err
	}
	if err := printGateCommands(w, report.Gate); err != nil {
		return err
	}
	if !report.IsApproved && report.Approved != nil && !report.Approved.Empty() {
		if _, err := fmt.Fprintf(w, "approved: retries %d, timeout %s\n", report.Approved.Retries, report.Approved.Timeout); err != nil {
			return err
		}
		if err := printGateCommands(w, *report.Approved); err != nil {
			return err
		}
	}
	return nil
}

// printGateCommands lists gate_steps, then gate_test_sizes by size as
// "  (<size>) <command>" (spec 043 §2.7).
func printGateCommands(w io.Writer, g model.Gate) error {
	for _, step := range g.Steps {
		if _, err := fmt.Fprintf(w, "  %s\n", model.CommandLine(step)); err != nil {
			return err
		}
	}
	for _, size := range g.TestSizes.Names() {
		for _, step := range g.TestSizes[size] {
			if _, err := fmt.Fprintf(w, "  (%s) %s\n", size, model.CommandLine(step)); err != nil {
				return err
			}
		}
	}
	return nil
}

// approvePresetGate approves the project's gate after reifu wrote it from a
// preset: the user chose the preset, so its gate needs no second approval. A
// gate that differs from the preset's (kept from before) is left alone.
func (c CLI) approvePresetGate(root string, preset model.Gate) {
	if preset.Empty() {
		return
	}
	data, err := readRegular(root, syncer.MasterPath)
	if err != nil || data == nil {
		return
	}
	cfg, err := parseProjectConfig(data)
	if err != nil || !cfg.Gate().Equal(preset) {
		return
	}
	if err := c.approveGate(root, cfg); err != nil {
		fmt.Fprintf(c.Stderr, "warning: approve the gate: %v; run \"reifu gate approve\"\n", err)
	}
}
