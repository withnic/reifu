package scan

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/model"
)

type Identity struct {
	Homes []string
	Users []string
}

func UserIdentity(home string, getenv func(string) string) Identity {
	return Identity{
		Homes: []string{home, getenv("USERPROFILE"), getenv("HOME")},
		Users: []string{getenv("USERNAME"), getenv("USER")},
	}
}

type match struct {
	rule, severity, value, masked string
	start, end                    int
}

type tokenRule struct {
	id      string
	prefix  string
	pattern *regexp.Regexp
}

var tokens = []tokenRule{
	{model.RuleAPIKey, "AKIA", regexp.MustCompile("AKIA[A-Z0-9]{16}")},
	{model.RuleAPIKey, "", regexp.MustCompile("gh[posu]_[A-Za-z0-9]{36}")},
	{model.RuleAPIKey, "github_pat_", regexp.MustCompile("github_pat_[A-Za-z0-9_]{22,}")},
	{model.RuleAPIKey, "sk-ant-", regexp.MustCompile("sk-ant-[A-Za-z0-9_-]{20,}")},
	{model.RuleAPIKey, "sk-", regexp.MustCompile("sk-[A-Za-z0-9_-]{20,}")},
	{model.RuleAPIKey, "AIza", regexp.MustCompile("AIza[A-Za-z0-9_-]{35}")},
	{model.RuleAPIKey, "", regexp.MustCompile("xox[abprs]-[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*")},
	{model.RuleWebhookURL, "hooks.slack.com/services/", regexp.MustCompile("hooks\\.slack\\.com/services/T[A-Za-z0-9]+/B[A-Za-z0-9]+/[A-Za-z0-9]+")},
	{model.RuleWebhookURL, "", regexp.MustCompile("discord(?:app)?\\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+")},
}

var privateKey = regexp.MustCompile("-{5}BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-{5}")
var email = regexp.MustCompile("[A-Za-z0-9.!#$%&'*+/=?^_{}|~%-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+")
var homeMask = "C:\\Users\\<ユーザー名>"

func maskToken(prefix, token string) string {
	if len(token)-len(prefix) <= 4 {
		return prefix + "****"
	}
	return prefix + "****…" + token[len(token)-4:]
}

func tokenChar(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b == '-'
}

func emailMask(address string) string {
	local, domain, ok := strings.Cut(strings.ToLower(address), "@")
	if !ok || local == "noreply" || domain == "users.noreply.github.com" {
		return ""
	}
	for _, excluded := range []string{"example.com", "example.org", "example.net", "example", "test", "invalid", "localhost"} {
		if domain == excluded || strings.HasSuffix(domain, "."+excluded) {
			return ""
		}
	}
	return address[:1] + "***@" + address[len(local)+1:]
}

func secretName(name string) bool {
	base := strings.ToLower(path.Base(name))
	switch base {
	case ".env.example", ".env.sample", ".env.template":
		return false
	case ".env", "id_rsa", "id_ed25519", "id_ecdsa":
		return true
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".pfx", ".p12":
		return true
	}
	return strings.HasPrefix(base, ".env.")
}

type detector struct {
	homes []*regexp.Regexp
}

func newDetector(identity Identity) detector {
	homes := slices.Clone(identity.Homes)
	for _, user := range identity.Users {
		if user == "" || strings.ContainsAny(user, "/\\") {
			continue
		}
		for _, root := range []string{"C:/Users/", "/home/", "/Users/", "/mnt/c/Users/"} {
			homes = append(homes, root+user)
		}
	}
	seen := map[string]bool{}
	var d detector
	for _, home := range homes {
		home = strings.TrimRight(strings.TrimSpace(home), "/\\")
		if home == "" || home == "." || len(home) == 2 && home[1] == ':' {
			continue
		}
		parts := strings.Split(strings.ReplaceAll(home, "\\", "/"), "/")
		for i, part := range parts {
			parts[i] = regexp.QuoteMeta(part)
		}
		// Recognize native separators and escaped backslashes in source strings.
		pattern := "(?i)" + strings.Join(parts, "[/\\\\]{1,2}")
		if !seen[strings.ToLower(pattern)] {
			d.homes = append(d.homes, regexp.MustCompile(pattern))
			seen[strings.ToLower(pattern)] = true
		}
	}
	return d
}

func (d detector) matches(line string) []match {
	var matches []match
	for _, pos := range privateKey.FindAllStringIndex(line, -1) {
		matches = append(matches, match{model.RulePrivateKey, "error", line[pos[0]:pos[1]], "**** (private key header)", pos[0], pos[1]})
	}
	for _, rule := range tokens {
		for _, pos := range rule.pattern.FindAllStringIndex(line, -1) {
			start, end := pos[0], pos[1]
			value := line[start:end]
			if (start > 0 && tokenChar(line[start-1])) || (end < len(line) && tokenChar(line[end])) ||
				(rule.prefix == "sk-" && strings.HasPrefix(value, "sk-ant-")) {
				continue
			}
			prefix := rule.prefix
			if prefix == "" {
				prefix = value[:4]
				if rule.id == model.RuleWebhookURL {
					prefix = value[:strings.Index(value, "/webhooks/")+len("/webhooks/")]
				}
			}
			matches = append(matches, match{rule.id, "error", value, maskToken(prefix, value), start, end})
		}
	}
	for _, home := range d.homes {
		for _, pos := range home.FindAllStringIndex(line, -1) {
			start, end := pos[0], pos[1]
			if end < len(line) {
				next, _ := utf8.DecodeRuneInString(line[end:])
				if unicode.IsLetter(next) || unicode.IsNumber(next) || next == '_' || next == '-' || next == '.' && end+1 < len(line) && tokenChar(line[end+1]) {
					continue
				}
			}
			// A Windows or WSL path also matches its /Users/ suffix.
			overlap := slices.ContainsFunc(matches, func(m match) bool {
				return m.rule == model.RuleHomePath && start < m.end && end > m.start
			})
			if !overlap {
				matches = append(matches, match{model.RuleHomePath, "error", line[start:end], homeMask, start, end})
			}
		}
	}
	for _, pos := range email.FindAllStringIndex(line, -1) {
		value := line[pos[0]:pos[1]]
		if masked := emailMask(value); masked != "" {
			matches = append(matches, match{model.RuleEmail, "warning", value, masked, pos[0], pos[1]})
		}
	}
	return matches
}

func allowed(entries []model.ScanAllowance, rule, file, value string) bool {
	for _, entry := range entries {
		if entry.Rule != rule || entry.Value != "" && entry.Value != value {
			continue
		}
		if entry.Path != "" {
			if ok, _ := path.Match(entry.Path, file); !ok {
				continue
			}
		}
		return true
	}
	return false
}
