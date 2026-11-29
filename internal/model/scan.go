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
