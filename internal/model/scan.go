package model

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

const (
	RulePrivateKey        = "private-key"
	RuleAPIKey            = "api-key"
	RuleWebhookURL        = "webhook-url"
	RuleSecretFile        = "secret-file"
	RuleHomePath          = "home-path"
	RuleEmail             = "email"
	RuleAuthorEmail       = "author-email"
	RuleScanConfigChanged = "scan-config-changed"
)

// RuntimePaths are top-level paths that `reifu run` never commits. Patterns
// use path.Match syntax and are compared case-insensitively.
var RuntimePaths = []string{".reifu", ".reifu.run.json", ".reifu.state.json", ".reifu.lock", ".reifu.tmp.*", "BLOCKED_REPORT.md"}

type ScanConfig struct {
	Allow []ScanAllowance `json:"allow,omitempty"`
}

type ScanAllowance struct {
	Rule  string `json:"rule"`
	Value string `json:"value,omitempty"`
	Path  string `json:"path,omitempty"`
}

func (c ScanConfig) Validate() error {
	for i, entry := range c.Allow {
		field := fmt.Sprintf("scan.allow[%d]", i)
		switch entry.Rule {
		case RulePrivateKey, RuleHomePath:
			if entry.Value == "" {
				return invalid(field+".value", errors.New("value is required for this rule"))
			}
		case RuleAPIKey, RuleWebhookURL, RuleSecretFile, RuleEmail, RuleAuthorEmail:
		default:
			return invalid(field+".rule", errors.New("expected a supported scan rule"))
		}
		if entry.Value == "" && entry.Path == "" {
			return invalid(field, errors.New("value or path is required"))
		}
		if entry.Path != "" {
			pattern := entry.Path
			_, err := path.Match(pattern, "")
			if err != nil || strings.ContainsAny(pattern, "\\:\x00") || path.IsAbs(pattern) ||
				path.Clean(pattern) != pattern || pattern == "." || pattern == ".." || strings.HasPrefix(pattern, "../") {
				return invalid(field+".path", errors.New("expected a repository-relative slash-separated glob"))
			}
		}
	}
	return nil
}
