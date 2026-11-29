package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
)

type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Masked   string `json:"masked"`
}

type Result struct {
	Target   string    `json:"target"`
	Range    string    `json:"range,omitempty"`
	Commits  int       `json:"commits"`
	Findings []Finding `json:"findings"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
}

type Options struct {
	Range       string
	Unpushed    bool
	GuardConfig bool
	Identity    Identity
}

type scanState struct {
	result   Result
	detector detector
	allow    []model.ScanAllowance
}

func Scan(ctx context.Context, root string, options Options) (Result, error) {
	repo, err := Open(ctx, root)
	if err != nil {
		return Result{}, err
	}
	return repo.Scan(ctx, options)
}

func (r Repository) Scan(ctx context.Context, options Options) (Result, error) {
	s := scanState{result: Result{Target: "worktree", Findings: []Finding{}}, detector: newDetector(options.Identity)}
	master, err := r.readConfig()
	if err != nil {
		return Result{}, err
	}
	section, parseErr := scanSection(master)
	configChanged := false
	if options.GuardConfig {
		baseline, err := r.baseline(ctx)
		if err != nil {
			return Result{}, err
		}
		base, err := r.configAt(ctx, baseline)
		if err != nil {
			return Result{}, err
		}
		oldSection, oldErr := scanSection(base)
		configChanged = ((parseErr != nil || oldErr != nil) && master != base) ||
			(section.raw == nil) != (oldSection.raw == nil) || !reflect.DeepEqual(section.value, oldSection.value)
		if configChanged {
			s.add(model.RuleScanConfigChanged, "error", configPath, 0, "", "scan configuration changed")
			// A change must never suppress findings using the proposed allowlist.
			section, parseErr = oldSection, oldErr
		}
	}
	if parseErr == nil {
		s.allow, parseErr = scanAllowances(section)
	}
	if parseErr != nil && !configChanged {
		return Result{}, parseErr
	}
	if options.Unpushed || options.Range != "" {
		err = r.history(ctx, &s, options)
	} else {
		err = r.worktree(ctx, &s)
	}
	return s.result, err
}

type configSection struct {
	raw   json.RawMessage
	value any
}

func scanSection(text string) (configSection, error) {
	if text == "" {
		return configSection{}, nil
	}
	var doc struct{ Scan json.RawMessage }
	if err := jsonc.Unmarshal([]byte(text), &doc); err != nil {
		return configSection{}, fmt.Errorf("invalid JSONC in %s", configPath)
	}
	if doc.Scan == nil {
		return configSection{}, nil
	}
	var value any
	if err := json.Unmarshal(doc.Scan, &value); err != nil {
		return configSection{}, fmt.Errorf("invalid scan section in %s", configPath)
	}
	return configSection{raw: doc.Scan, value: value}, nil
}

func scanAllowances(section configSection) ([]model.ScanAllowance, error) {
	if section.raw == nil {
		return nil, nil
	}
	var cfg model.ScanConfig
	if json.Unmarshal(section.raw, &cfg) != nil {
		return nil, fmt.Errorf("invalid scan section in %s", configPath)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg.Allow, nil
}

func (s *scanState) add(rule, severity, file string, line int, commit, masked string) {
	if severity == "error" {
		s.result.Errors++
	} else {
		s.result.Warnings++
	}
	// Git paths are user-controlled and may themselves contain sensitive values.
	file = s.detector.redact(file, false)
	if severity == "warning" {
		masked = s.detector.redact(masked, true)
	}
	s.result.Findings = append(s.result.Findings, Finding{rule, severity, file, line, commit, masked})
}

func (d detector) redact(file string, errorsOnly bool) string {
	matches := d.matches(file)
	if len(matches) == 0 {
		return file
	}
	slices.SortFunc(matches, func(a, b match) int {
		if a.start == b.start {
			return b.end - a.end
		}
		return a.start - b.start
	})
	var redacted strings.Builder
	end := 0
	for _, m := range matches {
		if errorsOnly && m.severity != "error" {
			continue
		}
		if m.start >= end {
			redacted.WriteString(file[end:m.start])
			if m.severity == "warning" {
				m.masked = d.redact(m.masked, true)
			}
			redacted.WriteString(m.masked)
		}
		end = max(end, m.end)
	}
	redacted.WriteString(file[end:])
	return redacted.String()
}

func (s *scanState) file(file, commit string) {
	if secretName(file) && !allowed(s.allow, model.RuleSecretFile, file, file) {
		s.add(model.RuleSecretFile, "error", file, 0, commit, "sensitive filename")
	}
}

func (s *scanState) line(file string, line int, commit, content string) {
	for _, m := range s.detector.matches(content) {
		if m.severity == "warning" && strings.Contains(content, "reifu:allow-secret") || allowed(s.allow, m.rule, file, m.value) {
			continue
		}
		s.add(m.rule, m.severity, file, line, commit, m.masked)
	}
}

func (s *scanState) author(commit, value string) {
	if masked := emailMask(value); masked != "" && email.FindString(value) == value &&
		!allowed(s.allow, model.RuleAuthorEmail, "", value) {
		s.add(model.RuleAuthorEmail, "warning", "", 0, commit, masked)
	}
}

func (r Result) Write(w io.Writer) error {
	for _, f := range r.Findings {
		location := ""
		if f.Path != "" {
			location = fmt.Sprintf("%q ", f.Path)
		}
		if f.Line != 0 {
			location = fmt.Sprintf("%q:%d ", f.Path, f.Line)
		}
		if f.Commit != "" {
			location = f.Commit + " " + location
		}
		if _, err := fmt.Fprintf(w, "%s%s [%s] %s\n", location, f.Rule, f.Severity, f.Masked); err != nil {
			return err
		}
	}
	if len(r.Findings) == 0 {
		_, err := fmt.Fprintf(w, "見つかりませんでした（%s）\n", r.Target)
		return err
	}
	_, err := fmt.Fprintf(w, "%d error, %d warning（%s）\n", r.Errors, r.Warnings, r.Target)
	return err
}
